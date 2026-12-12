package main

import (
	"strings"
)

type GiftResult struct {
	RequestId string `json:"request_id"`
	Recipient string `json:"recipient"`
	Units     int64  `json:"units"`
	Balance   int64  `json:"balance"`
	ReceiptId string `json:"receipt_id"`
	Error     Error  `json:"-"`
}

var GiftProvider = "gift-v1"

func tokenGiftSend(database *Database, context Context, signer PrivateKey, sender string, recipient string, units int64, requestID string) GiftResult {
	var result GiftResult
	result.RequestId = requestID
	result.Recipient = recipient
	result.Units = units
	if !identityValidUserID(sender) || !identityValidUserID(recipient) || sender == recipient || units <= 0 || !identityValidClientID(requestID) {
		result.Error = errorsNew("invalid gift")
		return result
	}
	opened := sqlBegin(database, context, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	unavailable := errorsNew("Dew issuer unavailable")
	keyParts := [2]string{"gift:", requestID}
	var debit TokenEventInput
	debit.AccountID = sender
	debit.AppID = "inbe"
	debit.EventType = "debit"
	debit.AmountDelta = 0 - units
	debit.SourceType = "gift"
	debit.SourceRef = recipient
	spent := tokenLedgerSpendTx(transaction, context, signer, debit, strings.Join(keyParts[:2:2], ""), unavailable)
	result.Error = spent.Error
	if result.Error != nil {
		return result
	}
	if !spent.Created && (spent.Value.SourceRef != recipient || spent.Value.SourceType != "gift" || spent.Value.AmountDelta != -units) {
		result.Error = errorsNew("idempotency key reused for different spend")
		return result
	}
	if spent.Created && !friendStoreAreFriends(transaction, context, sender, recipient) {
		result.Error = errorsNew("friendship required")
		return result
	}
	var credit TokenEventInput
	credit.AccountID = recipient
	credit.AppID = "inbe"
	credit.EventType = "credit"
	credit.AmountDelta = units
	credit.SourceType = "gift"
	credit.SourceRef = sender
	paymentParts := []string{sender, ":", requestID}
	credited := tokenLedgerCreditPaymentTx(transaction, context, signer, "gift-v1", strings.Join(paymentParts, ""), credit, unavailable)
	result.Error = credited.Error
	if result.Error != nil {
		return result
	}
	result.Error = sqlCommit(transaction)
	if result.Error != nil {
		return result
	}
	result.Balance = spent.Balance
	result.ReceiptId = spent.Value.ReceiptID
	return result
}
