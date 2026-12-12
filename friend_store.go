package main

import "strings"

type FriendRequestResult struct {
	Value FriendRequest
	Found bool
	Error Error
}

type FriendRequestsResult struct {
	Incoming []FriendRequest
	Outgoing []FriendRequest
	Error    Error
}

type FriendsResult struct {
	Value []Friend
	Error Error
}

type SocialResult struct {
	Value []SocialSnapshot
	Error Error
}

type ProfileStatsResult struct {
	Applied int
	Error   Error
}

type RequestListResult struct {
	Value []FriendRequest
	Error Error
}

type UserPair struct {
	First  string
	Second string
}

func friendStorePair(first string, second string) UserPair {
	var result UserPair
	result.First = first
	result.Second = second
	if strings.Compare(second, first) < 0 {
		result.First = second
		result.Second = first
	}
	return result
}

func friendStoreFailure(err Error) FriendRequestResult {
	var result FriendRequestResult
	result.Error = err
	return result
}

func friendStoreDestinations(request *FriendRequest) [8]any {
	var values [8]any
	values[0] = &request.ID
	values[1] = &request.RequesterUserID
	values[2] = &request.RequesterAlias
	values[3] = &request.TargetUserID
	values[4] = &request.TargetAlias
	values[5] = &request.Status
	values[6] = &request.CreatedAt
	values[7] = &request.UpdatedAt
	return values
}

func friendStoreReadRequest(row *Row) FriendRequestResult {
	var result FriendRequestResult
	destinations := friendStoreDestinations(&result.Value)
	result.Error = sqlScanRow(row, destinations[:8:8])
	result.Found = result.Error == nil
	return result
}

func friendStoreRequestByUsers(database *Database, context Context, requester string, target string) FriendRequestResult {
	var parts [2]string
	parts[0] = `SELECT fr.id,fr.requester_user_id_hash,COALESCE(ru.alias,''),fr.target_user_id_hash,COALESCE(tu.alias,''),fr.status,fr.created_at,fr.updated_at
FROM server_friend_requests fr
JOIN server_users ru ON ru.user_id_hash=fr.requester_user_id_hash
JOIN server_users tu ON tu.user_id_hash=fr.target_user_id_hash
`
	parts[1] = "\nWHERE fr.requester_user_id_hash=?1 AND fr.target_user_id_hash=?2"
	var arguments [2]any
	arguments[0] = requester
	arguments[1] = target
	row := sqlQueryRow(database, context, strings.Join(parts[:2:2], ""), arguments[:2:2])
	return friendStoreReadRequest(row)
}

func friendStorePendingRequests(database *Database, context Context, userID string, condition string) RequestListResult {
	var result RequestListResult
	var parts [4]string
	parts[0] = `SELECT fr.id,fr.requester_user_id_hash,COALESCE(ru.alias,''),fr.target_user_id_hash,COALESCE(tu.alias,''),fr.status,fr.created_at,fr.updated_at
FROM server_friend_requests fr
JOIN server_users ru ON ru.user_id_hash=fr.requester_user_id_hash
JOIN server_users tu ON tu.user_id_hash=fr.target_user_id_hash
`
	parts[1] = "\nWHERE "
	parts[2] = condition
	parts[3] = " AND fr.status='pending'\nORDER BY fr.updated_at DESC"
	var arguments [1]any
	arguments[0] = userID
	queried := sqlQuery(database, context, strings.Join(parts[:4:4], ""), arguments[:1:1])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	result.Value = make([]FriendRequest, 0)
	for sqlNext(queried.Value) {
		var request FriendRequest
		destinations := friendStoreDestinations(&request)
		err := sqlScanRows(queried.Value, destinations[:8:8])
		if err != nil {
			result = RequestListResult{Error: err}
			cleanup_return_0 := result
			sqlCloseRows(queried.Value)
			return cleanup_return_0
		}
		result.Value = append(result.Value, request)
	}
	result.Error = sqlRowsError(queried.Value)
	cleanup_return_1 := result
	sqlCloseRows(queried.Value)
	return cleanup_return_1
}

func friendStoreCreateRequest(database *Database, context Context, id string, requester string, target string) FriendRequestResult {
	if requester == target {
		return friendStoreFailure(errorsNew("cannot friend self"))
	}
	pair := friendStorePair(requester, target)
	var arguments [4]any
	arguments[0] = pair.First
	arguments[1] = pair.Second
	var exists = 0
	var destinations [1]any
	destinations[0] = &exists
	row := sqlQueryRow(database, context, "SELECT EXISTS(SELECT 1 FROM server_friendships WHERE user_id_a=?1 AND user_id_b=?2)", arguments[:2:2])
	err := sqlScanRow(row, destinations[:1:1])
	if err != nil {
		return friendStoreFailure(err)
	}
	if exists != 0 {
		return friendStoreFailure(errorsNew("already friends"))
	}
	arguments[0] = id
	arguments[1] = requester
	arguments[2] = target
	arguments[3] = timeFormat(timeUTC(timeNow()), "2006-01-02T15:04:05Z07:00")
	query := `INSERT INTO server_friend_requests(id,requester_user_id_hash,target_user_id_hash,status,created_at,updated_at)
VALUES(?1,?2,?3,'pending',?4,?4)
ON CONFLICT(requester_user_id_hash,target_user_id_hash) DO UPDATE SET
    status=CASE WHEN server_friend_requests.status='declined' THEN 'pending' ELSE server_friend_requests.status END,
    updated_at=CASE WHEN server_friend_requests.status='declined' THEN excluded.updated_at ELSE server_friend_requests.updated_at END
`
	written := sqlExec(database, context, query, arguments[:4:4])
	if written.Error != nil {
		return friendStoreFailure(written.Error)
	}
	return friendStoreRequestByUsers(database, context, requester, target)
}

func friendStoreRequest(database *Database, context Context, id string) FriendRequestResult {
	var parts [2]string
	parts[0] = `SELECT fr.id,fr.requester_user_id_hash,COALESCE(ru.alias,''),fr.target_user_id_hash,COALESCE(tu.alias,''),fr.status,fr.created_at,fr.updated_at
FROM server_friend_requests fr
JOIN server_users ru ON ru.user_id_hash=fr.requester_user_id_hash
JOIN server_users tu ON tu.user_id_hash=fr.target_user_id_hash
`
	parts[1] = "\nWHERE fr.id=?1"
	var arguments [1]any
	arguments[0] = id
	row := sqlQueryRow(database, context, strings.Join(parts[:2:2], ""), arguments[:1:1])
	result := friendStoreReadRequest(row)
	if errorsIs(result.Error, sqlNoRows()) {
		result = FriendRequestResult{}
	}
	return result
}

func friendStoreRequests(database *Database, context Context, userID string) FriendRequestsResult {
	var result FriendRequestsResult
	incoming := friendStorePendingRequests(database, context, userID, "fr.target_user_id_hash=?1")
	result.Error = incoming.Error
	if result.Error != nil {
		return result
	}
	result.Incoming = incoming.Value
	outgoing := friendStorePendingRequests(database, context, userID, "fr.requester_user_id_hash=?1")
	result.Outgoing = outgoing.Value
	result.Error = outgoing.Error
	return result
}

func friendStoreAccept(database *Database, context Context, userID string, id string, missingUser Error) FriendRequestResult {
	opened := sqlBegin(database, context, nil)
	if opened.Error != nil {
		return friendStoreFailure(opened.Error)
	}
	var parts [2]string
	parts[0] = `SELECT fr.id,fr.requester_user_id_hash,COALESCE(ru.alias,''),fr.target_user_id_hash,COALESCE(tu.alias,''),fr.status,fr.created_at,fr.updated_at
FROM server_friend_requests fr
JOIN server_users ru ON ru.user_id_hash=fr.requester_user_id_hash
JOIN server_users tu ON tu.user_id_hash=fr.target_user_id_hash
`
	parts[1] = "\nWHERE fr.id=?1"
	var arguments [3]any
	arguments[0] = id
	row := sqlQueryRowTx(opened.Value, context, strings.Join(parts[:2:2], ""), arguments[:1:1])
	result := friendStoreReadRequest(row)
	if result.Error != nil {
		cleanup_return_0 := friendStoreFailure(result.Error)
		sqlRollback(opened.Value)
		return cleanup_return_0
	}
	if result.Value.TargetUserID != userID {
		cleanup_return_1 := friendStoreFailure(missingUser)
		sqlRollback(opened.Value)
		return cleanup_return_1
	}
	if result.Value.Status != "pending" {
		cleanup_return_2 := friendStoreFailure(errorsNew("request not pending"))
		sqlRollback(opened.Value)
		return cleanup_return_2
	}
	pair := friendStorePair(result.Value.RequesterUserID, result.Value.TargetUserID)
	now := timeFormat(timeUTC(timeNow()), "2006-01-02T15:04:05Z07:00")
	arguments[1] = now
	updated := sqlExecTx(opened.Value, context, "UPDATE server_friend_requests SET status='accepted',updated_at=?2 WHERE id=?1", arguments[:2:2])
	if updated.Error != nil {
		cleanup_return_3 := friendStoreFailure(updated.Error)
		sqlRollback(opened.Value)
		return cleanup_return_3
	}
	arguments[0] = pair.First
	arguments[1] = pair.Second
	arguments[2] = now
	inserted := sqlExecTx(opened.Value, context, "INSERT OR IGNORE INTO server_friendships(user_id_a,user_id_b,created_at) VALUES(?1,?2,?3)", arguments[:3:3])
	if inserted.Error != nil {
		cleanup_return_4 := friendStoreFailure(inserted.Error)
		sqlRollback(opened.Value)
		return cleanup_return_4
	}
	result.Error = sqlCommit(opened.Value)
	if result.Error != nil {
		cleanup_return_5 := friendStoreFailure(result.Error)
		sqlRollback(opened.Value)
		return cleanup_return_5
	}
	result.Value.Status = "accepted"
	result.Value.UpdatedAt = now
	cleanup_return_6 := result
	sqlRollback(opened.Value)
	return cleanup_return_6
}

func friendStoreDecline(database *Database, context Context, userID string, id string, missingUser Error) FriendRequestResult {
	result := friendStoreRequest(database, context, id)
	if result.Error != nil {
		return friendStoreFailure(result.Error)
	}
	if !result.Found {
		return friendStoreFailure(sqlNoRows())
	}
	if result.Value.TargetUserID != userID && result.Value.RequesterUserID != userID {
		return friendStoreFailure(missingUser)
	}
	if result.Value.Status != "pending" {
		return friendStoreFailure(errorsNew("request not pending"))
	}
	now := timeFormat(timeUTC(timeNow()), "2006-01-02T15:04:05Z07:00")
	var arguments [2]any
	arguments[0] = id
	arguments[1] = now
	updated := sqlExec(database, context, "UPDATE server_friend_requests SET status='declined',updated_at=?2 WHERE id=?1", arguments[:2:2])
	if updated.Error != nil {
		return friendStoreFailure(updated.Error)
	}
	result.Value.Status = "declined"
	result.Value.UpdatedAt = now
	return result
}

func friendStoreFriends(database *Database, context Context, userID string) FriendsResult {
	var result FriendsResult
	var arguments [1]any
	arguments[0] = userID
	queried := sqlQuery(database, context, `SELECT u.user_id_hash,COALESCE(u.alias,''),u.profile_icon,f.created_at
FROM server_friendships f
JOIN server_users u ON u.user_id_hash=CASE WHEN f.user_id_a=?1 THEN f.user_id_b ELSE f.user_id_a END
WHERE f.user_id_a=?1 OR f.user_id_b=?1
ORDER BY COALESCE(u.alias,u.user_id_hash),u.user_id_hash
`, arguments[:1:1])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	result.Value = make([]Friend, 0)
	for sqlNext(queried.Value) {
		var friend Friend
		var destinations [4]any
		destinations[0] = &friend.UserIDHash
		destinations[1] = &friend.Alias
		destinations[2] = &friend.ProfileIcon
		destinations[3] = &friend.CreatedAt
		err := sqlScanRows(queried.Value, destinations[:4:4])
		if err != nil {
			result = FriendsResult{Error: err}
			cleanup_return_0 := result
			sqlCloseRows(queried.Value)
			return cleanup_return_0
		}
		result.Value = append(result.Value, friend)
	}
	result.Error = sqlRowsError(queried.Value)
	cleanup_return_1 := result
	sqlCloseRows(queried.Value)
	return cleanup_return_1
}

func friendStoreAreFriends(transaction *SQLTransaction, context Context, first string, second string) bool {
	arguments := []any{first, second}
	row := sqlQueryRowTx(transaction, context, "SELECT EXISTS(SELECT 1 FROM server_friendships WHERE (user_id_a=?1 AND user_id_b=?2) OR (user_id_a=?2 AND user_id_b=?1))", arguments)
	found := false
	destinations := []any{&found}
	return sqlScanRow(row, destinations) ==
		nil && found
}

func friendStoreAuthoritative(database *Database, context Context, userID string) SocialResult {
	var result SocialResult
	friends := friendStoreFriends(database, context, userID)
	result.Error = friends.Error
	if result.Error != nil {
		return result
	}
	requests := friendStoreRequests(database, context, userID)
	result.Error = requests.Error
	if result.Error != nil {
		return result
	}
	var friendsResponse FriendsResponse
	friendsResponse.Friends = friends.Value
	friendsJSON := jsonMarshal(friendsResponse)
	result.Error = friendsJSON.Error
	if result.Error != nil {
		return result
	}
	var requestsResponse FriendRequestsResponse
	requestsResponse.Incoming = requests.Incoming
	requestsResponse.Outgoing = requests.Outgoing
	requestsJSON := jsonMarshal(requestsResponse)
	result.Error = requestsJSON.Error
	if result.Error != nil {
		return result
	}
	now := timestampCanonicalNow()
	result.Value = make([]SocialSnapshot, 2)
	(result.Value[0]).Kind = "friends.list"
	(result.Value[0]).JSON = RawJSON(friendsJSON.Value)
	(result.Value[0]).UpdatedAt = now
	(result.Value[1]).Kind = "friends.requests"
	(result.Value[1]).JSON = RawJSON(requestsJSON.Value)
	(result.Value[1]).UpdatedAt = now
	return result
}

func friendStoreRemove(database *Database, context Context, userID string, friendID string) Error {
	pair := friendStorePair(userID, friendID)
	opened := sqlBegin(database, context, nil)
	if opened.Error != nil {
		return opened.Error
	}
	var arguments [2]any
	arguments[0] = pair.First
	arguments[1] = pair.Second
	removed := sqlExecTx(opened.Value, context, "DELETE FROM server_friendships WHERE user_id_a=?1 AND user_id_b=?2", arguments[:2:2])
	if removed.Error != nil {
		cleanup_return_0 := removed.Error
		sqlRollback(opened.Value)
		return cleanup_return_0
	}
	arguments[0] = userID
	arguments[1] = friendID
	removed = sqlExecTx(opened.Value, context, "DELETE FROM server_friend_requests WHERE (requester_user_id_hash=?1 AND target_user_id_hash=?2) OR (requester_user_id_hash=?2 AND target_user_id_hash=?1)", arguments[:2:2])
	if removed.Error != nil {
		cleanup_return_1 := removed.Error
		sqlRollback(opened.Value)
		return cleanup_return_1
	}
	_, err := opened.Value.ExecContext(context, `UPDATE server_list_invitations SET status='declined',updated_at=CURRENT_TIMESTAMP
WHERE status IN ('pending','accepted') AND ((target=?1 AND list_id IN (SELECT id FROM server_shared_lists WHERE owner=?2))
 OR (target=?2 AND list_id IN (SELECT id FROM server_shared_lists WHERE owner=?1)))`, userID, friendID)
	if err != nil {
		sqlRollback(opened.Value)
		return err
	}
	return sqlCommit(opened.Value)
}

func friendStoreUpsertStats(database *Database, context Context, userID string, app string, metrics []ProfileMetric) ProfileStatsResult {
	var result ProfileStatsResult
	opened := sqlBegin(database, context, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	now := timeFormat(timeUTC(timeNow()), "2006-01-02T15:04:05Z07:00")
	query := `INSERT INTO server_profile_stats(user_id_hash,app,practice,metric,value,label,local_date,updated_at)
VALUES(?1,?2,?3,?4,?5,?6,?7,?8)
ON CONFLICT(user_id_hash,app,practice,metric) DO UPDATE SET
    value=excluded.value,label=excluded.label,local_date=excluded.local_date,updated_at=excluded.updated_at
WHERE excluded.value != server_profile_stats.value
   OR excluded.label != server_profile_stats.label
   OR excluded.local_date != server_profile_stats.local_date
`
	var arguments [8]any
	arguments[0] = userID
	arguments[1] = app
	arguments[7] = now
	for _, metric := range metrics {
		practice := strings.TrimSpace(metric.Practice)
		name := strings.TrimSpace(metric.Metric)
		if practice == "" || name == "" {
			continue
		}
		arguments[2] = practice
		arguments[3] = name
		arguments[4] = metric.Value
		arguments[5] = metric.Label
		arguments[6] = metric.LocalDate
		written := sqlExecTx(opened.Value, context, query, arguments[:8:8])
		if written.Error != nil {
			result.Applied = 0
			result.Error = written.Error
			cleanup_return_0 := result
			sqlRollback(opened.Value)
			return cleanup_return_0
		}
		result.Applied += accountStateAffected(written.Value)
	}
	result.Error = sqlCommit(opened.Value)
	cleanup_return_1 := result
	sqlRollback(opened.Value)
	return cleanup_return_1
}
