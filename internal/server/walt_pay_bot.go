package server

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mesh/internal/dbutil"
	"mesh/internal/settings"
	"mesh/internal/telegram"
	"mesh/internal/transport"
)

func waltCreate(ctx context.Context, db *sql.DB, cfg *settings.Config, order waltIntent) (string, error) {
	// First redemption is atomically checked against the handoff deadline by
	// waltBotHandle. A claimed intent must recover the same provider order even
	// after that deadline; an ambiguous POST retries its persisted external ID.
	if order.Redeemed == 0 {
		return "", errors.New("intent redemption required")
	}
	if order.Provider != "" && waltPayLinkValid(order.Link) {
		return order.Link, nil
	}
	// Retry exactly the persisted terms, including TTL; ALREADY recovers ambiguity.
	input := json.RawMessage(order.ProviderRequest)
	var response struct {
		Status string      `json:"status"`
		Data   waltPreview `json:"data"`
	}
	if err := waltCall(ctx, cfg.WaltPay.Key, "POST", "/wpay/store-api/v1/order", input, &response); err != nil {
		return "", err
	}
	id, err := strconv.ParseInt(response.Data.ID, 10, 64)
	amount, moneyErr := waltAtoms(response.Data.Amount)
	if (response.Status != "SUCCESS" && response.Status != "ALREADY") || err != nil || id <= 0 || strconv.FormatInt(id, 10) != response.Data.ID || moneyErr != nil || amount != order.Amount || !waltPayLinkValid(response.Data.Link) {
		return "", errors.New("provider create response mismatch")
	}
	switch response.Data.Status {
	case "ACTIVE", "PAID", "EXPIRED", "CANCELLED":
	default:
		return "", errors.New("unknown Walt create status")
	}
	_, err = db.ExecContext(ctx, "UPDATE walt_intents SET provider_id=?,pay_link=? WHERE id=? AND (provider_id='' OR provider_id=?)", response.Data.ID, response.Data.Link, order.ID, response.Data.ID)
	if err != nil {
		return "", err
	}
	return response.Data.Link, nil
}

// Called only by the authenticated Lumi webhook. Consume payment commands even
// when disabled, keeping tokens out of private conversation and model ingestion.
func waltBotHandle(service ChatService, node string, w http.ResponseWriter, r *http.Request, update TelegramUpdate) bool {
	parsed := telegram.LumiCommandsParse(update.Message.Text)
	if !strings.HasPrefix(parsed.Message, "/start dew_") {
		return false
	}
	message := update.Message
	sender := message.From
	if parsed.Foreign || message.Chat.Type != "private" || sender.ID <= 0 || sender.IsBot || message.Chat.ID != sender.ID || update.UpdateId <= 0 {
		transport.WriteJSON(w, 200, true)
		return true
	}
	token := strings.TrimPrefix(parsed.Message, "/start dew_")
	decoded, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(decoded) != 32 {
		transport.WriteJSON(w, 200, true)
		return true
	}
	db := service.Database
	ctx := r.Context()
	if waltEnsure(db, ctx) != nil {
		transport.WriteError(w, 503, "Walt bridge unavailable")
		return true
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		transport.WriteError(w, 503, "Walt bridge unavailable")
		return true
	}
	defer dbutil.IgnoreCleanupError(tx.Rollback)
	order, err := waltScan(tx.QueryRowContext(ctx, "SELECT "+waltColumns+" FROM walt_intents WHERE token_hash=?", waltHash(token)))
	cfg := service.Configuration
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		transport.WriteError(w, 503, "Walt bridge unavailable")
		return true
	}
	if err != nil || order.State == "credited" || order.Buyer != sender.ID || order.Node != node || order.Store != cfg.WaltPay.Store || order.Bot != telegramInitBotID(cfg.LumiBotToken) || waltUnavailable(cfg, order.App) != "" || (order.Redeemed == 0 && order.Expires <= time.Now().Unix()) {
		transport.WriteJSON(w, 200, true)
		return true
	}
	var linked int64
	err = tx.QueryRowContext(ctx, "SELECT b.telegram_id FROM server_lumi_telegram b JOIN server_apps a ON a.app_id=? AND a.status='active' WHERE b.account_id=? AND NOT EXISTS(SELECT 1 FROM server_app_manifests m WHERE m.app_id=a.app_id AND (m.status<>'active' OR (m.expires_at>0 AND m.expires_at<=?)))", order.App, order.Account, time.Now().Unix()).Scan(&linked)
	if err != nil || linked != order.Buyer {
		transport.WriteJSON(w, 200, true)
		return true
	}
	if _, err = tx.ExecContext(ctx, "UPDATE walt_intents SET redeemed=1 WHERE id=?", order.ID); err != nil {
		transport.WriteError(w, 503, "Walt bridge persistence failed")
		return true
	}
	var prior string
	var delivered int
	_, err = tx.ExecContext(ctx, "INSERT INTO walt_updates(bot_id,update_id,intent_id) VALUES(?,?,?) ON CONFLICT DO NOTHING", order.Bot, update.UpdateId, order.ID)
	if err == nil {
		err = tx.QueryRowContext(ctx, "SELECT intent_id,delivered FROM walt_updates WHERE bot_id=? AND update_id=?", order.Bot, update.UpdateId).Scan(&prior, &delivered)
	}
	if err == nil && (prior != order.ID || delivered != 0) {
		transport.WriteJSON(w, 200, true)
		return true
	}
	if err != nil || tx.Commit() != nil {
		transport.WriteError(w, 503, "Walt bridge persistence failed")
		return true
	}
	order.Redeemed = 1
	link, err := waltCreate(ctx, db, cfg, order)
	if err != nil {
		transport.WriteError(w, 503, "Walt order creation pending")
		return true
	}
	claim, err := db.ExecContext(ctx, "UPDATE walt_updates SET delivered=1 WHERE bot_id=? AND update_id=? AND intent_id=? AND delivered=0", order.Bot, update.UpdateId, order.ID)
	if err != nil {
		transport.WriteError(w, 503, "Walt update persistence failed")
		return true
	}
	count, err := claim.RowsAffected()
	if err != nil || count != 1 {
		transport.WriteJSON(w, 200, true)
		return true
	}
	// Webhook-response sendMessage stays inside the authenticated bot dialog.
	keyboard := map[string]any{"inline_keyboard": [][]map[string]string{{{"text": "👛 Walt Pay", "url": link}}}}
	transport.WriteJSON(w, 200, map[string]any{"method": "sendMessage", "chat_id": sender.ID, "text": "Dew purchase", "reply_markup": keyboard})
	return true
}
