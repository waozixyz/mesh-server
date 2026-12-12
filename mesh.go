package main

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
)

type Mesh struct {
	Database      *Database
	Configuration *Config
	Identity      *NodeIdentity
	ConvertError  ConvertError
}

type HeaderParts struct {
	Before string
	After  string
	Found  bool
}

type TokenCredential struct {
	NodeID string
	Secret string
	Value  string
	Valid  bool
}

func meshCut(Value string, Separator string) HeaderParts {
	var result HeaderParts
	result.Before, result.After, result.Found = strings.Cut(Value, Separator)
	return result
}

func meshRetainNetworkScope(Value NetworkScope) NetworkScope {
	return Value
}

const MaxPagesPerPull = 64
const MaxMeshResponseBytes = 268435456

var headerNames [2]string = [2]string{"X-Mesh-Node-Token", "X-Ksync-Node-Token"}

func meshParseTokenCredential(credential string) TokenCredential {
	var result TokenCredential
	parsed := nodeTokenParseToken(credential)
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

func meshPresentedToken(request *Request) string {
	provided := strings.TrimSpace(httpAuthHeaderAlias(request, headerNames[:2:2]))
	if provided == "" {
		provided = meshBearerToken(wireHeadersValue(httpHeaders(request), "Authorization"))
	}
	return provided
}

func meshRequestTokenCredential(mesh Mesh, request *Request) TokenCredential {
	var result TokenCredential
	configured := meshParseTokenCredential(mesh.Configuration.NodeSyncToken)
	if !configured.Valid {
		return result
	}
	candidate := meshParseTokenCredential(meshPresentedToken(request))
	if !candidate.Valid || !constantTimeConstantTimeTextEqual(candidate.Value, configured.Value) {
		return result
	}
	return candidate
}

func meshRun(mesh Mesh, context Context) {
	if int64(mesh.Configuration.NodeSyncInterval) <= 0 {
		return
	}
	ticker := timeNewTicker(mesh.Configuration.NodeSyncInterval)
	defer ticker.Stop()
	meshPullPeers(mesh, context)
	for {
		var cases [2]ReflectSelectCase
		cases[0] = selectReceive(contextDone(context))
		cases[1] = selectReceive(timeTickerChannel(ticker))
		if selectSelect(cases[:2:2]).
			Chosen == 0 {
			return
		}
		meshPullPeers(mesh, context)
	}
}

func meshExport(mesh Mesh, writer ResponseWriter, request *Request) {
	body := httpBodyReadJSON(writer, request, mesh.Configuration.MaxBodyBytes)
	if body.Error != nil {
		responseError(writer, 400, errorsMessage(body.Error))
		return
	}
	if !meshAuthorize(mesh, writer, request, body.Value) {
		return
	}
	var input NodeMeshExportRequest
	if len(bytes.TrimSpace(body.Value)) > 0 {
		if jsonUnmarshal(body.Value, &input) !=
			nil {
			responseError(writer, 400, "invalid mesh export request")
			return
		}
	}
	if !meshPolicyValidInbound(input.Policy) {
		responseError(writer, 400, "explicit mesh policy required")
		return
	}
	if !meshAuthorizePolicy(mesh, writer, request, input.Policy, "export") {
		return
	}
	context := httpContext(request)
	exportedApps := meshAppsExport(mesh.Database, context, input.Policy)
	if exportedApps.Error != nil {
		slog.Error("mesh app registry export", "error", exportedApps.Error)
		responseError(writer, 500, "mesh app registry export failed")
		return
	}
	limit := meshCursorBatchLimit(input.Limit, mesh.Configuration.NodeSyncBatchLimit)
	exportedRecords := meshStoreExportEncryptedRecords(mesh.Database, context, input.Policy, input.Cursor, limit)
	if exportedRecords.Error != nil {
		slog.Error("mesh export", "error", exportedRecords.Error)
		responseError(writer, 500, "mesh export failed")
		return
	}
	exportedNames := trustStoreExportMeshNames(mesh.Database, context, input.Policy)
	if exportedNames.Error != nil {
		slog.Error("mesh name export", "error", exportedNames.Error)
		responseError(writer, 500, "mesh name export failed")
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
	responseJSON(writer, 200, struct {
		NodeMeshExportResponse
		Names []exportedClaim `json:"names,omitempty"`
	}{value, names})
}

func meshImport(mesh Mesh, writer ResponseWriter, request *Request) {
	body := httpBodyReadJSON(writer, request, mesh.Configuration.MaxBodyBytes)
	if body.Error != nil {
		responseError(writer, 400, errorsMessage(body.Error))
		return
	}
	if !meshAuthorize(mesh, writer, request, body.Value) {
		return
	}
	var input NodeMeshImportRequest
	if jsonUnmarshal(body.Value, &input) !=
		nil {
		responseError(writer, 400, "invalid mesh import request")
		return
	}
	if !meshPolicyValidInbound(input.Policy) {
		responseError(writer, 400, "explicit mesh policy required")
		return
	}
	if !meshAuthorizePolicy(mesh, writer, request, input.Policy, "import") {
		return
	}
	result := importPeerBatch(mesh, request.Context(), input, meshNetworkScope(mesh), nil)
	if errorsIs(result.Error, ErrStorageFull) {
		accountStorageRespondFull(writer, result.Storage)
		return
	}
	if result.Error != nil {
		status := 400
		if result.Error == errAppNetworkScope {
			status = 403
		}
		responseError(writer, status, result.Error.Error())
		return
	}
	responseJSON(writer, 200, NodeMeshImportResponse{
		Status:  "ok",
		Records: len(input.Apps) + len(input.Records) + len(input.Deletions) + len(input.Names),
		Applied: result.Value,
	})
}

func meshAuthorize(mesh Mesh, writer ResponseWriter, request *Request, body []byte) bool {
	scope := meshNetworkScope(mesh)
	if scope.LANOnly && !networkScopeAllowsAddress(scope, httpRemoteAddress(request)) {
		responseError(writer, 403, "peer is outside the node LAN")
		return false
	}
	scopeError := appNetworkStoredAllowed(scope, mesh.Database, httpContext(request))
	if scopeError != nil {
		responseError(writer, 403, "app manifests forbid this node network scope")
		return false
	}
	headers := httpHeaders(request)
	if strings.TrimSpace(wireHeadersValue(headers, "X-Mesh-Node-ID")) != "" {
		err := nodeAuthVerify(mesh.Database, httpContext(request), request, body)
		if err != nil {
			responseError(writer, 401, errorsMessage(err))
			return false
		}
		return true
	}
	decision := nodeTokenDecide(mesh.Configuration.NodeSyncToken,
		meshPresentedToken(request), scope.LANOnly)
	if decision.Status != 0 {
		responseError(writer, func(value int32) int { return int(value) }(decision.Status), decision.Error)
		return false
	}
	return true
}

func meshAuthorizePolicy(mesh Mesh, writer ResponseWriter, request *Request, requested NodeSyncPolicy, operation string) bool {
	nodeID := strings.TrimSpace(wireHeadersValue(httpHeaders(request), "X-Mesh-Node-ID"))
	if nodeID == "" {
		credential := meshRequestTokenCredential(mesh, request)
		if !credential.Valid {
			responseError(writer, 401, "invalid node token")
			return false
		}
		nodeID = credential.NodeID
	}
	approved := trustStoreTrustedPeerPolicy(mesh.Database, httpContext(request), nodeID)
	if approved.Error != nil {
		responseError(writer, 500, "peer policy lookup failed")
		return false
	}
	if !approved.Found || !meshPolicyValidInbound(approved.Value) || !meshPolicyAllowsOperation(approved.Value, requested, operation) {
		responseError(writer, 403, "requested mesh policy exceeds paired scope")
		return false
	}
	return true
}

func meshBearerToken(header string) string {
	cut := meshCut(strings.TrimSpace(header), " ")
	if cut.Found && strings.EqualFold(cut.Before, "Bearer") {
		return strings.TrimSpace(cut.After)
	}
	return ""
}

func meshPullPeers(mesh Mesh, context Context) {
	peers := make([]NodePeer, len(mesh.Configuration.KnownNodes))
	{
		value_0 := mesh.Configuration.KnownNodes[:]
		loop_view_1 := value_0[:len(value_0):len(value_0)]
		loop_count_1 := int64(len(loop_view_1))
		var loop_cursor_1 int64 = 0
		for loop_cursor_1 < loop_count_1 {
			loop_index_1 := loop_cursor_1
			peer := loop_view_1[loop_index_1]
			index := loop_index_1
			peers[index] = peer
			loop_cursor_1++
		}
	}
	listed := trustStoreListTrustedPeers(mesh.Database, context)
	if listed.Error != nil {
		slog.Warn("load paired mesh peers", "error", listed.Error)
	}
	for _, item := range listed.Value {
		if len(item.Addresses) > 0 {
			sync := item.Policy
			var peer NodePeer
			peer.Name = item.DisplayName
			peer.URL = item.Addresses[0]
			peer.NodeID = item.NodeID
			peer.Sync = &sync
			peers = append(peers, peer)
		}
	}
	for it_index := int64(0); it_index < int64(len(peers)); it_index++ {
		peer := peers[it_index]
		if !meshPolicyAllowsPull(peer.Sync) {
			continue
		}
		err := meshPullPeer(mesh, context, peer)
		if err != nil {
			slog.Warn("mesh peer pull failed", "peer", peer.Name, "url", peer.URL, "error", err)
		}
	}
}

func meshPullPeer(mesh Mesh, context Context, peer NodePeer) Error {
	scope := meshNetworkScope(mesh)
	if scope.LANOnly && peer.NodeID == "" {
		return errorsNew("LAN mesh requires signed peer identity")
	}
	scopeError := appNetworkStoredAllowed(scope, mesh.Database, context)
	if scopeError != nil {
		return scopeError
	}
	baseURL := strings.TrimRight(strings.TrimSpace(peer.URL), "/")
	if baseURL == "" {
		return nil
	}
	var sync NodeSyncPolicy
	if peer.Sync != nil {
		sync = *(peer.Sync)
	}
	peerKey := meshCursorPeerKey(baseURL, sync)
	loaded := meshStoreLoadCursor(mesh.Database, context, peerKey)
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
		err := meshPostJSON(mesh, context, peer.NodeID, target, request, &exported)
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
		imported := importPeerBatch(mesh, context, NodeMeshImportRequest{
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
			return errorsNew("mesh peer cursor did not advance")
		}
		currentCursor = exported.NextCursor
	}
	return nil
}

func meshPostJSON(mesh Mesh, context Context, peerNodeID string, target string, request any, reply any) Error {
	encoded := jsonMarshal(request)
	if encoded.Error != nil {
		return encoded.Error
	}
	outbound := httpNewRequest(context, "POST", target, ioFromBytes(encoded.Value))
	if outbound.Error != nil {
		return outbound.Error
	}
	headers := httpHeaders(outbound.Value)
	httpSetHeader(headers, "Content-Type", "application/json")
	if peerNodeID != "" {
		nodeAuthSign(mesh.Identity.ID, mesh.Identity.PrivateKey, outbound.Value, encoded.Value)
	} else {
		token := []string{"Bearer ", mesh.Configuration.NodeSyncToken}
		httpSetHeader(headers, "Authorization", strings.Join(token, ""))
	}
	client := networkScopeClient(meshNetworkScope(mesh), Duration(20000000000))
	result := httpDo(client, outbound.Value)
	if result.Error != nil {
		return result.Error
	}
	body := httpResponseBody(result.Value)
	defer ignoreCleanupError(body.Close)
	status := httpStatusCode(result.Value)
	if status < 200 || status >= 300 {
		data := ioReadAll(ioLimitReader(Reader(body), 2048))
		return fmt.Errorf("node mesh request failed: %s %s", httpStatus(result.Value), strings.TrimSpace(string(data.Value)))
	}
	limited := ioLimitReader(Reader(body), 268435456)
	return jsonDecode(jsonNewDecoder(limited), reply)
}

func meshNetworkScope(mesh Mesh) NetworkScope {
	var scope NetworkScope
	scope.LANOnly = mesh.Configuration.NodeLANOnly
	scope.Networks = mesh.Configuration.NodeLANNetworks
	return meshRetainNetworkScope(scope)
}
