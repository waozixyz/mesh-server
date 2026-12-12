// Original mesh orchestration from 9c61336, retained as an independent port oracle.
package server

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/catalog"
	"mesh/internal/dbutil"
	peerinfo "mesh/internal/peers"
	"mesh/internal/protocol"
	"mesh/internal/transport"
)

func (s *Server) baselineMeshHandleNodeMeshExport(w http.ResponseWriter, r *http.Request) {
	bodyResult := transport.ReadJSON(w, r, s.Cfg.MaxBodyBytes)
	body, err := bodyResult.Value, bodyResult.Error
	if err != nil {
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.baselineMeshAuthorizeNodeSync(w, r, body) {
		return
	}
	var req NodeMeshExportRequest
	if len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			transport.WriteError(w, http.StatusBadRequest, "invalid mesh export request")
			return
		}
	}
	if !meshPolicyValidInbound(req.Policy) {
		transport.WriteError(w, http.StatusBadRequest, "explicit mesh policy required")
		return
	}
	if !s.baselineMeshAuthorizeRequestedPolicy(w, r, req.Policy, "export") {
		return
	}
	exportedApps := meshAppsExport(s.Store.Database, r.Context(), req.Policy)
	apps, err := exportedApps.Value, exportedApps.Error
	if err != nil {
		slog.Error("mesh app registry export", "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "mesh app registry export failed")
		return
	}
	limit := meshCursorBatchLimit(req.Limit, s.Cfg.NodeSyncBatchLimit)
	exportedRecords := meshStoreExportEncryptedRecords(s.Store.Database, r.Context(), req.Policy, req.Cursor, limit)
	records, deletions, nextCursor, truncated, err := exportedRecords.Records, exportedRecords.Deletions, exportedRecords.NextCursor, exportedRecords.Truncated, exportedRecords.Error
	if err != nil {
		slog.Error("mesh export", "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "mesh export failed")
		return
	}
	exportedNames := trustStoreExportMeshNames(s.Store.Database, r.Context(), req.Policy)
	spaces, names, err := exportedNames.Spaces, exportedNames.Names, exportedNames.Error
	if err != nil {
		slog.Error("mesh name export", "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "mesh name export failed")
		return
	}
	transport.WriteJSON(w, http.StatusOK, NodeMeshExportResponse{
		Status:     "ok",
		Apps:       apps,
		Records:    records,
		Deletions:  deletions,
		Spaces:     spaces,
		Names:      names,
		NextCursor: nextCursor,
		Truncated:  truncated,
	})
}

func (s *Server) baselineMeshHandleNodeMeshImport(w http.ResponseWriter, r *http.Request) {
	bodyResult := transport.ReadJSON(w, r, s.Cfg.MaxBodyBytes)
	body, err := bodyResult.Value, bodyResult.Error
	if err != nil {
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.baselineMeshAuthorizeNodeSync(w, r, body) {
		return
	}
	var req NodeMeshImportRequest
	if err := json.Unmarshal(body, &req); err != nil {
		transport.WriteError(w, http.StatusBadRequest, "invalid mesh import request")
		return
	}
	if !meshPolicyValidInbound(req.Policy) {
		transport.WriteError(w, http.StatusBadRequest, "explicit mesh policy required")
		return
	}
	if !s.baselineMeshAuthorizeRequestedPolicy(w, r, req.Policy, "import") {
		return
	}
	importedApps := meshAppsImport(s.Store.Database, r.Context(), s.Cfg.NodeRegistryPublicKey, req.Policy, req.Apps, baselineAuthenticationError)
	appCount, err := importedApps.Value, importedApps.Error
	if err != nil {
		slog.Error("mesh app registry import", "error", err)
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	importedRecords := meshStoreImportEncryptedBatch(s.Store.Database, r.Context(), req.Policy, req.Records, req.Deletions, s.Cfg.AccountStorageLimitBytes, s.Cfg.StoragePlansEnabled)
	applied, err := importedRecords.Value, importedRecords.Error
	if err != nil {
		slog.Error("mesh import", "error", err)
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	importedNames := trustStoreImportMeshNames(s.Store.Database, r.Context(), req.Policy, req.Spaces, req.Names)
	nameCount, err := importedNames.Value, importedNames.Error
	if err != nil {
		slog.Error("mesh name import", "error", err)
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	transport.WriteJSON(w, http.StatusOK, NodeMeshImportResponse{
		Status:  "ok",
		Records: len(req.Apps) + len(req.Records) + len(req.Deletions) + len(req.Names),
		Applied: appCount + applied + nameCount,
	})
}

func (s *Server) baselineMeshAuthorizeNodeSync(w http.ResponseWriter, r *http.Request, body []byte) bool {
	// The network-scope prerequisite is shared by both implementations. These
	// fixtures compare the retained HTTP protocol after that new safety check.
	if err := catalog.AppNetworkStoredAllowed(meshNetworkScope(s.mesh()), s.Store.Database, r.Context()); err != nil {
		transport.WriteError(w, http.StatusForbidden, "app manifests forbid this node network scope")
		return false
	}
	if nodeID := strings.TrimSpace(r.Header.Get("X-Mesh-Node-ID")); nodeID != "" {
		if err := peerinfo.Verify(s.Store.Database, r.Context(), r, body); err != nil {
			transport.WriteError(w, http.StatusUnauthorized, err.Error())
			return false
		}
		return true
	}
	token := strings.TrimSpace(s.Cfg.NodeSyncToken)
	if token == "" {
		transport.WriteError(w, http.StatusUnauthorized, "signed peer identity required")
		return false
	}
	got := strings.TrimSpace(authn.HeaderAlias(r, []string{"X-Mesh-Node-Token", "X-Ksync-Node-Token"}))
	if got == "" {
		got = baselineMeshBearerToken(r.Header.Get("Authorization"))
	}
	if got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
		transport.WriteError(w, http.StatusUnauthorized, "invalid node token")
		return false
	}
	return true
}

func (s *Server) baselineMeshAuthorizeRequestedPolicy(
	w http.ResponseWriter,
	r *http.Request,
	requested protocol.NodeSyncPolicy,
	operation string,
) bool {
	nodeID := strings.TrimSpace(r.Header.Get("X-Mesh-Node-ID"))
	if nodeID == "" {
		return true
	}
	trustedPolicy := trustStoreTrustedPeerPolicy(s.Store.Database, r.Context(), nodeID)
	approved, found, err := trustedPolicy.Value, trustedPolicy.Found, trustedPolicy.Error
	if err != nil {
		transport.WriteError(w, http.StatusInternalServerError, "peer policy lookup failed")
		return false
	}
	if !found || !meshPolicyAllowsOperation(approved, requested, operation) {
		transport.WriteError(w, http.StatusForbidden, "requested mesh policy exceeds paired scope")
		return false
	}
	return true
}

func baselineMeshBearerToken(header string) string {
	if before, after, ok := strings.Cut(strings.TrimSpace(header), " "); ok && strings.EqualFold(before, "Bearer") {
		return strings.TrimSpace(after)
	}
	return ""
}

func (s *Server) baselineMeshRunNodeSync(ctx context.Context) {
	if s.Cfg.NodeSyncInterval <= 0 {
		return
	}
	ticker := time.NewTicker(s.Cfg.NodeSyncInterval)
	defer ticker.Stop()
	s.baselineMeshPullConfiguredNodePeers(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.baselineMeshPullConfiguredNodePeers(ctx)
		}
	}
}

func (s *Server) baselineMeshPullConfiguredNodePeers(ctx context.Context) {
	peers := append([]protocol.NodePeer(nil), s.Cfg.KnownNodes...)
	listedPeers := trustStoreListTrustedPeers(s.Store.Database, ctx)
	trusted, err := listedPeers.Value, listedPeers.Error
	if err != nil {
		slog.Warn("load paired mesh peers", "error", err)
	}
	for _, item := range trusted {
		if len(item.Addresses) > 0 {
			policy := item.Policy
			peers = append(peers, protocol.NodePeer{
				Name:   item.DisplayName,
				URL:    item.Addresses[0],
				NodeID: item.NodeID,
				Sync:   &policy,
			})
		}
	}
	for _, peer := range peers {
		if !meshPolicyAllowsPull(peer.Sync) {
			continue
		}
		if err := s.baselineMeshPullNodePeer(ctx, peer); err != nil {
			slog.Warn("mesh peer pull failed", "peer", peer.Name, "url", peer.URL, "error", err)
		}
	}
}

func (s *Server) baselineMeshPullNodePeer(ctx context.Context, peer protocol.NodePeer) error {
	baseURL := strings.TrimRight(strings.TrimSpace(peer.URL), "/")
	if baseURL == "" {
		return nil
	}
	policy := baselineMeshEffectiveNodeSyncPolicy(peer.Sync)
	peerKey := meshCursorPeerKey(baseURL, policy)
	loadedCursor := meshStoreLoadCursor(s.Store.Database, ctx, peerKey)
	cursor, err := loadedCursor.Value, loadedCursor.Error
	if err != nil {
		return err
	}
	for {
		req := NodeMeshExportRequest{
			Cursor: cursor,
			Limit:  meshCursorBatchLimit(0, s.Cfg.NodeSyncBatchLimit),
			Policy: policy,
		}
		var exported NodeMeshExportResponse
		if err := s.baselineMeshPostNodeMeshJSON(ctx, peer.NodeID, baseURL+"/api/v1/node/mesh/export", req, &exported); err != nil {
			return err
		}
		if len(exported.Apps) == 0 && len(exported.Records) == 0 && len(exported.Deletions) == 0 &&
			len(exported.Names) == 0 {
			return nil
		}
		importedApps := meshAppsImport(s.Store.Database, ctx, s.Cfg.NodeRegistryPublicKey, policy, exported.Apps, baselineAuthenticationError)
		appCount, err := importedApps.Value, importedApps.Error
		if err != nil {
			return err
		}
		importedRecords := meshStoreImportEncryptedBatch(s.Store.Database, ctx, policy, exported.Records, exported.Deletions, s.Cfg.AccountStorageLimitBytes, s.Cfg.StoragePlansEnabled)
		applied, err := importedRecords.Value, importedRecords.Error
		if err != nil {
			return err
		}
		importedNames := trustStoreImportMeshNames(s.Store.Database, ctx, policy, exported.Spaces, exported.Names)
		nameCount, err := importedNames.Value, importedNames.Error
		if err != nil {
			return err
		}
		slog.Info("mesh peer pull applied changes", "peer", peer.Name, "url", baseURL,
			"apps", len(exported.Apps),
			"records", len(exported.Records), "deletions", len(exported.Deletions),
			"names", len(exported.Names), "applied", appCount+applied+nameCount)
		lastCursor := exported.NextCursor
		if lastCursor == "" {
			lastSeq := int64(0)
			for _, record := range exported.Records {
				if record.MeshVersion > lastSeq {
					lastSeq = record.MeshVersion
				}
			}
			for _, deletion := range exported.Deletions {
				if deletion.MeshVersion > lastSeq {
					lastSeq = deletion.MeshVersion
				}
			}
			encodedCursor := meshCursorEncode(MeshCursor{Seq: lastSeq})
			lastCursor, err = encodedCursor.Value, encodedCursor.Error
			if err != nil {
				return err
			}
		}
		if err := meshStoreSaveCursor(s.Store.Database, ctx, peerKey, lastCursor); err != nil {
			return err
		}
		if !exported.Truncated || exported.NextCursor == "" {
			return nil
		}
		cursor = exported.NextCursor
	}
}

func (s *Server) baselineMeshPostNodeMeshJSON(ctx context.Context, peerNodeID, target string, req any, resp any) error {
	body, err := json.Marshal(req)
	if err != nil {
		return err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if peerNodeID != "" {
		peerinfo.Sign(s.Node.ID, s.Node.PrivateKey, httpReq, body)
	} else {
		httpReq.Header.Set("Authorization", "Bearer "+s.Cfg.NodeSyncToken)
	}
	client := &http.Client{Timeout: 20 * time.Second}
	httpResp, err := client.Do(httpReq)
	if err != nil {
		return err
	}
	defer dbutil.IgnoreCleanupError(httpResp.Body.Close)
	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(httpResp.Body, 2048))
		return fmt.Errorf("node mesh request failed: %s %s", httpResp.Status, strings.TrimSpace(string(data)))
	}
	if err := json.NewDecoder(httpResp.Body).Decode(resp); err != nil {
		return err
	}
	return nil
}

func baselineMeshEffectiveNodeSyncPolicy(policy *protocol.NodeSyncPolicy) protocol.NodeSyncPolicy {
	if policy == nil {
		return protocol.NodeSyncPolicy{}
	}
	return *policy
}
