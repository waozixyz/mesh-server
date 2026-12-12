package main

import (
	"strconv"
	"strings"
	"time"
)

type DeviceKey struct {
	AccountID  string `json:"account_id,omitempty"`
	AppID      string `json:"app_id"`
	KeyID      string `json:"device_key_id"`
	ClientID   string `json:"client_id"`
	PublicKey  string `json:"public_key"`
	CreatedAt  string `json:"created_at,omitempty"`
	LastUsedAt string `json:"last_used_at,omitempty"`
	RevokedAt  string `json:"revoked_at,omitempty"`
}

type DeviceRegistrationRequest struct {
	AppID     string `json:"app_id"`
	KeyID     string `json:"device_key_id"`
	ClientID  string `json:"client_id"`
	PublicKey string `json:"public_key"`
	Nonce     string `json:"nonce"`
	ExpiresAt int64  `json:"expires_at"`
	Signature string `json:"signature"`
}

type DeviceRevocationRequest struct {
	AppID     string `json:"app_id"`
	KeyID     string `json:"device_key_id"`
	Nonce     string `json:"nonce"`
	ExpiresAt int64  `json:"expires_at"`
	Signature string `json:"signature"`
}

type DeviceKeyResult struct {
	Value DeviceKey
	Found bool
	Error Error
}

type DeviceListResult struct {
	Value []DeviceKey
	Error Error
}

type deviceKeysTransactionResult struct {
	Value *SQLTransaction
	Error Error
}

type deviceKeysExecResult struct {
	Value Result
	Error Error
}

type deviceKeysRowsResult struct {
	Value *Rows
	Error Error
}

type KeyResult struct {
	Value []byte
	Error Error
}

func deviceKeysBegin(Database *Database, Context Context, Options *TransactionOptions) deviceKeysTransactionResult {
	var result deviceKeysTransactionResult
	result.Value, result.Error = Database.BeginTx(Context, Options)
	return result
}

func deviceKeysDeleteNonces(Transaction *SQLTransaction, Context Context, Query string, Cutoff string) deviceKeysExecResult {
	var result deviceKeysExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, Cutoff)
	return result
}

func deviceKeysInsertNonce(Transaction *SQLTransaction, Context Context, Query string, AccountID string, Nonce string, Created string) deviceKeysExecResult {
	var result deviceKeysExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, AccountID, Nonce, Created)
	return result
}

func deviceKeysInsertDevice(Transaction *SQLTransaction, Context Context, Query string, AccountID string, AppID string, KeyID string, ClientID string, Key string, Created string) deviceKeysExecResult {
	var result deviceKeysExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, AccountID, AppID, KeyID, ClientID, Key, Created)
	return result
}

func deviceKeysRevokeDevice(Transaction *SQLTransaction, Context Context, Query string, AccountID string, AppID string, KeyID string, Revoked string) deviceKeysExecResult {
	var result deviceKeysExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, AccountID, AppID, KeyID, Revoked)
	return result
}

func deviceKeysTouchDevice(Database *Database, Context Context, Query string, AccountID string, AppID string, KeyID string, Used string) deviceKeysExecResult {
	var result deviceKeysExecResult
	result.Value, result.Error = Database.ExecContext(Context, Query, AccountID, AppID, KeyID, Used)
	return result
}

func deviceKeysQueryDevices(Database *Database, Context Context, Query string, AccountID string) deviceKeysRowsResult {
	var result deviceKeysRowsResult
	result.Value, result.Error = Database.QueryContext(Context, Query, AccountID)
	return result
}

var ErrDeviceKeyRevoked Error

func deviceKeysRecordNonce(transaction *SQLTransaction, context Context, accountID string, nonce string, replay Error) Error {
	cutoff := timestampCanonicalTimestamp(timeAdd(timeNow(), Duration(-1800000000000)))
	deleted := deviceKeysDeleteNonces(transaction, context, "DELETE FROM server_device_registration_nonces WHERE created_at<?1", cutoff)
	if deleted.Error != nil {
		return deleted.Error
	}
	inserted := deviceKeysInsertNonce(transaction, context, "INSERT INTO server_device_registration_nonces(account_id,nonce,created_at) VALUES(?1,?2,?3) ON CONFLICT(account_id,nonce) DO NOTHING", accountID, nonce, timestampCanonicalNow())
	if inserted.Error != nil {
		return inserted.Error
	}
	changed := sqlRowsAffected(inserted.Value)
	if changed.Error != nil {
		return changed.Error
	}
	if changed.Value == 0 {
		return replay
	}
	return nil
}

func deviceKeysRegistrationMessageWithContext(domain string, accountID string, request DeviceRegistrationRequest) []byte {
	parts := []string{domain, accountID, request.AppID, request.KeyID, request.ClientID, request.PublicKey, request.Nonce, strconv.FormatInt(int64(request.ExpiresAt), 10), ""}
	return []byte(strings.Join(parts, "\n"))
}

func deviceKeysRevocationMessageWithContext(domain string, accountID string, request DeviceRevocationRequest) []byte {
	parts := []string{domain, accountID, request.AppID, request.KeyID, request.Nonce, strconv.FormatInt(int64(request.ExpiresAt), 10), ""}
	return []byte(strings.Join(parts, "\n"))
}

func deviceKeysRegistrationMessage(accountID string, request DeviceRegistrationRequest) []byte {
	return deviceKeysRegistrationMessageWithContext("mesh-device-registration-v1", accountID, request)
}

func deviceKeysRevocationMessage(accountID string, request DeviceRevocationRequest) []byte {
	return deviceKeysRevocationMessageWithContext("mesh-device-revocation-v1", accountID, request)
}

func deviceKeysNormalizeRegistration(request *DeviceRegistrationRequest) {
	request.AppID = wireTextTrimSpace(request.AppID)
	request.KeyID = wireTextTrimSpace(request.KeyID)
	request.ClientID = wireTextTrimSpace(request.ClientID)
	request.PublicKey = strings.ToLower(wireTextTrimSpace(request.PublicKey))
	request.Nonce = wireTextTrimSpace(request.Nonce)
	request.Signature = wireTextTrimSpace(request.Signature)

}

func deviceKeysNormalizeRevocation(request *DeviceRevocationRequest) {
	request.AppID = wireTextTrimSpace(request.AppID)
	request.KeyID = wireTextTrimSpace(request.KeyID)
	request.Nonce = wireTextTrimSpace(request.Nonce)
	request.Signature = wireTextTrimSpace(request.Signature)

}

func deviceKeysValidExpiry(expiresAt int64) bool {
	now := timeNow()
	return expiresAt > timeUnix(now) && !timeAfter(time.Unix(int64(expiresAt), int64(0)), timeAdd(now, Duration(900000000000)))

}

func deviceKeysValidRegistration(request DeviceRegistrationRequest) bool {
	if !identityValidNamespace(request.AppID) || !identityValidClientID(request.KeyID) || !identityValidClientID(request.ClientID) || !identityValidClientID(request.Nonce) {
		return false
	}
	if !codecClientKeyHex(request.PublicKey, timeUnix(timeNow())) {
		return false
	}
	return deviceKeysValidExpiry(request.ExpiresAt)
}

func deviceKeysVerifyRegistration(database *Database, context Context, accountID string, request DeviceRegistrationRequest, verifySignature VerifySignature) AuthenticationResult {
	if !deviceKeysValidRegistration(request) {
		return authenticationFailure(400, "invalid device registration")
	}
	account := accountKeysPublicKey(database, context, accountID)
	if account.Error != nil {
		return authenticationNativeFailure(account.Error)
	}
	if !account.Found {
		return authenticationFailure(401, "sync account not found")
	}
	signature := codecDecodeBinaryField(request.Signature)
	if signature.Error != "" || len(signature.Value) != 2420 {
		return authenticationFailure(400, "invalid device registration signature")
	}
	sigBytes := []byte(signature.Value)
	if !verifySignature(account.Value, deviceKeysRegistrationMessage(accountID, request), sigBytes) && (timeUnix(timeNow()) > 1828655999 || !verifySignature(account.Value, deviceKeysRegistrationMessageWithContext("daochi-device-registration-v1", accountID, request), sigBytes)) {
		return authenticationFailure(401, "device registration rejected")
	}
	return authenticationNativeFailure(nil)
}

func deviceKeysVerifyRevocation(database *Database, context Context, accountID string, request DeviceRevocationRequest, verifySignature VerifySignature) AuthenticationResult {
	if !identityValidNamespace(request.AppID) || !identityValidClientID(request.KeyID) || !identityValidClientID(request.Nonce) || !deviceKeysValidExpiry(request.ExpiresAt) {
		return authenticationFailure(400, "invalid device revocation")
	}
	account := accountKeysPublicKey(database, context, accountID)
	if account.Error != nil {
		return authenticationNativeFailure(account.Error)
	}
	if !account.Found {
		return authenticationFailure(401, "sync account not found")
	}
	signature := codecDecodeBinaryField(request.Signature)
	if signature.Error != "" || len(signature.Value) != 2420 {
		return authenticationFailure(400, "invalid device revocation signature")
	}
	sigBytes := []byte(signature.Value)
	if !verifySignature(account.Value, deviceKeysRevocationMessage(accountID, request), sigBytes) && (timeUnix(timeNow()) > 1828655999 || !verifySignature(account.Value, deviceKeysRevocationMessageWithContext("daochi-device-revocation-v1", accountID, request), sigBytes)) {
		return authenticationFailure(401, "device revocation rejected")
	}
	return authenticationNativeFailure(nil)
}

func deviceKeysRegister(database *Database, context Context, device DeviceKey, nonce string, replay Error) Error {
	begun := deviceKeysBegin(database, context, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer ignoreCleanupError(transaction.Rollback)
	err := deviceKeysRecordNonce(transaction, context, device.AccountID, nonce, replay)
	if err != nil {
		return err
	}
	inserted := deviceKeysInsertDevice(transaction, context, `
INSERT INTO server_device_keys(account_id,app_id,device_key_id,client_id,public_key,created_at,last_used_at,revoked_at)
VALUES(?1,?2,?3,?4,?5,?6,?6,'')
ON CONFLICT(account_id,app_id,device_key_id) DO UPDATE SET
 client_id=excluded.client_id,
 public_key=excluded.public_key,
 last_used_at=excluded.last_used_at
WHERE server_device_keys.revoked_at=''
`, device.AccountID, device.AppID, device.KeyID, device.ClientID, device.PublicKey, timestampCanonicalNow())
	if inserted.Error != nil {
		return inserted.Error
	}
	changed := sqlRowsAffected(inserted.Value)
	if changed.Error != nil {
		return changed.Error
	}
	if changed.Value == 0 {
		return ErrDeviceKeyRevoked
	}
	return sqlCommit(transaction)
}

func deviceKeysRevoke(database *Database, context Context, accountID string, request DeviceRevocationRequest, replay Error) Error {
	begun := deviceKeysBegin(database, context, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer ignoreCleanupError(transaction.Rollback)
	err := deviceKeysRecordNonce(transaction, context, accountID, request.Nonce, replay)
	if err != nil {
		return err
	}
	revoked := deviceKeysRevokeDevice(transaction, context, `
UPDATE server_device_keys SET revoked_at=?4
WHERE account_id=?1 AND app_id=?2 AND device_key_id=?3 AND revoked_at=''
`, accountID, request.AppID, request.KeyID, timestampCanonicalNow())
	if revoked.Error != nil {
		return revoked.Error
	}
	changed := sqlRowsAffected(revoked.Value)
	if changed.Error != nil {
		return changed.Error
	}
	if changed.Value == 0 {
		return sqlNoRows()
	}
	clientArguments := [3]any{accountID, request.AppID, request.KeyID}
	clientID := ""
	clientDestinations := [1]any{&clientID}
	clientError := sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT client_id FROM server_device_keys WHERE account_id=?1 AND app_id=?2 AND device_key_id=?3", clientArguments[:3:3]),
		clientDestinations[:1:1])
	if clientError != nil {
		return clientError
	}
	err = authSessionsRevokeDeviceTx(transaction, context, accountID, clientID)
	if err != nil {
		return err
	}
	err = authSessionsRevokeLegacyTx(transaction, context, accountID)
	if err != nil {
		return err
	}
	return sqlCommit(transaction)
}

func deviceKeysActive(database *Database, context Context, accountID string, appID string, keyID string) DeviceKeyResult {
	var result DeviceKeyResult
	var device DeviceKey
	row := database.QueryRowContext(context, `
SELECT account_id,app_id,device_key_id,client_id,public_key,created_at,last_used_at,revoked_at
FROM server_device_keys
WHERE account_id=?1 AND app_id=?2 AND device_key_id=?3 AND revoked_at=''
`, accountID, appID, keyID)
	err := row.Scan(&device.AccountID, &device.AppID, &device.KeyID, &device.ClientID, &device.PublicKey, &device.CreatedAt, &device.LastUsedAt, &device.RevokedAt)
	if errorsIs(err, sqlNoRows()) {
		return result
	}
	result.Value = device
	result.Found = err == nil
	result.Error = err
	return result
}

func deviceKeysTouch(database *Database, context Context, accountID string, appID string, keyID string) Error {
	touched := deviceKeysTouchDevice(database, context, `
UPDATE server_device_keys SET last_used_at=?4
WHERE account_id=?1 AND app_id=?2 AND device_key_id=?3 AND revoked_at=''
`, accountID, appID, keyID, timestampCanonicalNow())
	return touched.Error
}

func deviceKeysList(database *Database, context Context, accountID string) DeviceListResult {
	var result DeviceListResult
	queried := deviceKeysQueryDevices(database, context, `
SELECT account_id,app_id,device_key_id,client_id,public_key,created_at,last_used_at,revoked_at
FROM server_device_keys WHERE account_id=?1 ORDER BY app_id,device_key_id
`, accountID)
	if queried.Error != nil {
		result.Error = queried.Error
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	var devices []DeviceKey
	for sqlNext(rows) {
		var device DeviceKey
		result.Error = rows.Scan(&device.AccountID, &device.AppID, &device.KeyID, &device.ClientID, &device.PublicKey, &device.CreatedAt, &device.LastUsedAt, &device.RevokedAt)
		if result.Error != nil {
			return result
		}
		devices = append(devices, device)
	}
	result.Value = devices
	result.Error = sqlRowsError(rows)
	return result
}

func init() {
	ErrDeviceKeyRevoked = errorsNew("device key revoked")
}
