package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/catalog"
	"mesh/internal/netutil"
	"mesh/internal/peers"
	"mesh/internal/protocol"
	"mesh/internal/settings"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type Trust struct {
	Database      *sql.DB
	Configuration *settings.Config
	Identity      NodeIdentity
}

type PairingAcceptanceResult struct {
	Value PairingAcceptance
	Error error
}

type CreateInviteRequest struct {
	DisplayName string                  `json:"display_name"`
	Addresses   []string                `json:"addresses"`
	SpaceID     string                  `json:"space_id"`
	ExpiresIn   int64                   `json:"expires_in_seconds"`
	Policy      protocol.NodeSyncPolicy `json:"policy"`
}

type CompletePairingRequest struct {
	Invite     PairingInvite     `json:"invite"`
	Acceptance PairingAcceptance `json:"acceptance"`
}

type PairingResponse struct {
	NodeID string `json:"node_id"`
	Status string `json:"status"`
}

type PeersResponse struct {
	Peers []TrustedNodePeer `json:"peers"`
}

type CreateSpaceRequest struct {
	DisplayName string `json:"display_name"`
}

type SpaceResponse struct {
	DisplayName string `json:"display_name"`
	SpaceID     string `json:"space_id"`
}

type NameResponse struct {
	Claim      NameClaim `json:"claim"`
	TtlSeconds int64     `json:"ttl_seconds"`
	Uri        string    `json:"uri"`
}

func trustHTTPValidPairingPolicy(value protocol.NodeSyncPolicy) bool {
	direction := strings.ToLower(strings.TrimSpace(value.Direction))
	if direction == "pull" || direction == "push" || direction == "bidirectional" {
		return meshPolicyValidInbound(value)
	}
	return false
}

func trustHTTPCreateInvite(trust Trust, writer http.ResponseWriter, request *http.Request) {
	if !authn.RequireLocalOperator(writer, request, trust.Configuration.AdminToken) {
		return
	}
	body := transport.ReadJSON(writer, request, trust.Configuration.MaxBodyBytes)
	if body.Error != nil {
		transport.WriteError(writer, 400, body.Error.Error())
		return
	}
	var input CreateInviteRequest
	if len(body.Value) > 0 {
		if json.Unmarshal(body.Value, &input) != nil {
			transport.WriteError(writer, 400, "invalid pairing invite request")
			return
		}
	}
	var lifetime int64 = 600000000000
	if input.ExpiresIn > 0 {
		lifetime = input.ExpiresIn * 1000000000
	}
	if lifetime > 86400000000000 {
		transport.WriteError(writer, 400, "pairing invite expiry exceeds 24 hours")
		return
	}
	input.Policy.Direction = settings.SyncDirection(input.Policy.Direction)
	if !trustHTTPValidPairingPolicy(input.Policy) {
		transport.WriteError(writer, 400, "explicit pairing policy required")
		return
	}
	addresses := input.Addresses
	if len(addresses) == 0 && strings.TrimSpace(trust.Configuration.BaseURL) != "" {
		addresses = make([]string, 1)
		addresses[0] = strings.TrimRight(trust.Configuration.BaseURL, "/")
	}
	invalid := nodeIdentityValidateAddresses(addresses)
	if invalid != nil {
		transport.WriteError(writer, 400, invalid.Error())
		return
	}
	var invite PairingInvite
	invite.Version = 1
	invite.InviteID = peers.RandomHex(16)
	invite.NodeID = trust.Identity.ID
	invite.PublicKey = hex.EncodeToString([]byte(trust.Identity.PublicKey))
	invite.DisplayName = catalog.ManifestDefaultString(strings.TrimSpace(input.DisplayName),
		trust.Configuration.NodeDisplayName)
	invite.Addresses = addresses
	invite.SpaceID = strings.TrimSpace(input.SpaceID)
	invite.ExpiresAt = time.Now().Add(time.Duration(lifetime)).Unix()
	invite.Nonce = peers.RandomHex(16)
	invite.Policy = input.Policy
	nodeIdentitySignInvite(trust.Identity, &invite)
	if trustStoreRecordIssuedPairingInvite(trust.Database, request.Context(), invite) != nil {
		transport.WriteError(writer, 500, "pairing invite creation failed")
		return
	}
	transport.WriteJSON(writer, 200, invite)
}

func trustHTTPNewAcceptance(trust Trust, invite PairingInvite) PairingAcceptanceResult {
	var result PairingAcceptanceResult
	addresses := make([]string, 1)
	addresses[0] = strings.TrimRight(strings.TrimSpace(trust.Configuration.BaseURL), "/")
	if nodeIdentityValidateAddresses(addresses) != nil {
		result.Error = errors.New("this node needs a reachable MESH_BASE_URL")
		return result
	}
	result.Value.Version = 1
	result.Value.InviteID = invite.InviteID
	result.Value.NodeID = trust.Identity.ID
	result.Value.PublicKey = hex.EncodeToString([]byte(trust.Identity.PublicKey))
	result.Value.DisplayName = trust.Configuration.NodeDisplayName
	result.Value.Addresses = addresses
	result.Value.AcceptedAt = time.Now().Unix()
	result.Value.Nonce = peers.RandomHex(16)
	nodeIdentitySignAcceptance(trust.Identity, invite, &result.Value)
	return result
}

func trustHTTPCompleteRemote(ctx context.Context, invite PairingInvite, acceptance PairingAcceptance, scope netutil.NetworkScope) error {
	var input CompletePairingRequest
	input.Invite = invite
	input.Acceptance = acceptance
	body := wire.MarshalJSON(input)
	if body.Error != nil {
		return body.Error
	}
	client := netutil.Client(scope, 10*time.Second)
	var lastError error
	for _, address := range invite.Addresses {
		target := strings.TrimRight(address, "/") + "/api/v1/node/pairing/complete"
		request := netutil.HTTPNewRequest(ctx, "POST", target, bytes.NewReader(body.Value))
		if request.Error != nil {
			lastError = request.Error
			continue
		}
		request.Value.Header.Set("Content-Type", "application/json")
		reply := netutil.HTTPDo(client, request.Value)
		if reply.Error != nil {
			lastError = reply.Error
			continue
		}
		reader := reply.Value.Body
		responseBody := transport.ReadAll(io.LimitReader(io.Reader(reader), 2048))
		_ = reader.Close()
		if responseBody.Error != nil {
			lastError = responseBody.Error
			continue
		}
		status := reply.Value.StatusCode
		if status >= 200 && status < 300 {
			return nil
		}
		lastError = fmt.Errorf("pairing completion failed: %s %s", reply.Value.Status, strings.TrimSpace(string(responseBody.Value)))
	}
	if lastError == nil {
		lastError = errors.New("invite has no reachable address")
	}
	return fmt.Errorf("could not complete pairing with inviter: %w", lastError)
}

func trustHTTPAcceptInvite(trust Trust, writer http.ResponseWriter, request *http.Request) {
	if !authn.RequireLocalOperator(writer, request, trust.Configuration.AdminToken) {
		return
	}
	body := transport.ReadJSON(writer, request, trust.Configuration.MaxBodyBytes)
	if body.Error != nil {
		transport.WriteError(writer, 400, body.Error.Error())
		return
	}
	var invite PairingInvite
	if json.Unmarshal(body.Value, &invite) != nil {
		transport.WriteError(writer, 400, "invalid pairing invite")
		return
	}
	publicKey := nodeIdentityValidateInvite(invite,
		time.Now())
	if publicKey.Error != nil {
		transport.WriteError(writer, 400, publicKey.Error.Error())
		return
	}
	if invite.NodeID == trust.Identity.ID {
		transport.WriteError(writer, 400, "cannot pair a node with itself")
		return
	}
	acceptance := trustHTTPNewAcceptance(trust, invite)
	if acceptance.Error != nil {
		transport.WriteError(writer, 400, acceptance.Error.Error())
		return
	}
	scope := netutil.NetworkScope{LANOnly: trust.Configuration.NodeLANOnly, Networks: trust.Configuration.NodeLANNetworks}
	remoteError := trustHTTPCompleteRemote(request.Context(), invite, acceptance.Value, scope)
	if remoteError != nil {
		transport.WriteError(writer, 502, remoteError.Error())
		return
	}
	trustError := trustStoreTrustPeer(trust.Database, request.Context(), invite, publicKey.Value)
	if trustError != nil {
		transport.WriteError(writer, 409, trustError.Error())
		return
	}
	var value PairingResponse
	value.NodeID = invite.NodeID
	value.Status = "paired"
	transport.WriteJSON(writer, 200, value)
}

func trustHTTPCompletePairing(trust Trust, writer http.ResponseWriter, request *http.Request) {
	body := transport.ReadJSON(writer, request, trust.Configuration.MaxBodyBytes)
	if body.Error != nil {
		transport.WriteError(writer, 400, body.Error.Error())
		return
	}
	var input CompletePairingRequest
	if json.Unmarshal(body.Value, &input) != nil {
		transport.WriteError(writer, 400, "invalid pairing completion")
		return
	}
	validated := nodeIdentityValidateInvite(input.Invite,
		time.Now())
	if validated.Error != nil {
		transport.WriteError(writer, 400, validated.Error.Error())
		return
	}
	if input.Invite.NodeID != trust.Identity.ID {
		transport.WriteError(writer, 400, "pairing invite belongs to another node")
		return
	}
	publicKey := nodeIdentityValidateAcceptance(input.Invite,
		input.Acceptance,
		time.Now())
	if publicKey.Error != nil {
		transport.WriteError(writer, 400, publicKey.Error.Error())
		return
	}
	if input.Acceptance.NodeID == trust.Identity.ID {
		transport.WriteError(writer, 400, "cannot pair a node with itself")
		return
	}
	err := trustStoreCompleteIssuedPairing(trust.Database, request.Context(), input.Invite, input.Acceptance, publicKey.Value)
	if err != nil {
		message := "could not record pairing"
		if conflict, ok := err.(pairingConflict); ok {
			message = conflict.Error()
		}
		transport.WriteError(writer, 409, message)
		return
	}
	var value PairingResponse
	value.NodeID = input.Acceptance.NodeID
	value.Status = "paired"
	transport.WriteJSON(writer, 200, value)
}

func trustHTTPListPeers(trust Trust, writer http.ResponseWriter, request *http.Request) {
	if !authn.RequireLocalOperator(writer, request, trust.Configuration.AdminToken) {
		return
	}
	listed := trustStoreListTrustedPeers(trust.Database, request.Context())
	if listed.Error != nil {
		transport.WriteError(writer, 500, "peer list failed")
		return
	}
	var value PeersResponse
	value.Peers = listed.Value
	transport.WriteJSON(writer, 200, value)
}

func trustHTTPCreateSpace(trust Trust, writer http.ResponseWriter, request *http.Request) {
	if !authn.RequireLocalOperator(writer, request, trust.Configuration.AdminToken) {
		return
	}
	body := transport.ReadJSON(writer, request, trust.Configuration.MaxBodyBytes)
	if body.Error != nil {
		transport.WriteError(writer, 400, body.Error.Error())
		return
	}
	var input CreateSpaceRequest
	if json.Unmarshal(body.Value, &input) != nil || strings.TrimSpace(input.DisplayName) == "" {
		transport.WriteError(writer, 400, "invalid trust space")
		return
	}
	displayName := strings.TrimSpace(input.DisplayName)
	created := trustStoreCreateTrustSpace(trust.Database, request.Context(), displayName)
	if created.Error != nil {
		transport.WriteError(writer, 500, "trust space creation failed")
		return
	}
	var value SpaceResponse
	value.DisplayName = displayName
	value.SpaceID = created.Value
	transport.WriteJSON(writer, 201, value)
}

func trustHTTPRegisterName(trust Trust, writer http.ResponseWriter, request *http.Request) {
	if !authn.RequireLocalOperator(writer, request, trust.Configuration.AdminToken) {
		return
	}
	body := transport.ReadJSON(writer, request, trust.Configuration.MaxBodyBytes)
	if body.Error != nil {
		transport.WriteError(writer, 400, body.Error.Error())
		return
	}
	var claim NameClaim
	if json.Unmarshal(body.Value, &claim) != nil {
		transport.WriteError(writer, 400, "invalid name claim")
		return
	}
	claim.SpaceID = strings.TrimSpace(claim.SpaceID)
	claim.Name = nodeIdentityNormalizeName(claim.Name)
	claim.NodeID = strings.TrimSpace(claim.NodeID)
	if !wire.ValidUserID(claim.SpaceID) || !nodeIdentityValidName(claim.Name) || !wire.ValidUserID(claim.NodeID) {
		transport.WriteError(writer, 400, "invalid space, name, or node ID")
		return
	}
	if claim.ExpiresAt == 0 {
		claim.ExpiresAt = time.Now().Add(365 * 24 * time.Hour).Unix()
	}
	remaining := int64(time.Until(time.Unix(claim.ExpiresAt, 0)))
	if remaining <= 0 || remaining > 31622400000000000 {
		transport.WriteError(writer, 400, "invalid name expiry")
		return
	}
	invalid := trustStoreValidateServices(claim.Services)
	if invalid != nil {
		transport.WriteError(writer, 400, invalid.Error())
		return
	}
	signed := trustStoreSignAndStoreNameClaim(trust.Database, request.Context(), claim)
	if signed.Error != nil {
		transport.WriteError(writer, 400, signed.Error.Error())
		return
	}
	transport.WriteJSON(writer, 200, signed.Value)
}

func trustHTTPResolveName(trust Trust, writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	spaceID := strings.TrimSpace(query.Get("space_id"))
	name := nodeIdentityNormalizeName(query.Get("name"))
	if !wire.ValidUserID(spaceID) || !nodeIdentityValidName(name) {
		transport.WriteError(writer, 400, "invalid space or name")
		return
	}
	resolved := trustStoreResolveNameClaim(trust.Database, request.Context(), spaceID, name)
	if resolved.Error != nil {
		transport.WriteError(writer, 500, "name resolution failed")
		return
	}
	if !resolved.Found {
		transport.WriteError(writer, 404, "name not found")
		return
	}
	var value NameResponse
	value.Claim = resolved.Value
	value.TtlSeconds = resolved.Value.ExpiresAt - time.Now().Unix()
	uriParts := []string{"mesh://", spaceID, "/", name}
	value.Uri = strings.Join(uriParts, "")
	transport.WriteJSON(writer, 200, value)
}
