package main

import (
	"strconv"
	"strings"
)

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
	Error   Error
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
	Error    Error
}

var Currency = "XTR"
var Provider = "telegram_stars"
var PayloadPrefix = "entity_stars."

const InvoiceLifetime = 900

func telegramStarsStoreScan(row *Row) telegramStarsStoreReadResult {
	var result telegramStarsStoreReadResult
	invoice := &result.Invoice
	reply := &invoice.Reply
	destinations := []any{&reply.ID, &invoice.Account, &invoice.App, &invoice.Bot, &invoice.Buyer, &invoice.Node, &invoice.Audience, &invoice.RequestID, &reply.Product, &invoice.Title, &reply.Amount, &reply.Units, &invoice.Expires, &reply.Status, &reply.Link, &invoice.LinkAttempt, &invoice.Checkout, &invoice.Charge}
	result.Error = sqlScanRow(row, destinations)
	if errorsIs(result.Error,
		sqlNoRows()) {
		result.Error = nil
	} else if result.Error == nil {
		reply.Currency = "XTR"
		result.Found = true
	}
	return result
}

func telegramStarsStoreBindLaunch(transaction *SQLTransaction, context Context, merchant Merchant, digest string, account string, app string, buyer int64, expires int64, now int64) Settlement {
	cutoff := []any{now}
	pruned := sqlExecTx(transaction, context, "DELETE FROM telegram_stars_launches WHERE expires_at<=?1", cutoff)
	if pruned.Error != nil {
		return Settlement{Error: pruned.Error}
	}
	values := []any{digest, account, app, merchant.Bot, buyer, merchant.Node, merchant.Audience, expires}
	bound := sqlExecTx(transaction, context, "INSERT INTO telegram_stars_launches(digest,account_id,app_id,bot_id,buyer_id,node_id,audience,expires_at) VALUES(?1,?2,?3,?4,?5,?6,?7,?8) ON CONFLICT(digest) DO UPDATE SET expires_at=excluded.expires_at WHERE account_id=excluded.account_id AND app_id=excluded.app_id AND bot_id=excluded.bot_id AND buyer_id=excluded.buyer_id AND node_id=excluded.node_id AND audience=excluded.audience", values)
	if bound.Error != nil {
		return Settlement{Error: bound.Error}
	}
	count := sqlRowsAffected(bound.Value)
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

func telegramStarsStoreForRequest(transaction *SQLTransaction, context Context, desired Invoice) telegramStarsStoreReadResult {
	values := [6]any{desired.Account, desired.App, desired.Bot, desired.Node, desired.Audience, desired.RequestID}
	parts := []string{"SELECT invoice_id,account_id,app_id,bot_id,buyer_id,node_id,audience,request_id,product_id,title,amount,units,expires_at,state,invoice_url,link_attempt,checkout_id,charge_id FROM telegram_stars_invoices ", "WHERE account_id=?1 AND app_id=?2 AND bot_id=?3 AND node_id=?4 AND audience=?5 AND request_id=?6"}
	return telegramStarsStoreScan(sqlQueryRowTx(transaction, context, strings.Join(parts, ""), values[:6:6]))
}

func telegramStarsStoreReserve(transaction *SQLTransaction, context Context, desired Invoice) telegramStarsStoreReadResult {
	values := [13]any{desired.Reply.ID, desired.Account, desired.App, desired.Bot, desired.Buyer, desired.Node, desired.Audience, desired.RequestID, desired.Reply.Product, desired.Title, desired.Reply.Amount, desired.Reply.Units, desired.Expires}
	var result telegramStarsStoreReadResult
	result.Error = sqlExecTx(transaction, context, "INSERT INTO telegram_stars_invoices(invoice_id,account_id,app_id,bot_id,buyer_id,node_id,audience,request_id,product_id,title,amount,units,expires_at) VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?13) ON CONFLICT(account_id,app_id,bot_id,node_id,audience,request_id) DO NOTHING", values[:13:13]).
		Error
	if result.Error != nil {
		return result
	}
	return telegramStarsStoreForRequest(transaction, context, desired)
}

func telegramStarsStoreRead(transaction *SQLTransaction, context Context, id string) telegramStarsStoreReadResult {
	values := [1]any{id}
	parts := []string{"SELECT invoice_id,account_id,app_id,bot_id,buyer_id,node_id,audience,request_id,product_id,title,amount,units,expires_at,state,invoice_url,link_attempt,checkout_id,charge_id FROM telegram_stars_invoices ", "WHERE invoice_id=?1"}
	return telegramStarsStoreScan(sqlQueryRowTx(transaction, context, strings.Join(parts, ""), values[:1:1]))
}

func telegramStarsStoreReadQuote(database *Database, context Context, id string) telegramStarsStoreReadResult {
	values := [1]any{id}
	parts := []string{"SELECT invoice_id,account_id,app_id,bot_id,buyer_id,node_id,audience,request_id,product_id,title,amount,units,expires_at,state,invoice_url,link_attempt,checkout_id,charge_id FROM telegram_stars_invoices ", "WHERE invoice_id=?1"}
	return telegramStarsStoreScan(sqlQueryRow(database, context, strings.Join(parts, ""), values[:1:1]))
}

func telegramStarsStoreClaimLink(transaction *SQLTransaction, context Context, id string, now int64) Settlement {
	values := []any{id, now, now - 20}
	written := sqlExecTx(transaction, context, "UPDATE telegram_stars_invoices SET link_attempt=?2 WHERE invoice_id=?1 AND state='pending' AND invoice_url='' AND link_attempt<=?3 AND expires_at>?2", values)
	if written.Error != nil {
		return Settlement{Error: written.Error}
	}
	count := sqlRowsAffected(written.Value)
	return Settlement{Accepted: (count.Value == 1), Error: count.Error}
}

func telegramStarsStoreStoreLink(database *Database, context Context, id string, attempt int64, link string) Settlement {
	var value_0 [4]any
	value_0[0] = id
	value_0[1] = attempt
	value_0[2] = link
	var value_1 int64
	if link == "" {
		value_1 = 0
	} else {
		value_1 = attempt
	}
	value_0[3] = value_1
	values := value_0
	written := sqlExec(database, context, "UPDATE telegram_stars_invoices SET invoice_url=?3,link_attempt=?4 WHERE invoice_id=?1 AND link_attempt=?2 AND invoice_url='' AND state='pending'", values[:4:4])
	if written.Error != nil {
		return Settlement{Error: written.Error}
	}
	count := sqlRowsAffected(written.Value)
	return Settlement{Accepted: (count.Value == 1), Error: count.Error}
}

func telegramStarsStoreCancel(transaction *SQLTransaction, context Context, id string, now int64) Settlement {
	values := []any{id, now}
	written := sqlExecTx(transaction, context, "UPDATE telegram_stars_invoices SET state='cancelled' WHERE invoice_id=?1 AND state='pending' AND checkout_id='' AND expires_at>?2", values)
	if written.Error != nil {
		return Settlement{Error: written.Error}
	}
	count := sqlRowsAffected(written.Value)
	return Settlement{Accepted: (count.Value == 1), Error: count.Error}
}

func telegramStarsStoreApprove(database *Database, context Context, merchant Merchant, payment Payment, checkout string, now int64) Settlement {
	values := []any{payment.InvoiceID, merchant.Bot, merchant.Node, merchant.Audience, payment.Buyer, payment.Amount, checkout, now}
	written := sqlExec(database, context, "UPDATE telegram_stars_invoices SET checkout_id=?7 WHERE invoice_id=?1 AND bot_id=?2 AND node_id=?3 AND audience=?4 AND buyer_id=?5 AND amount=?6 AND state='pending' AND invoice_url<>'' AND (checkout_id='' OR checkout_id=?7) AND expires_at>?8 AND EXISTS(SELECT 1 FROM server_lumi_telegram b WHERE b.account_id=telegram_stars_invoices.account_id AND b.telegram_id=buyer_id) AND EXISTS(SELECT 1 FROM server_users u WHERE u.user_id_hash=telegram_stars_invoices.account_id) AND EXISTS(SELECT 1 FROM server_apps a WHERE a.app_id=telegram_stars_invoices.app_id AND a.status='active' AND NOT EXISTS(SELECT 1 FROM server_app_manifests m WHERE m.app_id=a.app_id AND (m.status<>'active' OR (m.expires_at>0 AND m.expires_at<=?8))))", values)
	if written.Error != nil {
		return Settlement{Error: written.Error}
	}
	count := sqlRowsAffected(written.Value)
	return Settlement{Accepted: (count.Value == 1), Error: count.Error}
}

func telegramStarsStoreSettle(database *Database, context Context, merchant Merchant, payment Payment, signer PrivateKey, refund bool) Settlement {
	opened := sqlBegin(database, context, nil)
	if opened.Error != nil {
		return Settlement{Error: opened.Error}
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	values := []any{payment.InvoiceID}
	locked := sqlExecTx(transaction, context, "UPDATE telegram_stars_invoices SET invoice_id=invoice_id WHERE invoice_id=?1", values)
	if locked.Error != nil {
		return Settlement{Error: locked.Error}
	}
	refundKey := [6]any{merchant.Bot, merchant.Node, merchant.Audience, payment.Charge, payment.Buyer, payment.Amount}
	var record telegramStarsStoreReadResult
	if refund && payment.InvoiceID == "" {
		parts := []string{"SELECT invoice_id,account_id,app_id,bot_id,buyer_id,node_id,audience,request_id,product_id,title,amount,units,expires_at,state,invoice_url,link_attempt,checkout_id,charge_id FROM telegram_stars_invoices ", "WHERE bot_id=?1 AND node_id=?2 AND audience=?3 AND charge_id=?4"}
		record = telegramStarsStoreScan(sqlQueryRowTx(transaction, context, strings.Join(parts, ""), refundKey[:4:4]))
		if record.Error == nil && !record.Found {
			saved := sqlExecTx(transaction, context, "INSERT INTO telegram_stars_history_refunds(bot_id,node_id,audience,charge_id,buyer_id,amount) SELECT ?1,?2,?3,?4,?5,?6 WHERE EXISTS(SELECT 1 FROM telegram_stars_invoices WHERE bot_id=?1 AND node_id=?2 AND audience=?3 AND buyer_id=?5 AND amount=?6 AND checkout_id<>'' AND charge_id='' AND state='pending') ON CONFLICT DO NOTHING", refundKey[:6:6])
			if saved.Error != nil {
				return Settlement{Error: saved.Error}
			}
			var value_6 Settlement
			value_6.Error = sqlCommit(transaction)
			return value_6
		}
	} else {
		record = telegramStarsStoreRead(transaction, context, payment.InvoiceID)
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
		row := sqlQueryRowTx(transaction, context, "SELECT EXISTS(SELECT 1 FROM telegram_stars_history_refunds WHERE bot_id=?1 AND node_id=?2 AND audience=?3 AND charge_id=?4 AND buyer_id=?5 AND amount=?6)", refundKey[:6:6])
		failure := sqlScanRow(row, destination[:1:1])
		if failure != nil {
			return Settlement{Error: failure}
		}
		refund = held != 0
	}
	if invoice.Reply.Status == "refunded" || (invoice.Reply.Status == "credited" && !refund) {
		var value_12 Settlement
		value_12.Accepted = true
		value_12.Error = sqlCommit(transaction)
		return value_12
	}
	unavailable := errorsNew("Telegram wallet issuer unavailable")
	source := [2]string{strconv.FormatInt(int64(merchant.Bot), 10), payment.Charge}
	var value_16 TokenEventInput
	value_16.AccountID = invoice.Account
	value_16.AppID = invoice.App
	value_16.EventType = "credit"
	value_16.AmountDelta = invoice.Reply.Units
	value_16.SourceType = "telegram_stars"
	value_16.SourceRef = strings.Join(source[:2:2], ":")
	event := value_16
	if invoice.Reply.Status == "pending" {
		chargeArgs := []any{invoice.Reply.ID, payment.Charge}
		written := sqlExecTx(transaction, context, "UPDATE telegram_stars_invoices SET charge_id=?2 WHERE invoice_id=?1 AND NOT EXISTS(SELECT 1 FROM telegram_stars_invoices other WHERE other.bot_id=telegram_stars_invoices.bot_id AND other.charge_id=?2)", chargeArgs)
		if written.Error != nil {
			return Settlement{Error: written.Error}
		}
		count := sqlRowsAffected(written.Value)
		if count.Error != nil || count.Value != 1 {
			return Settlement{Error: count.Error}
		}
		var owner int64 = 0
		ownerArgs := [1]any{invoice.Account}
		ownerDest := [1]any{&owner}
		failure := sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT COUNT(*) FROM server_users WHERE user_id_hash=?1", ownerArgs[:1:1]),
			ownerDest[:1:1])
		if failure != nil || owner != 1 {
			return Settlement{Error: failure}
		}
		credit := tokenLedgerCreditPaymentTx(transaction, context, signer, "telegram_stars", event.SourceRef, event, unavailable)
		if credit.Error != nil || !credit.Created {
			return Settlement{Error: credit.Error}
		}
	}
	if refund {
		event.EventType = "debit"
		event.AmountDelta = 0 - invoice.Reply.Units
		reversal := tokenLedgerInsert(transaction, context, signer, event, unavailable)
		if reversal.Error != nil {
			return Settlement{Error: reversal.Error}
		}
		removed := sqlExecTx(transaction, context, "DELETE FROM telegram_stars_history_refunds WHERE bot_id=?1 AND node_id=?2 AND audience=?3 AND charge_id=?4 AND buyer_id=?5 AND amount=?6", refundKey[:6:6])
		if removed.Error != nil {
			return Settlement{Error: removed.Error}
		}
	}
	var value_26 [2]any
	value_26[0] = invoice.Reply.ID
	value_27 := ""
	if refund {
		value_27 = "refunded"
	} else {
		value_27 = "credited"
	}
	value_26[1] = value_27
	state := value_26
	written := sqlExecTx(transaction, context, "UPDATE telegram_stars_invoices SET state=?2 WHERE invoice_id=?1", state[:2:2])
	if written.Error != nil {
		return Settlement{Error: written.Error}
	}
	var value_28 Settlement
	value_28.Accepted = true
	value_28.Error = sqlCommit(transaction)
	return value_28
}
