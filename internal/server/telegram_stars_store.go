package server

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"strconv"
	"strings"

	"mesh/internal/dbutil"
	"mesh/internal/ledger"
)

var errTelegramIssuerUnavailable = errors.New("Telegram wallet issuer unavailable") //nolint:staticcheck // ST1005: Telegram is a proper name in this message.

type InvoiceReply struct {
	ID       string `json:"invoice_id"`
	Link     string `json:"invoice_url,omitempty"`
	Product  string `json:"product_id"`
	Currency string `json:"currency"`
	Amount   int64  `json:"amount"`
	Units    int64  `json:"units"`
	Status   string `json:"status"`
}

type Invoice struct {
	Reply       InvoiceReply
	Account     string
	App         string
	Bot         int64
	Buyer       int64
	Node        string
	Audience    string
	RequestID   string
	Title       string
	Expires     int64
	LinkAttempt int64
	Checkout    string
	Charge      string
}

type telegramStarsStoreReadResult struct {
	Invoice Invoice
	Found   bool
	Error   error
}

type Merchant struct {
	Bot      int64
	Node     string
	Audience string
}

type Payment struct {
	InvoiceID string
	Buyer     int64
	Amount    int64
	Currency  string
	Charge    string
}

type Settlement struct {
	Accepted bool
	Error    error
}

var Currency = "XTR"
var Provider = "telegram_stars"
var PayloadPrefix = "entity_stars."

const InvoiceLifetime = 900

func telegramStarsStoreScan(row *sql.Row) telegramStarsStoreReadResult {
	var result telegramStarsStoreReadResult
	invoice := &result.Invoice
	reply := &invoice.Reply
	destinations := []any{&reply.ID, &invoice.Account, &invoice.App, &invoice.Bot, &invoice.Buyer, &invoice.Node, &invoice.Audience, &invoice.RequestID, &reply.Product, &invoice.Title, &reply.Amount, &reply.Units, &invoice.Expires, &reply.Status, &reply.Link, &invoice.LinkAttempt, &invoice.Checkout, &invoice.Charge}
	result.Error = row.Scan(destinations...)
	if errors.Is(result.Error,
		sql.ErrNoRows) {
		result.Error = nil
	} else if result.Error == nil {
		reply.Currency = "XTR"
		result.Found = true
	}
	return result
}

func telegramStarsStoreBindLaunch(transaction *sql.Tx, ctx context.Context, merchant Merchant, digest string, account string, app string, buyer int64, expires int64, now int64) Settlement {
	cutoff := []any{now}
	pruned := dbutil.ExecTx(transaction, ctx, "DELETE FROM telegram_stars_launches WHERE expires_at<=?1", cutoff)
	if pruned.Error != nil {
		return Settlement{Error: pruned.Error}
	}
	values := []any{digest, account, app, merchant.Bot, buyer, merchant.Node, merchant.Audience, expires}
	bound := dbutil.ExecTx(transaction, ctx, "INSERT INTO telegram_stars_launches(digest,account_id,app_id,bot_id,buyer_id,node_id,audience,expires_at) VALUES(?1,?2,?3,?4,?5,?6,?7,?8) ON CONFLICT(digest) DO UPDATE SET expires_at=excluded.expires_at WHERE account_id=excluded.account_id AND app_id=excluded.app_id AND bot_id=excluded.bot_id AND buyer_id=excluded.buyer_id AND node_id=excluded.node_id AND audience=excluded.audience", values)
	if bound.Error != nil {
		return Settlement{Error: bound.Error}
	}
	count := dbutil.RowsAffected(bound.Value)
	return Settlement{Accepted: (count.Value == 1), Error: count.Error}
}

func telegramStarsStorePublicReply(invoice Invoice, now int64) InvoiceReply {
	reply := invoice.Reply
	if reply.Status == "pending" && invoice.Expires <= now {
		reply.Status = "expired"
	}
	if reply.Status != "pending" {
		reply.Link = ""
	}
	return reply
}

func telegramStarsStoreForRequest(transaction *sql.Tx, ctx context.Context, desired Invoice) telegramStarsStoreReadResult {
	values := [6]any{desired.Account, desired.App, desired.Bot, desired.Node, desired.Audience, desired.RequestID}
	parts := []string{"SELECT invoice_id,account_id,app_id,bot_id,buyer_id,node_id,audience,request_id,product_id,title,amount,units,expires_at,state,invoice_url,link_attempt,checkout_id,charge_id FROM telegram_stars_invoices ", "WHERE account_id=?1 AND app_id=?2 AND bot_id=?3 AND node_id=?4 AND audience=?5 AND request_id=?6"}
	return telegramStarsStoreScan(transaction.QueryRowContext(ctx, strings.Join(parts, ""), values[:6:6]...))
}

func telegramStarsStoreReserve(transaction *sql.Tx, ctx context.Context, desired Invoice) telegramStarsStoreReadResult {
	values := [13]any{desired.Reply.ID, desired.Account, desired.App, desired.Bot, desired.Buyer, desired.Node, desired.Audience, desired.RequestID, desired.Reply.Product, desired.Title, desired.Reply.Amount, desired.Reply.Units, desired.Expires}
	var result telegramStarsStoreReadResult
	result.Error = dbutil.ExecTx(transaction, ctx, "INSERT INTO telegram_stars_invoices(invoice_id,account_id,app_id,bot_id,buyer_id,node_id,audience,request_id,product_id,title,amount,units,expires_at) VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?13) ON CONFLICT(account_id,app_id,bot_id,node_id,audience,request_id) DO NOTHING", values[:13:13]).Error
	if result.Error != nil {
		return result
	}
	return telegramStarsStoreForRequest(transaction, ctx, desired)
}

func telegramStarsStoreRead(transaction *sql.Tx, ctx context.Context, id string) telegramStarsStoreReadResult {
	values := [1]any{id}
	parts := []string{"SELECT invoice_id,account_id,app_id,bot_id,buyer_id,node_id,audience,request_id,product_id,title,amount,units,expires_at,state,invoice_url,link_attempt,checkout_id,charge_id FROM telegram_stars_invoices ", "WHERE invoice_id=?1"}
	return telegramStarsStoreScan(transaction.QueryRowContext(ctx, strings.Join(parts, ""), values[:1:1]...))
}

func telegramStarsStoreReadQuote(database *sql.DB, ctx context.Context, id string) telegramStarsStoreReadResult {
	values := [1]any{id}
	parts := []string{"SELECT invoice_id,account_id,app_id,bot_id,buyer_id,node_id,audience,request_id,product_id,title,amount,units,expires_at,state,invoice_url,link_attempt,checkout_id,charge_id FROM telegram_stars_invoices ", "WHERE invoice_id=?1"}
	return telegramStarsStoreScan(database.QueryRowContext(ctx, strings.Join(parts, ""), values[:1:1]...))
}

func telegramStarsStoreClaimLink(transaction *sql.Tx, ctx context.Context, id string, now int64) Settlement {
	values := []any{id, now, now - 20}
	written := dbutil.ExecTx(transaction, ctx, "UPDATE telegram_stars_invoices SET link_attempt=?2 WHERE invoice_id=?1 AND state='pending' AND invoice_url='' AND link_attempt<=?3 AND expires_at>?2", values)
	if written.Error != nil {
		return Settlement{Error: written.Error}
	}
	count := dbutil.RowsAffected(written.Value)
	return Settlement{Accepted: (count.Value == 1), Error: count.Error}
}

func telegramStarsStoreStoreLink(database *sql.DB, ctx context.Context, id string, attempt int64, link string) Settlement {
	var values [4]any
	values[0] = id
	values[1] = attempt
	values[2] = link
	var amount int64
	if link == "" {
		amount = 0
	} else {
		amount = attempt
	}
	values[3] = amount
	written := dbutil.Exec(database, ctx, "UPDATE telegram_stars_invoices SET invoice_url=?3,link_attempt=?4 WHERE invoice_id=?1 AND link_attempt=?2 AND invoice_url='' AND state='pending'", values[:4:4])
	if written.Error != nil {
		return Settlement{Error: written.Error}
	}
	count := dbutil.RowsAffected(written.Value)
	return Settlement{Accepted: (count.Value == 1), Error: count.Error}
}

func telegramStarsStoreCancel(transaction *sql.Tx, ctx context.Context, id string, now int64) Settlement {
	values := []any{id, now}
	written := dbutil.ExecTx(transaction, ctx, "UPDATE telegram_stars_invoices SET state='cancelled' WHERE invoice_id=?1 AND state='pending' AND checkout_id='' AND expires_at>?2", values)
	if written.Error != nil {
		return Settlement{Error: written.Error}
	}
	count := dbutil.RowsAffected(written.Value)
	return Settlement{Accepted: (count.Value == 1), Error: count.Error}
}

func telegramStarsStoreApprove(database *sql.DB, ctx context.Context, merchant Merchant, payment Payment, checkout string, now int64) Settlement {
	values := []any{payment.InvoiceID, merchant.Bot, merchant.Node, merchant.Audience, payment.Buyer, payment.Amount, checkout, now}
	written := dbutil.Exec(database, ctx, "UPDATE telegram_stars_invoices SET checkout_id=?7 WHERE invoice_id=?1 AND bot_id=?2 AND node_id=?3 AND audience=?4 AND buyer_id=?5 AND amount=?6 AND state='pending' AND invoice_url<>'' AND (checkout_id='' OR checkout_id=?7) AND expires_at>?8 AND EXISTS(SELECT 1 FROM server_lumi_telegram b WHERE b.account_id=telegram_stars_invoices.account_id AND b.telegram_id=buyer_id) AND EXISTS(SELECT 1 FROM server_users u WHERE u.user_id_hash=telegram_stars_invoices.account_id) AND EXISTS(SELECT 1 FROM server_apps a WHERE a.app_id=telegram_stars_invoices.app_id AND a.status='active' AND NOT EXISTS(SELECT 1 FROM server_app_manifests m WHERE m.app_id=a.app_id AND (m.status<>'active' OR (m.expires_at>0 AND m.expires_at<=?8))))", values)
	if written.Error != nil {
		return Settlement{Error: written.Error}
	}
	count := dbutil.RowsAffected(written.Value)
	return Settlement{Accepted: (count.Value == 1), Error: count.Error}
}

func telegramStarsStoreSettle(database *sql.DB, ctx context.Context, merchant Merchant, payment Payment, signer ed25519.PrivateKey, refund bool) Settlement {
	opened := dbutil.Begin(database, ctx, nil)
	if opened.Error != nil {
		return Settlement{Error: opened.Error}
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	values := []any{payment.InvoiceID}
	locked := dbutil.ExecTx(transaction, ctx, "UPDATE telegram_stars_invoices SET invoice_id=invoice_id WHERE invoice_id=?1", values)
	if locked.Error != nil {
		return Settlement{Error: locked.Error}
	}
	refundKey := [6]any{merchant.Bot, merchant.Node, merchant.Audience, payment.Charge, payment.Buyer, payment.Amount}
	var record telegramStarsStoreReadResult
	if refund && payment.InvoiceID == "" {
		parts := []string{"SELECT invoice_id,account_id,app_id,bot_id,buyer_id,node_id,audience,request_id,product_id,title,amount,units,expires_at,state,invoice_url,link_attempt,checkout_id,charge_id FROM telegram_stars_invoices ", "WHERE bot_id=?1 AND node_id=?2 AND audience=?3 AND charge_id=?4"}
		record = telegramStarsStoreScan(transaction.QueryRowContext(ctx, strings.Join(parts, ""), refundKey[:4:4]...))
		if record.Error == nil && !record.Found {
			saved := dbutil.ExecTx(transaction, ctx, "INSERT INTO telegram_stars_history_refunds(bot_id,node_id,audience,charge_id,buyer_id,amount) SELECT ?1,?2,?3,?4,?5,?6 WHERE EXISTS(SELECT 1 FROM telegram_stars_invoices WHERE bot_id=?1 AND node_id=?2 AND audience=?3 AND buyer_id=?5 AND amount=?6 AND checkout_id<>'' AND charge_id='' AND state='pending') ON CONFLICT DO NOTHING", refundKey[:6:6])
			if saved.Error != nil {
				return Settlement{Error: saved.Error}
			}
			return Settlement{Error: transaction.Commit()}
		}
	} else {
		record = telegramStarsStoreRead(transaction, ctx, payment.InvoiceID)
	}
	invoice := record.Invoice
	if record.Error != nil {
		return Settlement{Error: record.Error}
	}
	if !record.Found || invoice.Buyer != payment.Buyer || invoice.Reply.Amount != payment.Amount || payment.Currency != "XTR" || invoice.Checkout == "" || invoice.Reply.Status == "cancelled" || invoice.Bot != merchant.Bot || invoice.Node != merchant.Node || invoice.Audience != merchant.Audience || (invoice.Charge != "" && invoice.Charge != payment.Charge) {
		return Settlement{}
	}
	if !refund && invoice.Reply.Status == "pending" {
		var held int64 = 0
		destination := [1]any{&held}
		row := transaction.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM telegram_stars_history_refunds WHERE bot_id=?1 AND node_id=?2 AND audience=?3 AND charge_id=?4 AND buyer_id=?5 AND amount=?6)", refundKey[:6:6]...)
		failure := row.Scan(destination[:1:1]...)
		if failure != nil {
			return Settlement{Error: failure}
		}
		refund = held != 0
	}
	if invoice.Reply.Status == "refunded" || (invoice.Reply.Status == "credited" && !refund) {
		var settlement Settlement
		settlement.Accepted = true
		settlement.Error = transaction.Commit()
		return settlement
	}
	unavailable := errTelegramIssuerUnavailable
	source := [2]string{strconv.FormatInt(int64(merchant.Bot), 10), payment.Charge}
	var event ledger.TokenEventInput
	event.AccountID = invoice.Account
	event.AppID = invoice.App
	event.EventType = "credit"
	event.AmountDelta = invoice.Reply.Units
	event.SourceType = "telegram_stars"
	event.SourceRef = strings.Join(source[:2:2], ":")
	if invoice.Reply.Status == "pending" {
		chargeArgs := []any{invoice.Reply.ID, payment.Charge}
		written := dbutil.ExecTx(transaction, ctx, "UPDATE telegram_stars_invoices SET charge_id=?2 WHERE invoice_id=?1 AND NOT EXISTS(SELECT 1 FROM telegram_stars_invoices other WHERE other.bot_id=telegram_stars_invoices.bot_id AND other.charge_id=?2)", chargeArgs)
		if written.Error != nil {
			return Settlement{Error: written.Error}
		}
		count := dbutil.RowsAffected(written.Value)
		if count.Error != nil || count.Value != 1 {
			return Settlement{Error: count.Error}
		}
		var owner int64 = 0
		ownerArgs := [1]any{invoice.Account}
		ownerDest := [1]any{&owner}
		failure := transaction.QueryRowContext(ctx, "SELECT COUNT(*) FROM server_users WHERE user_id_hash=?1", ownerArgs[:1:1]...).Scan(ownerDest[:1:1]...)
		if failure != nil || owner != 1 {
			return Settlement{Error: failure}
		}
		credit := tokenLedgerCreditPaymentTx(transaction, ctx, signer, "telegram_stars", event.SourceRef, event, unavailable)
		if credit.Error != nil || !credit.Created {
			return Settlement{Error: credit.Error}
		}
	}
	if refund {
		event.EventType = "debit"
		event.AmountDelta = 0 - invoice.Reply.Units
		reversal := tokenLedgerInsert(transaction, ctx, signer, event, unavailable)
		if reversal.Error != nil {
			return Settlement{Error: reversal.Error}
		}
		removed := dbutil.ExecTx(transaction, ctx, "DELETE FROM telegram_stars_history_refunds WHERE bot_id=?1 AND node_id=?2 AND audience=?3 AND charge_id=?4 AND buyer_id=?5 AND amount=?6", refundKey[:6:6])
		if removed.Error != nil {
			return Settlement{Error: removed.Error}
		}
	}
	var state [2]any
	state[0] = invoice.Reply.ID
	status := ""
	if refund {
		status = "refunded"
	} else {
		status = "credited"
	}
	state[1] = status
	written := dbutil.ExecTx(transaction, ctx, "UPDATE telegram_stars_invoices SET state=?2 WHERE invoice_id=?1", state[:2:2])
	if written.Error != nil {
		return Settlement{Error: written.Error}
	}
	var settlement Settlement
	settlement.Accepted = true
	settlement.Error = transaction.Commit()
	return settlement
}
