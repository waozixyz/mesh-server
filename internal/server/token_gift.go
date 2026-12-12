package server

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"strings"

	"mesh/internal/dbutil"
	"mesh/internal/ledger"
	"mesh/internal/wire"
)

type GiftResult struct {
	RequestId string `json:"request_id"`
	Recipient string `json:"recipient"`
	Units     int64  `json:"units"`
	Balance   int64  `json:"balance"`
	ReceiptId string `json:"receipt_id"`
	Error     error  `json:"-"`
}

var GiftProvider = "gift-v1"

func tokenGiftSend(database *sql.DB, ctx context.Context, signer ed25519.PrivateKey, sender string, recipient string, units int64, requestID string) GiftResult {
	var result GiftResult
	result.RequestId = requestID
	result.Recipient = recipient
	result.Units = units
	if !wire.ValidUserID(sender) || !wire.ValidUserID(recipient) || sender == recipient || units <= 0 || !wire.ValidClientID(requestID) {
		result.Error = errors.New("invalid gift")
		return result
	}
	opened := dbutil.Begin(database, ctx, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	unavailable := errDewIssuerUnavailable
	keyParts := [2]string{"gift:", requestID}
	var debit ledger.TokenEventInput
	debit.AccountID = sender
	debit.AppID = "inbe"
	debit.EventType = "debit"
	debit.AmountDelta = 0 - units
	debit.SourceType = "gift"
	debit.SourceRef = recipient
	spent := tokenLedgerSpendTx(transaction, ctx, signer, debit, strings.Join(keyParts[:2:2], ""), unavailable)
	result.Error = spent.Error
	if result.Error != nil {
		return result
	}
	if !spent.Created && (spent.Value.SourceRef != recipient || spent.Value.SourceType != "gift" || spent.Value.AmountDelta != -units) {
		result.Error = errors.New("idempotency key reused for different spend")
		return result
	}
	if spent.Created && !friendStoreAreFriends(transaction, ctx, sender, recipient) {
		result.Error = errors.New("friendship required")
		return result
	}
	var credit ledger.TokenEventInput
	credit.AccountID = recipient
	credit.AppID = "inbe"
	credit.EventType = "credit"
	credit.AmountDelta = units
	credit.SourceType = "gift"
	credit.SourceRef = sender
	paymentParts := []string{sender, ":", requestID}
	credited := tokenLedgerCreditPaymentTx(transaction, ctx, signer, "gift-v1", strings.Join(paymentParts, ""), credit, unavailable)
	result.Error = credited.Error
	if result.Error != nil {
		return result
	}
	result.Error = transaction.Commit()
	if result.Error != nil {
		return result
	}
	result.Balance = spent.Balance
	result.ReceiptId = spent.Value.ReceiptID
	return result
}
