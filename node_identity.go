package main

import (
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

type NodeIdentity struct {
	ID         string
	PublicKey  Ed25519PublicKey
	PrivateKey PrivateKey
}

type NodeIdentityResult struct {
	Value NodeIdentity
	Error Error
}

type nodeIdentityPrivateKeyResult struct {
	Value PrivateKey
	Error Error
}

type PublicKeyResult struct {
	Value Ed25519PublicKey
	Error Error
}

type PairingInvite struct {
	Version     int            `json:"version"`
	InviteID    string         `json:"invite_id"`
	NodeID      string         `json:"node_id"`
	PublicKey   string         `json:"public_key"`
	DisplayName string         `json:"display_name"`
	Addresses   []string       `json:"addresses"`
	SpaceID     string         `json:"space_id,omitempty"`
	ExpiresAt   int64          `json:"expires_at"`
	Nonce       string         `json:"nonce"`
	Policy      NodeSyncPolicy `json:"policy"`
	Signature   string         `json:"signature"`
}

type PairingAcceptance struct {
	Version     int      `json:"version"`
	InviteID    string   `json:"invite_id"`
	NodeID      string   `json:"node_id"`
	PublicKey   string   `json:"public_key"`
	DisplayName string   `json:"display_name"`
	Addresses   []string `json:"addresses"`
	AcceptedAt  int64    `json:"accepted_at"`
	Nonce       string   `json:"nonce"`
	Signature   string   `json:"signature"`
}

type ServiceRecord struct {
	Service      string   `json:"service"`
	Endpoints    []string `json:"endpoints"`
	Capabilities []string `json:"capabilities,omitempty"`
}

type NameClaim struct {
	Version   int             `json:"version"`
	SpaceID   string          `json:"space_id"`
	Name      string          `json:"name"`
	NodeID    string          `json:"node_id"`
	Sequence  int64           `json:"sequence"`
	ExpiresAt int64           `json:"expires_at"`
	Services  []ServiceRecord `json:"services,omitempty"`
	Signature string          `json:"signature"`
}

type MeshTrustSpace struct {
	SpaceID            string `json:"space_id"`
	DisplayName        string `json:"display_name"`
	AuthorityPublicKey string `json:"authority_public_key"`
}

type nodeIdentityHexResult struct {
	Value []byte
	Error Error
}

type OsFile = os.File

type nodeIdentityFileResult struct {
	Value *OsFile
	Error Error
}

type nodeIdentityWriteResult struct {
	Count int
	Error Error
}

func nodeIdentityDecodeHex(Value string) nodeIdentityHexResult {
	var result nodeIdentityHexResult
	result.Value, result.Error = hex.DecodeString(Value)
	return result
}

func nodeIdentityCreateTemporary(Directory string, Pattern string) nodeIdentityFileResult {
	var result nodeIdentityFileResult
	result.Value, result.Error = os.CreateTemp(Directory, Pattern)
	return result
}

func nodeIdentityWrite(File *OsFile, Data []byte) nodeIdentityWriteResult {
	var result nodeIdentityWriteResult
	result.Count, result.Error = File.Write(Data)
	return result
}

func nodeIdentityExistsError() Error {
	return os.ErrExist
}

const MaximumInviteLifetimeSeconds = 86400

func nodeIdentityConcat(left string, right string) string {
	parts := []string{left, right}
	return strings.Join(parts, "")
}

func nodeIdentityCopyBytes(value []byte) []byte {
	output := make([]byte, len(value))
	var index int64 = 0
	for index < int64(len(value)) {
		output[index] = value[index]
		index++
	}
	return output
}

func nodeIdentitySortedAddresses(addresses []string) string {
	values := make([]string, len(addresses))
	var index int64 = 0
	for index < int64(len(addresses)) {
		values[index] = addresses[index]
		index++
	}
	sort.Strings(values)
	return strings.Join(values, ",")
}

func nodeIdentitySignedMessage(key PrivateKey, message []byte) string {
	signature := ed25519Sign(key, message)
	encoded := codecEncodeBase64(string(signature), true, false)
	return encoded.Value
}

func nodeIdentityReadKey(path string) nodeIdentityPrivateKeyResult {
	read := fileReadFile(path)
	if read.Error != nil {
		return nodeIdentityPrivateKeyResult{Error: read.Error}
	}
	decoded := nodeIdentityDecodeHex(strings.TrimSpace(string(read.Value)))
	if decoded.Error != nil {
		var value_0 nodeIdentityPrivateKeyResult
		value_0.Error = fmt.Errorf("decode %s: %w", path, decoded.Error)
		return value_0
	}
	if len(decoded.Value) == 32 {
		var value_2 nodeIdentityPrivateKeyResult
		value_2.Value = ed25519NewKeyFromSeed(decoded.Value)
		return value_2
	}
	if len(decoded.Value) != 64 {
		var value_4 nodeIdentityPrivateKeyResult
		value_4.Error = errorsNew(nodeIdentityConcat(path, " has invalid key length"))
		return value_4
	}
	value_6 := decoded.Value[:]
	derived := ed25519NewKeyFromSeed(value_6[:32:32])
	derivedBytes := []byte(derived)
	value_8 := decoded.Value[:]
	if subtle.ConstantTimeCompare(derivedBytes[32:64:64], value_8[32:64:64]) != 1 {
		var value_9 nodeIdentityPrivateKeyResult
		value_9.Error = errorsNew(nodeIdentityConcat(path, " public key does not match its seed"))
		return value_9
	}
	return nodeIdentityPrivateKeyResult{Value: derived}
}

func nodeIdentityNew(privateKey PrivateKey) NodeIdentityResult {
	var result NodeIdentityResult
	privateBytes := []byte(privateKey)
	if len(privateBytes) == 0 {
		generated := ed25519GenerateKey()
		if generated.Error != nil {
			result.Error = generated.Error
			return result
		}
		privateKey = generated.PrivateKey
		privateBytes = []byte(privateKey)
	}
	if len(privateBytes) != 64 {
		result.Error = errorsNew("invalid Ed25519 node identity key")
		return result
	}
	publicBytes := nodeIdentityCopyBytes(privateBytes[32:64:64])
	result.Value.ID = signingSHA256Hex(publicBytes)
	result.Value.PublicKey = Ed25519PublicKey(publicBytes)
	result.Value.PrivateKey = PrivateKey(nodeIdentityCopyBytes(privateBytes))
	return result
}

func nodeIdentityLoadOrCreateKey(rawPath string) nodeIdentityPrivateKeyResult {
	path := strings.TrimSpace(rawPath)
	if path == "" {
		var value_0 nodeIdentityPrivateKeyResult
		value_0.Error = errorsNew("empty node identity key path")
		return value_0
	}
	read := nodeIdentityReadKey(path)
	if !errorsIs(read.Error, fileNotExist()) {
		return read
	}
	directory := fileDir(path)
	created := fileMkdirAll(directory, FileMode(448))
	if created != nil {
		return nodeIdentityPrivateKeyResult{Error: created}
	}
	generated := ed25519GenerateKey()
	if generated.Error != nil {
		return nodeIdentityPrivateKeyResult{Error: generated.Error}
	}
	opened := nodeIdentityCreateTemporary(directory, ".mesh-node-key-*")
	if opened.Error != nil {
		return nodeIdentityPrivateKeyResult{Error: opened.Error}
	}
	temporary := opened.Value.Name()
	defer func() { _ = os.Remove(temporary) }()
	encoded := nodeIdentityConcat(hex.EncodeToString([]byte(generated.PrivateKey)), "\n")
	written := nodeIdentityWrite(opened.Value, []byte(encoded))
	if written.Error != nil {
		_ = opened.Value.Close()
		return nodeIdentityPrivateKeyResult{Error: written.Error}
	}
	synced := opened.Value.Sync()
	closed := opened.Value.Close()
	if synced != nil {
		return nodeIdentityPrivateKeyResult{Error: synced}
	}
	if closed != nil {
		return nodeIdentityPrivateKeyResult{Error: closed}
	}
	linked := os.Link(temporary, path)
	if errorsIs(linked, nodeIdentityExistsError()) {
		return nodeIdentityReadKey(path)
	}
	if linked != nil {
		return nodeIdentityPrivateKeyResult{Error: linked}
	}
	return nodeIdentityPrivateKeyResult{Value: generated.PrivateKey}
}

func nodeIdentityInviteMessageWithDomain(domain string, invite PairingInvite) []byte {
	policy := jsonMarshal(invite.Policy)
	parts := []string{domain, strconv.FormatInt(int64(invite.Version), 10), invite.InviteID, invite.NodeID, invite.PublicKey, invite.DisplayName, nodeIdentitySortedAddresses(invite.Addresses), invite.SpaceID, strconv.FormatInt(int64(invite.ExpiresAt), 10), invite.Nonce, signingSHA256Hex(policy.Value), ""}
	return []byte(strings.Join(parts, "\n"))
}

func nodeIdentityInviteMessage(invite PairingInvite) []byte {
	return nodeIdentityInviteMessageWithDomain("mesh-pairing-invite-v1", invite)
}

func nodeIdentitySignInvite(node NodeIdentity, invite *PairingInvite) {
	invite.Signature = nodeIdentitySignedMessage(node.PrivateKey, nodeIdentityInviteMessage(*(invite)))

}

func nodeIdentityAcceptanceMessageWithDomain(domain string, invite PairingInvite, acceptance PairingAcceptance) []byte {
	parts := []string{domain, strconv.FormatInt(int64(acceptance.Version), 10), acceptance.InviteID, acceptance.NodeID, acceptance.PublicKey, acceptance.DisplayName, nodeIdentitySortedAddresses(acceptance.Addresses), strconv.FormatInt(int64(acceptance.AcceptedAt), 10), acceptance.Nonce, signingSHA256Hex([]byte(invite.Signature)), ""}
	return []byte(strings.Join(parts, "\n"))
}

func nodeIdentityAcceptanceMessage(invite PairingInvite, acceptance PairingAcceptance) []byte {
	return nodeIdentityAcceptanceMessageWithDomain("mesh-pairing-invite-v1-acceptance", invite, acceptance)
}

func nodeIdentitySignAcceptance(node NodeIdentity, invite PairingInvite, acceptance *PairingAcceptance) {
	acceptance.Signature = nodeIdentitySignedMessage(node.PrivateKey, nodeIdentityAcceptanceMessage(invite, *(acceptance)))

}

func nodeIdentityValidateAddresses(addresses []string) Error {
	if len(addresses) == 0 {
		return errorsNew("at least one reachable address is required")
	}
	for _, address := range addresses {
		parsed := urlParse(address)
		if parsed.Error != nil || urlHost(parsed.Value) == "" || urlScheme(parsed.Value) != "http" && urlScheme(parsed.Value) != "https" {
			return errorsNew("invalid pairing address")
		}
	}
	return nil
}

func nodeIdentityValidateAcceptance(invite PairingInvite, acceptance PairingAcceptance, now Time) PublicKeyResult {
	var result PublicKeyResult
	if acceptance.Version != 1 || acceptance.InviteID != invite.InviteID || !identityValidUserID(acceptance.NodeID) || acceptance.Nonce == "" {
		result.Error = errorsNew("invalid pairing acceptance")
		return result
	}
	var window int64 = 300000000000
	if acceptance.AcceptedAt < timeUnix(timeAdd(now, Duration((0-window)))) || acceptance.AcceptedAt > timeUnix(timeAdd(now, Duration(window))) {
		result.Error = errorsNew("pairing acceptance time is outside the allowed window")
		return result
	}
	result.Error = nodeIdentityValidateAddresses(acceptance.Addresses)
	if result.Error != nil {
		return result
	}
	publicBytes := nodeIdentityDecodeHex(acceptance.PublicKey)
	if publicBytes.Error != nil || len(publicBytes.Value) != 32 {
		result.Error = errorsNew("invalid pairing acceptance public key")
		return result
	}
	if signingSHA256Hex(publicBytes.Value) != acceptance.NodeID {
		result.Error = errorsNew("pairing acceptance node ID does not match public key")
		return result
	}
	signature := codecDecodeBase64(acceptance.Signature, true, false)
	key := Ed25519PublicKey(publicBytes.Value)
	sigBytes := []byte(signature.Value)
	if signature.Error != "" || !ed25519Verify(key, nodeIdentityAcceptanceMessage(invite, acceptance), sigBytes) && (timeUnix(now) > 1826928000 || !ed25519Verify(key, nodeIdentityAcceptanceMessageWithDomain("daochi-pairing-invite-v1-acceptance", invite, acceptance), sigBytes)) {
		result.Error = errorsNew("invalid pairing acceptance signature")
		return result
	}
	result.Value = key
	return result
}

func nodeIdentityValidateInvite(invite PairingInvite, now Time) PublicKeyResult {
	var result PublicKeyResult
	if invite.Version != 1 || !identityValidUserID(invite.NodeID) || invite.InviteID == "" || invite.Nonce == "" {
		result.Error = errorsNew("invalid pairing invite")
		return result
	}
	lifetime := Duration(86400000000000)
	if invite.ExpiresAt <= timeUnix(now) || invite.ExpiresAt > timeUnix(timeAdd(now, lifetime)) {
		result.Error = errorsNew("pairing invite expired or too far in the future")
		return result
	}
	publicBytes := nodeIdentityDecodeHex(invite.PublicKey)
	if publicBytes.Error != nil || len(publicBytes.Value) != 32 {
		result.Error = errorsNew("invalid pairing public key")
		return result
	}
	if signingSHA256Hex(publicBytes.Value) != invite.NodeID {
		result.Error = errorsNew("pairing node ID does not match public key")
		return result
	}
	signature := codecDecodeBase64(invite.Signature, true, false)
	key := Ed25519PublicKey(publicBytes.Value)
	sigBytes := []byte(signature.Value)
	if signature.Error != "" || !ed25519Verify(key, nodeIdentityInviteMessage(invite), sigBytes) && (timeUnix(now) > 1826928000 || !ed25519Verify(key, nodeIdentityInviteMessageWithDomain("daochi-pairing-invite-v1", invite), sigBytes)) {
		result.Error = errorsNew("invalid pairing signature")
		return result
	}
	result.Error = nodeIdentityValidateAddresses(invite.Addresses)
	if result.Error != nil {
		return result
	}
	result.Value = key
	return result
}

func nodeIdentityNormalizeName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func nodeIdentityValidName(name string) bool {
	return nameRulesValid(name)
}

func nodeIdentityNameClaimMessageWithDomain(domain string, claim NameClaim) []byte {
	services := jsonMarshal(claim.Services)
	parts := []string{domain, strconv.FormatInt(int64(claim.Version), 10), claim.SpaceID, claim.Name, claim.NodeID, strconv.FormatInt(int64(claim.Sequence), 10), strconv.FormatInt(int64(claim.ExpiresAt), 10), signingSHA256Hex(services.Value), ""}
	return []byte(strings.Join(parts, "\n"))
}

func nodeIdentityNameClaimMessage(claim NameClaim) []byte {
	return nodeIdentityNameClaimMessageWithDomain("mesh-name-claim-v1", claim)
}
