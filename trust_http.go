package main

import (
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

type Trust struct {
	Database      *Database
	Configuration *Config
	Identity      NodeIdentity
}

type PairingAcceptanceResult struct {
	Value PairingAcceptance
	Error Error
}

type CreateInviteRequest struct {
	DisplayName string         `json:"display_name"`
	Addresses   []string       `json:"addresses"`
	SpaceID     string         `json:"space_id"`
	ExpiresIn   int64          `json:"expires_in_seconds"`
	Policy      NodeSyncPolicy `json:"policy"`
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

func trustHttpValidPairingPolicy(value NodeSyncPolicy) bool {
	direction := strings.ToLower(strings.TrimSpace(value.Direction))
	if direction == "pull" || direction == "push" || direction == "bidirectional" {
		return meshPolicyValidInbound(value)
	}
	return false
}

func trustHttpCreateInvite(trust Trust, writer ResponseWriter, request *Request) {
	if !httpAuthRequireLocalOperator(writer, request, trust.Configuration.AdminToken) {
		return
	}
	body := httpBodyReadJSON(writer, request, trust.Configuration.MaxBodyBytes)
	if body.Error != nil {
		responseError(writer, 400, errorsMessage(body.Error))
		return
	}
	var input CreateInviteRequest
	if len(body.Value) > 0 {
		if jsonUnmarshal(body.Value, &input) !=
			nil {
			responseError(writer, 400, "invalid pairing invite request")
			return
		}
	}
	var lifetime int64 = 600000000000
	if input.ExpiresIn > 0 {
		lifetime = input.ExpiresIn * 1000000000
	}
	if lifetime > 86400000000000 {
		responseError(writer, 400, "pairing invite expiry exceeds 24 hours")
		return
	}
	input.Policy.Direction = configValuesSyncDirection(input.Policy.Direction)
	if !trustHttpValidPairingPolicy(input.Policy) {
		responseError(writer, 400, "explicit pairing policy required")
		return
	}
	addresses := input.Addresses
	if len(addresses) == 0 && strings.TrimSpace(trust.Configuration.BaseURL) != "" {
		addresses = make([]string, 1)
		addresses[0] = strings.TrimRight(trust.Configuration.BaseURL, "/")
	}
	invalid := nodeIdentityValidateAddresses(addresses)
	if invalid != nil {
		responseError(writer, 400, errorsMessage(invalid))
		return
	}
	var invite PairingInvite
	invite.Version = 1
	invite.InviteID = nodeAuthRandomHex(16)
	invite.NodeID = trust.Identity.ID
	invite.PublicKey = hex.EncodeToString([]byte(trust.Identity.PublicKey))
	invite.DisplayName = manifestDefaultString(strings.TrimSpace(input.DisplayName),
		trust.Configuration.NodeDisplayName)
	invite.Addresses = addresses
	invite.SpaceID = strings.TrimSpace(input.SpaceID)
	invite.ExpiresAt = timeUnix(timeAdd(timeNow(), Duration(lifetime)))
	invite.Nonce = nodeAuthRandomHex(16)
	invite.Policy = input.Policy
	nodeIdentitySignInvite(trust.Identity, &invite)
	if trustStoreRecordIssuedPairingInvite(trust.Database, httpContext(request), invite) !=
		nil {
		responseError(writer, 500, "pairing invite creation failed")
		return
	}
	responseJSON(writer, 200, invite)
}

func trustHttpNewAcceptance(trust Trust, invite PairingInvite) PairingAcceptanceResult {
	var result PairingAcceptanceResult
	addresses := make([]string, 1)
	addresses[0] = strings.TrimRight(strings.TrimSpace(trust.Configuration.BaseURL), "/")
	if nodeIdentityValidateAddresses(addresses) !=
		nil {
		result.Error = errorsNew("this node needs a reachable MESH_BASE_URL")
		return result
	}
	result.Value.Version = 1
	result.Value.InviteID = invite.InviteID
	result.Value.NodeID = trust.Identity.ID
	result.Value.PublicKey = hex.EncodeToString([]byte(trust.Identity.PublicKey))
	result.Value.DisplayName = trust.Configuration.NodeDisplayName
	result.Value.Addresses = addresses
	result.Value.AcceptedAt = timeUnix(timeNow())
	result.Value.Nonce = nodeAuthRandomHex(16)
	nodeIdentitySignAcceptance(trust.Identity, invite, &result.Value)
	return result
}

func trustHttpCompleteRemote(context Context, invite PairingInvite, acceptance PairingAcceptance, scope NetworkScope) Error {
	var input CompletePairingRequest
	input.Invite = invite
	input.Acceptance = acceptance
	body := jsonMarshal(input)
	if body.Error != nil {
		return body.Error
	}
	client := networkScopeClient(scope, 10*time.Second)
	var lastError Error
	for _, address := range invite.Addresses {
		target := strings.TrimRight(address, "/") + "/api/v1/node/pairing/complete"
		request := httpNewRequest(context, "POST", target, ioFromBytes(body.Value))
		if request.Error != nil {
			lastError = request.Error
			continue
		}
		httpSetHeader(httpHeaders(request.Value), "Content-Type", "application/json")
		reply := httpDo(client, request.Value)
		if reply.Error != nil {
			lastError = reply.Error
			continue
		}
		reader := httpResponseBody(reply.Value)
		responseBody := ioReadAll(ioLimitReader(Reader(reader), 2048))
		ioClose(reader)
		if responseBody.Error != nil {
			lastError = responseBody.Error
			continue
		}
		status := httpStatusCode(reply.Value)
		if status >= 200 && status < 300 {
			return nil
		}
		lastError = fmt.Errorf("pairing completion failed: %s %s", httpStatus(reply.Value), strings.TrimSpace(string(responseBody.Value)))
	}
	if lastError == nil {
		lastError = errorsNew("invite has no reachable address")
	}
	return fmt.Errorf("could not complete pairing with inviter: %w", lastError)
}

func trustHttpAcceptInvite(trust Trust, writer ResponseWriter, request *Request) {
	if !httpAuthRequireLocalOperator(writer, request, trust.Configuration.AdminToken) {
		return
	}
	body := httpBodyReadJSON(writer, request, trust.Configuration.MaxBodyBytes)
	if body.Error != nil {
		responseError(writer, 400, errorsMessage(body.Error))
		return
	}
	var invite PairingInvite
	if jsonUnmarshal(body.Value, &invite) !=
		nil {
		responseError(writer, 400, "invalid pairing invite")
		return
	}
	publicKey := nodeIdentityValidateInvite(invite,
		timeNow())
	if publicKey.Error != nil {
		responseError(writer, 400, errorsMessage(publicKey.Error))
		return
	}
	if invite.NodeID == trust.Identity.ID {
		responseError(writer, 400, "cannot pair a node with itself")
		return
	}
	acceptance := trustHttpNewAcceptance(trust, invite)
	if acceptance.Error != nil {
		responseError(writer, 400, errorsMessage(acceptance.Error))
		return
	}
	scope := NetworkScope{LANOnly: trust.Configuration.NodeLANOnly, Networks: trust.Configuration.NodeLANNetworks}
	remoteError := trustHttpCompleteRemote(httpContext(request), invite, acceptance.Value, scope)
	if remoteError != nil {
		responseError(writer, 502, errorsMessage(remoteError))
		return
	}
	trustError := trustStoreTrustPeer(trust.Database, httpContext(request), invite, publicKey.Value)
	if trustError != nil {
		responseError(writer, 409, errorsMessage(trustError))
		return
	}
	var value PairingResponse
	value.NodeID = invite.NodeID
	value.Status = "paired"
	responseJSON(writer, 200, value)
}

func trustHttpCompletePairing(trust Trust, writer ResponseWriter, request *Request) {
	body := httpBodyReadJSON(writer, request, trust.Configuration.MaxBodyBytes)
	if body.Error != nil {
		responseError(writer, 400, errorsMessage(body.Error))
		return
	}
	var input CompletePairingRequest
	if jsonUnmarshal(body.Value, &input) !=
		nil {
		responseError(writer, 400, "invalid pairing completion")
		return
	}
	validated := nodeIdentityValidateInvite(input.Invite,
		timeNow())
	if validated.Error != nil {
		responseError(writer, 400, errorsMessage(validated.Error))
		return
	}
	if input.Invite.NodeID != trust.Identity.ID {
		responseError(writer, 400, "pairing invite belongs to another node")
		return
	}
	publicKey := nodeIdentityValidateAcceptance(input.Invite,
		input.Acceptance,
		timeNow())
	if publicKey.Error != nil {
		responseError(writer, 400, errorsMessage(publicKey.Error))
		return
	}
	if input.Acceptance.NodeID == trust.Identity.ID {
		responseError(writer, 400, "cannot pair a node with itself")
		return
	}
	err := trustStoreCompleteIssuedPairing(trust.Database, httpContext(request), input.Invite, input.Acceptance, publicKey.Value)
	if err != nil {
		message := "could not record pairing"
		if conflict, ok := err.(pairingConflict); ok {
			message = conflict.Error()
		}
		responseError(writer, 409, message)
		return
	}
	var value PairingResponse
	value.NodeID = input.Acceptance.NodeID
	value.Status = "paired"
	responseJSON(writer, 200, value)
}

func trustHttpListPeers(trust Trust, writer ResponseWriter, request *Request) {
	if !httpAuthRequireLocalOperator(writer, request, trust.Configuration.AdminToken) {
		return
	}
	listed := trustStoreListTrustedPeers(trust.Database, httpContext(request))
	if listed.Error != nil {
		responseError(writer, 500, "peer list failed")
		return
	}
	var value PeersResponse
	value.Peers = listed.Value
	responseJSON(writer, 200, value)
}

func trustHttpCreateSpace(trust Trust, writer ResponseWriter, request *Request) {
	if !httpAuthRequireLocalOperator(writer, request, trust.Configuration.AdminToken) {
		return
	}
	body := httpBodyReadJSON(writer, request, trust.Configuration.MaxBodyBytes)
	if body.Error != nil {
		responseError(writer, 400, errorsMessage(body.Error))
		return
	}
	var input CreateSpaceRequest
	if jsonUnmarshal(body.Value, &input) !=
		nil || strings.TrimSpace(input.DisplayName) == "" {
		responseError(writer, 400, "invalid trust space")
		return
	}
	displayName := strings.TrimSpace(input.DisplayName)
	created := trustStoreCreateTrustSpace(trust.Database, httpContext(request), displayName)
	if created.Error != nil {
		responseError(writer, 500, "trust space creation failed")
		return
	}
	var value SpaceResponse
	value.DisplayName = displayName
	value.SpaceID = created.Value
	responseJSON(writer, 201, value)
}

func trustHttpRegisterName(trust Trust, writer ResponseWriter, request *Request) {
	if !httpAuthRequireLocalOperator(writer, request, trust.Configuration.AdminToken) {
		return
	}
	body := httpBodyReadJSON(writer, request, trust.Configuration.MaxBodyBytes)
	if body.Error != nil {
		responseError(writer, 400, errorsMessage(body.Error))
		return
	}
	var claim NameClaim
	if jsonUnmarshal(body.Value, &claim) !=
		nil {
		responseError(writer, 400, "invalid name claim")
		return
	}
	claim.SpaceID = strings.TrimSpace(claim.SpaceID)
	claim.Name = nodeIdentityNormalizeName(claim.Name)
	claim.NodeID = strings.TrimSpace(claim.NodeID)
	if !identityValidUserID(claim.SpaceID) || !nodeIdentityValidName(claim.Name) || !identityValidUserID(claim.NodeID) {
		responseError(writer, 400, "invalid space, name, or node ID")
		return
	}
	if claim.ExpiresAt == 0 {
		claim.ExpiresAt = timeUnix(timeAdd(timeNow(), Duration(31536000000000000)))
	}
	remaining := int64(timeUntil(timeFromUnix(claim.ExpiresAt, 0)))
	if remaining <= 0 || remaining > 31622400000000000 {
		responseError(writer, 400, "invalid name expiry")
		return
	}
	invalid := trustStoreValidateServices(claim.Services)
	if invalid != nil {
		responseError(writer, 400, errorsMessage(invalid))
		return
	}
	signed := trustStoreSignAndStoreNameClaim(trust.Database, httpContext(request), claim)
	if signed.Error != nil {
		responseError(writer, 400, errorsMessage(signed.Error))
		return
	}
	responseJSON(writer, 200, signed.Value)
}

func trustHttpResolveName(trust Trust, writer ResponseWriter, request *Request) {
	query := urlQuery(httpRequestURL(request))
	spaceID := strings.TrimSpace(urlValue(query, "space_id"))
	name := nodeIdentityNormalizeName(urlValue(query, "name"))
	if !identityValidUserID(spaceID) || !nodeIdentityValidName(name) {
		responseError(writer, 400, "invalid space or name")
		return
	}
	resolved := trustStoreResolveNameClaim(trust.Database, httpContext(request), spaceID, name)
	if resolved.Error != nil {
		responseError(writer, 500, "name resolution failed")
		return
	}
	if !resolved.Found {
		responseError(writer, 404, "name not found")
		return
	}
	var value NameResponse
	value.Claim = resolved.Value
	value.TtlSeconds = resolved.Value.ExpiresAt - timeUnix(timeNow())
	uriParts := []string{"mesh://", spaceID, "/", name}
	value.Uri = strings.Join(uriParts, "")
	responseJSON(writer, 200, value)
}
