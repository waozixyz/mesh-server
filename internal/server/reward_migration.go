package server

import (
	"context"
	"crypto/cipher"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"golang.org/x/crypto/chacha20poly1305"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/transport"
	"mesh/internal/wire"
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
	Error error
}

type MigrationCipherResult struct {
	Value cipher.AEAD
	Error error
}

func rewardMigrationRawURL() *base64.Encoding {
	return base64.RawURLEncoding
}

func rewardMigrationDecode64(encoding *base64.Encoding, value string) MigrationBytesResult {
	var result MigrationBytesResult
	result.Value, result.Error = encoding.DecodeString(value)
	return result
}

func rewardMigrationDecodeHex(value string) MigrationBytesResult {
	var result MigrationBytesResult
	result.Value, result.Error = hex.DecodeString(value)
	return result
}

func rewardMigrationNewCipher(key []byte) MigrationCipherResult {
	var result MigrationCipherResult
	result.Value, result.Error = chacha20poly1305.New(key)
	return result
}

func rewardMigrationOpenCipher(value cipher.AEAD, destination []byte, nonce []byte, sealed []byte, aad []byte) MigrationBytesResult {
	var result MigrationBytesResult
	result.Value, result.Error = value.Open(destination, nonce, sealed, aad)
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

func rewardMigrationReadEnvelope(account string, ciphertext string, envelope *MigrationEnvelope) error {
	if len(ciphertext) < 1 || len(ciphertext) > 262144 {
		return errors.New("invalid frozen progress size")
	}
	decoded := rewardMigrationDecode64(rewardMigrationRawURL(), ciphertext)
	if decoded.Error != nil || (json.Unmarshal(decoded.Value, envelope) != nil) || envelope.Profile != "daochi-record-v1" || envelope.Alg != "xchacha20poly1305" || envelope.KeyId != "entity-v1" || envelope.Aad.AccountId != account || envelope.Aad.AppId != "entity" || envelope.Aad.Collection != "private.entity.v1.game-progress" || envelope.Aad.ID != "fd65a3d7ac3d5ceb2d4d96cc5224a740" || envelope.Aad.Schema != "entity.game-progress.v1" {
		return errors.New("frozen progress does not belong to this account and game")
	}
	return nil
}

func rewardMigrationEnsure(database *sql.DB, ctx context.Context) error {
	schemaSQL := `CREATE TABLE IF NOT EXISTS game_legacy_migration (id INTEGER PRIMARY KEY CHECK(id=1));
CREATE TABLE IF NOT EXISTS game_legacy_snapshots (
 account_id TEXT PRIMARY KEY REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
 ciphertext TEXT NOT NULL, server_version INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS game_legacy_progress (
 account_id TEXT PRIMARY KEY REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
 unlocked INTEGER NOT NULL, completed TEXT NOT NULL, snapshot TEXT NOT NULL, migrated_at INTEGER NOT NULL
);
`
	created := dbutil.Exec(database, ctx, schemaSQL, nil)
	if created.Error != nil {
		return created.Error
	}
	return rewardMigrationFreeze(database, ctx)
}

func rewardMigrationFreeze(database *sql.DB, ctx context.Context) error {
	started := dbutil.Begin(database, ctx, nil)
	if started.Error != nil {
		return started.Error
	}
	transaction := started.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	marker := dbutil.ExecTx(transaction, ctx, "INSERT INTO game_legacy_migration(id) VALUES(1) ON CONFLICT DO NOTHING", nil)
	if marker.Error != nil {
		return marker.Error
	}
	affected := dbutil.RowsAffected(marker.Value)
	if affected.Error != nil {
		return affected.Error
	}
	if affected.Value == 1 {
		copied := dbutil.ExecTx(transaction, ctx, "INSERT INTO game_legacy_snapshots(account_id,ciphertext,server_version) SELECT user_id_hash,ciphertext,server_version FROM server_encrypted_records WHERE collection='private.entity.v1.game-progress' AND id='fd65a3d7ac3d5ceb2d4d96cc5224a740' AND key_id='entity-v1' AND deleted_at=0 AND ciphertext<>'' ON CONFLICT DO NOTHING", nil)
		if copied.Error != nil {
			return copied.Error
		}
	}
	return transaction.Commit()
}

func rewardMigrationRead(database *sql.DB, ctx context.Context, account string) MigrationSnapshot {
	result := MigrationSnapshot{Status: "missing"}
	var migrated int32 = 0
	arguments := [1]any{account}
	counts := [1]any{&migrated}
	if database.QueryRowContext(ctx, "SELECT COUNT(*) FROM game_legacy_progress WHERE account_id=?1", arguments[:1:1]...).Scan(counts[:1:1]...) != nil {
		result.Status = "failed"
		return result
	}
	if migrated != 0 {
		result.Status = "done"
		return result
	}
	destinations := [1]any{&result.Ciphertext}
	err := database.QueryRowContext(ctx, "SELECT ciphertext FROM game_legacy_snapshots WHERE account_id=?1", arguments[:1:1]...).Scan(destinations[:1:1]...)
	if err == sql.ErrNoRows {
		return result
	}
	if err != nil {
		result.Status = "failed"
		return result
	}
	var envelope MigrationEnvelope
	if rewardMigrationReadEnvelope(account, result.Ciphertext, &envelope) != nil {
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

func rewardMigrationMigrate(database *sql.DB, ctx context.Context, account string, command MigrationCommand) error {
	snapshot := rewardMigrationRead(database, ctx, account)
	if snapshot.Status == "done" {
		return nil
	}
	if snapshot.Status != "available" || command.Snapshot != snapshot.Snapshot || len(command.Key) != 64 {
		return errors.New("no matching pre-upgrade progress snapshot")
	}
	var envelope MigrationEnvelope
	if rewardMigrationReadEnvelope(account, snapshot.Ciphertext, &envelope) != nil {
		return errors.New("invalid frozen progress")
	}
	key := rewardMigrationDecodeHex(command.Key)
	if key.Error != nil || len(key.Value) != 32 {
		rewardMigrationWipe(key.Value)
		return errors.New("invalid snapshot opening key")
	}
	nonce := rewardMigrationDecode64(rewardMigrationRawURL(),
		envelope.Nonce)
	sealed := rewardMigrationDecode64(rewardMigrationRawURL(),
		envelope.Ciphertext)
	aad := wire.MarshalJSON(envelope.Aad)
	if nonce.Error != nil || len(nonce.Value) != 24 || sealed.Error != nil || len(sealed.Value) < 17 || len(sealed.Value) > 146448 || aad.Error != nil {
		rewardMigrationWipe(key.Value)
		return errors.New("invalid frozen progress envelope")
	}
	var shortNonce [12]uint8
	for index := range int32(8) {
		shortNonce[(4 + index)] = nonce.Value[(16 + index)]
	}
	aead := rewardMigrationNewCipher(key.Value)
	rewardMigrationWipe(key.Value)
	if aead.Error != nil {
		return aead.Error
	}
	var empty [0]uint8
	_ = empty
	var additionalData []byte
	opened := rewardMigrationOpenCipher(aead.Value, additionalData[:], shortNonce[:12:12], sealed.Value, aad.Value)
	if opened.Error != nil {
		return errors.New("snapshot proof did not authenticate")
	}
	var progress MigrationProgress
	err := json.Unmarshal(opened.Value, &progress)
	for index := range int64(len(opened.Value)) {
		opened.Value[index] = 0
	}
	if err != nil || progress.Game != "shovey.classic" || progress.Unlocked < 1 || progress.Unlocked > 4096 || len(progress.Completed) > 4096 {
		return errors.New("invalid legacy game progress")
	}
	for _, mark := range progress.Completed {
		if mark != 48 && mark != 49 {
			return errors.New("invalid legacy completion marks")
		}
	}
	values := [5]any{account, progress.Unlocked, progress.Completed, snapshot.Snapshot, time.Now().Unix()}
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer dbutil.IgnoreCleanupError(tx.Rollback)
	saved := dbutil.ExecTx(tx, ctx, "INSERT INTO game_legacy_progress(account_id,unlocked,completed,snapshot,migrated_at) VALUES(?1,?2,?3,?4,?5) ON CONFLICT DO NOTHING", values[:5:5])
	if saved.Error != nil {
		return saved.Error
	}
	return tx.Commit()
}

func rewardMigrationHandle(accounts Accounts, writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(accounts.Database, request, accounts.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, accounts.Counters, user.Authentication)
		return
	}
	writer.Header().Set("Cache-Control", "private, no-store")
	if request.Method == "GET" {
		snapshot := rewardMigrationRead(accounts.Database, request.Context(), user.Value)
		if snapshot.Status == "failed" {
			transport.WriteError(writer, 503, "legacy progress unavailable")
		} else {
			transport.WriteJSON(writer, 200, snapshot)
		}
		return
	}
	read := transport.ReadJSON(writer, request, 1024)
	var command MigrationCommand
	if read.Error != nil || (wire.DecodeStrictJSON(read.Value, &command) != nil) {
		transport.WriteError(writer, 400, "invalid progress migration")
		return
	}
	if rewardMigrationMigrate(accounts.Database, request.Context(), user.Value, command) != nil {
		transport.WriteError(writer, 403, "legacy progress proof refused")
		return
	}
	transport.WriteJSON(writer, 200, MigrationSnapshot{Status: "done"})
}
