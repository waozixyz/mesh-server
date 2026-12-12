package server

import (
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"mesh/internal/netutil"
	"mesh/internal/protocol"
	"mesh/internal/signing"
	"mesh/internal/wire"
)

type NodeIdentity struct {
	ID         string
	PublicKey  ed25519.PublicKey
	PrivateKey ed25519.PrivateKey
}

type NodeIdentityResult struct {
	Value NodeIdentity
	Error error
}

type nodeIdentityPrivateKeyResult struct {
	Value ed25519.PrivateKey
	Error error
}

type PublicKeyResult struct {
	Value ed25519.PublicKey
	Error error
}

type PairingInvite struct {
	Version     int                     `json:"version"`
	InviteID    string                  `json:"invite_id"`
	NodeID      string                  `json:"node_id"`
	PublicKey   string                  `json:"public_key"`
	DisplayName string                  `json:"display_name"`
	Addresses   []string                `json:"addresses"`
	SpaceID     string                  `json:"space_id,omitempty"`
	ExpiresAt   int64                   `json:"expires_at"`
	Nonce       string                  `json:"nonce"`
	Policy      protocol.NodeSyncPolicy `json:"policy"`
	Signature   string                  `json:"signature"`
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
	Error error
}

type nodeIdentityFileResult struct {
	Value *os.File
	Error error
}

type nodeIdentityWriteResult struct {
	Count int
	Error error
}

func nodeIdentityDecodeHex(value string) nodeIdentityHexResult {
	var result nodeIdentityHexResult
	result.Value, result.Error = hex.DecodeString(value)
	return result
}

func nodeIdentityCreateTemporary(directory string, pattern string) nodeIdentityFileResult {
	var result nodeIdentityFileResult
	result.Value, result.Error = os.CreateTemp(directory, pattern)
	return result
}

func nodeIdentityWrite(file *os.File, data []byte) nodeIdentityWriteResult {
	var result nodeIdentityWriteResult
	result.Count, result.Error = file.Write(data)
	return result
}

func nodeIdentityExistsError() error {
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

func nodeIdentitySignedMessage(key ed25519.PrivateKey, message []byte) string {
	signature := ed25519.Sign(key, message)
	encoded := wire.EncodeBase64(string(signature), true, false)
	return encoded.Value
}

func nodeIdentityReadKey(path string) nodeIdentityPrivateKeyResult {
	read := fileReadFile(path)
	if read.Error != nil {
		return nodeIdentityPrivateKeyResult{Error: read.Error}
	}
	decoded := nodeIdentityDecodeHex(strings.TrimSpace(string(read.Value)))
	if decoded.Error != nil {
		return nodeIdentityPrivateKeyResult{Error: fmt.Errorf("decode %s: %w", path, decoded.Error)}
	}
	if len(decoded.Value) == 32 {
		return nodeIdentityPrivateKeyResult{Value: ed25519.NewKeyFromSeed(decoded.Value)}
	}
	if len(decoded.Value) != 64 {
		return nodeIdentityPrivateKeyResult{Error: errors.New(nodeIdentityConcat(path, " has invalid key length"))}
	}
	derived := ed25519.NewKeyFromSeed(decoded.Value[:][:32:32])
	derivedBytes := []byte(derived)
	if subtle.ConstantTimeCompare(derivedBytes[32:64:64], decoded.Value[:][32:64:64]) != 1 {
		return nodeIdentityPrivateKeyResult{Error: errors.New(nodeIdentityConcat(path, " public key does not match its seed"))}
	}
	return nodeIdentityPrivateKeyResult{Value: derived}
}

func nodeIdentityNew(privateKey ed25519.PrivateKey) NodeIdentityResult {
	var result NodeIdentityResult
	privateBytes := []byte(privateKey)
	if len(privateBytes) == 0 {
		generated := signing.Ed25519GenerateKey()
		if generated.Error != nil {
			result.Error = generated.Error
			return result
		}
		privateKey = generated.PrivateKey
		privateBytes = []byte(privateKey)
	}
	if len(privateBytes) != 64 {
		result.Error = errors.New("invalid Ed25519 node identity key")
		return result
	}
	publicBytes := nodeIdentityCopyBytes(privateBytes[32:64:64])
	result.Value.ID = signing.SHA256Hex(publicBytes)
	result.Value.PublicKey = ed25519.PublicKey(publicBytes)
	result.Value.PrivateKey = ed25519.PrivateKey(nodeIdentityCopyBytes(privateBytes))
	return result
}

func nodeIdentityLoadOrCreateKey(rawPath string) nodeIdentityPrivateKeyResult {
	path := strings.TrimSpace(rawPath)
	if path == "" {
		return nodeIdentityPrivateKeyResult{Error: errors.New("empty node identity key path")}
	}
	read := nodeIdentityReadKey(path)
	if !errors.Is(read.Error, os.ErrNotExist) {
		return read
	}
	directory := filepath.Dir(path)
	created := os.MkdirAll(directory, os.FileMode(448))
	if created != nil {
		return nodeIdentityPrivateKeyResult{Error: created}
	}
	generated := signing.Ed25519GenerateKey()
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
	if errors.Is(linked, nodeIdentityExistsError()) {
		return nodeIdentityReadKey(path)
	}
	if linked != nil {
		return nodeIdentityPrivateKeyResult{Error: linked}
	}
	return nodeIdentityPrivateKeyResult{Value: generated.PrivateKey}
}

func nodeIdentityInviteMessageWithDomain(domain string, invite PairingInvite) []byte {
	policy := wire.MarshalJSON(invite.Policy)
	parts := []string{domain, strconv.FormatInt(int64(invite.Version), 10), invite.InviteID, invite.NodeID, invite.PublicKey, invite.DisplayName, nodeIdentitySortedAddresses(invite.Addresses), invite.SpaceID, strconv.FormatInt(int64(invite.ExpiresAt), 10), invite.Nonce, signing.SHA256Hex(policy.Value), ""}
	return []byte(strings.Join(parts, "\n"))
}

func nodeIdentityInviteMessage(invite PairingInvite) []byte {
	return nodeIdentityInviteMessageWithDomain("mesh-pairing-invite-v1", invite)
}

func nodeIdentitySignInvite(node NodeIdentity, invite *PairingInvite) {
	invite.Signature = nodeIdentitySignedMessage(node.PrivateKey, nodeIdentityInviteMessage(*(invite)))

}

func nodeIdentityAcceptanceMessageWithDomain(domain string, invite PairingInvite, acceptance PairingAcceptance) []byte {
	parts := []string{domain, strconv.FormatInt(int64(acceptance.Version), 10), acceptance.InviteID, acceptance.NodeID, acceptance.PublicKey, acceptance.DisplayName, nodeIdentitySortedAddresses(acceptance.Addresses), strconv.FormatInt(int64(acceptance.AcceptedAt), 10), acceptance.Nonce, signing.SHA256Hex([]byte(invite.Signature)), ""}
	return []byte(strings.Join(parts, "\n"))
}

func nodeIdentityAcceptanceMessage(invite PairingInvite, acceptance PairingAcceptance) []byte {
	return nodeIdentityAcceptanceMessageWithDomain("mesh-pairing-invite-v1-acceptance", invite, acceptance)
}

func nodeIdentitySignAcceptance(node NodeIdentity, invite PairingInvite, acceptance *PairingAcceptance) {
	acceptance.Signature = nodeIdentitySignedMessage(node.PrivateKey, nodeIdentityAcceptanceMessage(invite, *(acceptance)))

}

func nodeIdentityValidateAddresses(addresses []string) error {
	if len(addresses) == 0 {
		return errors.New("at least one reachable address is required")
	}
	for _, address := range addresses {
		parsed := netutil.UrlParse(address)
		if parsed.Error != nil || parsed.Value.Host == "" || parsed.Value.Scheme != "http" && parsed.Value.Scheme != "https" {
			return errors.New("invalid pairing address")
		}
	}
	return nil
}

func nodeIdentityValidateAcceptance(invite PairingInvite, acceptance PairingAcceptance, now time.Time) PublicKeyResult {
	var result PublicKeyResult
	if acceptance.Version != 1 || acceptance.InviteID != invite.InviteID || !wire.ValidUserID(acceptance.NodeID) || acceptance.Nonce == "" {
		result.Error = errors.New("invalid pairing acceptance")
		return result
	}
	var window int64 = 300000000000
	if acceptance.AcceptedAt < now.Add(time.Duration((0-window))).Unix() || acceptance.AcceptedAt > now.Add(time.Duration(window)).Unix() {
		result.Error = errors.New("pairing acceptance time is outside the allowed window")
		return result
	}
	result.Error = nodeIdentityValidateAddresses(acceptance.Addresses)
	if result.Error != nil {
		return result
	}
	publicBytes := nodeIdentityDecodeHex(acceptance.PublicKey)
	if publicBytes.Error != nil || len(publicBytes.Value) != 32 {
		result.Error = errors.New("invalid pairing acceptance public key")
		return result
	}
	if signing.SHA256Hex(publicBytes.Value) != acceptance.NodeID {
		result.Error = errors.New("pairing acceptance node ID does not match public key")
		return result
	}
	signature := wire.DecodeBase64(acceptance.Signature, true, false)
	key := ed25519.PublicKey(publicBytes.Value)
	sigBytes := []byte(signature.Value)
	if signature.Error != "" || !ed25519.Verify(key, nodeIdentityAcceptanceMessage(invite, acceptance), sigBytes) && (now.Unix() > 1826928000 || !ed25519.Verify(key, nodeIdentityAcceptanceMessageWithDomain("daochi-pairing-invite-v1-acceptance", invite, acceptance), sigBytes)) {
		result.Error = errors.New("invalid pairing acceptance signature")
		return result
	}
	result.Value = key
	return result
}

func nodeIdentityValidateInvite(invite PairingInvite, now time.Time) PublicKeyResult {
	var result PublicKeyResult
	if invite.Version != 1 || !wire.ValidUserID(invite.NodeID) || invite.InviteID == "" || invite.Nonce == "" {
		result.Error = errors.New("invalid pairing invite")
		return result
	}
	lifetime := 24 * time.Hour
	if invite.ExpiresAt <= now.Unix() || invite.ExpiresAt > now.Add(lifetime).Unix() {
		result.Error = errors.New("pairing invite expired or too far in the future")
		return result
	}
	publicBytes := nodeIdentityDecodeHex(invite.PublicKey)
	if publicBytes.Error != nil || len(publicBytes.Value) != 32 {
		result.Error = errors.New("invalid pairing public key")
		return result
	}
	if signing.SHA256Hex(publicBytes.Value) != invite.NodeID {
		result.Error = errors.New("pairing node ID does not match public key")
		return result
	}
	signature := wire.DecodeBase64(invite.Signature, true, false)
	key := ed25519.PublicKey(publicBytes.Value)
	sigBytes := []byte(signature.Value)
	if signature.Error != "" || !ed25519.Verify(key, nodeIdentityInviteMessage(invite), sigBytes) && (now.Unix() > 1826928000 || !ed25519.Verify(key, nodeIdentityInviteMessageWithDomain("daochi-pairing-invite-v1", invite), sigBytes)) {
		result.Error = errors.New("invalid pairing signature")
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
	return protocol.NameRulesValid(name)
}

func nodeIdentityNameClaimMessageWithDomain(domain string, claim NameClaim) []byte {
	services := wire.MarshalJSON(claim.Services)
	parts := []string{domain, strconv.FormatInt(int64(claim.Version), 10), claim.SpaceID, claim.Name, claim.NodeID, strconv.FormatInt(int64(claim.Sequence), 10), strconv.FormatInt(int64(claim.ExpiresAt), 10), signing.SHA256Hex(services.Value), ""}
	return []byte(strings.Join(parts, "\n"))
}

func nodeIdentityNameClaimMessage(claim NameClaim) []byte {
	return nodeIdentityNameClaimMessageWithDomain("mesh-name-claim-v1", claim)
}
