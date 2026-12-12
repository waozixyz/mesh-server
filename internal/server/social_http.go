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

type Social struct {
	Accounts      Accounts
	Notifications *records.SyncHub
}

type FriendCreateDecodeResult struct {
	Value protocol.FriendRequestCreateRequest
	Error error
}

type ProfileStatsDecodeResult struct {
	Value protocol.ProfileStatsRequest
	Error error
}

type FriendRequestPath struct {
	ID     string
	Action string
	Valid  bool
}

func socialHTTPBearer(social Social, writer http.ResponseWriter, request *http.Request) authn.UserAuthenticationResult {
	result := authn.BearerUser(social.Accounts.Database, request, social.Accounts.Configuration.TokenSecret)
	if result.Authentication.Error != nil || result.Authentication.Status != 0 {
		authn.Respond(writer, social.Accounts.Counters, result.Authentication)
	}
	return result
}

func socialHTTPFailed(result authn.UserAuthenticationResult) bool {
	return result.Authentication.Error != nil || result.Authentication.Status != 0
}

func socialHTTPCache(social Social, ctx context.Context, userID string, kind string, value any) {
	marshaled := wire.MarshalJSON(value)
	if marshaled.Error != nil {
		slog.Error("marshal social cache", "user", transport.LogText(userID), "kind", transport.LogText(kind), "error", marshaled.Error)
		return
	}
	written := socialCacheSet(social.Accounts.Database, ctx, userID, kind, marshaled.Value)
	if written.Error != nil {
		slog.Error("write social cache", "user", transport.LogText(userID), "kind", transport.LogText(kind), "error", written.Error)
		return
	}
	if written.Applied > 0 {
		records.SyncHubPublish(social.Notifications, userID, 0)
	}
}

func socialHTTPGameMetric(metric string) bool {
	return metric == "achievements" || metric == "levels" || metric == "level" || metric == "score"
}

func socialHTTPValidMetric(practice string, metric string) bool {
	if socialHTTPGameMetric(metric) {
		return wire.ValidNamespace(practice)
	}
	if practice == "whm" {
		return metric == "streak" || metric == "avg_hold"
	}
	if practice == "meditation" {
		return metric == "streak" || metric == "avg_time"
	}
	if practice == "sun_salutation" || practice == "patterns" || practice == "tai_chi" || practice == "astral_projection" || practice == "workout" {
		return metric == "streak"
	}
	return false
}

func socialHTTPParseRequestPath(path string) FriendRequestPath {
	var result FriendRequestPath
	rest := strings.TrimPrefix(path, "/api/v1/friends/requests/")
	if rest == path || rest == "" {
		return result
	}
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 2 && wire.ValidResourceID(parts[0]) && (parts[1] == "accept" || parts[1] == "decline") {
		result.ID = parts[0]
		result.Action = parts[1]
		result.Valid = true
	}
	return result
}

func socialHTTPReadCreate(writer http.ResponseWriter, request *http.Request, limit int64) FriendCreateDecodeResult {
	var result FriendCreateDecodeResult
	read := transport.ReadJSON(writer, request, limit)
	result.Error = read.Error
	if result.Error != nil {
		return result
	}
	if json.Unmarshal(read.Value, &result.Value) != nil {
		result.Error = errors.New("invalid json")
		return result
	}
	result.Value.Target = strings.TrimSpace(result.Value.Target)
	if result.Value.Target == "" {
		result.Error = errors.New("target required")
	}
	return result
}

func socialHTTPReadStats(writer http.ResponseWriter, request *http.Request, limit int64) ProfileStatsDecodeResult {
	var result ProfileStatsDecodeResult
	read := transport.ReadJSON(writer, request, limit)
	result.Error = read.Error
	if result.Error != nil {
		return result
	}
	if json.Unmarshal(read.Value, &result.Value) != nil {
		result.Error = errors.New("invalid json")
		return result
	}
	result.Value.App = strings.TrimSpace(result.Value.App)
	if !wire.ValidNamespace(result.Value.App) {
		result.Error = errors.New("invalid app")
		return result
	}
	if len(result.Value.Metrics) > 100 {
		result.Error = errors.New("too many metrics")
		return result
	}
	var index int64 = 0
	for index < int64(len(result.Value.Metrics)) {
		(result.Value.Metrics[index]).Practice = strings.TrimSpace((result.Value.Metrics[index]).Practice)
		(result.Value.Metrics[index]).Metric = strings.TrimSpace((result.Value.Metrics[index]).Metric)
		(result.Value.Metrics[index]).Label = strings.TrimSpace((result.Value.Metrics[index]).Label)
		if !wire.ValidNamespace((result.Value.Metrics[index]).Practice) || !wire.ValidNamespace((result.Value.Metrics[index]).Metric) {
			result.Error = errors.New("invalid metric")
			return result
		}
		index++
	}
	return result
}

func socialHTTPFriends(social Social, writer http.ResponseWriter, request *http.Request) {
	user := socialHTTPBearer(social, writer, request)
	if socialHTTPFailed(user) {
		return
	}
	listed := friendStoreFriends(social.Accounts.Database, request.Context(), user.Value)
	if listed.Error != nil {
		slog.Error("list friends", "user", transport.LogText(user.Value), "error", listed.Error)
		transport.WriteError(writer, 500, "friends failed")
		return
	}
	var output protocol.FriendsResponse
	output.Friends = listed.Value
	socialHTTPCache(social, request.Context(), user.Value, "friends.list", output)
	transport.WriteJSON(writer, 200, output)
}

func socialHTTPRemoveFriend(social Social, writer http.ResponseWriter, request *http.Request) {
	user := socialHTTPBearer(social, writer, request)
	if socialHTTPFailed(user) {
		return
	}
	friendID := strings.ToLower(strings.Trim(strings.TrimPrefix(request.URL.Path, "/api/v1/friends/"), "/"))
	if !wire.ValidUserID(friendID) {
		transport.WriteError(writer, 404, "friend not found")
		return
	}
	err := friendStoreRemove(social.Accounts.Database, request.Context(), user.Value, friendID)
	if err != nil {
		slog.Error("remove friend", "user", transport.LogText(user.Value), "friend", transport.LogText(friendID), "error", err)
		transport.WriteError(writer, 500, "friend remove failed")
		return
	}
	records.SyncHubPublish(social.Notifications, user.Value, 0)
	records.SyncHubPublish(social.Notifications, friendID, 0)
	output := map[string]string{
		"status": "removed",
	}
	transport.WriteJSON(writer, 200, output)
}

func socialHTTPRequests(social Social, writer http.ResponseWriter, request *http.Request) {
	user := socialHTTPBearer(social, writer, request)
	if socialHTTPFailed(user) {
		return
	}
	listed := friendStoreRequests(social.Accounts.Database, request.Context(), user.Value)
	if listed.Error != nil {
		slog.Error("list friend requests", "user", transport.LogText(user.Value), "error", listed.Error)
		transport.WriteError(writer, 500, "friend requests failed")
		return
	}
	var output protocol.FriendRequestsResponse
	output.Incoming = listed.Incoming
	output.Outgoing = listed.Outgoing
	socialHTTPCache(social, request.Context(), user.Value, "friends.requests", output)
	transport.WriteJSON(writer, 200, output)
}

func socialHTTPCreateRequest(social Social, writer http.ResponseWriter, request *http.Request) {
	user := socialHTTPBearer(social, writer, request)
	if socialHTTPFailed(user) {
		return
	}
	decoded := socialHTTPReadCreate(writer, request, social.Accounts.Configuration.MaxBodyBytes)
	if decoded.Error != nil {
		transport.WriteError(writer, 400, decoded.Error.Error())
		return
	}
	target := accountLookupResolve(social.Accounts.Database, request.Context(), decoded.Value.Target)
	if target.Error != nil {
		slog.Error("resolve friend target", "user", transport.LogText(user.Value), "error", target.Error)
		transport.WriteError(writer, 500, "friend request failed")
		return
	}
	if !target.Found {
		transport.WriteError(writer, 404, "friend target not found")
		return
	}
	identifier := protocol.ResourceIdNew()
	if identifier.Error != nil {
		slog.Error("generate friend request id", "error", identifier.Error)
		transport.WriteError(writer, 500, "friend request failed")
		return
	}
	created := friendStoreCreateRequest(social.Accounts.Database, request.Context(), identifier.Value, user.Value, target.Value)
	if created.Error != nil {
		message := created.Error.Error()
		if strings.Contains(message, "self") || strings.Contains(message, "already friends") {
			transport.WriteError(writer, 409, message)
			return
		}
		slog.Error("create friend request", "user", transport.LogText(user.Value), "target", transport.LogText(target.Value), "error", created.Error)
		transport.WriteError(writer, 500, "friend request failed")
		return
	}
	records.SyncHubPublish(social.Notifications, user.Value, 0)
	records.SyncHubPublish(social.Notifications, target.Value, 0)
	var output protocol.FriendRequestResponse
	output.Status = "ok"
	output.Request = created.Value
	transport.WriteJSON(writer, 201, output)
}

func socialHTTPRequestAction(social Social, writer http.ResponseWriter, request *http.Request) {
	user := socialHTTPBearer(social, writer, request)
	if socialHTTPFailed(user) {
		return
	}
	path := socialHTTPParseRequestPath(request.URL.Path)
	if !path.Valid {
		transport.WriteError(writer, 404, "friend request not found")
		return
	}
	var changed FriendRequestResult
	switch path.Action {
	case "accept":
		changed = friendStoreAccept(social.Accounts.Database, request.Context(), user.Value, path.ID, social.Accounts.MissingUser)
	case "decline":
		changed = friendStoreDecline(social.Accounts.Database, request.Context(), user.Value, path.ID, social.Accounts.MissingUser)
	default:
		transport.WriteError(writer, 404, "friend request not found")
		return
	}
	if errors.Is(changed.Error, sql.ErrNoRows) {
		transport.WriteError(writer, 404, "friend request not found")
		return
	}
	if errors.Is(changed.Error, social.Accounts.MissingUser) {
		transport.WriteError(writer, 403, "friend request not owned by user")
		return
	}
	if changed.Error != nil {
		message := changed.Error.Error()
		if strings.Contains(message, "not pending") {
			transport.WriteError(writer, 409, message)
			return
		}
		slog.Error("friend request action", "user", transport.LogText(user.Value), "request", transport.LogText(path.ID), "action", transport.LogText(path.Action), "error", changed.Error)
		transport.WriteError(writer, 500, "friend request failed")
		return
	}
	records.SyncHubPublish(social.Notifications, changed.Value.RequesterUserID, 0)
	records.SyncHubPublish(social.Notifications, changed.Value.TargetUserID, 0)
	var output protocol.FriendRequestResponse
	output.Status = changed.Value.Status
	output.Request = changed.Value
	transport.WriteJSON(writer, 200, output)
}

func socialHTTPPutStats(social Social, writer http.ResponseWriter, request *http.Request) {
	user := socialHTTPBearer(social, writer, request)
	if socialHTTPFailed(user) {
		return
	}
	decoded := socialHTTPReadStats(writer, request, social.Accounts.Configuration.MaxBodyBytes)
	if decoded.Error != nil {
		transport.WriteError(writer, 400, decoded.Error.Error())
		return
	}
	written := friendStoreUpsertStats(social.Accounts.Database, request.Context(), user.Value, decoded.Value.App, decoded.Value.Metrics)
	if written.Error != nil {
		slog.Error("upsert profile stats", "user", transport.LogText(user.Value), "app", transport.LogText(decoded.Value.App), "error", written.Error)
		transport.WriteError(writer, 500, "profile stats failed")
		return
	}
	if written.Applied > 0 {
		records.SyncHubPublish(social.Notifications, user.Value, 0)
		listed := friendStoreFriends(social.Accounts.Database, request.Context(), user.Value)
		if listed.Error == nil {
			for _, friend := range listed.Value {
				records.SyncHubPublish(social.Notifications, friend.UserIDHash, 0)
			}
		} else {
			slog.Error("notify profile stats friends", "user", transport.LogText(user.Value), "error", listed.Error)
		}
	}
	var output protocol.ProfileStatsResponse
	output.Status = "ok"
	output.Applied = written.Applied
	transport.WriteJSON(writer, 200, output)
}

func socialHTTPFriendStats(social Social, writer http.ResponseWriter, request *http.Request) {
	user := socialHTTPBearer(social, writer, request)
	if socialHTTPFailed(user) {
		return
	}
	query := request.URL.Query()
	app := strings.TrimSpace(query.Get("app"))
	practice := strings.TrimSpace(query.Get("practice"))
	metric := strings.TrimSpace(query.Get("metric"))
	if !wire.ValidNamespace(app) || !wire.ValidNamespace(practice) || !wire.ValidNamespace(metric) || !socialHTTPValidMetric(practice, metric) {
		transport.WriteError(writer, 400, "invalid stats query")
		return
	}
	listed := leaderboardFriends(social.Accounts.Database, request.Context(), user.Value, app, practice, metric)
	if listed.Error != nil {
		slog.Error("friend stats", "user", transport.LogText(user.Value), "app", transport.LogText(app), "practice", transport.LogText(practice), "metric", transport.LogText(metric), "error", listed.Error)
		transport.WriteError(writer, 500, "friend stats failed")
		return
	}
	var output protocol.FriendStatsResponse
	output.Rows = listed.Value
	parts := []string{"leaderboard", app, practice, metric}
	socialHTTPCache(social, request.Context(), user.Value, strings.Join(parts, "."), output)
	transport.WriteJSON(writer, 200, output)
}
