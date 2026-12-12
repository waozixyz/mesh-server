package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/protocol"
	"mesh/internal/signing"
	"mesh/internal/wire"
)

type SignedHeaderResult struct {
	Value          protocol.SignedTxEnvelope
	Authentication authn.AuthenticationResult
}

type signedTxExecResult struct {
	Value sql.Result
	Error error
}

func signedTxDeleteExpired(database *sql.DB, ctx context.Context, query string, now int64) signedTxExecResult {
	var result signedTxExecResult
	result.Value, result.Error = database.ExecContext(ctx, query, now)
	return result
}

func signedTxInsert(database *sql.DB, ctx context.Context, query string, accountID string, txID string, appID string, nonce string, expiry int64) signedTxExecResult {
	var result signedTxExecResult
	result.Value, result.Error = database.ExecContext(ctx, query, accountID, txID, appID, nonce, expiry)
	return result
}

func signedTxDelete(database *sql.DB, ctx context.Context, query string, accountID string, txID string, appID string, nonce string) signedTxExecResult {
	var result signedTxExecResult
	result.Value, result.Error = database.ExecContext(ctx, query, accountID, txID, appID, nonce)
	return result
}

var TransactionContext = "mesh-tx-v1"
var LegacyTransactionContext = "daochi-tx-v1"

const MaxFutureSkew = 900000000000

func signedTxReadHeader(request *http.Request) SignedHeaderResult {
	var result SignedHeaderResult
	value := strings.TrimSpace(wire.HeaderValue(request.Header, "X-Mesh-Tx"))
	if value == "" {
		result.Authentication = authn.AuthenticationFailure(401, "signed transaction required")
		return result
	}
	raw := value
	if !strings.HasPrefix(value, "{") {
		decoded := wire.DecodeBase64(value, true, false)
		if decoded.Error != "" {
			decoded = wire.DecodeBase64(value, true, true)
		}
		if decoded.Error != "" {
			result.Authentication = authn.AuthenticationFailure(400, "invalid signed transaction")
			return result
		}
		raw = decoded.Value
	}
	var tx protocol.SignedTxEnvelope
	if json.Unmarshal([]byte(raw), &tx) != nil {
		result.Authentication = authn.AuthenticationFailure(400, "invalid signed transaction")
		return result
	}
	protocol.TransactionNormalize(&tx)
	result.Value = tx
	return result
}

func signedTxVerify(database *sql.DB, ctx context.Context, request *http.Request, body []byte, tx protocol.SignedTxEnvelope, accountID string, appID string, verifySignature authn.VerifySignature, replay error) authn.AuthenticationResult {
	return signedTxVerifyRequest(database, ctx, request, body, tx, accountID, appID, verifySignature, replay, true)
}

func signedTxVerifyRequest(database *sql.DB, ctx context.Context, request *http.Request, body []byte, tx protocol.SignedTxEnvelope, accountID string, appID string, verifySignature authn.VerifySignature, replay error, touchDevice bool) authn.AuthenticationResult {
	accountID = strings.ToLower(strings.TrimSpace(accountID))
	appID = strings.TrimSpace(appID)
	if tx.ProtocolVersion < 6 {
		return authn.AuthenticationFailure(400, "signed transaction protocol too old")
	}
	now := time.Now()
	nowUnix := now.Unix()
	legacyAllowed := nowUnix <= 1828655999
	if tx.SignatureContext != "" && tx.SignatureContext != "mesh-tx-v1" && (!legacyAllowed || tx.SignatureContext != "daochi-tx-v1") {
		return authn.AuthenticationFailure(400, "invalid signed transaction context")
	}
	if !wire.ValidClientID(tx.TxID) || !wire.ValidClientID(tx.Nonce) {
		return authn.AuthenticationFailure(400, "invalid signed transaction id")
	}
	if !wire.ValidUserID(tx.AccountID) || tx.AccountID != accountID {
		return authn.AuthenticationFailure(401, "signed transaction account mismatch")
	}
	if !wire.ValidNamespace(tx.AppID) || tx.AppID != appID {
		return authn.AuthenticationFailure(401, "signed transaction app mismatch")
	}
	if tx.Method != request.Method || tx.Path != request.URL.Path {
		return authn.AuthenticationFailure(401, "signed transaction route mismatch")
	}
	if tx.BodySHA256 != signing.SHA256Hex(body) {
		return authn.AuthenticationFailure(401, "signed transaction body mismatch")
	}
	if tx.ExpiresAt <= nowUnix || time.Unix(tx.ExpiresAt, 0).After(now.Add(15*time.Minute)) {
		return authn.AuthenticationFailure(401, "signed transaction expired")
	}
	account := authn.AccountKeysPublicKey(database, ctx, tx.AccountID)
	if account.Error != nil {
		return authn.AuthenticationNativeFailure(account.Error)
	}
	if !account.Found {
		return authn.AuthenticationFailure(401, "sync account not found")
	}
	signature := wire.DecodeBinaryField(tx.Signature)
	if signature.Error != "" || len(signature.Value) != 2420 {
		return authn.AuthenticationFailure(400, "invalid signed transaction signature")
	}
	sigContext := ""
	if tx.SignatureContext != "" {
		sigContext = tx.SignatureContext
	} else {
		sigContext = "mesh-tx-v1"
	}
	message := []byte(protocol.TransactionCanonicalMessage(sigContext, tx))
	if !verifySignature(account.Value, message, []byte(signature.Value)) {
		if tx.SignatureContext == "" && legacyAllowed {
			legacy := []byte(protocol.TransactionCanonicalMessage("daochi-tx-v1", tx))
			if verifySignature(account.Value, legacy, []byte(signature.Value)) {
				message = legacy
			} else {
				return authn.AuthenticationFailure(401, "signed transaction rejected")
			}
		} else {
			return authn.AuthenticationFailure(401, "signed transaction rejected")
		}
	}
	device := signedTxVerifyDevice(database, ctx, tx, message, nowUnix)
	if device.Status != 0 || device.Error != nil {
		return device
	}
	recorded := signedTxRecord(database, ctx, tx, replay)
	if recorded != nil {
		if errors.Is(recorded, replay) {
			return authn.AuthenticationFailure(409, "signed transaction replay")
		}
		return authn.AuthenticationNativeFailure(recorded)
	}
	if !touchDevice {
		return authn.AuthenticationResult{}
	}
	return authn.AuthenticationNativeFailure(authn.DeviceKeysTouch(database, ctx, tx.AccountID, tx.AppID, tx.DeviceKeyID))
}

func signedTxVerifyDevice(database *sql.DB, ctx context.Context, tx protocol.SignedTxEnvelope, message []byte, now int64) authn.AuthenticationResult {
	if !wire.ValidClientID(tx.DeviceKeyID) {
		return authn.AuthenticationFailure(400, "invalid device key id")
	}
	device := authn.DeviceKeysActive(database, ctx, tx.AccountID, tx.AppID, tx.DeviceKeyID)
	if device.Error != nil {
		return authn.AuthenticationNativeFailure(device.Error)
	}
	if !device.Found {
		return authn.AuthenticationFailure(401, "device key not registered")
	}
	publicKey := wire.DecodeBinaryField(device.Value.PublicKey)
	if publicKey.Error != "" || !wire.ClientKeySize(int64(len(publicKey.Value)), now) {
		return authn.AuthenticationFailure(401, "invalid app public key")
	}
	signature := wire.DecodeBinaryField(tx.DeviceSignature)
	if signature.Error != "" || !wire.ClientProofSize(int64(len(publicKey.Value)), int64(len(signature.Value)), now) {
		return authn.AuthenticationFailure(400, "invalid device signature")
	}
	if !clientSignatureVerify([]byte(publicKey.Value), message, []byte(signature.Value), now) {
		return authn.AuthenticationFailure(401, "device signature rejected")
	}
	return authn.AuthenticationNativeFailure(nil)
}

func signedTxRecord(database *sql.DB, ctx context.Context, tx protocol.SignedTxEnvelope, replay error) error {
	deleted := signedTxDeleteExpired(database, ctx, "DELETE FROM server_signed_transactions WHERE expires_at<?1", int64(time.Now().Unix()))
	if deleted.Error != nil {
		return deleted.Error
	}
	inserted := signedTxInsert(database, ctx, "INSERT INTO server_signed_transactions(account_id,tx_id,app_id,nonce,expires_at) VALUES(?1,?2,?3,?4,?5)", tx.AccountID, tx.TxID, tx.AppID, tx.Nonce, int64(tx.ExpiresAt))
	if inserted.Error != nil && strings.Contains(inserted.Error.Error(), "UNIQUE") {
		return replay
	}
	return inserted.Error
}

func signedTxForget(database *sql.DB, ctx context.Context, tx protocol.SignedTxEnvelope) {
	signedTxDelete(database, ctx, "DELETE FROM server_signed_transactions WHERE account_id=?1 AND tx_id=?2 AND app_id=?3 AND nonce=?4", tx.AccountID, tx.TxID, tx.AppID, tx.Nonce)
}
