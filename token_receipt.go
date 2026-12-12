package main

import (
	"encoding/hex"
	"strings"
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
	Error Error
}

func tokenReceiptDecodeHex(Value string) tokenReceiptBytesResult {
	var result tokenReceiptBytesResult
	result.Value, result.Error = hex.DecodeString(Value)
	return result
}

func tokenReceiptIssuerIdentifier() string {
	return "waozi"
}

func tokenReceiptAssetIdentifier() string {
	return "waozi:token"
}

func tokenReceiptValidate(input TokenEventInput) Error {
	if !identityValidUserID(input.AccountID) {
		return errorsNew("invalid account_id")
	}
	if input.AppID != "" && !identityValidNamespace(input.AppID) {
		return errorsNew("invalid app_id")
	}
	if input.EventType != "credit" && input.EventType != "debit" {
		return errorsNew("invalid event_type")
	}
	if input.AmountDelta == 0 {
		return errorsNew("amount required")
	}
	if input.EventType == "credit" && input.AmountDelta < 0 {
		return errorsNew("credit amount must be positive")
	}
	if input.EventType == "debit" && input.AmountDelta > 0 {
		return errorsNew("debit amount must be negative")
	}
	if !identityValidNamespace(input.SourceType) || wireTextTrimSpace(input.SourceRef) == "" || len(input.SourceRef) > 256 {
		return errorsNew("invalid source")
	}
	return nil
}

func tokenReceiptSpendRequestHash(input TokenEventInput) string {
	return signingSHA256Hex(jsonMarshal(input).
		Value)
}

func tokenReceiptCanonical(payload ReceiptPayload) []byte {
	encoded := jsonMarshal(payload)
	parts := []string{"ksync-token-receipt-v1\n", string(encoded.Value)}
	return []byte(strings.Join(parts, ""))
}

func tokenReceiptHash(payload ReceiptPayload) string {
	payload.EventHash = ""
	return signingSHA256Hex(tokenReceiptCanonical(payload))
}

func tokenReceiptFromPayload(payload ReceiptPayload, signature []byte) TokenReceipt {
	var result TokenReceipt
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

func tokenReceiptPayload(receipt TokenReceipt) ReceiptPayload {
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

func tokenReceiptValidSignature(publicKey Ed25519PublicKey, receipt TokenReceipt) bool {
	if len(publicKey) != 32 {
		return false
	}
	signature := tokenReceiptDecodeHex(receipt.Signature)
	if signature.Error != nil || len(signature.Value) != 64 {
		return false
	}
	payload := tokenReceiptPayload(receipt)
	return receipt.EventHash == tokenReceiptHash(payload) && ed25519Verify(publicKey, tokenReceiptCanonical(payload), signature.Value)

}
