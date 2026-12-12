package main

import (
	"fmt"
	"strings"
)

type LinkResponse struct {
	Url string `json:"url"`
}

type LinkResult struct {
	Status string `json:"link_status"`
	Error  Error  `json:"-"`
}

type TelegramUser struct {
	ID    int64 `json:"id"`
	IsBot bool  `json:"is_bot"`
}

type TelegramChat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

type TelegramReply struct {
	From TelegramUser `json:"from"`
}

type TelegramMessage struct {
	MessageId       int64         `json:"message_id"`
	From            TelegramUser  `json:"from"`
	Chat            TelegramChat  `json:"chat"`
	Text            string        `json:"text"`
	MessageThreadId int64         `json:"message_thread_id"`
	ReplyToMessage  TelegramReply `json:"reply_to_message"`
}

type TelegramCallback struct {
	ID      string          `json:"id"`
	From    TelegramUser    `json:"from"`
	Message TelegramMessage `json:"message"`
	Data    string          `json:"data"`
}

type TelegramUpdate struct {
	UpdateId      int64            `json:"update_id"`
	Message       TelegramMessage  `json:"message"`
	CallbackQuery TelegramCallback `json:"callback_query"`
}

type LumiUpdate struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind"`
	Text     string `json:"text"`
	Choice   int    `json:"choice"`
	CanReply bool   `json:"can_reply,omitempty"`
}

type LumiPoll struct {
	Linked   bool       `json:"linked"`
	LinkedAt int64      `json:"linked_at"`
	Update   LumiUpdate `json:"update"`
}

type LumiReceipt struct {
	ID     int64  `json:"id"`
	Client string `json:"client"`
	Reply  string `json:"reply"`
}

type LumiMessage struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	Draft string `json:"draft"`
	Time  int64  `json:"time"`
}

const HandledUpdateSeconds = 86400

var ClaimTelegramReply = `UPDATE server_lumi_updates SET done=1,done_at=?4,text=''
WHERE account_id=?1 AND id=?2 AND executor=?3 AND done=0
  AND kind='message' AND telegram_message_id>0 AND EXISTS(
      SELECT 1 FROM server_lumi_telegram
      WHERE account_id=?1 AND telegram_id=server_lumi_updates.telegram_chat_id)
RETURNING telegram_chat_id,telegram_message_id
`
var ReadTelegramReply = `SELECT telegram_reply_id FROM server_lumi_updates
WHERE account_id=?1 AND id=?2 AND executor=?3 AND done=1
  AND kind='message' AND telegram_message_id>0 AND EXISTS(
      SELECT 1 FROM server_lumi_telegram
      WHERE account_id=?1 AND telegram_id=server_lumi_updates.telegram_chat_id)
`
var ForgetReport = "CREATE TRIGGER IF NOT EXISTS server_lumi_forget_report AFTER DELETE ON server_app_feedback BEGIN DELETE FROM server_lumi_updates WHERE kind='feedback' AND (CASE WHEN json_valid(text) THEN json_extract(text,'$.account_id') END)=OLD.account_id AND (CASE WHEN json_valid(text) THEN json_extract(text,'$.report_id') END)=OLD.id; END"
var AcknowledgeReport = "UPDATE server_app_feedback SET owner_delivered=1 WHERE owner_delivered=0 AND EXISTS(SELECT 1 FROM server_lumi_updates u WHERE u.account_id=?1 AND u.id=?2 AND u.executor=?3 AND u.kind='feedback' AND (CASE WHEN json_valid(u.text) THEN json_extract(u.text,'$.account_id') END)=server_app_feedback.account_id AND (CASE WHEN json_valid(u.text) THEN json_extract(u.text,'$.report_id') END)=server_app_feedback.id)"
var MarkAcknowledgedReports = "UPDATE server_app_feedback SET owner_delivered=1 WHERE owner_delivered=0 AND EXISTS(SELECT 1 FROM server_lumi_updates u WHERE u.done=1 AND u.kind='feedback' AND (CASE WHEN json_valid(u.text) THEN json_extract(u.text,'$.account_id') END)=server_app_feedback.account_id AND (CASE WHEN json_valid(u.text) THEN json_extract(u.text,'$.report_id') END)=server_app_feedback.id)"
var DeleteOrphanedReports = "DELETE FROM server_lumi_updates WHERE kind='feedback' AND NOT EXISTS(SELECT 1 FROM server_app_feedback f WHERE f.account_id=(CASE WHEN json_valid(server_lumi_updates.text) THEN json_extract(server_lumi_updates.text,'$.account_id') END) AND f.id=(CASE WHEN json_valid(server_lumi_updates.text) THEN json_extract(server_lumi_updates.text,'$.report_id') END))"

func lumiTelegramEnsureSchema(database *Database, context Context) bool {
	value_0 := "CREATE TABLE IF NOT EXISTS server_lumi_link_codes(code TEXT PRIMARY KEY,account_id TEXT NOT NULL REFERENCES server_users(user_id_hash) ON DELETE CASCADE,expires INTEGER NOT NULL); CREATE TABLE IF NOT EXISTS server_lumi_telegram(account_id TEXT PRIMARY KEY REFERENCES server_users(user_id_hash) ON DELETE CASCADE,telegram_id INTEGER NOT NULL UNIQUE,linked_at INTEGER NOT NULL); CREATE TABLE IF NOT EXISTS server_lumi_updates(id INTEGER PRIMARY KEY,account_id TEXT NOT NULL REFERENCES server_users(user_id_hash) ON DELETE CASCADE,kind TEXT NOT NULL,text TEXT NOT NULL,choice INTEGER NOT NULL DEFAULT 0,done INTEGER NOT NULL DEFAULT 0,executor TEXT NOT NULL DEFAULT ''); CREATE TABLE IF NOT EXISTS server_lumi_deliveries(account_id TEXT NOT NULL REFERENCES server_users(user_id_hash) ON DELETE CASCADE,id TEXT NOT NULL,state TEXT NOT NULL,PRIMARY KEY(account_id,id));"
	result := sqlExec(database, context, value_0, nil)
	if result.Error != nil {
		return false
	}
	if storeSchemaAddColumn(database, context, "server_lumi_link_codes", "consumed_at", "ALTER TABLE server_lumi_link_codes ADD COLUMN consumed_at INTEGER NOT NULL DEFAULT 0") !=
		nil {
		return false
	}
	if storeSchemaAddColumn(database, context, "server_lumi_link_codes", "telegram_id", "ALTER TABLE server_lumi_link_codes ADD COLUMN telegram_id INTEGER NOT NULL DEFAULT 0") !=
		nil {
		return false
	}
	if storeSchemaAddColumn(database, context, "server_lumi_updates", "done_at", "ALTER TABLE server_lumi_updates ADD COLUMN done_at INTEGER NOT NULL DEFAULT 0") !=
		nil {
		return false
	}
	if storeSchemaAddColumn(database, context, "server_lumi_updates", "telegram_chat_id", "ALTER TABLE server_lumi_updates ADD COLUMN telegram_chat_id INTEGER NOT NULL DEFAULT 0") !=
		nil || (storeSchemaAddColumn(database, context, "server_lumi_updates", "telegram_message_id", "ALTER TABLE server_lumi_updates ADD COLUMN telegram_message_id INTEGER NOT NULL DEFAULT 0") !=
		nil) || (storeSchemaAddColumn(database, context, "server_lumi_updates", "telegram_reply_id", "ALTER TABLE server_lumi_updates ADD COLUMN telegram_reply_id INTEGER NOT NULL DEFAULT 0") !=
		nil) {
		return false
	}
	if storeSchemaAddColumn(database, context, "server_app_feedback", "owner_delivered", "ALTER TABLE server_app_feedback ADD COLUMN owner_delivered INTEGER NOT NULL DEFAULT 0") !=
		nil {
		return false
	}
	value_13 := "CREATE TRIGGER IF NOT EXISTS server_lumi_forget_report AFTER DELETE ON server_app_feedback BEGIN DELETE FROM server_lumi_updates WHERE kind='feedback' AND (CASE WHEN json_valid(text) THEN json_extract(text,'$.account_id') END)=OLD.account_id AND (CASE WHEN json_valid(text) THEN json_extract(text,'$.report_id') END)=OLD.id; END"
	trigger := sqlExec(database, context, value_13, nil)
	return trigger.Error == nil
}

func lumiTelegramSchema(service chatChat, request *Request) bool {
	return lumiTelegramEnsureSchema(service.Database, httpContext(request))
}

func lumiTelegramPrune(transaction *SQLTransaction, context Context, now int64) Error {
	value_0 := "UPDATE server_app_feedback SET owner_delivered=1 WHERE owner_delivered=0 AND EXISTS(SELECT 1 FROM server_lumi_updates u WHERE u.done=1 AND u.kind='feedback' AND (CASE WHEN json_valid(u.text) THEN json_extract(u.text,'$.account_id') END)=server_app_feedback.account_id AND (CASE WHEN json_valid(u.text) THEN json_extract(u.text,'$.report_id') END)=server_app_feedback.id)"
	marked := sqlExecTx(transaction, context, value_0, nil)
	if marked.Error != nil {
		return marked.Error
	}
	handledBefore := []any{now - 86400}
	handled := sqlExecTx(transaction, context, "DELETE FROM server_lumi_updates WHERE done=1 AND (kind='feedback' OR done_at<?1)", handledBefore)
	if handled.Error != nil {
		return handled.Error
	}
	value_3 := "DELETE FROM server_lumi_updates WHERE kind='feedback' AND NOT EXISTS(SELECT 1 FROM server_app_feedback f WHERE f.account_id=(CASE WHEN json_valid(server_lumi_updates.text) THEN json_extract(server_lumi_updates.text,'$.account_id') END) AND f.id=(CASE WHEN json_valid(server_lumi_updates.text) THEN json_extract(server_lumi_updates.text,'$.report_id') END))"
	orphaned := sqlExecTx(transaction, context, value_3, nil)
	if orphaned.Error != nil {
		return orphaned.Error
	}
	expiredBy := []any{now}
	expired := sqlExecTx(transaction, context, "DELETE FROM server_lumi_link_codes WHERE expires<=?1", expiredBy)
	return expired.Error
}

func lumiTelegramConsumeLink(database *Database, requestContext Context, code string, sender int64, now int64) LinkResult {
	result := LinkResult{Status: "invalid"}
	if len(code) != 32 || sender <= 0 || now <= 0 {
		return result
	}
	opened := sqlBegin(database, requestContext, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	arguments := [5]any{code, sender, now, "", ""}
	claimed := sqlExecTx(transaction, requestContext, "UPDATE server_lumi_link_codes SET consumed_at=?3,telegram_id=?2 WHERE code=?1 AND expires>?3 AND consumed_at=0", arguments[:3:3])
	result.Error = claimed.Error
	if result.Error != nil {
		return result
	}
	changed := sqlRowsAffected(claimed.Value)
	result.Error = changed.Error
	if result.Error != nil {
		return result
	}
	account := ""
	var expiry int64 = 0
	var consumed int64 = 0
	destinations := [3]any{&account, &expiry, &consumed}
	row := sqlQueryRowTx(transaction, requestContext, "SELECT account_id,expires,consumed_at FROM server_lumi_link_codes WHERE code=?1", arguments[:1:1])
	scanned := sqlScanRow(row, destinations[:3:3])
	if scanned != nil {
		if scanned != sqlNoRows() {
			result.Error = scanned
		}
		return result
	}
	if changed.Value != 1 {
		if consumed > 0 {
			result.Status = "reused"
		} else if expiry <= now {
			result.Status = "expired"
		}
		return result
	}
	arguments[3] = account
	var conflicts int64 = 0
	conflictDestination := [1]any{&conflicts}
	row = sqlQueryRowTx(transaction, requestContext, "SELECT COUNT(*) FROM server_lumi_telegram WHERE (account_id=?4 AND telegram_id<>?2) OR (telegram_id=?2 AND account_id<>?4)", arguments[:4:4])
	result.Error = sqlScanRow(row, conflictDestination[:1:1])
	if result.Error != nil {
		return result
	}
	if conflicts != 0 {
		result.Status = "conflicting_account"
		return result
	}
	bound := sqlExecTx(transaction, requestContext, "INSERT INTO server_lumi_telegram(account_id,telegram_id,linked_at) VALUES(?4,?2,?3) ON CONFLICT(account_id) DO UPDATE SET telegram_id=excluded.telegram_id WHERE server_lumi_telegram.telegram_id=excluded.telegram_id", arguments[:4:4])
	result.Error = bound.Error
	if result.Error != nil {
		return result
	}
	changed = sqlRowsAffected(bound.Value)
	result.Error = changed.Error
	if result.Error != nil || changed.Value != 1 {
		result.Status = "conflicting_account"
		return result
	}
	result.Error = sqlCommit(transaction)
	if result.Error == nil {
		result.Status = "connected"
	}
	return result
}

func lumiTelegramReplyToUpdate(service chatChat, writer ResponseWriter, context Context, account string, input LumiReceipt, now int64) {
	arguments := [5]any{account, input.ID, input.Client, now, 0}
	var destination int64 = 0
	var original int64 = 0
	destinations := [2]any{&destination, &original}
	row := sqlQueryRow(service.Database, context, `UPDATE server_lumi_updates SET done=1,done_at=?4,text=''
WHERE account_id=?1 AND id=?2 AND executor=?3 AND done=0
  AND kind='message' AND telegram_message_id>0 AND EXISTS(
      SELECT 1 FROM server_lumi_telegram
      WHERE account_id=?1 AND telegram_id=server_lumi_updates.telegram_chat_id)
RETURNING telegram_chat_id,telegram_message_id
`, arguments[:4:4])
	scanned := sqlScanRow(row, destinations[:2:2])
	if scanned == sqlNoRows() {
		var delivered int64 = 0
		delivery := [1]any{&delivered}
		row = sqlQueryRow(service.Database, context, `SELECT telegram_reply_id FROM server_lumi_updates
WHERE account_id=?1 AND id=?2 AND executor=?3 AND done=1
  AND kind='message' AND telegram_message_id>0 AND EXISTS(
      SELECT 1 FROM server_lumi_telegram
      WHERE account_id=?1 AND telegram_id=server_lumi_updates.telegram_chat_id)
`, arguments[:3:3])
		scanned = sqlScanRow(row, delivery[:1:1])
		if scanned == sqlNoRows() {
			responseError(writer, 409, "no matching Telegram message claim")
			return
		}
		if scanned == nil {
			var value_5 int
			if delivered > 0 {
				value_5 = 200
			} else {
				value_5 = 202
			}
			var status = value_5
			responseJSON(writer, status, true)
			return
		}
	}
	if scanned != nil {
		responseError(writer, 503, "Telegram reply claim unavailable")
		return
	}
	receipt := telegramTransportDeliverReply(service.Configuration.LumiBotToken, destination, original, 0, input.Reply, false)
	if receipt.MessageId > 0 {
		arguments[4] = receipt.MessageId
		saved := sqlExec(service.Database, contextBackground(), "UPDATE server_lumi_updates SET telegram_reply_id=?5 WHERE account_id=?1 AND id=?2 AND executor=?3 AND done_at=?4", arguments[:5:5])
		if saved.Error == nil {
			responseJSON(writer, 200, true)
			return
		}
		fmt.Print("Lumi private reply receipt could not be saved\n")
	} else {
		fmt.Printf("Lumi private reply delivery failed: http=%d api=%d reason=%s\n", receipt.HttpStatus, receipt.ErrorCode, receipt.Reason)
	}
	responseJSON(writer, 202, true)
}

func lumiTelegramAccount(service chatChat, writer ResponseWriter, request *Request, action string) {
	user := httpAuthBearerUser(service.Database, request, service.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, service.Counters, user.Authentication)
		return
	}
	if action == "publish" {
		received := httpBodyReadJSON(writer, request, 16384)
		var input LumiMessage
		if received.Error != nil || (jsonUnmarshal(received.Value, &input) !=
			nil) || len(input.ID) < 1 || len(input.ID) > 180 || len(input.Text) < 1 || len(input.Text) > 4096 || (input.Draft != "" && len(input.Draft) != 32) {
			responseError(writer, 400, "invalid message")
			return
		}
		responseJSON(writer, 200, true)
		return
	}
	if service.Configuration.LumiBotToken == "" || !lumiTelegramSchema(service, request) {
		responseError(writer, 503, "Lumi Telegram unavailable")
		return
	}
	context := httpContext(request)
	now := timeUnix(timeNow())
	arguments := [4]any{user.Value, "", now, ""}
	if action == "link" {
		code := telegramTransportNonce()
		if len(code) != 32 {
			responseError(writer, 503, "link unavailable")
			return
		}
		arguments[1] = code
		arguments[2] = now + 600
		written := sqlExec(service.Database, context, "INSERT INTO server_lumi_link_codes(code,account_id,expires) VALUES(?2,?1,?3)", arguments[:3:3])
		if written.Error != nil {
			responseError(writer, 503, "link unavailable")
			return
		}
		parts := [2]string{"https://t.me/inlumi_bot?start=", code}
		var value_11 LinkResponse
		value_11.Url = strings.Join(parts[:2:2], "")
		result := value_11
		responseJSON(writer, 200, result)
		return
	}
	if action == "unlink" {
		opened := sqlBegin(service.Database, context, nil)
		if opened.Error != nil {
			responseError(writer, 503, "unlink unavailable")
			return
		}
		transaction := opened.Value
		defer ignoreCleanupError(transaction.Rollback)
		written := sqlExecTx(transaction, context, "DELETE FROM server_lumi_telegram WHERE account_id=?1", arguments[:1:1])
		if written.Error != nil {
			responseError(writer, 503, "unlink unavailable")
			return
		}
		values := [2]any{user.Value, now}
		queries := [3]string{"UPDATE server_authorization_grants SET revoked_at=?2 WHERE account_id=?1 AND revoked_at=0 AND request_id IN (SELECT request_id FROM server_authorization_requests WHERE bot_id>0)", "UPDATE server_authorization_requests SET status='cancelled' WHERE account_id=?1 AND bot_id>0 AND status IN ('pending','claimed')", "UPDATE server_lumi_link_codes SET expires=?2 WHERE account_id=?1 AND consumed_at=0 AND expires>?2"}
		for _, query := range queries {
			written = sqlExecTx(transaction, context, query, values[:2:2])
			if written.Error != nil {
				responseError(writer, 503, "unlink unavailable")
				return
			}
		}
		if sqlCommit(transaction) !=
			nil {
			responseError(writer, 503, "unlink unavailable")
			return
		}
		responseJSON(writer, 200, true)
		return
	}
	if action == "ack" {
		received := httpBodyReadJSON(writer, request, 32768)
		var input LumiReceipt
		if received.Error != nil || (jsonUnmarshal(received.Value, &input) !=
			nil) || input.ID == 0 || len(input.Client) != 64 || len(input.Reply) > 4096 || input.Reply != "" && (input.ID < 0 || strings.TrimSpace(input.Reply) == "") {
			responseError(writer, 400, "invalid receipt")
			return
		}
		if input.Reply != "" {
			lumiTelegramReplyToUpdate(service, writer, context, user.Value, input, now)
			return
		}
		arguments[1] = input.ID
		arguments[2] = input.Client
		arguments[3] = now
		delivered := sqlExec(service.Database, context, "UPDATE server_app_feedback SET owner_delivered=1 WHERE owner_delivered=0 AND EXISTS(SELECT 1 FROM server_lumi_updates u WHERE u.account_id=?1 AND u.id=?2 AND u.executor=?3 AND u.kind='feedback' AND (CASE WHEN json_valid(u.text) THEN json_extract(u.text,'$.account_id') END)=server_app_feedback.account_id AND (CASE WHEN json_valid(u.text) THEN json_extract(u.text,'$.report_id') END)=server_app_feedback.id)", arguments[:3:3])
		if delivered.Error != nil {
			responseError(writer, 503, "receipt unavailable")
			return
		}
		written := sqlExec(service.Database, context, "UPDATE server_lumi_updates SET done=1,done_at=?4,text='' WHERE account_id=?1 AND id=?2 AND executor=?3 AND done=0", arguments[:4:4])
		if written.Error != nil {
			responseError(writer, 503, "receipt unavailable")
			return
		}
		responseJSON(writer, 200, true)
		return
	}
	var destination int64 = 0
	var linkedAt int64 = 0
	destinations := [2]any{&destination, &linkedAt}
	row := sqlQueryRow(service.Database, context, "SELECT telegram_id,linked_at FROM server_lumi_telegram WHERE account_id=?1", arguments[:1:1])
	linked := sqlScanRow(row, destinations[:2:2]) ==
		nil
	if action == "poll" {
		client := urlValue(urlQuery(httpRequestURL(request)), "client")
		if len(client) != 64 {
			responseError(writer, 400, "app client required")
			return
		}
		if len(service.Configuration.LumiOwnerID) == 64 && user.Value == service.Configuration.LumiOwnerID {
			written := sqlExec(service.Database, context, "INSERT OR IGNORE INTO server_lumi_updates(id,account_id,kind,text) SELECT -rowid,?1,'feedback',json_object('title',title,'message',message,'account_id',account_id,'report_id',id) FROM server_app_feedback WHERE app_id='inbe' AND owner_delivered=0", arguments[:1:1])
			if written.Error != nil {
				responseError(writer, 503, "feedback unavailable")
				return
			}
		}
		var result LumiPoll
		result.Linked = linked
		result.LinkedAt = linkedAt
		updateDestinations := [5]any{&result.Update.ID, &result.Update.Kind, &result.Update.Text, &result.Update.Choice, &result.Update.CanReply}
		arguments[1] = client
		arguments[2] = destination
		row = sqlQueryRow(service.Database, context, "UPDATE server_lumi_updates SET executor=?2 WHERE account_id=?1 AND done=0 AND id=(SELECT id FROM server_lumi_updates WHERE account_id=?1 AND done=0 ORDER BY id LIMIT 1) AND (executor='' OR executor=?2) RETURNING id,kind,text,choice,(kind='message' AND telegram_chat_id=?3 AND telegram_chat_id>0 AND telegram_message_id>0)", arguments[:3:3])
		sqlScanRow(row, updateDestinations[:5:5])
		responseJSON(writer, 200, result)
		return
	}
	responseError(writer, 409, "Telegram is not linked")
}

func lumiTelegramSendAccountMenu(service chatChat, entryService AccountEntries, request *Request, sender int64, requestID string) bool {
	if !service.Configuration.TelegramAccountsEnabled {
		return false
	}
	issued := telegramAccountEntryCreate(entryService, httpContext(request), sender)
	if issued.Error != nil {
		return false
	}
	connectID := issued.Connect.EntryID
	if requestID != "" {
		if !authorizationHexID(requestID, 32) {
			return false
		}
		var matches int64 = 0
		arguments := [5]any{requestID, sender, entryService.NodeID, service.Configuration.BaseURL, timeUnix(timeNow())}
		destinations := [1]any{&matches}
		row := sqlQueryRow(service.Database, httpContext(request), "SELECT COUNT(*) FROM server_authorization_requests r JOIN server_lumi_telegram t ON t.account_id=r.account_id AND t.telegram_id=r.telegram_id WHERE r.request_id=?1 AND r.telegram_id=?2 AND r.node_id=?3 AND r.audience=?4 AND r.expires_at>?5 AND r.app_id='inbe' AND r.status='pending'", arguments[:5:5])
		if sqlScanRow(row, destinations[:1:1]) !=
			nil || matches != 1 {
			return false
		}
		connectID = requestID
	}
	create := [3]string{service.Configuration.LumiCanvasURL, "?r=", issued.Create.EntryID}
	restore := [3]string{service.Configuration.LumiCanvasURL, "?r=", issued.Restore.EntryID}
	connect := [3]string{service.Configuration.LumiCanvasURL, "?r=", connectID}
	return telegramAccountMenuSend(service.Configuration.LumiBotToken,
		sender, strings.Join(create[:3:3], ""), strings.Join(restore[:3:3], ""), strings.Join(connect[:3:3], ""))
}

func lumiTelegramWebhook(service chatChat, entryService AccountEntries, writer ResponseWriter, request *Request) {
	if service.Configuration.LumiBotToken == "" || service.Configuration.LumiWebhookSecret == "" || !telegramTransportWebhookTrusted(request, service.Configuration.LumiWebhookSecret) {
		responseError(writer, 401, "Telegram authentication required")
		return
	}
	received := httpBodyReadJSON(writer, request, 32768)
	var update TelegramUpdate
	if received.Error != nil || (jsonUnmarshal(received.Value, &update) !=
		nil) || update.UpdateId <= 0 {
		responseError(writer, 400, "invalid update")
		return
	}
	if telegramStarsBotHandle(service.Database, service.Configuration, entryService.NodeID, writer, request, received.Value) {
		return
	}
	if !lumiTelegramSchema(service, request) {
		responseError(writer, 503, "Telegram queue temporarily unavailable")
		return
	}
	message := update.Message
	sender := message.From
	callback := update.CallbackQuery
	if callback.ID != "" {
		message = callback.Message
		sender = callback.From
	}
	if callback.ID == "" && (message.Chat.Type == "group" || message.Chat.Type == "supergroup") {
		if !sender.IsBot {
			lumiGroupHandle(service, writer, request, update.UpdateId, message.Chat.ID, sender.ID, message.MessageId, message.MessageThreadId, message.Text, message.ReplyToMessage.From.ID)
		} else {
			responseJSON(writer, 200, true)
		}
		return
	}
	if message.Chat.Type != "private" || sender.ID <= 0 || sender.IsBot || message.Chat.ID != sender.ID {
		responseJSON(writer, 200, true)
		return
	}
	context := httpContext(request)
	arguments := [5]any{sender.ID, "", timeUnix(timeNow()), "", ""}
	parsed := lumiCommandsParse(message.Text)
	if callback.ID == "" && parsed.Foreign {
		responseJSON(writer, 200, true)
		return
	}
	text := parsed.Message
	if callback.ID == "" && text == "/paysupport" {
		if !telegramTransportDeliver(service.Configuration.LumiBotToken, sender.ID, "For help with a Telegram Stars purchase or refund, send /feedback followed by a description. Include the date and Dew pack. Keep your passwords and sign-in codes private.", "", "") {
			responseError(writer, 503, "Telegram payment support temporarily unavailable")
		} else {
			responseJSON(writer, 200, true)
		}
		return
	}
	if callback.ID == "" && (len(text) == 0 || len(text) >= 1024) {
		responseJSON(writer, 200, true)
		return
	}
	if callback.ID == "" && len(text) == 44 && text[:12] == "/start auth_" {
		if !lumiTelegramSendAccountMenu(service, entryService, request, sender.ID, text[12:]) {
			telegramTransportDeliver(service.Configuration.LumiBotToken, sender.ID, "This Mini App request is unavailable or expired. Request access again in Inner Breeze.", "", "")
		}
		responseJSON(writer, 200, true)
		return
	}
	if callback.ID == "" && len(text) == 39 && text[:7] == "/start " {
		code := text[7:]
		linked := lumiTelegramConsumeLink(service.Database, context, code, sender.ID, timeUnix(timeNow()))
		if linked.Error != nil {
			responseError(writer, 503, "link temporarily unavailable")
			return
		}
		notice := "This link does not work. In Inner Breeze, tap Connect Telegram again."
		switch linked.Status {
		case "connected":
			notice = "✅ Connected to Inner Breeze.\n\nWrite to me like a chat, or try /lists, /todo Buy tea or /help. I answer while Inner Breeze is open on one of your devices."
		case "expired":
			notice = "This link expired. In Inner Breeze, tap Connect Telegram again."
		case "reused":
			notice = "This link was already used. If this chat is not connected yet, tap Connect Telegram in Inner Breeze again."
		case "conflicting_account":
			notice = "This Telegram account is already connected to another Inner Breeze account. Disconnect it there first."
		}
		value_13 := ""
		if service.Configuration.TelegramAccountsEnabled {
			value_13 = ""
		} else {
			value_13 = service.Configuration.LumiCanvasURL
		}
		canvas := value_13
		telegramTransportDeliver(service.Configuration.LumiBotToken, sender.ID, notice, "", canvas)
		if linked.Status == "connected" && service.Configuration.TelegramAccountsEnabled {
			lumiTelegramSendAccountMenu(service, entryService, request, sender.ID, "")
		}
		responseJSON(writer, 200, linked)
		return
	}
	account := ""
	destination := [1]any{&account}
	row := sqlQueryRow(service.Database, context, "SELECT account_id FROM server_lumi_telegram WHERE telegram_id=?1", arguments[:1:1])
	linked := sqlScanRow(row, destination[:1:1]) ==
		nil
	if callback.ID == "" && parsed.Name == "help" {
		telegramTransportDeliver(service.Configuration.LumiBotToken,
			sender.ID, lumiCommandsHelp(linked),
			"", service.Configuration.LumiCanvasURL)
		responseJSON(writer, 200, true)
		return
	}
	if callback.ID == "" && (parsed.Name == "start" || parsed.Name == "app" || parsed.Name == "history") {
		if service.Configuration.TelegramAccountsEnabled {
			if !lumiTelegramSendAccountMenu(service, entryService, request, sender.ID, "") {
				responseError(writer, 503, "Telegram account entry unavailable")
				return
			}
		} else {
			value_21 := ""
			if linked {
				value_21 = "You are connected. Write to me here, or open Inner Breeze for your full Lumi history."
			} else {
				value_21 = "Open Inner Breeze, sign in, then open Profile, Telegram input, and tap Connect Telegram to link this chat."
			}
			notice := value_21
			telegramTransportDeliver(service.Configuration.LumiBotToken, sender.ID, notice, "", service.Configuration.LumiCanvasURL)
		}
		responseJSON(writer, 200, true)
		return
	}
	if !linked {
		telegramTransportDeliver(service.Configuration.LumiBotToken, sender.ID, "Connect this chat first: in Inner Breeze, open Settings and tap Connect Telegram.", "", service.Configuration.LumiCanvasURL)
		responseJSON(writer, 200, true)
		return
	}
	if callback.ID == "" && len(text) > 0 && text[0] == 47 {
		notice := ""
		if !lumiCommandsKnown(parsed.Name) {
			notice = "Unknown command. Use /help to see Lumi's commands, or send a normal chat message."
		} else {
			usage := lumiCommandsUsage(parsed.Name)
			if usage != "" && !parsed.HasArgument {
				parts := []string{"Use ", usage}
				notice = strings.Join(parts, "")
			}
		}
		if notice != "" {
			telegramTransportDeliver(service.Configuration.LumiBotToken, sender.ID, notice, "", "")
			responseJSON(writer, 200, true)
			return
		}
	}
	kind := "message"
	var choice = 0
	if callback.ID != "" {
		if len(callback.Data) != 33 || (callback.Data[0] != 89 && callback.Data[0] != 78) {
			responseJSON(writer, 200, true)
			return
		}
		kind = "confirmation"
		value_26 := callback.Data
		text = value_26[1:]
		var value_27 int
		if callback.Data[0] == 89 {
			value_27 = 1
		} else {
			value_27 = 2
		}
		choice = value_27
		telegramTransportAnswerCallback(service.Configuration.LumiBotToken, callback.ID)
	}
	var value_28 int64
	if kind == "message" {
		value_28 = message.MessageId
	} else {
		value_28 = 0
	}
	original := value_28
	queued := []any{update.UpdateId, account, kind, text, choice, sender.ID, original}
	written := sqlExec(service.Database, context, "INSERT OR IGNORE INTO server_lumi_updates(id,account_id,kind,text,choice,telegram_chat_id,telegram_message_id) VALUES(?1,?2,?3,?4,?5,?6,?7)", queued)
	if written.Error != nil {
		responseError(writer, 503, "app queue unavailable")
		return
	}
	if kind == "message" {
		telegramTransportTyping(service.Configuration.LumiBotToken, sender.ID)
	}
	responseJSON(writer, 200, true)
}
