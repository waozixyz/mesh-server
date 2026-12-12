package protocol

import (
	"strconv"
	"strings"
)

type SignedTxEnvelope struct {
	ProtocolVersion  int    `json:"protocol_version"`
	TxID             string `json:"tx_id"`
	AccountID        string `json:"account_id"`
	AppID            string `json:"app_id"`
	DeviceKeyID      string `json:"device_key_id"`
	Method           string `json:"method"`
	Path             string `json:"path"`
	BodySHA256       string `json:"body_sha256"`
	Nonce            string `json:"nonce"`
	ExpiresAt        int64  `json:"expires_at"`
	SignatureContext string `json:"signature_context,omitempty"`
	Signature        string `json:"signature"`
	DeviceSignature  string `json:"device_signature"`
}

type SignedAppGrantRequest struct {
	Tx    SignedTxEnvelope `json:"tx"`
	Grant AppGrantRequest  `json:"grant"`
}

func TransactionNormalize(tx *SignedTxEnvelope) {
	tx.TxID = strings.TrimSpace(tx.TxID)
	tx.AccountID = strings.ToLower(strings.TrimSpace(tx.AccountID))
	tx.AppID = strings.TrimSpace(tx.AppID)
	tx.DeviceKeyID = strings.TrimSpace(tx.DeviceKeyID)
	tx.Method = strings.ToUpper(strings.TrimSpace(tx.Method))
	tx.Path = strings.TrimSpace(tx.Path)
	tx.BodySHA256 = strings.ToLower(strings.TrimSpace(tx.BodySHA256))
	tx.Nonce = strings.TrimSpace(tx.Nonce)
	tx.SignatureContext = strings.TrimSpace(tx.SignatureContext)
	tx.Signature = strings.TrimSpace(tx.Signature)
	tx.DeviceSignature = strings.TrimSpace(tx.DeviceSignature)

}

func TransactionCanonicalMessage(context string, tx SignedTxEnvelope) string {
	parts := []string{context, strconv.FormatInt(int64(tx.ProtocolVersion), 10), tx.TxID, tx.AccountID, tx.AppID, tx.DeviceKeyID, tx.Method, tx.Path, tx.BodySHA256, tx.Nonce, strconv.FormatInt(int64(tx.ExpiresAt), 10), ""}
	return strings.Join(parts, "\n")
}
