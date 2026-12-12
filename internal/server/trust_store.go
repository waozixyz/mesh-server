package server

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"mesh/internal/date"
	"mesh/internal/dbutil"
	"mesh/internal/protocol"
	"mesh/internal/signing"
	"mesh/internal/wire"
)

type TrustedNodePeer struct {
	NodeID      string                  `json:"node_id"`
	PublicKey   string                  `json:"public_key"`
	DisplayName string                  `json:"display_name"`
	Addresses   []string                `json:"addresses"`
	SpaceID     string                  `json:"space_id,omitempty"`
	Policy      protocol.NodeSyncPolicy `json:"policy"`
	TrustedAt   string                  `json:"trusted_at"`
}

type PolicyResult struct {
	Value protocol.NodeSyncPolicy
	Found bool
	Error error
}

type PeersResult struct {
	Value []TrustedNodePeer
	Error error
}

type TrustSpaceResult struct {
	Value string
	Error error
}

type trustStoreClaimResult struct {
	Value NameClaim
	Found bool
	Error error
}

type MeshNamesResult struct {
	Spaces []MeshTrustSpace
	Names  []NameClaim
	Error  error
}

type ImportNamesResult struct {
	Value int
	Error error
}

type trustStoreTransactionResult struct {
	Value *sql.Tx
	Error error
}

type trustStoreExecResult struct {
	Value sql.Result
	Error error
}

type QueriedRows struct {
	Value *sql.Rows
	Error error
}

type DecodedKey struct {
	Value []byte
	Error error
}

func trustStoreBegin(database *sql.DB, ctx context.Context, options *sql.TxOptions) trustStoreTransactionResult {
	var result trustStoreTransactionResult
	result.Value, result.Error = database.BeginTx(ctx, options)
	return result
}

func trustStoreDatabaseExec(database *sql.DB, ctx context.Context, query string) trustStoreExecResult {
	var result trustStoreExecResult
	result.Value, result.Error = database.ExecContext(ctx, query)
	return result
}

func trustStoreDatabaseRows(database *sql.DB, ctx context.Context, query string) QueriedRows {
	var result QueriedRows
	result.Value, result.Error = database.QueryContext(ctx, query)
	return result
}

func trustStoreDatabaseRowsOne(database *sql.DB, ctx context.Context, query string, key string) QueriedRows {
	var result QueriedRows
	result.Value, result.Error = database.QueryContext(ctx, query, key)
	return result
}

func trustStoreTransactionExecTwo(transaction *sql.Tx, ctx context.Context, query string, first string, second string) trustStoreExecResult {
	var result trustStoreExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, first, second)
	return result
}

func trustStoreUpsertPeer(transaction *sql.Tx, ctx context.Context, query string, nodeID string, key []byte, name string, addresses string, spaceID string, policy string, trusted string) trustStoreExecResult {
	var result trustStoreExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, nodeID, key, name, addresses, spaceID, policy, trusted)
	return result
}

func trustStoreIssueInvite(database *sql.DB, ctx context.Context, query string, inviteID string, signature string, expiry int64, created string) trustStoreExecResult {
	var result trustStoreExecResult
	result.Value, result.Error = database.ExecContext(ctx, query, inviteID, signature, expiry, created)
	return result
}

func trustStoreCreateSpace(database *sql.DB, ctx context.Context, query string, spaceID string, name string, publicKey []byte, privateKey []byte, created string) trustStoreExecResult {
	var result trustStoreExecResult
	result.Value, result.Error = database.ExecContext(ctx, query, spaceID, name, publicKey, privateKey, created)
	return result
}

func trustStoreImportSpace(transaction *sql.Tx, ctx context.Context, query string, spaceID string, name string, key []byte, created string) trustStoreExecResult {
	var result trustStoreExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, spaceID, name, key, created)
	return result
}

func trustStoreImportClaim(transaction *sql.Tx, ctx context.Context, query string, spaceID string, name string, nodeID string, sequence int64, expiry int64, services string, signature string, updated string) trustStoreExecResult {
	var result trustStoreExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, spaceID, name, nodeID, sequence, expiry, services, signature, updated)
	return result
}

func trustStoreDecodeHex(value string) DecodedKey {
	var result DecodedKey
	result.Value, result.Error = hex.DecodeString(value)
	return result
}

var ExistingAuthorityQuery = "\nSELECT authority_public_key FROM trust_spaces\nWHERE space_id=?1\n"
var ClaimAuthorityQuery = "\nSELECT authority_public_key FROM trust_spaces\nWHERE space_id=?1\n"
var ImportClaimSQL = `
INSERT INTO name_claims(
    space_id,name,node_id,sequence,expires_at,services_json,signature,updated_at
) VALUES(?1,?2,?3,?4,?5,?6,?7,?8)
ON CONFLICT(space_id,name) DO UPDATE SET
    node_id=excluded.node_id,
    sequence=excluded.sequence,
    expires_at=excluded.expires_at,
    services_json=excluded.services_json,
    signature=excluded.signature,
    updated_at=excluded.updated_at
`

func trustStoreUpsertTrustedPeer(ctx context.Context, transaction *sql.Tx, invite PairingInvite, publicKey ed25519.PublicKey) error {
	addresses := wire.MarshalJSON(invite.Addresses)
	if addresses.Error != nil {
		return addresses.Error
	}
	policyJSON := wire.MarshalJSON(invite.Policy)
	if policyJSON.Error != nil {
		return policyJSON.Error
	}
	written := trustStoreUpsertPeer(transaction, ctx, `
INSERT INTO trusted_node_peers(
    node_id,public_key,display_name,addresses_json,space_id,policy_json,trusted_at
) VALUES(?1,?2,?3,?4,?5,?6,?7)
ON CONFLICT(node_id) DO UPDATE SET
    public_key=excluded.public_key,
    display_name=excluded.display_name,
    addresses_json=excluded.addresses_json,
    space_id=excluded.space_id,
    policy_json=excluded.policy_json,
    trusted_at=excluded.trusted_at,
    revoked_at=''
`, invite.NodeID, []byte(publicKey), invite.DisplayName, string(addresses.Value), invite.SpaceID, string(policyJSON.Value), date.CanonicalNow())
	return written.Error
}

func trustStoreImportTrustSpace(ctx context.Context, transaction *sql.Tx, space MeshTrustSpace, publicKey ed25519.PublicKey) error {
	var existing []byte
	row := transaction.QueryRowContext(ctx, "\nSELECT authority_public_key FROM trust_spaces\nWHERE space_id=?1\n", space.SpaceID)
	err := row.Scan(&existing)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && !ed25519.PublicKey(existing).Equal(publicKey) {
		return errors.New("trust-space authority fork detected")
	}
	written := trustStoreImportSpace(transaction, ctx, `
INSERT OR IGNORE INTO trust_spaces(
    space_id,display_name,authority_public_key,authority_private_key,created_at
) VALUES(?1,?2,?3,'',?4)
`, space.SpaceID, space.DisplayName, []byte(publicKey), date.CanonicalNow())
	return written.Error
}

func trustStoreImportNameClaim(ctx context.Context, transaction *sql.Tx, claim NameClaim) ImportNamesResult {
	var result ImportNamesResult
	if claim.Version != 1 || !wire.ValidUserID(claim.SpaceID) || !wire.ValidUserID(claim.NodeID) || !nodeIdentityValidName(claim.Name) || claim.Sequence <= 0 {
		result.Error = errors.New("invalid mesh name claim")
		return result
	}
	result.Error = trustStoreValidateServices(claim.Services)
	if result.Error != nil {
		return result
	}
	var publicKey []byte
	row := transaction.QueryRowContext(ctx, "\nSELECT authority_public_key FROM trust_spaces\nWHERE space_id=?1\n", claim.SpaceID)
	if row.Scan(&publicKey) != nil {
		result.Error = errors.New("mesh name claim has no trusted authority")
		return result
	}
	signature := wire.DecodeBase64(claim.Signature, true, false)
	sigBytes := []byte(signature.Value)
	if signature.Error != "" || !ed25519.Verify(ed25519.PublicKey(publicKey),
		nodeIdentityNameClaimMessage(claim), sigBytes) && (time.Now().Unix() > 1826928000 || !ed25519.Verify(ed25519.PublicKey(publicKey),
		nodeIdentityNameClaimMessageWithDomain("daochi-name-claim-v1", claim), sigBytes)) {
		result.Error = errors.New("invalid mesh name claim signature")
		return result
	}
	var currentSequence int64 = 0
	currentSignature := ""
	current := transaction.QueryRowContext(ctx, "\nSELECT sequence,signature FROM name_claims\nWHERE space_id=?1 AND name=?2\n", claim.SpaceID, claim.Name)
	err := current.Scan(&currentSequence, &currentSignature)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		result.Error = err
		return result
	}
	if err == nil {
		if currentSequence > claim.Sequence {
			return result
		}
		if currentSequence == claim.Sequence {
			if currentSignature != claim.Signature {
				result.Error = errors.New("namespace history fork detected")
			}
			return result
		}
	}
	services := wire.MarshalJSON(claim.Services)
	if services.Error != nil {
		result.Error = services.Error
		return result
	}
	written := trustStoreImportClaim(transaction, ctx, `
INSERT INTO name_claims(
    space_id,name,node_id,sequence,expires_at,services_json,signature,updated_at
) VALUES(?1,?2,?3,?4,?5,?6,?7,?8)
ON CONFLICT(space_id,name) DO UPDATE SET
    node_id=excluded.node_id,
    sequence=excluded.sequence,
    expires_at=excluded.expires_at,
    services_json=excluded.services_json,
    signature=excluded.signature,
    updated_at=excluded.updated_at
`, claim.SpaceID, claim.Name, claim.NodeID, int64(claim.Sequence), int64(claim.ExpiresAt), string(services.Value), claim.Signature, date.CanonicalNow())
	result.Error = written.Error
	if written.Error == nil {
		result.Value = 1
	}
	return result
}

func trustStoreEnsureSchema(database *sql.DB, ctx context.Context) error {
	result := trustStoreDatabaseExec(database, ctx, `
CREATE TABLE IF NOT EXISTS trusted_node_peers (
    node_id TEXT PRIMARY KEY,
    public_key BLOB NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    addresses_json TEXT NOT NULL DEFAULT '[]',
    space_id TEXT NOT NULL DEFAULT '',
    policy_json TEXT NOT NULL DEFAULT '{}',
    trusted_at TEXT NOT NULL,
    revoked_at TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS consumed_pairing_invites (
    invite_id TEXT PRIMARY KEY,
    consumed_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS issued_pairing_invites (
    invite_id TEXT PRIMARY KEY,
    signature TEXT NOT NULL,
    expires_at INTEGER NOT NULL,
    completed_node_id TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS node_request_nonces (
    node_id TEXT NOT NULL,
    nonce TEXT NOT NULL,
    expires_at INTEGER NOT NULL,
    PRIMARY KEY(node_id, nonce)
);
CREATE TABLE IF NOT EXISTS trust_spaces (
    space_id TEXT PRIMARY KEY,
    display_name TEXT NOT NULL,
    authority_public_key BLOB NOT NULL,
    authority_private_key BLOB NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS name_claims (
    space_id TEXT NOT NULL,
    name TEXT NOT NULL,
    node_id TEXT NOT NULL,
    sequence INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    services_json TEXT NOT NULL DEFAULT '[]',
    signature TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY(space_id, name)
);
CREATE INDEX IF NOT EXISTS node_request_nonces_expiry
    ON node_request_nonces(expires_at);
`)
	return result.Error
}

func trustStoreTrustPeer(database *sql.DB, ctx context.Context, invite PairingInvite, publicKey ed25519.PublicKey) error {
	begun := trustStoreBegin(database, ctx, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	var consumed = 0
	row := transaction.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM consumed_pairing_invites WHERE invite_id=?1)", invite.InviteID)
	err := row.Scan(&consumed)
	if err != nil {
		return err
	}
	if consumed != 0 {
		return errors.New("pairing invite already consumed")
	}
	inserted := trustStoreTransactionExecTwo(transaction, ctx, "INSERT INTO consumed_pairing_invites(invite_id,consumed_at) VALUES(?1,?2)", invite.InviteID, date.CanonicalNow())
	if inserted.Error != nil {
		return inserted.Error
	}
	err = trustStoreUpsertTrustedPeer(ctx, transaction, invite, publicKey)
	if err != nil {
		return err
	}
	return transaction.Commit()
}

func trustStoreRecordIssuedPairingInvite(database *sql.DB, ctx context.Context, invite PairingInvite) error {
	written := trustStoreIssueInvite(database, ctx, "\nINSERT INTO issued_pairing_invites(invite_id,signature,expires_at,created_at)\nVALUES(?1,?2,?3,?4)\n", invite.InviteID, invite.Signature, int64(invite.ExpiresAt), date.CanonicalNow())
	return written.Error
}

type pairingConflict string

func (conflict pairingConflict) Error() string {
	return string(conflict)
}

func trustStoreCompleteIssuedPairing(database *sql.DB, ctx context.Context, invite PairingInvite, acceptance PairingAcceptance, publicKey ed25519.PublicKey) error {
	begun := trustStoreBegin(database, ctx, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	storedSignature := ""
	var expiresAt int64 = 0
	completedNodeID := ""
	row := transaction.QueryRowContext(ctx, "\nSELECT signature,expires_at,completed_node_id\nFROM issued_pairing_invites\nWHERE invite_id=?1\n", invite.InviteID)
	err := row.Scan(&storedSignature, &expiresAt, &completedNodeID)
	if errors.Is(err, sql.ErrNoRows) {
		return pairingConflict("pairing invite was not issued by this node")
	}
	if err != nil {
		return err
	}
	if storedSignature != invite.Signature || expiresAt != invite.ExpiresAt {
		return pairingConflict("pairing invite does not match the issued invite")
	}
	if expiresAt <=
		time.Now().Unix() {
		return pairingConflict("pairing invite expired")
	}
	if completedNodeID != "" {
		if completedNodeID == acceptance.NodeID {
			return transaction.Commit()
		}
		return pairingConflict("pairing invite already completed by another node")
	}
	written := trustStoreTransactionExecTwo(transaction, ctx, "\nUPDATE issued_pairing_invites\nSET completed_node_id=?1\nWHERE invite_id=?2 AND completed_node_id=''\n", acceptance.NodeID, invite.InviteID)
	if written.Error != nil {
		return written.Error
	}
	updated := dbutil.RowsAffected(written.Value)
	if updated.Error != nil {
		return updated.Error
	}
	if updated.Value != 1 {
		return pairingConflict("pairing invite was completed concurrently")
	}
	var peer PairingInvite
	peer.NodeID = acceptance.NodeID
	peer.PublicKey = acceptance.PublicKey
	peer.DisplayName = acceptance.DisplayName
	peer.Addresses = acceptance.Addresses
	peer.SpaceID = invite.SpaceID
	peer.Policy = meshPolicyInverse(invite.Policy)
	err = trustStoreUpsertTrustedPeer(ctx, transaction, peer, publicKey)
	if err != nil {
		return err
	}
	return transaction.Commit()
}

func trustStoreTrustedPeerPolicy(database *sql.DB, ctx context.Context, nodeID string) PolicyResult {
	var result PolicyResult
	policyJSON := ""
	row := database.QueryRowContext(ctx, "SELECT policy_json FROM trusted_node_peers WHERE node_id=?1 AND revoked_at=''", nodeID)
	err := row.Scan(&policyJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return result
	}
	if err != nil {
		result.Error = err
		return result
	}
	var value protocol.NodeSyncPolicy
	result.Error = json.Unmarshal([]byte(policyJSON), &value)
	if result.Error != nil {
		return result
	}
	result.Value = value
	result.Found = true
	return result
}

func trustStoreListTrustedPeers(database *sql.DB, ctx context.Context) PeersResult {
	var result PeersResult
	queried := trustStoreDatabaseRows(database, ctx, `SELECT node_id,public_key,display_name,addresses_json,space_id,policy_json,trusted_at
FROM trusted_node_peers
WHERE revoked_at=''
ORDER BY display_name,node_id
`)
	if queried.Error != nil {
		result.Error = queried.Error
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	peers := make([]TrustedNodePeer, 0)
	for rows.Next() {
		var peer TrustedNodePeer
		var publicKey []byte
		addressesJSON := ""
		policyJSON := ""
		result.Error = rows.Scan(&peer.NodeID, &publicKey, &peer.DisplayName, &addressesJSON, &peer.SpaceID, &policyJSON, &peer.TrustedAt)
		if result.Error != nil {
			return result
		}
		peer.PublicKey = hex.EncodeToString(publicKey)
		result.Error = json.Unmarshal([]byte(addressesJSON), &peer.Addresses)
		if result.Error != nil {
			return result
		}
		result.Error = json.Unmarshal([]byte(policyJSON), &peer.Policy)
		if result.Error != nil {
			return result
		}
		peers = append(peers, peer)
	}
	result.Value = peers
	result.Error = rows.Err()
	return result
}

func trustStoreCreateTrustSpace(database *sql.DB, ctx context.Context, displayName string) TrustSpaceResult {
	var result TrustSpaceResult
	generated := signing.Ed25519GenerateKey()
	if generated.Error != nil {
		result.Error = generated.Error
		return result
	}
	result.Value = signing.SHA256Hex([]byte(generated.PublicKey))
	written := trustStoreCreateSpace(database, ctx, `
INSERT INTO trust_spaces(
    space_id,display_name,authority_public_key,authority_private_key,created_at
) VALUES(?1,?2,?3,?4,?5)
`, result.Value, displayName, []byte(generated.PublicKey), []byte(generated.PrivateKey), date.CanonicalNow())
	result.Error = written.Error
	return result
}

func trustStoreSignAndStoreNameClaim(database *sql.DB, ctx context.Context, claim NameClaim) trustStoreClaimResult {
	// Read the previous sequence and publish the signed replacement in one transaction.
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return trustStoreClaimResult{Value: claim, Error: err}
	}
	defer dbutil.IgnoreCleanupError(tx.Rollback)
	var privateKey []byte
	if err := tx.QueryRowContext(ctx, `
SELECT authority_private_key FROM trust_spaces
WHERE space_id=?1`, claim.SpaceID).Scan(&privateKey); err != nil {
		return trustStoreClaimResult{Value: claim, Error: err}
	}
	if len(privateKey) != ed25519.PrivateKeySize {
		return trustStoreClaimResult{Value: claim, Error: errors.New("namespace authority is not available on this node")}
	}
	var currentSequence int64
	err = tx.QueryRowContext(ctx, `
SELECT sequence FROM name_claims
WHERE space_id=?1 AND name=?2`, claim.SpaceID, claim.Name).Scan(&currentSequence)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return trustStoreClaimResult{Value: claim, Error: err}
	}
	claim.Version = 1
	claim.Sequence = currentSequence + 1
	services, err := json.Marshal(claim.Services)
	if err != nil {
		return trustStoreClaimResult{Value: claim, Error: err}
	}
	claim.Signature = base64.RawURLEncoding.EncodeToString(
		ed25519.Sign(ed25519.PrivateKey(privateKey), nodeIdentityNameClaimMessage(claim)))
	_, err = tx.ExecContext(ctx, `
INSERT INTO name_claims(
    space_id,name,node_id,sequence,expires_at,services_json,signature,updated_at
) VALUES(?1,?2,?3,?4,?5,?6,?7,?8)
ON CONFLICT(space_id,name) DO UPDATE SET
    node_id=excluded.node_id,
    sequence=excluded.sequence,
    expires_at=excluded.expires_at,
    services_json=excluded.services_json,
    signature=excluded.signature,
    updated_at=excluded.updated_at`, claim.SpaceID, claim.Name, claim.NodeID,
		claim.Sequence, claim.ExpiresAt, string(services), claim.Signature, date.CanonicalNow())
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		err = errors.New("name claim could not be stored")
	}
	return trustStoreClaimResult{Value: claim, Error: err}
}

func trustStoreResolveNameClaim(database *sql.DB, ctx context.Context, spaceID string, name string) trustStoreClaimResult {
	var result trustStoreClaimResult
	servicesJSON := ""
	row := database.QueryRowContext(ctx, `
SELECT space_id,name,node_id,sequence,expires_at,services_json,signature
FROM name_claims
WHERE space_id=?1 AND name=?2
`, spaceID, name)
	err := row.Scan(&result.Value.SpaceID, &result.Value.Name, &result.Value.NodeID, &result.Value.Sequence, &result.Value.ExpiresAt, &servicesJSON, &result.Value.Signature)
	if errors.Is(err, sql.ErrNoRows) {
		return result
	}
	if err != nil {
		result.Error = err
		return result
	}
	result.Value.Version = 1
	result.Error = json.Unmarshal([]byte(servicesJSON), &result.Value.Services)
	if result.Error != nil {
		return result
	}
	if result.Value.ExpiresAt <=
		time.Now().Unix() {
		return result
	}
	var publicKey []byte
	authority := database.QueryRowContext(ctx, "\nSELECT authority_public_key FROM trust_spaces\nWHERE space_id=?1\n", spaceID)
	result.Error = authority.Scan(&publicKey)
	if result.Error != nil {
		return result
	}
	signature := wire.DecodeBase64(result.Value.Signature, true, false)
	sigBytes := []byte(signature.Value)
	if signature.Error != "" || !ed25519.Verify(ed25519.PublicKey(publicKey),
		nodeIdentityNameClaimMessage(result.Value), sigBytes) && (time.Now().Unix() > 1826928000 || !ed25519.Verify(ed25519.PublicKey(publicKey),
		nodeIdentityNameClaimMessageWithDomain("daochi-name-claim-v1", result.Value), sigBytes)) {
		result.Error = errors.New("invalid stored name claim signature")
		return result
	}
	result.Found = true
	return result
}

func trustStoreExportMeshNames(database *sql.DB, ctx context.Context, meshPolicy protocol.NodeSyncPolicy) MeshNamesResult {
	var result MeshNamesResult
	if !meshPolicyIncludesData(&meshPolicy, "names") || len(meshPolicy.Spaces) == 0 {
		return result
	}
	spaces := make([]MeshTrustSpace, 0, len(meshPolicy.Spaces))
	names := make([]NameClaim, 0)
	for _, spaceID := range meshPolicy.Spaces {
		var space MeshTrustSpace
		var publicKey []byte
		row := database.QueryRowContext(ctx, "\nSELECT space_id,display_name,authority_public_key\nFROM trust_spaces\nWHERE space_id=?1\n", spaceID)
		err := row.Scan(&space.SpaceID, &space.DisplayName, &publicKey)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			result.Error = err
			return result
		}
		space.AuthorityPublicKey = hex.EncodeToString(publicKey)
		spaces = append(spaces, space)
		queried := trustStoreDatabaseRowsOne(database, ctx, `
SELECT space_id,name,node_id,sequence,expires_at,services_json,signature
FROM name_claims
WHERE space_id=?1
ORDER BY name
`, spaceID)
		if queried.Error != nil {
			result.Error = queried.Error
			return result
		}
		rows := queried.Value
		for rows.Next() {
			var claim NameClaim
			servicesJSON := ""
			result.Error = rows.Scan(&claim.SpaceID, &claim.Name, &claim.NodeID, &claim.Sequence, &claim.ExpiresAt, &servicesJSON, &claim.Signature)
			if result.Error != nil {
				_ = rows.Close()
				return result
			}
			claim.Version = 1
			result.Error = json.Unmarshal([]byte(servicesJSON), &claim.Services)
			if result.Error != nil {
				_ = rows.Close()
				return result
			}
			names = append(names, claim)
		}
		result.Error = rows.Close()
		if result.Error != nil {
			return result
		}
	}
	result.Spaces = spaces
	result.Names = names
	return result
}

func trustStoreImportMeshNames(database *sql.DB, ctx context.Context, meshPolicy protocol.NodeSyncPolicy, spaces []MeshTrustSpace, claims []NameClaim) ImportNamesResult {
	var result ImportNamesResult
	if !meshPolicyIncludesData(&meshPolicy, "names") {
		return result
	}
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return ImportNamesResult{Error: err}
	}
	defer dbutil.IgnoreCleanupError(tx.Rollback)
	result = importMeshNames(tx, ctx, meshPolicy, spaces, claims)
	if result.Error == nil {
		result.Error = tx.Commit()
	}
	return result
}

func importMeshNames(transaction *sql.Tx, ctx context.Context, meshPolicy protocol.NodeSyncPolicy, spaces []MeshTrustSpace, claims []NameClaim) ImportNamesResult {
	var result ImportNamesResult
	allowedSpaces := make(map[string]bool, len(meshPolicy.Spaces))
	for _, spaceID := range meshPolicy.Spaces {
		allowedSpaces[spaceID] = true
	}
	for _, space := range spaces {
		if !allowedSpaces[space.SpaceID] {
			continue
		}
		publicKey := trustStoreValidateMeshTrustSpace(space)
		if publicKey.Error != nil {
			result.Error = publicKey.Error
			return result
		}
		result.Error = trustStoreImportTrustSpace(ctx, transaction, space, publicKey.Value)
		if result.Error != nil {
			return result
		}
	}
	for _, claim := range claims {
		if !allowedSpaces[claim.SpaceID] {
			continue
		}
		applied := trustStoreImportNameClaim(ctx, transaction, claim)
		if applied.Error != nil {
			result.Error = applied.Error
			return result
		}
		result.Value += applied.Value
	}
	return result
}

func trustStoreValidateMeshTrustSpace(space MeshTrustSpace) PublicKeyResult {
	var result PublicKeyResult
	decoded := trustStoreDecodeHex(space.AuthorityPublicKey)
	if decoded.Error != nil || len(decoded.Value) != 32 {
		result.Error = errors.New("invalid mesh trust-space public key")
		return result
	}
	publicKey := decoded.Value
	if signing.SHA256Hex(publicKey) != space.SpaceID {
		result.Error = errors.New("mesh trust-space ID does not match authority key")
		return result
	}
	result.Value = ed25519.PublicKey(publicKey)
	return result
}

func trustStoreValidateServices(services []ServiceRecord) error {
	for _, service := range services {
		if !nodeIdentityValidName(nodeIdentityNormalizeName(service.Service)) {
			return errors.New("invalid service name")
		}
		if nodeIdentityValidateAddresses(service.Endpoints) != nil {
			return errors.New("invalid service endpoint")
		}
	}
	return nil
}
