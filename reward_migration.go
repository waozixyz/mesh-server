package main

import (
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"

	"golang.org/x/crypto/chacha20poly1305"
)

type MigrationAAD struct {
	AccountId  string `json:"account_id"`
	AppId      string `json:"app_id"`
	Collection string `json:"collection"`
	ID         string `json:"id"`
	Schema     string `json:"schema"`
}

type MigrationEnvelope struct {
	Aad        MigrationAAD `json:"aad"`
	Alg        string       `json:"alg"`
	Ciphertext string       `json:"ciphertext"`
	KeyId      string       `json:"key_id"`
	Nonce      string       `json:"nonce"`
	Profile    string       `json:"profile"`
}

type MigrationProgress struct {
	Game      string `json:"game"`
	Unlocked  int32  `json:"unlocked"`
	Completed string `json:"completed"`
}

type MigrationSnapshot struct {
	Status     string `json:"status"`
	Snapshot   string `json:"snapshot,omitempty"`
	Ciphertext string `json:"ciphertext,omitempty"`
	NonceHex   string `json:"nonce_hex,omitempty"`
}

type MigrationCommand struct {
	Snapshot string `json:"snapshot"`
	Key      string `json:"key"`
}

type MigrationBytesResult struct {
	Value []byte
	Error Error
}

type MigrationEncoding = base64.Encoding

type MigrationCipher = cipher.AEAD

type MigrationCipherResult struct {
	Value MigrationCipher
	Error Error
}

func rewardMigrationRawURL() *MigrationEncoding {
	return base64.RawURLEncoding
}

func rewardMigrationDecode64(Encoding *MigrationEncoding, Value string) MigrationBytesResult {
	var result MigrationBytesResult
	result.Value, result.Error = Encoding.DecodeString(Value)
	return result
}

func rewardMigrationDecodeHex(Value string) MigrationBytesResult {
	var result MigrationBytesResult
	result.Value, result.Error = hex.DecodeString(Value)
	return result
}

func rewardMigrationNewCipher(Key []byte) MigrationCipherResult {
	var result MigrationCipherResult
	result.Value, result.Error = chacha20poly1305.New(Key)
	return result
}

func rewardMigrationOpenCipher(Value MigrationCipher, Destination []byte, Nonce []byte, Sealed []byte, Aad []byte) MigrationBytesResult {
	var result MigrationBytesResult
	result.Value, result.Error = Value.Open(Destination, Nonce, Sealed, Aad)
	return result
}

var ProgressCollection = "private.entity.v1.game-progress"
var ProgressRecordID = "fd65a3d7ac3d5ceb2d4d96cc5224a740"
var ReadFrozen = "SELECT ciphertext FROM game_legacy_snapshots WHERE account_id=?1"
var ReadMigrated = "SELECT COUNT(*) FROM game_legacy_progress WHERE account_id=?1"
var InsertProgress = "INSERT INTO game_legacy_progress(account_id,unlocked,completed,snapshot,migrated_at) VALUES(?1,?2,?3,?4,?5) ON CONFLICT DO NOTHING"

func rewardMigrationWipe(bytes []byte) {
	for index := int64(0); index < int64(len(bytes)); index++ {
		bytes[index] = 0
	}
}

func rewardMigrationDigest(value string) string {
	hash := sha256.Sum256([]byte(value))
	return hex.EncodeToString(hash[:32:32])
}

func rewardMigrationReadEnvelope(account string, ciphertext string, envelope *MigrationEnvelope) Error {
	if len(ciphertext) < 1 || len(ciphertext) > 262144 {
		return errorsNew("invalid frozen progress size")
	}
	decoded := rewardMigrationDecode64(rewardMigrationRawURL(), ciphertext)
	if decoded.Error != nil || (jsonUnmarshal(decoded.Value, envelope) !=
		nil) || envelope.Profile != "daochi-record-v1" || envelope.Alg != "xchacha20poly1305" || envelope.KeyId != "entity-v1" || envelope.Aad.AccountId != account || envelope.Aad.AppId != "entity" || envelope.Aad.Collection != "private.entity.v1.game-progress" || envelope.Aad.ID != "fd65a3d7ac3d5ceb2d4d96cc5224a740" || envelope.Aad.Schema != "entity.game-progress.v1" {
		return errorsNew("frozen progress does not belong to this account and game")
	}
	return nil
}

func rewardMigrationEnsure(database *Database, context Context) Error {
	value_0 := `CREATE TABLE IF NOT EXISTS game_legacy_migration (id INTEGER PRIMARY KEY CHECK(id=1));
CREATE TABLE IF NOT EXISTS game_legacy_snapshots (
 account_id TEXT PRIMARY KEY REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
 ciphertext TEXT NOT NULL, server_version INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS game_legacy_progress (
 account_id TEXT PRIMARY KEY REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
 unlocked INTEGER NOT NULL, completed TEXT NOT NULL, snapshot TEXT NOT NULL, migrated_at INTEGER NOT NULL
);
`
	created := sqlExec(database, context, value_0, nil)
	if created.Error != nil {
		return created.Error
	}
	return rewardMigrationFreeze(database, context)
}

func rewardMigrationFreeze(database *Database, context Context) Error {
	started := sqlBegin(database, context, nil)
	if started.Error != nil {
		return started.Error
	}
	transaction := started.Value
	defer ignoreCleanupError(transaction.Rollback)
	marker := sqlExecTx(transaction, context, "INSERT INTO game_legacy_migration(id) VALUES(1) ON CONFLICT DO NOTHING", nil)
	if marker.Error != nil {
		return marker.Error
	}
	affected := sqlRowsAffected(marker.Value)
	if affected.Error != nil {
		return affected.Error
	}
	if affected.Value == 1 {
		value_1 := "INSERT INTO game_legacy_snapshots(account_id,ciphertext,server_version) SELECT user_id_hash,ciphertext,server_version FROM server_encrypted_records WHERE collection='private.entity.v1.game-progress' AND id='fd65a3d7ac3d5ceb2d4d96cc5224a740' AND key_id='entity-v1' AND deleted_at=0 AND ciphertext<>'' ON CONFLICT DO NOTHING"
		copied := sqlExecTx(transaction, context, value_1, nil)
		if copied.Error != nil {
			return copied.Error
		}
	}
	return sqlCommit(transaction)
}

func rewardMigrationRead(database *Database, context Context, account string) MigrationSnapshot {
	result := MigrationSnapshot{Status: "missing"}
	var migrated int32 = 0
	arguments := [1]any{account}
	counts := [1]any{&migrated}
	if sqlScanRow(sqlQueryRow(database, context, "SELECT COUNT(*) FROM game_legacy_progress WHERE account_id=?1", arguments[:1:1]),
		counts[:1:1]) !=
		nil {
		result.Status = "failed"
		return result
	}
	if migrated != 0 {
		result.Status = "done"
		return result
	}
	destinations := [1]any{&result.Ciphertext}
	err := sqlScanRow(sqlQueryRow(database, context, "SELECT ciphertext FROM game_legacy_snapshots WHERE account_id=?1", arguments[:1:1]),
		destinations[:1:1])
	if err == sqlNoRows() {
		return result
	}
	if err != nil {
		result.Status = "failed"
		return result
	}
	var envelope MigrationEnvelope
	if rewardMigrationReadEnvelope(account, result.Ciphertext, &envelope) !=
		nil {
		result.Status = "failed"
		result.Ciphertext = ""
		return result
	}
	nonce := rewardMigrationDecode64(rewardMigrationRawURL(),
		envelope.Nonce)
	if nonce.Error != nil || len(nonce.Value) != 24 {
		result.Status = "failed"
		result.Ciphertext = ""
		return result
	}
	result.Status = "available"
	result.Snapshot = rewardMigrationDigest(result.Ciphertext)
	result.NonceHex = hex.EncodeToString(nonce.Value)
	return result
}

func rewardMigrationMigrate(database *Database, context Context, account string, command MigrationCommand) Error {
	snapshot := rewardMigrationRead(database, context, account)
	if snapshot.Status == "done" {
		return nil
	}
	if snapshot.Status != "available" || command.Snapshot != snapshot.Snapshot || len(command.Key) != 64 {
		return errorsNew("no matching pre-upgrade progress snapshot")
	}
	var envelope MigrationEnvelope
	if rewardMigrationReadEnvelope(account, snapshot.Ciphertext, &envelope) !=
		nil {
		return errorsNew("invalid frozen progress")
	}
	key := rewardMigrationDecodeHex(command.Key)
	if key.Error != nil || len(key.Value) != 32 {
		rewardMigrationWipe(key.Value)
		return errorsNew("invalid snapshot opening key")
	}
	nonce := rewardMigrationDecode64(rewardMigrationRawURL(),
		envelope.Nonce)
	sealed := rewardMigrationDecode64(rewardMigrationRawURL(),
		envelope.Ciphertext)
	aad := jsonMarshal(envelope.Aad)
	if nonce.Error != nil || len(nonce.Value) != 24 || sealed.Error != nil || len(sealed.Value) < 17 || len(sealed.Value) > 146448 || aad.Error != nil {
		rewardMigrationWipe(key.Value)
		return errorsNew("invalid frozen progress envelope")
	}
	var short_nonce [12]uint8
	{
		var range_first_24 int32 = 0
		var range_last_24 int32 = 7
		index := range_first_24
		for index <= range_last_24 {
			short_nonce[(4 + index)] = nonce.Value[(16 + index)]
			if index == range_last_24 {
				break
			}
			index++
		}
	}
	aead := rewardMigrationNewCipher(key.Value)
	rewardMigrationWipe(key.Value)
	if aead.Error != nil {
		return aead.Error
	}
	var empty [0]uint8
	_ = empty
	var value_5 []byte
	opened := rewardMigrationOpenCipher(aead.Value, value_5[:len(value_5):len(value_5)], short_nonce[:12:12], sealed.Value, aad.Value)
	if opened.Error != nil {
		return errorsNew("snapshot proof did not authenticate")
	}
	var progress MigrationProgress
	err := jsonUnmarshal(opened.Value, &progress)
	{
		var range_first_39 int64 = 0
		range_last_39 := int64(len(opened.Value)) - 1
		index := range_first_39
		for index <= range_last_39 {
			opened.Value[index] = 0
			if index == range_last_39 {
				break
			}
			index++
		}
	}
	if err != nil || progress.Game != "shovey.classic" || progress.Unlocked < 1 || progress.Unlocked > 4096 || len(progress.Completed) > 4096 {
		return errorsNew("invalid legacy game progress")
	}
	{
		value_8 := progress.Completed
		loop_view_45 := value_8[0:]
		loop_count_45 := int64(len(loop_view_45))
		var loop_cursor_45 int64 = 0
		for loop_cursor_45 < loop_count_45 {
			loop_index_45 := loop_cursor_45
			mark := loop_view_45[loop_index_45]
			if mark != 48 && mark != 49 {
				return errorsNew("invalid legacy completion marks")
			}
			loop_cursor_45++
		}
	}
	values := [5]any{account, progress.Unlocked, progress.Completed, snapshot.Snapshot, timeUnix(timeNow())}
	tx, err := database.BeginTx(context, nil)
	if err != nil {
		return err
	}
	defer ignoreCleanupError(tx.Rollback)
	saved := sqlExecTx(tx, context, "INSERT INTO game_legacy_progress(account_id,unlocked,completed,snapshot,migrated_at) VALUES(?1,?2,?3,?4,?5) ON CONFLICT DO NOTHING", values[:5:5])
	if saved.Error != nil {
		return saved.Error
	}
	return tx.Commit()
}

func rewardMigrationHandle(accounts Accounts, writer ResponseWriter, request *Request) {
	user := httpAuthBearerUser(accounts.Database, request, accounts.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, accounts.Counters, user.Authentication)
		return
	}
	httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "private, no-store")
	if httpMethod(request) == "GET" {
		snapshot := rewardMigrationRead(accounts.Database, httpContext(request), user.Value)
		if snapshot.Status == "failed" {
			responseError(writer, 503, "legacy progress unavailable")
		} else {
			responseJSON(writer, 200, snapshot)
		}
		return
	}
	read := httpBodyReadJSON(writer, request, 1024)
	var command MigrationCommand
	if read.Error != nil || (strictJsonDecode(read.Value, &command) !=
		nil) {
		responseError(writer, 400, "invalid progress migration")
		return
	}
	if rewardMigrationMigrate(accounts.Database, httpContext(request), user.Value, command) !=
		nil {
		responseError(writer, 403, "legacy progress proof refused")
		return
	}
	responseJSON(writer, 200, MigrationSnapshot{Status: "done"})
}
