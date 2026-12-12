package main

import (
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
)

type TrustedNodePeer struct {
	NodeID      string         `json:"node_id"`
	PublicKey   string         `json:"public_key"`
	DisplayName string         `json:"display_name"`
	Addresses   []string       `json:"addresses"`
	SpaceID     string         `json:"space_id,omitempty"`
	Policy      NodeSyncPolicy `json:"policy"`
	TrustedAt   string         `json:"trusted_at"`
}

type PolicyResult struct {
	Value NodeSyncPolicy
	Found bool
	Error Error
}

type PeersResult struct {
	Value []TrustedNodePeer
	Error Error
}

type TrustSpaceResult struct {
	Value string
	Error Error
}

type trustStoreClaimResult struct {
	Value NameClaim
	Found bool
	Error Error
}

type MeshNamesResult struct {
	Spaces []MeshTrustSpace
	Names  []NameClaim
	Error  Error
}

type ImportNamesResult struct {
	Value int
	Error Error
}

type trustStoreTransactionResult struct {
	Value *SQLTransaction
	Error Error
}

type trustStoreExecResult struct {
	Value Result
	Error Error
}

type QueriedRows struct {
	Value *Rows
	Error Error
}

type DecodedKey struct {
	Value []byte
	Error Error
}

func trustStoreBegin(Database *Database, Context Context, Options *TransactionOptions) trustStoreTransactionResult {
	var result trustStoreTransactionResult
	result.Value, result.Error = Database.BeginTx(Context, Options)
	return result
}

func trustStoreDatabaseExec(Database *Database, Context Context, Query string) trustStoreExecResult {
	var result trustStoreExecResult
	result.Value, result.Error = Database.ExecContext(Context, Query)
	return result
}

func trustStoreDatabaseRows(Database *Database, Context Context, Query string) QueriedRows {
	var result QueriedRows
	result.Value, result.Error = Database.QueryContext(Context, Query)
	return result
}

func trustStoreDatabaseRowsOne(Database *Database, Context Context, Query string, Key string) QueriedRows {
	var result QueriedRows
	result.Value, result.Error = Database.QueryContext(Context, Query, Key)
	return result
}

func trustStoreTransactionExecTwo(Transaction *SQLTransaction, Context Context, Query string, First string, Second string) trustStoreExecResult {
	var result trustStoreExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, First, Second)
	return result
}

func trustStoreUpsertPeer(Transaction *SQLTransaction, Context Context, Query string, NodeID string, Key []byte, Name string, Addresses string, SpaceID string, Policy string, Trusted string) trustStoreExecResult {
	var result trustStoreExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, NodeID, Key, Name, Addresses, SpaceID, Policy, Trusted)
	return result
}

func trustStoreIssueInvite(Database *Database, Context Context, Query string, InviteID string, Signature string, Expiry int64, Created string) trustStoreExecResult {
	var result trustStoreExecResult
	result.Value, result.Error = Database.ExecContext(Context, Query, InviteID, Signature, Expiry, Created)
	return result
}

func trustStoreCreateSpace(Database *Database, Context Context, Query string, SpaceID string, Name string, PublicKey []byte, PrivateKey []byte, Created string) trustStoreExecResult {
	var result trustStoreExecResult
	result.Value, result.Error = Database.ExecContext(Context, Query, SpaceID, Name, PublicKey, PrivateKey, Created)
	return result
}

func trustStoreImportSpace(Transaction *SQLTransaction, Context Context, Query string, SpaceID string, Name string, Key []byte, Created string) trustStoreExecResult {
	var result trustStoreExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, SpaceID, Name, Key, Created)
	return result
}

func trustStoreImportClaim(Transaction *SQLTransaction, Context Context, Query string, SpaceID string, Name string, NodeID string, Sequence int64, Expiry int64, Services string, Signature string, Updated string) trustStoreExecResult {
	var result trustStoreExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, SpaceID, Name, NodeID, Sequence, Expiry, Services, Signature, Updated)
	return result
}

func trustStoreDecodeHex(Value string) DecodedKey {
	var result DecodedKey
	result.Value, result.Error = hex.DecodeString(Value)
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

func trustStoreUpsertTrustedPeer(context Context, transaction *SQLTransaction, invite PairingInvite, publicKey Ed25519PublicKey) Error {
	addresses := jsonMarshal(invite.Addresses)
	if addresses.Error != nil {
		return addresses.Error
	}
	policyJSON := jsonMarshal(invite.Policy)
	if policyJSON.Error != nil {
		return policyJSON.Error
	}
	written := trustStoreUpsertPeer(transaction, context, `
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
`, invite.NodeID, []byte(publicKey), invite.DisplayName, string(addresses.Value), invite.SpaceID, string(policyJSON.Value), timestampCanonicalNow())
	return written.Error
}

func trustStoreImportTrustSpace(context Context, transaction *SQLTransaction, space MeshTrustSpace, publicKey Ed25519PublicKey) Error {
	var existing []byte
	row := transaction.QueryRowContext(context, "\nSELECT authority_public_key FROM trust_spaces\nWHERE space_id=?1\n", space.SpaceID)
	err := row.Scan(&existing)
	if err != nil && !errorsIs(err, sqlNoRows()) {
		return err
	}
	if err == nil && !ed25519Equal(Ed25519PublicKey(existing), publicKey) {
		return errorsNew("trust-space authority fork detected")
	}
	written := trustStoreImportSpace(transaction, context, `
INSERT OR IGNORE INTO trust_spaces(
    space_id,display_name,authority_public_key,authority_private_key,created_at
) VALUES(?1,?2,?3,'',?4)
`, space.SpaceID, space.DisplayName, []byte(publicKey), timestampCanonicalNow())
	return written.Error
}

func trustStoreImportNameClaim(context Context, transaction *SQLTransaction, claim NameClaim) ImportNamesResult {
	var result ImportNamesResult
	if claim.Version != 1 || !identityValidUserID(claim.SpaceID) || !identityValidUserID(claim.NodeID) || !nodeIdentityValidName(claim.Name) || claim.Sequence <= 0 {
		result.Error = errorsNew("invalid mesh name claim")
		return result
	}
	result.Error = trustStoreValidateServices(claim.Services)
	if result.Error != nil {
		return result
	}
	var publicKey []byte
	row := transaction.QueryRowContext(context, "\nSELECT authority_public_key FROM trust_spaces\nWHERE space_id=?1\n", claim.SpaceID)
	if row.Scan(&publicKey) !=
		nil {
		result.Error = errorsNew("mesh name claim has no trusted authority")
		return result
	}
	signature := codecDecodeBase64(claim.Signature, true, false)
	sigBytes := []byte(signature.Value)
	if signature.Error != "" || !ed25519Verify(Ed25519PublicKey(publicKey),
		nodeIdentityNameClaimMessage(claim), sigBytes) && (timeUnix(timeNow()) > 1826928000 || !ed25519Verify(Ed25519PublicKey(publicKey),
		nodeIdentityNameClaimMessageWithDomain("daochi-name-claim-v1", claim), sigBytes)) {
		result.Error = errorsNew("invalid mesh name claim signature")
		return result
	}
	var currentSequence int64 = 0
	currentSignature := ""
	current := transaction.QueryRowContext(context, "\nSELECT sequence,signature FROM name_claims\nWHERE space_id=?1 AND name=?2\n", claim.SpaceID, claim.Name)
	err := current.Scan(&currentSequence, &currentSignature)
	if err != nil && !errorsIs(err, sqlNoRows()) {
		result.Error = err
		return result
	}
	if err == nil {
		if currentSequence > claim.Sequence {
			return result
		}
		if currentSequence == claim.Sequence {
			if currentSignature != claim.Signature {
				result.Error = errorsNew("namespace history fork detected")
			}
			return result
		}
	}
	services := jsonMarshal(claim.Services)
	if services.Error != nil {
		result.Error = services.Error
		return result
	}
	written := trustStoreImportClaim(transaction, context, `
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
`, claim.SpaceID, claim.Name, claim.NodeID, int64(claim.Sequence), int64(claim.ExpiresAt), string(services.Value), claim.Signature, timestampCanonicalNow())
	result.Error = written.Error
	if written.Error == nil {
		result.Value = 1
	}
	return result
}

func trustStoreEnsureSchema(database *Database, context Context) Error {
	result := trustStoreDatabaseExec(database, context, `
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

func trustStoreTrustPeer(database *Database, context Context, invite PairingInvite, publicKey Ed25519PublicKey) Error {
	begun := trustStoreBegin(database, context, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer ignoreCleanupError(transaction.Rollback)
	var consumed = 0
	row := transaction.QueryRowContext(context, "SELECT EXISTS(SELECT 1 FROM consumed_pairing_invites WHERE invite_id=?1)", invite.InviteID)
	err := row.Scan(&consumed)
	if err != nil {
		return err
	}
	if consumed != 0 {
		return errorsNew("pairing invite already consumed")
	}
	inserted := trustStoreTransactionExecTwo(transaction, context, "INSERT INTO consumed_pairing_invites(invite_id,consumed_at) VALUES(?1,?2)", invite.InviteID, timestampCanonicalNow())
	if inserted.Error != nil {
		return inserted.Error
	}
	err = trustStoreUpsertTrustedPeer(context, transaction, invite, publicKey)
	if err != nil {
		return err
	}
	return sqlCommit(transaction)
}

func trustStoreRecordIssuedPairingInvite(database *Database, context Context, invite PairingInvite) Error {
	written := trustStoreIssueInvite(database, context, "\nINSERT INTO issued_pairing_invites(invite_id,signature,expires_at,created_at)\nVALUES(?1,?2,?3,?4)\n", invite.InviteID, invite.Signature, int64(invite.ExpiresAt), timestampCanonicalNow())
	return written.Error
}

type pairingConflict string

func (conflict pairingConflict) Error() string {
	return string(conflict)
}

func trustStoreCompleteIssuedPairing(database *Database, context Context, invite PairingInvite, acceptance PairingAcceptance, publicKey Ed25519PublicKey) Error {
	begun := trustStoreBegin(database, context, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer ignoreCleanupError(transaction.Rollback)
	storedSignature := ""
	var expiresAt int64 = 0
	completedNodeID := ""
	row := transaction.QueryRowContext(context, "\nSELECT signature,expires_at,completed_node_id\nFROM issued_pairing_invites\nWHERE invite_id=?1\n", invite.InviteID)
	err := row.Scan(&storedSignature, &expiresAt, &completedNodeID)
	if errorsIs(err, sqlNoRows()) {
		return pairingConflict("pairing invite was not issued by this node")
	}
	if err != nil {
		return err
	}
	if storedSignature != invite.Signature || expiresAt != invite.ExpiresAt {
		return pairingConflict("pairing invite does not match the issued invite")
	}
	if expiresAt <=
		timeUnix(timeNow()) {
		return pairingConflict("pairing invite expired")
	}
	if completedNodeID != "" {
		if completedNodeID == acceptance.NodeID {
			return sqlCommit(transaction)
		}
		return pairingConflict("pairing invite already completed by another node")
	}
	written := trustStoreTransactionExecTwo(transaction, context, "\nUPDATE issued_pairing_invites\nSET completed_node_id=?1\nWHERE invite_id=?2 AND completed_node_id=''\n", acceptance.NodeID, invite.InviteID)
	if written.Error != nil {
		return written.Error
	}
	updated := sqlRowsAffected(written.Value)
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
	err = trustStoreUpsertTrustedPeer(context, transaction, peer, publicKey)
	if err != nil {
		return err
	}
	return sqlCommit(transaction)
}

func trustStoreTrustedPeerPolicy(database *Database, context Context, nodeID string) PolicyResult {
	var result PolicyResult
	policyJSON := ""
	row := database.QueryRowContext(context, "SELECT policy_json FROM trusted_node_peers WHERE node_id=?1 AND revoked_at=''", nodeID)
	err := row.Scan(&policyJSON)
	if errorsIs(err, sqlNoRows()) {
		return result
	}
	if err != nil {
		result.Error = err
		return result
	}
	var value NodeSyncPolicy
	result.Error = jsonUnmarshal([]byte(policyJSON), &value)
	if result.Error != nil {
		return result
	}
	result.Value = value
	result.Found = true
	return result
}

func trustStoreListTrustedPeers(database *Database, context Context) PeersResult {
	var result PeersResult
	queried := trustStoreDatabaseRows(database, context, `SELECT node_id,public_key,display_name,addresses_json,space_id,policy_json,trusted_at
FROM trusted_node_peers
WHERE revoked_at=''
ORDER BY display_name,node_id
`)
	if queried.Error != nil {
		result.Error = queried.Error
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	peers := make([]TrustedNodePeer, 0)
	for sqlNext(rows) {
		var peer TrustedNodePeer
		var publicKey []byte
		addressesJSON := ""
		policyJSON := ""
		result.Error = rows.Scan(&peer.NodeID, &publicKey, &peer.DisplayName, &addressesJSON, &peer.SpaceID, &policyJSON, &peer.TrustedAt)
		if result.Error != nil {
			return result
		}
		peer.PublicKey = hex.EncodeToString(publicKey)
		result.Error = jsonUnmarshal([]byte(addressesJSON), &peer.Addresses)
		if result.Error != nil {
			return result
		}
		result.Error = jsonUnmarshal([]byte(policyJSON), &peer.Policy)
		if result.Error != nil {
			return result
		}
		peers = append(peers, peer)
	}
	result.Value = peers
	result.Error = sqlRowsError(rows)
	return result
}

func trustStoreCreateTrustSpace(database *Database, context Context, displayName string) TrustSpaceResult {
	var result TrustSpaceResult
	generated := ed25519GenerateKey()
	if generated.Error != nil {
		result.Error = generated.Error
		return result
	}
	result.Value = signingSHA256Hex([]byte(generated.PublicKey))
	written := trustStoreCreateSpace(database, context, `
INSERT INTO trust_spaces(
    space_id,display_name,authority_public_key,authority_private_key,created_at
) VALUES(?1,?2,?3,?4,?5)
`, result.Value, displayName, []byte(generated.PublicKey), []byte(generated.PrivateKey), timestampCanonicalNow())
	result.Error = written.Error
	return result
}

func trustStoreSignAndStoreNameClaim(database *Database, ctx Context, claim NameClaim) trustStoreClaimResult {
	// Read the previous sequence and publish the signed replacement in one transaction.
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return trustStoreClaimResult{Value: claim, Error: err}
	}
	defer ignoreCleanupError(tx.Rollback)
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
		claim.Sequence, claim.ExpiresAt, string(services), claim.Signature, timestampCanonicalNow())
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		err = errors.New("name claim could not be stored")
	}
	return trustStoreClaimResult{Value: claim, Error: err}
}

func trustStoreResolveNameClaim(database *Database, context Context, spaceID string, name string) trustStoreClaimResult {
	var result trustStoreClaimResult
	servicesJSON := ""
	row := database.QueryRowContext(context, `
SELECT space_id,name,node_id,sequence,expires_at,services_json,signature
FROM name_claims
WHERE space_id=?1 AND name=?2
`, spaceID, name)
	err := row.Scan(&result.Value.SpaceID, &result.Value.Name, &result.Value.NodeID, &result.Value.Sequence, &result.Value.ExpiresAt, &servicesJSON, &result.Value.Signature)
	if errorsIs(err, sqlNoRows()) {
		return result
	}
	if err != nil {
		result.Error = err
		return result
	}
	result.Value.Version = 1
	result.Error = jsonUnmarshal([]byte(servicesJSON), &result.Value.Services)
	if result.Error != nil {
		return result
	}
	if result.Value.ExpiresAt <=
		timeUnix(timeNow()) {
		return result
	}
	var publicKey []byte
	authority := database.QueryRowContext(context, "\nSELECT authority_public_key FROM trust_spaces\nWHERE space_id=?1\n", spaceID)
	result.Error = authority.Scan(&publicKey)
	if result.Error != nil {
		return result
	}
	signature := codecDecodeBase64(result.Value.Signature, true, false)
	sigBytes := []byte(signature.Value)
	if signature.Error != "" || !ed25519Verify(Ed25519PublicKey(publicKey),
		nodeIdentityNameClaimMessage(result.Value), sigBytes) && (timeUnix(timeNow()) > 1826928000 || !ed25519Verify(Ed25519PublicKey(publicKey),
		nodeIdentityNameClaimMessageWithDomain("daochi-name-claim-v1", result.Value), sigBytes)) {
		result.Error = errorsNew("invalid stored name claim signature")
		return result
	}
	result.Found = true
	return result
}

func trustStoreExportMeshNames(database *Database, context Context, meshPolicy NodeSyncPolicy) MeshNamesResult {
	var result MeshNamesResult
	if !meshPolicyIncludesData(&meshPolicy, "names") || len(meshPolicy.Spaces) == 0 {
		return result
	}
	spaces := make([]MeshTrustSpace, 0, len(meshPolicy.Spaces))
	names := make([]NameClaim, 0)
	for _, spaceID := range meshPolicy.Spaces {
		var space MeshTrustSpace
		var publicKey []byte
		row := database.QueryRowContext(context, "\nSELECT space_id,display_name,authority_public_key\nFROM trust_spaces\nWHERE space_id=?1\n", spaceID)
		err := row.Scan(&space.SpaceID, &space.DisplayName, &publicKey)
		if errorsIs(err, sqlNoRows()) {
			continue
		}
		if err != nil {
			result.Error = err
			return result
		}
		space.AuthorityPublicKey = hex.EncodeToString(publicKey)
		spaces = append(spaces, space)
		queried := trustStoreDatabaseRowsOne(database, context, `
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
		for sqlNext(rows) {
			var claim NameClaim
			servicesJSON := ""
			result.Error = rows.Scan(&claim.SpaceID, &claim.Name, &claim.NodeID, &claim.Sequence, &claim.ExpiresAt, &servicesJSON, &claim.Signature)
			if result.Error != nil {
				sqlCloseRows(rows)
				return result
			}
			claim.Version = 1
			result.Error = jsonUnmarshal([]byte(servicesJSON), &claim.Services)
			if result.Error != nil {
				sqlCloseRows(rows)
				return result
			}
			names = append(names, claim)
		}
		result.Error = sqlCloseRows(rows)
		if result.Error != nil {
			return result
		}
	}
	result.Spaces = spaces
	result.Names = names
	return result
}

func trustStoreImportMeshNames(database *Database, context Context, meshPolicy NodeSyncPolicy, spaces []MeshTrustSpace, claims []NameClaim) ImportNamesResult {
	var result ImportNamesResult
	if !meshPolicyIncludesData(&meshPolicy, "names") {
		return result
	}
	tx, err := database.BeginTx(context, nil)
	if err != nil {
		return ImportNamesResult{Error: err}
	}
	defer ignoreCleanupError(tx.Rollback)
	result = importMeshNames(tx, context, meshPolicy, spaces, claims)
	if result.Error == nil {
		result.Error = tx.Commit()
	}
	return result
}

func importMeshNames(transaction *SQLTransaction, context Context, meshPolicy NodeSyncPolicy, spaces []MeshTrustSpace, claims []NameClaim) ImportNamesResult {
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
		result.Error = trustStoreImportTrustSpace(context, transaction, space, publicKey.Value)
		if result.Error != nil {
			return result
		}
	}
	for _, claim := range claims {
		if !allowedSpaces[claim.SpaceID] {
			continue
		}
		applied := trustStoreImportNameClaim(context, transaction, claim)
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
		result.Error = errorsNew("invalid mesh trust-space public key")
		return result
	}
	publicKey := decoded.Value
	if signingSHA256Hex(publicKey) != space.SpaceID {
		result.Error = errorsNew("mesh trust-space ID does not match authority key")
		return result
	}
	result.Value = Ed25519PublicKey(publicKey)
	return result
}

func trustStoreValidateServices(services []ServiceRecord) Error {
	for _, service := range services {
		if !nodeIdentityValidName(nodeIdentityNormalizeName(service.Service)) {
			return errorsNew("invalid service name")
		}
		if nodeIdentityValidateAddresses(service.Endpoints) !=
			nil {
			return errorsNew("invalid service endpoint")
		}
	}
	return nil
}
