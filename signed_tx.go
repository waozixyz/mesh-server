package main

import (
	"strings"
)

type SignedHeaderResult struct {
	Value          SignedTxEnvelope
	Authentication AuthenticationResult
}

type signedTxExecResult struct {
	Value Result
	Error Error
}

func signedTxDeleteExpired(Database *Database, Context Context, Query string, Now int64) signedTxExecResult {
	var result signedTxExecResult
	result.Value, result.Error = Database.ExecContext(Context, Query, Now)
	return result
}

func signedTxInsert(Database *Database, Context Context, Query string, AccountID string, TxID string, AppID string, Nonce string, Expiry int64) signedTxExecResult {
	var result signedTxExecResult
	result.Value, result.Error = Database.ExecContext(Context, Query, AccountID, TxID, AppID, Nonce, Expiry)
	return result
}

func signedTxDelete(Database *Database, Context Context, Query string, AccountID string, TxID string, AppID string, Nonce string) signedTxExecResult {
	var result signedTxExecResult
	result.Value, result.Error = Database.ExecContext(Context, Query, AccountID, TxID, AppID, Nonce)
	return result
}

var TransactionContext = "mesh-tx-v1"
var LegacyTransactionContext = "daochi-tx-v1"

const MaxFutureSkew = 900000000000

func signedTxReadHeader(request *Request) SignedHeaderResult {
	var result SignedHeaderResult
	value := strings.TrimSpace(wireHeadersValue(httpHeaders(request), "X-Mesh-Tx"))
	if value == "" {
		result.Authentication = authenticationFailure(401, "signed transaction required")
		return result
	}
	raw := value
	if !strings.HasPrefix(value, "{") {
		decoded := codecDecodeBase64(value, true, false)
		if decoded.Error != "" {
			decoded = codecDecodeBase64(value, true, true)
		}
		if decoded.Error != "" {
			result.Authentication = authenticationFailure(400, "invalid signed transaction")
			return result
		}
		raw = decoded.Value
	}
	var tx SignedTxEnvelope
	if jsonUnmarshal([]byte(raw), &tx) !=
		nil {
		result.Authentication = authenticationFailure(400, "invalid signed transaction")
		return result
	}
	transactionNormalize(&tx)
	result.Value = tx
	return result
}

func signedTxVerify(database *Database, context Context, request *Request, body []byte, tx SignedTxEnvelope, accountID string, appID string, verifySignature VerifySignature, replay Error) AuthenticationResult {
	return signedTxVerifyRequest(database, context, request, body, tx, accountID, appID, verifySignature, replay, true)
}

func signedTxVerifyRequest(database *Database, context Context, request *Request, body []byte, tx SignedTxEnvelope, accountID string, appID string, verifySignature VerifySignature, replay Error, touchDevice bool) AuthenticationResult {
	accountID = strings.ToLower(strings.TrimSpace(accountID))
	appID = strings.TrimSpace(appID)
	if tx.ProtocolVersion < 6 {
		return authenticationFailure(400, "signed transaction protocol too old")
	}
	now := timeNow()
	nowUnix := timeUnix(now)
	legacyAllowed := nowUnix <= 1828655999
	if tx.SignatureContext != "" && tx.SignatureContext != "mesh-tx-v1" && (!legacyAllowed || tx.SignatureContext != "daochi-tx-v1") {
		return authenticationFailure(400, "invalid signed transaction context")
	}
	if !identityValidClientID(tx.TxID) || !identityValidClientID(tx.Nonce) {
		return authenticationFailure(400, "invalid signed transaction id")
	}
	if !identityValidUserID(tx.AccountID) || tx.AccountID != accountID {
		return authenticationFailure(401, "signed transaction account mismatch")
	}
	if !identityValidNamespace(tx.AppID) || tx.AppID != appID {
		return authenticationFailure(401, "signed transaction app mismatch")
	}
	if tx.Method != httpMethod(request) || tx.Path != urlPath(httpRequestURL(request)) {
		return authenticationFailure(401, "signed transaction route mismatch")
	}
	if tx.BodySHA256 != signingSHA256Hex(body) {
		return authenticationFailure(401, "signed transaction body mismatch")
	}
	if tx.ExpiresAt <= nowUnix || timeAfter(timeFromUnix(tx.ExpiresAt, 0), timeAdd(now, Duration(900000000000))) {
		return authenticationFailure(401, "signed transaction expired")
	}
	account := accountKeysPublicKey(database, context, tx.AccountID)
	if account.Error != nil {
		return authenticationNativeFailure(account.Error)
	}
	if !account.Found {
		return authenticationFailure(401, "sync account not found")
	}
	signature := codecDecodeBinaryField(tx.Signature)
	if signature.Error != "" || len(signature.Value) != 2420 {
		return authenticationFailure(400, "invalid signed transaction signature")
	}
	value_10 := ""
	if tx.SignatureContext != "" {
		value_10 = tx.SignatureContext
	} else {
		value_10 = "mesh-tx-v1"
	}
	sigContext := value_10
	message := []byte(transactionCanonicalMessage(sigContext, tx))
	if !verifySignature(account.Value, message, []byte(signature.Value)) {
		if tx.SignatureContext == "" && legacyAllowed {
			legacy := []byte(transactionCanonicalMessage("daochi-tx-v1", tx))
			if verifySignature(account.Value, legacy, []byte(signature.Value)) {
				message = legacy
			} else {
				return authenticationFailure(401, "signed transaction rejected")
			}
		} else {
			return authenticationFailure(401, "signed transaction rejected")
		}
	}
	device := signedTxVerifyDevice(database, context, tx, message, nowUnix)
	if device.Status != 0 || device.Error != nil {
		return device
	}
	recorded := signedTxRecord(database, context, tx, replay)
	if recorded != nil {
		if errorsIs(recorded, replay) {
			return authenticationFailure(409, "signed transaction replay")
		}
		return authenticationNativeFailure(recorded)
	}
	if !touchDevice {
		return AuthenticationResult{}
	}
	return authenticationNativeFailure(deviceKeysTouch(database, context, tx.AccountID, tx.AppID, tx.DeviceKeyID))
}

func signedTxVerifyDevice(database *Database, context Context, tx SignedTxEnvelope, message []byte, now int64) AuthenticationResult {
	if !identityValidClientID(tx.DeviceKeyID) {
		return authenticationFailure(400, "invalid device key id")
	}
	device := deviceKeysActive(database, context, tx.AccountID, tx.AppID, tx.DeviceKeyID)
	if device.Error != nil {
		return authenticationNativeFailure(device.Error)
	}
	if !device.Found {
		return authenticationFailure(401, "device key not registered")
	}
	publicKey := codecDecodeBinaryField(device.Value.PublicKey)
	if publicKey.Error != "" || !codecClientKeySize(int64(len(publicKey.Value)), now) {
		return authenticationFailure(401, "invalid app public key")
	}
	signature := codecDecodeBinaryField(tx.DeviceSignature)
	if signature.Error != "" || !codecClientProofSize(int64(len(publicKey.Value)), int64(len(signature.Value)), now) {
		return authenticationFailure(400, "invalid device signature")
	}
	if !clientSignatureVerify([]byte(publicKey.Value), message, []byte(signature.Value), now) {
		return authenticationFailure(401, "device signature rejected")
	}
	return authenticationNativeFailure(nil)
}

func signedTxRecord(database *Database, context Context, tx SignedTxEnvelope, replay Error) Error {
	deleted := signedTxDeleteExpired(database, context, "DELETE FROM server_signed_transactions WHERE expires_at<?1", int64(timeUnix(timeNow())))
	if deleted.Error != nil {
		return deleted.Error
	}
	inserted := signedTxInsert(database, context, "INSERT INTO server_signed_transactions(account_id,tx_id,app_id,nonce,expires_at) VALUES(?1,?2,?3,?4,?5)", tx.AccountID, tx.TxID, tx.AppID, tx.Nonce, int64(tx.ExpiresAt))
	if inserted.Error != nil && strings.Contains(errorsMessage(inserted.Error), "UNIQUE") {
		return replay
	}
	return inserted.Error
}

func signedTxForget(database *Database, context Context, tx SignedTxEnvelope) {
	signedTxDelete(database, context, "DELETE FROM server_signed_transactions WHERE account_id=?1 AND tx_id=?2 AND app_id=?3 AND nonce=?4", tx.AccountID, tx.TxID, tx.AppID, tx.Nonce)
}
