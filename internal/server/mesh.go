package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/catalog"
	"mesh/internal/dbutil"
	"mesh/internal/netutil"
	peerinfo "mesh/internal/peers"
	"mesh/internal/protocol"
	"mesh/internal/settings"
	"mesh/internal/signing"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type Mesh struct {
	Database      *sql.DB
	Configuration *settings.Config
	Identity      *NodeIdentity
	ConvertError  authn.ConvertError
}

type TokenCredential struct {
	NodeID string
	Secret string
	Value  string
	Valid  bool
}

const MaxPagesPerPull = 64
const MaxMeshResponseBytes = 268435456

var headerNames [2]string = [2]string{"X-Mesh-Node-Token", "X-Ksync-Node-Token"}

func meshParseTokenCredential(credential string) TokenCredential {
	var result TokenCredential
	parsed := peerinfo.ParseToken(credential)
	if parsed.Node == "" {
		return result
	}
	result.NodeID = parsed.Node
	result.Secret = parsed.Secret
	value := []string{result.NodeID, result.Secret}
	result.Value = strings.Join(value, ":")
	result.Valid = true
	return result
}

func meshPresentedToken(request *http.Request) string {
	provided := strings.TrimSpace(authn.HeaderAlias(request, headerNames[:2:2]))
	if provided == "" {
		provided = meshBearerToken(wire.HeaderValue(request.Header, "Authorization"))
	}
	return provided
}

func meshRequestTokenCredential(mesh Mesh, request *http.Request) TokenCredential {
	var result TokenCredential
	configured := meshParseTokenCredential(mesh.Configuration.NodeSyncToken)
	if !configured.Valid {
		return result
	}
	candidate := meshParseTokenCredential(meshPresentedToken(request))
	if !candidate.Valid || !signing.EqualText(candidate.Value, configured.Value) {
		return result
	}
	return candidate
}

func meshRun(mesh Mesh, ctx context.Context) {
	if int64(mesh.Configuration.NodeSyncInterval) <= 0 {
		return
	}
	ticker := time.NewTicker(mesh.Configuration.NodeSyncInterval)
	defer ticker.Stop()
	meshPullPeers(mesh, ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		meshPullPeers(mesh, ctx)
	}
}

func meshExport(mesh Mesh, writer http.ResponseWriter, request *http.Request) {
	body := transport.ReadJSON(writer, request, mesh.Configuration.MaxBodyBytes)
	if body.Error != nil {
		transport.WriteError(writer, 400, body.Error.Error())
		return
	}
	if !meshAuthorize(mesh, writer, request, body.Value) {
		return
	}
	var input NodeMeshExportRequest
	if len(bytes.TrimSpace(body.Value)) > 0 {
		if json.Unmarshal(body.Value, &input) != nil {
			transport.WriteError(writer, 400, "invalid mesh export request")
			return
		}
	}
	if !meshPolicyValidInbound(input.Policy) {
		transport.WriteError(writer, 400, "explicit mesh policy required")
		return
	}
	if !meshAuthorizePolicy(mesh, writer, request, input.Policy, "export") {
		return
	}
	ctx := request.Context()
	exportedApps := meshAppsExport(mesh.Database, ctx, input.Policy)
	if exportedApps.Error != nil {
		slog.Error("mesh app registry export", "error", exportedApps.Error)
		transport.WriteError(writer, 500, "mesh app registry export failed")
		return
	}
	limit := meshCursorBatchLimit(input.Limit, mesh.Configuration.NodeSyncBatchLimit)
	exportedRecords := meshStoreExportEncryptedRecords(mesh.Database, ctx, input.Policy, input.Cursor, limit)
	if exportedRecords.Error != nil {
		slog.Error("mesh export", "error", exportedRecords.Error)
		transport.WriteError(writer, 500, "mesh export failed")
		return
	}
	exportedNames := trustStoreExportMeshNames(mesh.Database, ctx, input.Policy)
	if exportedNames.Error != nil {
		slog.Error("mesh name export", "error", exportedNames.Error)
		transport.WriteError(writer, 500, "mesh name export failed")
		return
	}
	var value NodeMeshExportResponse
	value.Status = "ok"
	value.Apps = exportedApps.Value
	value.Records = exportedRecords.Records
	value.Deletions = exportedRecords.Deletions
	value.Spaces = exportedNames.Spaces
	value.Names = exportedNames.Names
	value.NextCursor = exportedRecords.NextCursor
	value.Truncated = exportedRecords.Truncated
	// A peer must reproduce the exact signed services JSON, including [] versus null.
	type exportedClaim struct {
		NameClaim
		Services []ServiceRecord `json:"services"`
	}
	names := make([]exportedClaim, len(value.Names))
	for i, claim := range value.Names {
		names[i] = exportedClaim{claim, claim.Services}
	}
	transport.WriteJSON(writer, 200, struct {
		NodeMeshExportResponse
		Names []exportedClaim `json:"names,omitempty"`
	}{value, names})
}

func meshImport(mesh Mesh, writer http.ResponseWriter, request *http.Request) {
	body := transport.ReadJSON(writer, request, mesh.Configuration.MaxBodyBytes)
	if body.Error != nil {
		transport.WriteError(writer, 400, body.Error.Error())
		return
	}
	if !meshAuthorize(mesh, writer, request, body.Value) {
		return
	}
	var input NodeMeshImportRequest
	if json.Unmarshal(body.Value, &input) != nil {
		transport.WriteError(writer, 400, "invalid mesh import request")
		return
	}
	if !meshPolicyValidInbound(input.Policy) {
		transport.WriteError(writer, 400, "explicit mesh policy required")
		return
	}
	if !meshAuthorizePolicy(mesh, writer, request, input.Policy, "import") {
		return
	}
	result := importPeerBatch(mesh, request.Context(), input, meshNetworkScope(mesh), nil)
	if errors.Is(result.Error, ErrStorageFull) {
		accountStorageRespondFull(writer, result.Storage)
		return
	}
	if result.Error != nil {
		status := 400
		if result.Error == errAppNetworkScope {
			status = 403
		}
		transport.WriteError(writer, status, result.Error.Error())
		return
	}
	transport.WriteJSON(writer, 200, NodeMeshImportResponse{
		Status:  "ok",
		Records: len(input.Apps) + len(input.Records) + len(input.Deletions) + len(input.Names),
		Applied: result.Value,
	})
}

func meshAuthorize(mesh Mesh, writer http.ResponseWriter, request *http.Request, body []byte) bool {
	scope := meshNetworkScope(mesh)
	if scope.LANOnly && !netutil.AllowsAddress(scope, request.RemoteAddr) {
		transport.WriteError(writer, 403, "peer is outside the node LAN")
		return false
	}
	scopeError := catalog.AppNetworkStoredAllowed(scope, mesh.Database, request.Context())
	if scopeError != nil {
		transport.WriteError(writer, 403, "app manifests forbid this node network scope")
		return false
	}
	headers := request.Header
	if strings.TrimSpace(wire.HeaderValue(headers, "X-Mesh-Node-ID")) != "" {
		err := peerinfo.Verify(mesh.Database, request.Context(), request, body)
		if err != nil {
			transport.WriteError(writer, 401, err.Error())
			return false
		}
		return true
	}
	decision := peerinfo.NodeTokenDecide(mesh.Configuration.NodeSyncToken,
		meshPresentedToken(request), scope.LANOnly)
	if decision.Status != 0 {
		transport.WriteError(writer, int(decision.Status), decision.Error)
		return false
	}
	return true
}

func meshAuthorizePolicy(mesh Mesh, writer http.ResponseWriter, request *http.Request, requested protocol.NodeSyncPolicy, operation string) bool {
	nodeID := strings.TrimSpace(wire.HeaderValue(request.Header, "X-Mesh-Node-ID"))
	if nodeID == "" {
		credential := meshRequestTokenCredential(mesh, request)
		if !credential.Valid {
			transport.WriteError(writer, 401, "invalid node token")
			return false
		}
		nodeID = credential.NodeID
	}
	approved := trustStoreTrustedPeerPolicy(mesh.Database, request.Context(), nodeID)
	if approved.Error != nil {
		transport.WriteError(writer, 500, "peer policy lookup failed")
		return false
	}
	if !approved.Found || !meshPolicyValidInbound(approved.Value) || !meshPolicyAllowsOperation(approved.Value, requested, operation) {
		transport.WriteError(writer, 403, "requested mesh policy exceeds paired scope")
		return false
	}
	return true
}

func meshBearerToken(header string) string {
	scheme, token, found := strings.Cut(strings.TrimSpace(header), " ")
	if found && strings.EqualFold(scheme, "Bearer") {
		return strings.TrimSpace(token)
	}
	return ""
}

func meshPullPeers(mesh Mesh, ctx context.Context) {
	peers := make([]protocol.NodePeer, len(mesh.Configuration.KnownNodes))
	copy(peers, mesh.Configuration.KnownNodes)
	listed := trustStoreListTrustedPeers(mesh.Database, ctx)
	if listed.Error != nil {
		slog.Warn("load paired mesh peers", "error", listed.Error)
	}
	for _, item := range listed.Value {
		if len(item.Addresses) > 0 {
			sync := item.Policy
			var peer protocol.NodePeer
			peer.Name = item.DisplayName
			peer.URL = item.Addresses[0]
			peer.NodeID = item.NodeID
			peer.Sync = &sync
			peers = append(peers, peer)
		}
	}
	for offsetIndex := int64(0); offsetIndex < int64(len(peers)); offsetIndex++ {
		peer := peers[offsetIndex]
		if !meshPolicyAllowsPull(peer.Sync) {
			continue
		}
		err := meshPullPeer(mesh, ctx, peer)
		if err != nil {
			slog.Warn("mesh peer pull failed", "peer", peer.Name, "url", peer.URL, "error", err)
		}
	}
}

func meshPullPeer(mesh Mesh, ctx context.Context, peer protocol.NodePeer) error {
	scope := meshNetworkScope(mesh)
	if scope.LANOnly && peer.NodeID == "" {
		return errors.New("LAN mesh requires signed peer identity")
	}
	scopeError := catalog.AppNetworkStoredAllowed(scope, mesh.Database, ctx)
	if scopeError != nil {
		return scopeError
	}
	baseURL := strings.TrimRight(strings.TrimSpace(peer.URL), "/")
	if baseURL == "" {
		return nil
	}
	var sync protocol.NodeSyncPolicy
	if peer.Sync != nil {
		sync = *(peer.Sync)
	}
	peerKey := meshCursorPeerKey(baseURL, sync)
	loaded := meshStoreLoadCursor(mesh.Database, ctx, peerKey)
	if loaded.Error != nil {
		return loaded.Error
	}
	currentCursor := loaded.Value
	for pages := 0; pages < MaxPagesPerPull; pages++ {
		var request NodeMeshExportRequest
		request.Cursor = currentCursor
		request.Limit = meshCursorBatchLimit(0, mesh.Configuration.NodeSyncBatchLimit)
		request.Policy = sync
		var exported NodeMeshExportResponse
		target := baseURL + "/api/v1/node/mesh/export"
		err := meshPostJSON(mesh, ctx, peer.NodeID, target, request, &exported)
		if err != nil {
			return err
		}
		if len(exported.Apps) == 0 && len(exported.Records) == 0 && len(exported.Deletions) == 0 && len(exported.Names) == 0 {
			return nil
		}
		lastCursor := exported.NextCursor
		if lastCursor == "" {
			var lastSequence int64 = 0
			for _, record := range exported.Records {
				if record.MeshVersion > lastSequence {
					lastSequence = record.MeshVersion
				}
			}
			for _, deletion := range exported.Deletions {
				if deletion.MeshVersion > lastSequence {
					lastSequence = deletion.MeshVersion
				}
			}
			var value MeshCursor
			value.Seq = lastSequence
			encoded := meshCursorEncode(value)
			if encoded.Error != nil {
				return encoded.Error
			}
			lastCursor = encoded.Value
		}
		imported := importPeerBatch(mesh, ctx, NodeMeshImportRequest{
			Apps: exported.Apps, Records: exported.Records, Deletions: exported.Deletions,
			Spaces: exported.Spaces, Names: exported.Names, Policy: sync,
		}, scope, &peerProgress{key: peerKey, cursor: lastCursor})
		if imported.Error != nil {
			return imported.Error
		}
		slog.Info("mesh peer pull applied changes", "peer", peer.Name, "url", baseURL, "apps", len(exported.Apps), "records", len(exported.Records), "deletions", len(exported.Deletions), "names", len(exported.Names), "applied", imported.Value)
		if !exported.Truncated || exported.NextCursor == "" {
			return nil
		}
		if exported.NextCursor == currentCursor {
			return errors.New("mesh peer cursor did not advance")
		}
		currentCursor = exported.NextCursor
	}
	return nil
}

func meshPostJSON(mesh Mesh, ctx context.Context, peerNodeID string, target string, request any, reply any) error {
	encoded := wire.MarshalJSON(request)
	if encoded.Error != nil {
		return encoded.Error
	}
	outbound := netutil.HTTPNewRequest(ctx, "POST", target, bytes.NewReader(encoded.Value))
	if outbound.Error != nil {
		return outbound.Error
	}
	headers := outbound.Value.Header
	headers.Set("Content-Type", "application/json")
	if peerNodeID != "" {
		peerinfo.Sign(mesh.Identity.ID, mesh.Identity.PrivateKey, outbound.Value, encoded.Value)
	} else {
		token := []string{"Bearer ", mesh.Configuration.NodeSyncToken}
		headers.Set("Authorization", strings.Join(token, ""))
	}
	client := netutil.Client(meshNetworkScope(mesh), 20*time.Second)
	result := netutil.HTTPDo(client, outbound.Value)
	if result.Error != nil {
		return result.Error
	}
	body := result.Value.Body
	defer dbutil.IgnoreCleanupError(body.Close)
	status := result.Value.StatusCode
	if status < 200 || status >= 300 {
		data := transport.ReadAll(io.LimitReader(io.Reader(body), 2048))
		return fmt.Errorf("node mesh request failed: %s %s", result.Value.Status, strings.TrimSpace(string(data.Value)))
	}
	limited := io.LimitReader(io.Reader(body), 268435456)
	return json.NewDecoder(limited).Decode(reply)
}

func meshNetworkScope(mesh Mesh) netutil.NetworkScope {
	var scope netutil.NetworkScope
	scope.LANOnly = mesh.Configuration.NodeLANOnly
	scope.Networks = mesh.Configuration.NodeLANNetworks
	return scope
}
