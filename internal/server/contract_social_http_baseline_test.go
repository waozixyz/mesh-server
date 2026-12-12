// Original profile and friend HTTP handlers retained as a regression oracle.
package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"mesh/internal/authn"
	"mesh/internal/protocol"
	"mesh/internal/records"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

func (s *Server) baselineSocialHttpHandleAlias(w http.ResponseWriter, r *http.Request) {
	_, req, err := baselineSocialHttpReadAliasRequest(w, r, s.Cfg.MaxBodyBytes)
	if err != nil {
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := baselineSocialHttpApplyHeaderUser(r, &req.UserIDHash); err != nil {
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	tokenUser, err := s.baselineAuthenticateToken(r)
	if err != nil {
		s.baselineWriteAuthError(w, err)
		return
	}
	if tokenUser != req.UserIDHash {
		transport.WriteError(w, http.StatusUnauthorized, "token user mismatch")
		return
	}
	alias := baselineSocialHttpNormalizeAlias(req.Alias)
	if !wire.ValidAccountAlias(alias) {
		transport.WriteError(w, http.StatusBadRequest, "invalid alias")
		return
	}
	if err := s.Store.baselineSocialSetAccountAlias(r.Context(), req.UserIDHash, alias); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			transport.WriteError(w, http.StatusConflict, "alias unavailable")
			return
		}
		if errors.Is(err, ErrSyncUserNotFound) {
			transport.WriteError(w, http.StatusNotFound, "sync account not found")
			return
		}
		slog.Error("set account alias", "user", transport.LogText(req.UserIDHash), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "alias failed")
		return
	}
	transport.WriteJSON(w, http.StatusOK, protocol.AliasResponse{Status: "ok", Alias: alias})
}

func (s *Server) baselineSocialHttpHandleProfileIcon(w http.ResponseWriter, r *http.Request) {
	_, req, err := baselineSocialHttpReadProfileIconRequest(w, r, s.Cfg.MaxBodyBytes)
	if err != nil {
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := baselineSocialHttpApplyHeaderUser(r, &req.UserIDHash); err != nil {
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	tokenUser, err := s.baselineAuthenticateToken(r)
	if err != nil {
		s.baselineWriteAuthError(w, err)
		return
	}
	if tokenUser != req.UserIDHash {
		transport.WriteError(w, http.StatusUnauthorized, "token user mismatch")
		return
	}
	if !baselineSocialHttpValidProfileIcon(req.ProfileIcon) {
		transport.WriteError(w, http.StatusBadRequest, "invalid profile_icon")
		return
	}
	if err := s.Store.baselineSocialSetAccountProfileIcon(r.Context(), req.UserIDHash, req.ProfileIcon); err != nil {
		if errors.Is(err, ErrSyncUserNotFound) {
			transport.WriteError(w, http.StatusNotFound, "sync account not found")
			return
		}
		slog.Error("set profile icon", "user", transport.LogText(req.UserIDHash), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "profile icon failed")
		return
	}
	transport.WriteJSON(w, http.StatusOK, protocol.ProfileIconResponse{Status: "ok", ProfileIcon: req.ProfileIcon})
}

func (s *Server) baselineSocialHttpHandleFriends(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.baselineBearerUser(w, r)
	if !ok {
		return
	}
	friends, err := s.Store.baselineSocialListFriends(r.Context(), userID)
	if err != nil {
		slog.Error("list friends", "user", transport.LogText(userID), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "friends failed")
		return
	}
	response := protocol.FriendsResponse{Friends: friends}
	s.baselineSocialHttpCacheSocialSnapshot(r.Context(), userID, "friends.list", response)
	transport.WriteJSON(w, http.StatusOK, response)
}

func (s *Server) baselineSocialHttpHandleFriendRoute(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.baselineBearerUser(w, r)
	if !ok {
		return
	}
	friendID := strings.TrimPrefix(r.URL.Path, "/api/v1/friends/")
	friendID = strings.ToLower(strings.Trim(friendID, "/"))
	if !wire.ValidUserID(friendID) {
		transport.WriteError(w, http.StatusNotFound, "friend not found")
		return
	}
	if err := s.Store.baselineSocialRemoveFriend(r.Context(), userID, friendID); err != nil {
		slog.Error("remove friend", "user", transport.LogText(userID), "friend", transport.LogText(friendID), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "friend remove failed")
		return
	}
	records.SyncHubPublish(s.SyncHub, userID, 0)
	records.SyncHubPublish(s.SyncHub, friendID, 0)
	transport.WriteJSON(w, http.StatusOK, map[string]string{"status": "removed"})
}

func (s *Server) baselineSocialHttpHandleFriendRequests(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.baselineBearerUser(w, r)
	if !ok {
		return
	}
	incoming, outgoing, err := s.Store.baselineSocialListFriendRequests(r.Context(), userID)
	if err != nil {
		slog.Error("list friend requests", "user", transport.LogText(userID), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "friend requests failed")
		return
	}
	response := protocol.FriendRequestsResponse{Incoming: incoming, Outgoing: outgoing}
	s.baselineSocialHttpCacheSocialSnapshot(r.Context(), userID, "friends.requests", response)
	transport.WriteJSON(w, http.StatusOK, response)
}

func (s *Server) baselineSocialHttpHandleFriendRequestCreate(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.baselineBearerUser(w, r)
	if !ok {
		return
	}
	req, err := baselineSocialHttpReadFriendRequestCreateRequest(w, r, s.Cfg.MaxBodyBytes)
	if err != nil {
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	target, found, err := s.Store.baselineSocialResolveAccountRef(r.Context(), req.Target)
	if err != nil {
		slog.Error("resolve friend target", "user", transport.LogText(userID), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "friend request failed")
		return
	}
	if !found {
		transport.WriteError(w, http.StatusNotFound, "friend target not found")
		return
	}
	resource := protocol.ResourceIdNew()
	id, err := resource.Value, resource.Error
	if err != nil {
		slog.Error("generate friend request id", "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "friend request failed")
		return
	}
	item, err := s.Store.baselineSocialCreateFriendRequest(r.Context(), id, userID, target)
	if err != nil {
		if strings.Contains(err.Error(), "self") || strings.Contains(err.Error(), "already friends") {
			transport.WriteError(w, http.StatusConflict, err.Error())
			return
		}
		slog.Error("create friend request", "user", transport.LogText(userID), "target", transport.LogText(target), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "friend request failed")
		return
	}
	records.SyncHubPublish(s.SyncHub, userID, 0)
	records.SyncHubPublish(s.SyncHub, target, 0)
	transport.WriteJSON(w, http.StatusCreated, protocol.FriendRequestResponse{Status: "ok", Request: item})
}

func (s *Server) baselineSocialHttpHandleFriendRequestRoute(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.baselineBearerUser(w, r)
	if !ok {
		return
	}
	requestID, action, ok := baselineSocialHttpParseFriendRequestPath(r.URL.Path)
	if !ok {
		transport.WriteError(w, http.StatusNotFound, "friend request not found")
		return
	}
	var item protocol.FriendRequest
	var err error
	switch action {
	case "accept":
		item, err = s.Store.baselineSocialAcceptFriendRequest(r.Context(), userID, requestID)
	case "decline":
		item, err = s.Store.baselineSocialDeclineFriendRequest(r.Context(), userID, requestID)
	default:
		transport.WriteError(w, http.StatusNotFound, "friend request not found")
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		transport.WriteError(w, http.StatusNotFound, "friend request not found")
		return
	}
	if errors.Is(err, ErrSyncUserNotFound) {
		transport.WriteError(w, http.StatusForbidden, "friend request not owned by user")
		return
	}
	if err != nil {
		if strings.Contains(err.Error(), "not pending") {
			transport.WriteError(w, http.StatusConflict, err.Error())
			return
		}
		slog.Error("friend request action", "user", transport.LogText(userID), "request", transport.LogText(requestID), "action", transport.LogText(action), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "friend request failed")
		return
	}
	records.SyncHubPublish(s.SyncHub, item.RequesterUserID, 0)
	records.SyncHubPublish(s.SyncHub, item.TargetUserID, 0)
	transport.WriteJSON(w, http.StatusOK, protocol.FriendRequestResponse{Status: item.Status, Request: item})
}

func (s *Server) baselineSocialHttpHandleProfileStatsPut(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.baselineBearerUser(w, r)
	if !ok {
		return
	}
	req, err := baselineSocialHttpReadProfileStatsRequest(w, r, s.Cfg.MaxBodyBytes)
	if err != nil {
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	applied, err := s.Store.baselineSocialUpsertProfileStats(r.Context(), userID, req.App, req.Metrics)
	if err != nil {
		slog.Error("upsert profile stats", "user", transport.LogText(userID), "app", transport.LogText(req.App), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "profile stats failed")
		return
	}
	if applied > 0 {
		records.SyncHubPublish(s.SyncHub, userID, 0)
		if friends, err := s.Store.baselineSocialListFriends(r.Context(), userID); err == nil {
			for _, friend := range friends {
				records.SyncHubPublish(s.SyncHub, friend.UserIDHash, 0)
			}
		} else {
			slog.Error("notify profile stats friends", "user", transport.LogText(userID), "error", err)
		}
	}
	transport.WriteJSON(w, http.StatusOK, protocol.ProfileStatsResponse{Status: "ok", Applied: applied})
}

func (s *Server) baselineSocialHttpHandleFriendStats(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.baselineBearerUser(w, r)
	if !ok {
		return
	}
	app := strings.TrimSpace(r.URL.Query().Get("app"))
	practice := strings.TrimSpace(r.URL.Query().Get("practice"))
	metric := strings.TrimSpace(r.URL.Query().Get("metric"))
	if !wire.ValidNamespace(app) || !wire.ValidNamespace(practice) || !wire.ValidNamespace(metric) ||
		!baselineSocialHttpValidLeaderboardMetric(practice, metric) {
		transport.WriteError(w, http.StatusBadRequest, "invalid stats query")
		return
	}
	rows, err := s.Store.baselineLeaderboardFriendStats(r.Context(), userID, app, practice, metric)
	if err != nil {
		slog.Error("friend stats", "user", transport.LogText(userID), "app", transport.LogText(app), "practice", transport.LogText(practice), "metric", transport.LogText(metric), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "friend stats failed")
		return
	}
	response := protocol.FriendStatsResponse{Rows: rows}
	s.baselineSocialHttpCacheSocialSnapshot(r.Context(), userID,
		"leaderboard."+app+"."+practice+"."+metric, response)
	transport.WriteJSON(w, http.StatusOK, response)
}

func (s *Server) baselineSocialHttpCacheSocialSnapshot(ctx context.Context, userID, kind string, value any) {
	payload, err := json.Marshal(value)
	if err != nil {
		slog.Error("marshal social cache", "user", transport.LogText(userID), "kind", transport.LogText(kind), "error", err)
		return
	}
	applied, err := s.Store.baselineSnapshotSet(ctx, userID, kind, payload)
	if err != nil {
		slog.Error("write social cache", "user", transport.LogText(userID), "kind", transport.LogText(kind), "error", err)
		return
	}
	if applied > 0 {
		records.SyncHubPublish(s.SyncHub, userID, 0)
	}
}

func baselineSocialHttpNormalizeAlias(alias string) string {
	alias = strings.ToLower(strings.TrimSpace(alias))
	alias = strings.TrimPrefix(alias, "@")
	return alias
}

func baselineSocialHttpValidProfileIcon(profileIcon int) bool {
	return profileIcon >= protocol.ProfileIconNone && profileIcon <= protocol.ProfileIconTree5
}

func baselineSocialHttpValidLeaderboardMetric(practice, metric string) bool {
	switch practice {
	case "whm":
		return metric == "streak" || metric == "avg_hold"
	case "meditation":
		return metric == "streak" || metric == "avg_time"
	case "sun_salutation", "patterns", "tai_chi", "astral_projection", "workout":
		return metric == "streak"
	default:
		return false
	}
}

func baselineSocialHttpApplyHeaderUser(r *http.Request, bodyUser *string) error {
	userHeader := authn.UserHeader(r)
	headerUser, headerName := userHeader.Value, userHeader.Name
	if headerUser == "" {
		return errors.New("missing X-Mesh-User")
	}
	if *bodyUser == "" {
		*bodyUser = headerUser
		return nil
	}
	*bodyUser = strings.ToLower(strings.TrimSpace(*bodyUser))
	if *bodyUser != headerUser {
		return errors.New(headerName + " does not match user_id_hash")
	}
	return nil
}

func baselineSocialHttpReadAliasRequest(w http.ResponseWriter, r *http.Request, maxBody int64) ([]byte, protocol.AliasRequest, error) {
	var req protocol.AliasRequest
	bodyResult := transport.ReadJSON(w, r, maxBody)
	body, err := bodyResult.Value, bodyResult.Error
	if err != nil {
		return nil, req, err
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, req, errors.New("invalid json")
	}
	req.UserIDHash = strings.ToLower(strings.TrimSpace(req.UserIDHash))
	req.Alias = baselineSocialHttpNormalizeAlias(req.Alias)
	return body, req, nil
}

func baselineSocialHttpReadProfileIconRequest(w http.ResponseWriter, r *http.Request, maxBody int64) ([]byte, protocol.ProfileIconRequest, error) {
	var req protocol.ProfileIconRequest
	bodyResult := transport.ReadJSON(w, r, maxBody)
	body, err := bodyResult.Value, bodyResult.Error
	if err != nil {
		return nil, req, err
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, req, errors.New("invalid json")
	}
	req.UserIDHash = strings.ToLower(strings.TrimSpace(req.UserIDHash))
	return body, req, nil
}

func baselineSocialHttpReadFriendRequestCreateRequest(w http.ResponseWriter, r *http.Request, maxBody int64) (protocol.FriendRequestCreateRequest, error) {
	var req protocol.FriendRequestCreateRequest
	bodyResult := transport.ReadJSON(w, r, maxBody)
	body, err := bodyResult.Value, bodyResult.Error
	if err != nil {
		return req, err
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return req, errors.New("invalid json")
	}
	req.Target = strings.TrimSpace(req.Target)
	if req.Target == "" {
		return req, errors.New("target required")
	}
	return req, nil
}

func baselineSocialHttpReadProfileStatsRequest(w http.ResponseWriter, r *http.Request, maxBody int64) (protocol.ProfileStatsRequest, error) {
	var req protocol.ProfileStatsRequest
	bodyResult := transport.ReadJSON(w, r, maxBody)
	body, err := bodyResult.Value, bodyResult.Error
	if err != nil {
		return req, err
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return req, errors.New("invalid json")
	}
	req.App = strings.TrimSpace(req.App)
	if !wire.ValidNamespace(req.App) {
		return req, errors.New("invalid app")
	}
	if len(req.Metrics) > 100 {
		return req, errors.New("too many metrics")
	}
	for i := range req.Metrics {
		req.Metrics[i].Practice = strings.TrimSpace(req.Metrics[i].Practice)
		req.Metrics[i].Metric = strings.TrimSpace(req.Metrics[i].Metric)
		req.Metrics[i].Label = strings.TrimSpace(req.Metrics[i].Label)
		if !wire.ValidNamespace(req.Metrics[i].Practice) || !wire.ValidNamespace(req.Metrics[i].Metric) {
			return req, errors.New("invalid metric")
		}
	}
	return req, nil
}

func baselineSocialHttpParseFriendRequestPath(path string) (requestID string, action string, ok bool) {
	const prefix = "/api/v1/friends/requests/"
	rest := strings.TrimPrefix(path, prefix)
	if rest == path || rest == "" {
		return "", "", false
	}
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 2 && wire.ValidResourceID(parts[0]) && (parts[1] == "accept" || parts[1] == "decline") {
		return parts[0], parts[1], true
	}
	return "", "", false
}
