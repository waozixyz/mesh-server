// Package ledger records token allocations and verifies signed receipts and
// checkpoints.
package ledger

import (
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"strings"

	"mesh/internal/protocol"
	"mesh/internal/signing"
	"mesh/internal/wire"
)

type TokenEventInput struct {
	AccountID   string
	AppID       string
	EventType   string
	AmountDelta int64
	SourceType  string
	SourceRef   string
}

type ReceiptPayload struct {
	ReceiptID    string `json:"receipt_id"`
	IssuerID     string `json:"issuer_id"`
	AssetID      string `json:"asset_id"`
	AccountID    string `json:"account_id"`
	AppID        string `json:"app_id,omitempty"`
	EventType    string `json:"event_type"`
	AmountDelta  int64  `json:"amount_delta"`
	LedgerSeq    int64  `json:"ledger_seq"`
	PreviousHash string `json:"previous_hash"`
	EventHash    string `json:"event_hash"`
	CreatedAt    string `json:"created_at"`
	SourceType   string `json:"source_type"`
	SourceRef    string `json:"source_ref"`
}

type tokenReceiptBytesResult struct {
	Value []byte
	Error error
}

func tokenReceiptDecodeHex(value string) tokenReceiptBytesResult {
	var result tokenReceiptBytesResult
	result.Value, result.Error = hex.DecodeString(value)
	return result
}

func TokenReceiptIssuerIdentifier() string {
	return "waozi"
}

func TokenReceiptAssetIdentifier() string {
	return "waozi:token"
}

func TokenReceiptValidate(input TokenEventInput) error {
	if !wire.ValidUserID(input.AccountID) {
		return errors.New("invalid account_id")
	}
	if input.AppID != "" && !wire.ValidNamespace(input.AppID) {
		return errors.New("invalid app_id")
	}
	if input.EventType != "credit" && input.EventType != "debit" {
		return errors.New("invalid event_type")
	}
	if input.AmountDelta == 0 {
		return errors.New("amount required")
	}
	if input.EventType == "credit" && input.AmountDelta < 0 {
		return errors.New("credit amount must be positive")
	}
	if input.EventType == "debit" && input.AmountDelta > 0 {
		return errors.New("debit amount must be negative")
	}
	if !wire.ValidNamespace(input.SourceType) || wire.TrimSpace(input.SourceRef) == "" || len(input.SourceRef) > 256 {
		return errors.New("invalid source")
	}
	return nil
}

func TokenReceiptSpendRequestHash(input TokenEventInput) string {
	return signing.SHA256Hex(wire.MarshalJSON(input).Value)
}

func TokenReceiptCanonical(payload ReceiptPayload) []byte {
	encoded := wire.MarshalJSON(payload)
	parts := []string{"ksync-token-receipt-v1\n", string(encoded.Value)}
	return []byte(strings.Join(parts, ""))
}

func TokenReceiptHash(payload ReceiptPayload) string {
	payload.EventHash = ""
	return signing.SHA256Hex(TokenReceiptCanonical(payload))
}

func TokenReceiptFromPayload(payload ReceiptPayload, signature []byte) protocol.TokenReceipt {
	var result protocol.TokenReceipt
	result.ReceiptID = payload.ReceiptID
	result.IssuerID = payload.IssuerID
	result.AssetID = payload.AssetID
	result.AccountID = payload.AccountID
	result.AppID = payload.AppID
	result.EventType = payload.EventType
	result.AmountDelta = payload.AmountDelta
	result.LedgerSeq = payload.LedgerSeq
	result.PreviousHash = payload.PreviousHash
	result.EventHash = payload.EventHash
	result.CreatedAt = payload.CreatedAt
	result.SourceType = payload.SourceType
	result.SourceRef = payload.SourceRef
	result.Signature = hex.EncodeToString(signature)
	return result
}

func tokenReceiptPayload(receipt protocol.TokenReceipt) ReceiptPayload {
	var result ReceiptPayload
	result.ReceiptID = receipt.ReceiptID
	result.IssuerID = receipt.IssuerID
	result.AssetID = receipt.AssetID
	result.AccountID = receipt.AccountID
	result.AppID = receipt.AppID
	result.EventType = receipt.EventType
	result.AmountDelta = receipt.AmountDelta
	result.LedgerSeq = receipt.LedgerSeq
	result.PreviousHash = receipt.PreviousHash
	result.EventHash = receipt.EventHash
	result.CreatedAt = receipt.CreatedAt
	result.SourceType = receipt.SourceType
	result.SourceRef = receipt.SourceRef
	return result
}

func TokenReceiptValidSignature(publicKey ed25519.PublicKey, receipt protocol.TokenReceipt) bool {
	if len(publicKey) != 32 {
		return false
	}
	signature := tokenReceiptDecodeHex(receipt.Signature)
	if signature.Error != nil || len(signature.Value) != 64 {
		return false
	}
	payload := tokenReceiptPayload(receipt)
	return receipt.EventHash == TokenReceiptHash(payload) && ed25519.Verify(publicKey, TokenReceiptCanonical(payload), signature.Value)
}
