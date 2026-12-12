package main

import (
	"log/slog"
	"strings"
)

type Social struct {
	Accounts      Accounts
	Notifications *SyncHub
}

type FriendCreateDecodeResult struct {
	Value FriendRequestCreateRequest
	Error Error
}

type ProfileStatsDecodeResult struct {
	Value ProfileStatsRequest
	Error Error
}

type FriendRequestPath struct {
	ID     string
	Action string
	Valid  bool
}

func socialHttpBearer(social Social, writer ResponseWriter, request *Request) UserAuthenticationResult {
	result := httpAuthBearerUser(social.Accounts.Database, request, social.Accounts.Configuration.TokenSecret)
	if result.Authentication.Error != nil || result.Authentication.Status != 0 {
		httpAuthRespond(writer, social.Accounts.Counters, result.Authentication)
	}
	return result
}

func socialHttpFailed(result UserAuthenticationResult) bool {
	return result.Authentication.Error != nil || result.Authentication.Status != 0
}

func socialHttpCache(social Social, context Context, userID string, kind string, value any) {
	marshaled := jsonMarshal(value)
	if marshaled.Error != nil {
		slog.Error("marshal social cache", "user", logSafetyLogText(userID), "kind", logSafetyLogText(kind), "error", marshaled.Error)
		return
	}
	written := socialCacheSet(social.Accounts.Database, context, userID, kind, marshaled.Value)
	if written.Error != nil {
		slog.Error("write social cache", "user", logSafetyLogText(userID), "kind", logSafetyLogText(kind), "error", written.Error)
		return
	}
	if written.Applied > 0 {
		syncHubPublish(social.Notifications, userID, 0)
	}
}

func socialHttpGameMetric(metric string) bool {
	return metric == "achievements" || metric == "levels" || metric == "level" || metric == "score"
}

func socialHttpValidMetric(practice string, metric string) bool {
	if socialHttpGameMetric(metric) {
		return identityValidNamespace(practice)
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

func socialHttpParseRequestPath(path string) FriendRequestPath {
	var result FriendRequestPath
	rest := strings.TrimPrefix(path, "/api/v1/friends/requests/")
	if rest == path || rest == "" {
		return result
	}
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 2 && identityValidResourceID(parts[0]) && (parts[1] == "accept" || parts[1] == "decline") {
		result.ID = parts[0]
		result.Action = parts[1]
		result.Valid = true
	}
	return result
}

func socialHttpReadCreate(writer ResponseWriter, request *Request, limit int64) FriendCreateDecodeResult {
	var result FriendCreateDecodeResult
	read := httpBodyReadJSON(writer, request, limit)
	result.Error = read.Error
	if result.Error != nil {
		return result
	}
	if jsonUnmarshal(read.Value, &result.Value) !=
		nil {
		result.Error = errorsNew("invalid json")
		return result
	}
	result.Value.Target = strings.TrimSpace(result.Value.Target)
	if result.Value.Target == "" {
		result.Error = errorsNew("target required")
	}
	return result
}

func socialHttpReadStats(writer ResponseWriter, request *Request, limit int64) ProfileStatsDecodeResult {
	var result ProfileStatsDecodeResult
	read := httpBodyReadJSON(writer, request, limit)
	result.Error = read.Error
	if result.Error != nil {
		return result
	}
	if jsonUnmarshal(read.Value, &result.Value) !=
		nil {
		result.Error = errorsNew("invalid json")
		return result
	}
	result.Value.App = strings.TrimSpace(result.Value.App)
	if !identityValidNamespace(result.Value.App) {
		result.Error = errorsNew("invalid app")
		return result
	}
	if len(result.Value.Metrics) > 100 {
		result.Error = errorsNew("too many metrics")
		return result
	}
	var index int64 = 0
	for index < int64(len(result.Value.Metrics)) {
		(result.Value.Metrics[index]).Practice = strings.TrimSpace((result.Value.Metrics[index]).Practice)
		(result.Value.Metrics[index]).Metric = strings.TrimSpace((result.Value.Metrics[index]).Metric)
		(result.Value.Metrics[index]).Label = strings.TrimSpace((result.Value.Metrics[index]).Label)
		if !identityValidNamespace((result.Value.Metrics[index]).Practice) || !identityValidNamespace((result.Value.Metrics[index]).Metric) {
			result.Error = errorsNew("invalid metric")
			return result
		}
		index++
	}
	return result
}

func socialHttpFriends(social Social, writer ResponseWriter, request *Request) {
	user := socialHttpBearer(social, writer, request)
	if socialHttpFailed(user) {
		return
	}
	listed := friendStoreFriends(social.Accounts.Database, httpContext(request), user.Value)
	if listed.Error != nil {
		slog.Error("list friends", "user", logSafetyLogText(user.Value), "error", listed.Error)
		responseError(writer, 500, "friends failed")
		return
	}
	var output FriendsResponse
	output.Friends = listed.Value
	socialHttpCache(social, httpContext(request), user.Value, "friends.list", output)
	responseJSON(writer, 200, output)
}

func socialHttpRemoveFriend(social Social, writer ResponseWriter, request *Request) {
	user := socialHttpBearer(social, writer, request)
	if socialHttpFailed(user) {
		return
	}
	friendID := strings.ToLower(strings.Trim(strings.TrimPrefix(urlPath(httpRequestURL(request)), "/api/v1/friends/"), "/"))
	if !identityValidUserID(friendID) {
		responseError(writer, 404, "friend not found")
		return
	}
	err := friendStoreRemove(social.Accounts.Database, httpContext(request), user.Value, friendID)
	if err != nil {
		slog.Error("remove friend", "user", logSafetyLogText(user.Value), "friend", logSafetyLogText(friendID), "error", err)
		responseError(writer, 500, "friend remove failed")
		return
	}
	syncHubPublish(social.Notifications, user.Value, 0)
	syncHubPublish(social.Notifications, friendID, 0)
	var output map[string]string
	var value_1 = &output
	value_2 := "status"
	value_3 := "removed"
	if (*value_1) == nil {
		(*value_1) = make(map[string]string)
	}
	(*value_1)[value_2] = value_3
	responseJSON(writer, 200, output)
}

func socialHttpRequests(social Social, writer ResponseWriter, request *Request) {
	user := socialHttpBearer(social, writer, request)
	if socialHttpFailed(user) {
		return
	}
	listed := friendStoreRequests(social.Accounts.Database, httpContext(request), user.Value)
	if listed.Error != nil {
		slog.Error("list friend requests", "user", logSafetyLogText(user.Value), "error", listed.Error)
		responseError(writer, 500, "friend requests failed")
		return
	}
	var output FriendRequestsResponse
	output.Incoming = listed.Incoming
	output.Outgoing = listed.Outgoing
	socialHttpCache(social, httpContext(request), user.Value, "friends.requests", output)
	responseJSON(writer, 200, output)
}

func socialHttpCreateRequest(social Social, writer ResponseWriter, request *Request) {
	user := socialHttpBearer(social, writer, request)
	if socialHttpFailed(user) {
		return
	}
	decoded := socialHttpReadCreate(writer, request, social.Accounts.Configuration.MaxBodyBytes)
	if decoded.Error != nil {
		responseError(writer, 400, errorsMessage(decoded.Error))
		return
	}
	target := accountLookupResolve(social.Accounts.Database, httpContext(request), decoded.Value.Target)
	if target.Error != nil {
		slog.Error("resolve friend target", "user", logSafetyLogText(user.Value), "error", target.Error)
		responseError(writer, 500, "friend request failed")
		return
	}
	if !target.Found {
		responseError(writer, 404, "friend target not found")
		return
	}
	identifier := resourceIdNew()
	if identifier.Error != nil {
		slog.Error("generate friend request id", "error", identifier.Error)
		responseError(writer, 500, "friend request failed")
		return
	}
	created := friendStoreCreateRequest(social.Accounts.Database, httpContext(request), identifier.Value, user.Value, target.Value)
	if created.Error != nil {
		message := errorsMessage(created.Error)
		if strings.Contains(message, "self") || strings.Contains(message, "already friends") {
			responseError(writer, 409, message)
			return
		}
		slog.Error("create friend request", "user", logSafetyLogText(user.Value), "target", logSafetyLogText(target.Value), "error", created.Error)
		responseError(writer, 500, "friend request failed")
		return
	}
	syncHubPublish(social.Notifications, user.Value, 0)
	syncHubPublish(social.Notifications, target.Value, 0)
	var output FriendRequestResponse
	output.Status = "ok"
	output.Request = created.Value
	responseJSON(writer, 201, output)
}

func socialHttpRequestAction(social Social, writer ResponseWriter, request *Request) {
	user := socialHttpBearer(social, writer, request)
	if socialHttpFailed(user) {
		return
	}
	path := socialHttpParseRequestPath(urlPath(httpRequestURL(request)))
	if !path.Valid {
		responseError(writer, 404, "friend request not found")
		return
	}
	var changed FriendRequestResult
	switch path.Action {
	case "accept":
		changed = friendStoreAccept(social.Accounts.Database, httpContext(request), user.Value, path.ID, social.Accounts.MissingUser)
	case "decline":
		changed = friendStoreDecline(social.Accounts.Database, httpContext(request), user.Value, path.ID, social.Accounts.MissingUser)
	default:
		responseError(writer, 404, "friend request not found")
		return
	}
	if errorsIs(changed.Error, sqlNoRows()) {
		responseError(writer, 404, "friend request not found")
		return
	}
	if errorsIs(changed.Error, social.Accounts.MissingUser) {
		responseError(writer, 403, "friend request not owned by user")
		return
	}
	if changed.Error != nil {
		message := errorsMessage(changed.Error)
		if strings.Contains(message, "not pending") {
			responseError(writer, 409, message)
			return
		}
		slog.Error("friend request action", "user", logSafetyLogText(user.Value), "request", logSafetyLogText(path.ID), "action", logSafetyLogText(path.Action), "error", changed.Error)
		responseError(writer, 500, "friend request failed")
		return
	}
	syncHubPublish(social.Notifications, changed.Value.RequesterUserID, 0)
	syncHubPublish(social.Notifications, changed.Value.TargetUserID, 0)
	var output FriendRequestResponse
	output.Status = changed.Value.Status
	output.Request = changed.Value
	responseJSON(writer, 200, output)
}

func socialHttpPutStats(social Social, writer ResponseWriter, request *Request) {
	user := socialHttpBearer(social, writer, request)
	if socialHttpFailed(user) {
		return
	}
	decoded := socialHttpReadStats(writer, request, social.Accounts.Configuration.MaxBodyBytes)
	if decoded.Error != nil {
		responseError(writer, 400, errorsMessage(decoded.Error))
		return
	}
	written := friendStoreUpsertStats(social.Accounts.Database, httpContext(request), user.Value, decoded.Value.App, decoded.Value.Metrics)
	if written.Error != nil {
		slog.Error("upsert profile stats", "user", logSafetyLogText(user.Value), "app", logSafetyLogText(decoded.Value.App), "error", written.Error)
		responseError(writer, 500, "profile stats failed")
		return
	}
	if written.Applied > 0 {
		syncHubPublish(social.Notifications, user.Value, 0)
		listed := friendStoreFriends(social.Accounts.Database, httpContext(request), user.Value)
		if listed.Error == nil {
			for _, friend := range listed.Value {
				syncHubPublish(social.Notifications, friend.UserIDHash, 0)
			}
		} else {
			slog.Error("notify profile stats friends", "user", logSafetyLogText(user.Value), "error", listed.Error)
		}
	}
	var output ProfileStatsResponse
	output.Status = "ok"
	output.Applied = written.Applied
	responseJSON(writer, 200, output)
}

func socialHttpFriendStats(social Social, writer ResponseWriter, request *Request) {
	user := socialHttpBearer(social, writer, request)
	if socialHttpFailed(user) {
		return
	}
	query := urlQuery(httpRequestURL(request))
	app := strings.TrimSpace(urlValue(query, "app"))
	practice := strings.TrimSpace(urlValue(query, "practice"))
	metric := strings.TrimSpace(urlValue(query, "metric"))
	if !identityValidNamespace(app) || !identityValidNamespace(practice) || !identityValidNamespace(metric) || !socialHttpValidMetric(practice, metric) {
		responseError(writer, 400, "invalid stats query")
		return
	}
	listed := leaderboardFriends(social.Accounts.Database, httpContext(request), user.Value, app, practice, metric)
	if listed.Error != nil {
		slog.Error("friend stats", "user", logSafetyLogText(user.Value), "app", logSafetyLogText(app), "practice", logSafetyLogText(practice), "metric", logSafetyLogText(metric), "error", listed.Error)
		responseError(writer, 500, "friend stats failed")
		return
	}
	var output FriendStatsResponse
	output.Rows = listed.Value
	parts := []string{"leaderboard", app, practice, metric}
	socialHttpCache(social, httpContext(request), user.Value, strings.Join(parts, "."), output)
	responseJSON(writer, 200, output)
}
