package schema

var ListPeersQuery = `SELECT node_id,public_key,display_name,addresses_json,space_id,policy_json,trusted_at
FROM trusted_node_peers
WHERE revoked_at=''
ORDER BY display_name,node_id
`
var PeerKeyQuery = "SELECT public_key FROM trusted_node_peers WHERE node_id=?1 AND revoked_at=''"
var PeerPolicyQuery = "SELECT policy_json FROM trusted_node_peers WHERE node_id=?1 AND revoked_at=''"
var ExpireNoncesSQL = "DELETE FROM node_request_nonces WHERE expires_at<?1"
var InsertNonceSQL = `INSERT INTO node_request_nonces(node_id,nonce,expires_at) VALUES(?1,?2,?3)
ON CONFLICT(node_id,nonce) DO NOTHING
`
var CollectionAppQuery = `SELECT app_id FROM server_app_collections
WHERE CASE WHEN substr(collection_prefix,-1)='*'
    THEN substr(?1,1,length(collection_prefix)-1)=substr(collection_prefix,1,length(collection_prefix)-1)
    ELSE collection_prefix=?1 END
ORDER BY length(collection_prefix)-(substr(collection_prefix,-1)='*') DESC,app_id,collection_prefix
LIMIT 1
`
var ConsumedInviteQuery = "SELECT EXISTS(SELECT 1 FROM consumed_pairing_invites WHERE invite_id=?1)"
var ConsumeInviteSQL = "INSERT INTO consumed_pairing_invites(invite_id,consumed_at) VALUES(?1,?2)"
var UpsertPeerSQL = `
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
`
var IssueInviteSQL = "\nINSERT INTO issued_pairing_invites(invite_id,signature,expires_at,created_at)\nVALUES(?1,?2,?3,?4)\n"
var IssuedInviteQuery = "\nSELECT signature,expires_at,completed_node_id\nFROM issued_pairing_invites\nWHERE invite_id=?1\n"
var CompleteInviteSQL = "\nUPDATE issued_pairing_invites\nSET completed_node_id=?1\nWHERE invite_id=?2 AND completed_node_id=''\n"
var CreateSpaceSQL = `
INSERT INTO trust_spaces(
    space_id,display_name,authority_public_key,authority_private_key,created_at
) VALUES(?1,?2,?3,?4,?5)
`
var PrivateAuthorityQuery = "\nSELECT authority_private_key FROM trust_spaces\nWHERE space_id=?1\n"
var CurrentSequenceQuery = "\nSELECT sequence FROM name_claims\nWHERE space_id=?1 AND name=?2\n"
var StoreClaimSQL = `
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
var ResolveClaimQuery = `
SELECT space_id,name,node_id,sequence,expires_at,services_json,signature
FROM name_claims
WHERE space_id=?1 AND name=?2
`
var PublicAuthorityQuery = "\nSELECT authority_public_key FROM trust_spaces\nWHERE space_id=?1\n"
var ExportSpaceQuery = "\nSELECT space_id,display_name,authority_public_key\nFROM trust_spaces\nWHERE space_id=?1\n"
var ExportNamesQuery = `
SELECT space_id,name,node_id,sequence,expires_at,services_json,signature
FROM name_claims
WHERE space_id=?1
ORDER BY name
`
var ExportAppsSQL = `SELECT app_id,manifest_json,manifest_signature,approval_signature
FROM server_app_manifests
ORDER BY app_id
`
var ExportRecordsSQL = `SELECT e.seq,e.op,e.user_id_hash,e.collection,e.record_id,e.deleted_at,
       r.id,r.key_id,r.nonce,r.ciphertext,r.updated_at,r.deleted_at,
       r.content_hash,r.schema_version,r.parent_id,r.free_bytes,u.public_key,u.created_at,u.last_seen_at
FROM server_mesh_changes e
LEFT JOIN server_encrypted_records r
  ON e.op!='delete' AND r.user_id_hash=e.user_id_hash AND r.collection=e.collection AND r.id=e.record_id
LEFT JOIN server_users u ON u.user_id_hash=e.user_id_hash
WHERE e.seq>?1
ORDER BY e.seq
`
var LoadCursorSQL = "SELECT cursor FROM node_sync_cursors WHERE peer_key=?1"
var NextPairedPeerQuery = `SELECT node_id,addresses_json,policy_json FROM trusted_node_peers
WHERE revoked_at='' AND node_id>?1
ORDER BY node_id LIMIT 1
`
