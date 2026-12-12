package main

import "strings"

type Item struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Comment string `json:"comment"`
	Done    int32  `json:"done"`
}

type List struct {
	ID       string `json:"id"`
	Owner    string `json:"owner"`
	Alias    string `json:"alias"`
	Title    string `json:"title"`
	Revision int64  `json:"revision"`
	Deleted  int32  `json:"deleted"`
	Items    []Item `json:"items"`
	Access   string `json:"access,omitempty"`
}

type Invitation struct {
	ID          string `json:"id"`
	ListId      string `json:"list_id"`
	Title       string `json:"title"`
	Owner       string `json:"owner"`
	Alias       string `json:"alias"`
	Target      string `json:"target"`
	TargetAlias string `json:"target_alias"`
	Status      string `json:"status"`
	Access      string `json:"access,omitempty"`
}

type Snapshot struct {
	Lists       []List       `json:"lists"`
	Invitations []Invitation `json:"invitations"`
	Error       Error        `json:"-"`
}

type Command struct {
	RequestId    string `json:"request_id"`
	Action       string `json:"action"`
	Target       string `json:"target"`
	InvitationId string `json:"invitation_id"`
	Access       string `json:"access,omitempty"`
	List         List   `json:"list"`
}

type Outcome struct {
	Recipients []string
	Status     int
	Error      Error
}

func sharedListsFailure(status int, message string) Outcome {
	var value_0 Outcome
	value_0.Status = status
	value_0.Error = errorsNew(message)
	return value_0
}

func sharedListsValidList(list List) bool {
	if !identityValidResourceID(list.ID) || len(list.ID) > 36 || strings.TrimSpace(list.Title) == "" || len(list.Title) > 127 || len(list.Items) > 256 {
		return false
	}
	{
		var range_first_3 int64 = 0
		range_last_3 := int64(len(list.Items)) - 1
		index := range_first_3
		for index <= range_last_3 {
			item := list.Items[index]
			if !identityValidResourceID(item.ID) || len(item.ID) > 36 || strings.TrimSpace(item.Title) == "" || len(item.Title) > 127 || len(item.Comment) > 511 || (item.Done != 0 && item.Done != 1) {
				return false
			}
			{
				var range_first_8 int64 = 0
				range_last_8 := index - 1
				previous := range_first_8
				for previous <= range_last_8 {
					if (list.Items[previous]).ID == item.ID {
						return false
					}
					if previous == range_last_8 {
						break
					}
					previous++
				}
			}
			if index == range_last_3 {
				break
			}
			index++
		}
	}
	return true
}

func sharedListsHasCapacity(transaction *SQLTransaction, context Context, user string, listID string, itemCount int64) bool {
	arguments := [2]any{user, listID}
	var lists int64 = 0
	var items int64 = 0
	destinations := [2]any{&lists, &items}
	row := sqlQueryRowTx(transaction, context, "SELECT COUNT(*),COALESCE(SUM(json_array_length(l.items)),0) FROM server_shared_lists l WHERE l.deleted=0 AND l.id<>?2 AND (l.owner=?1 OR EXISTS(SELECT 1 FROM server_list_invitations i WHERE i.list_id=l.id AND i.target=?1 AND i.status='accepted'))", arguments[:2:2])
	return sqlScanRow(row, destinations[:2:2]) ==
		nil && lists < 32 && items+itemCount <= 256
}

func sharedListsMemberCanEdit(transaction *SQLTransaction, context Context, listID string, user string) bool {
	arguments := [2]any{listID, user}
	allowed := false
	destinations := [1]any{&allowed}
	row := sqlQueryRowTx(transaction, context, "SELECT EXISTS(SELECT 1 FROM server_list_invitations i LEFT JOIN server_list_permissions p ON p.list_id=i.list_id AND p.target=i.target WHERE i.list_id=?1 AND i.target=?2 AND i.status='accepted' AND COALESCE(p.access,'editor') IN ('owner','editor'))", arguments[:2:2])
	return sqlScanRow(row, destinations[:1:1]) ==
		nil && allowed
}

func sharedListsMemberCanManage(transaction *SQLTransaction, context Context, listID string, user string, owner string) bool {
	if user == owner {
		return true
	}
	if !friendStoreAreFriends(transaction, context, owner, user) {
		return false
	}
	arguments := [2]any{listID, user}
	allowed := false
	destinations := [1]any{&allowed}
	row := sqlQueryRowTx(transaction, context, "SELECT EXISTS(SELECT 1 FROM server_list_invitations i JOIN server_list_permissions p ON p.list_id=i.list_id AND p.target=i.target WHERE i.list_id=?1 AND i.target=?2 AND i.status='accepted' AND p.access='owner')", arguments[:2:2])
	return sqlScanRow(row, destinations[:1:1]) ==
		nil && allowed
}

func sharedListsExecute(transaction *SQLTransaction, context Context, user string, command Command) Outcome {
	var arguments [6]any
	arguments[0] = command.List.ID
	arguments[1] = user
	if command.Action == "accept" || command.Action == "decline" {
		arguments[0] = command.InvitationId
		owner := ""
		target := ""
		status := ""
		listID := ""
		destinations := [4]any{&owner, &target, &status, &listID}
		row := sqlQueryRowTx(transaction, context, "SELECT l.owner,i.target,i.status,l.id FROM server_list_invitations i JOIN server_shared_lists l ON l.id=i.list_id WHERE i.id=?1 AND l.deleted=0", arguments[:1:1])
		if sqlScanRow(row, destinations[:4:4]) !=
			nil || target != user {
			return sharedListsFailure(404, "invitation not found")
		}
		wanted := "declined"
		if command.Action == "accept" {
			wanted = "accepted"
			if !friendStoreAreFriends(transaction, context, owner, user) {
				return sharedListsFailure(403, "sender is no longer a friend")
			}
			arguments[0] = listID
			var items int64 = 0
			size := [1]any{&items}
			sizeRow := sqlQueryRowTx(transaction, context, "SELECT json_array_length(items) FROM server_shared_lists WHERE id=?1", arguments[:1:1])
			if sqlScanRow(sizeRow, size[:1:1]) !=
				nil || !sharedListsHasCapacity(transaction, context, user, listID, items) {
				return sharedListsFailure(409, "shared list limit reached")
			}
			arguments[0] = command.InvitationId
		}
		if status == wanted {
			return Outcome{}
		}
		if status != "pending" {
			return sharedListsFailure(409, "invitation already answered")
		}
		arguments[1] = wanted
		changed := sqlExecTx(transaction, context, "UPDATE server_list_invitations SET status=?2,updated_at=CURRENT_TIMESTAMP WHERE id=?1 AND status='pending'", arguments[:2:2])
		return Outcome{Error: changed.Error}
	}
	owner := ""
	var revision int64 = 0
	title := ""
	destinations := [3]any{&owner, &revision, &title}
	row := sqlQueryRowTx(transaction, context, "SELECT owner,revision,title FROM server_shared_lists WHERE id=?1 AND deleted=0", arguments[:1:1])
	lookupError := sqlScanRow(row, destinations[:3:3])
	if command.Action == "invite" {
		access := command.Access
		if access == "" {
			access = "editor"
		}
		if access != "editor" && access != "viewer" && access != "owner" {
			return sharedListsFailure(400, "invalid access")
		}
		if !identityValidUserID(command.Target) || user == command.Target || !sharedListsValidList(command.List) || !friendStoreAreFriends(transaction, context, user, command.Target) {
			return sharedListsFailure(403, "only existing friends may be invited")
		}
		if errorsIs(lookupError, sqlNoRows()) {
			if !sharedListsHasCapacity(transaction, context, user, command.List.ID, int64(len(command.List.Items))) {
				return sharedListsFailure(409, "shared list limit reached")
			}
			payload := jsonMarshal(command.List.Items)
			if payload.Error != nil {
				return Outcome{Error: payload.Error}
			}
			arguments[2] = command.List.Title
			arguments[3] = string(payload.Value)
			created := sqlExecTx(transaction, context, "INSERT INTO server_shared_lists(id,owner,title,items,revision,deleted) VALUES(?1,?2,?3,?4,1,0)", arguments[:4:4])
			if created.Error != nil {
				return sharedListsFailure(409, "list cannot be shared")
			}
			owner = user
		} else if lookupError != nil {
			return Outcome{Error: lookupError}
		}
		if owner != user {
			if !sharedListsMemberCanEdit(transaction, context, command.List.ID, user) || !friendStoreAreFriends(transaction, context, owner, user) || !friendStoreAreFriends(transaction, context, owner, command.Target) {
				return sharedListsFailure(403, "only the owner or a member may invite the owner's friends")
			}
		}
		if access == "owner" && !sharedListsMemberCanManage(transaction, context, command.List.ID, user, owner) {
			return sharedListsFailure(403, "only an owner may grant ownership")
		}
		if command.Target == owner {
			return sharedListsFailure(400, "owner already has access")
		}
		arguments[1] = command.Target
		arguments[2] = command.RequestId
		changed := sqlExecTx(transaction, context, "INSERT INTO server_list_invitations(id,list_id,target,status) VALUES(?3,?1,?2,'pending') ON CONFLICT(list_id,target) DO UPDATE SET id=excluded.id,status='pending',updated_at=CURRENT_TIMESTAMP WHERE server_list_invitations.status='declined'", arguments[:3:3])
		if changed.Error != nil {
			return Outcome{Error: changed.Error}
		}
		arguments[3] = access
		permission := sqlExecTx(transaction, context, "INSERT INTO server_list_permissions(list_id,target,access) SELECT list_id,target,?4 FROM server_list_invitations WHERE list_id=?1 AND target=?2 AND id=?3 AND status='pending' ON CONFLICT(list_id,target) DO UPDATE SET access=excluded.access", arguments[:4:4])
		return Outcome{Error: permission.Error}
	}
	if lookupError != nil {
		return sharedListsFailure(404, "shared list not found")
	}
	if command.Action == "access" || command.Action == "remove" {
		if !sharedListsMemberCanManage(transaction, context, command.List.ID, user, owner) {
			return sharedListsFailure(403, "only an owner may manage access")
		}
		if !identityValidUserID(command.Target) || command.Target == owner {
			return sharedListsFailure(400, "invalid collaborator")
		}
		arguments[1] = command.Target
		present := false
		destination := [1]any{&present}
		member := sqlQueryRowTx(transaction, context, "SELECT EXISTS(SELECT 1 FROM server_list_invitations WHERE list_id=?1 AND target=?2 AND status IN ('pending','accepted'))", arguments[:2:2])
		if sqlScanRow(member, destination[:1:1]) !=
			nil || !present {
			return sharedListsFailure(404, "collaborator not found")
		}
		if command.Action == "remove" {
			removed := sqlExecTx(transaction, context, "UPDATE server_list_invitations SET status='declined',updated_at=CURRENT_TIMESTAMP WHERE list_id=?1 AND target=?2", arguments[:2:2])
			return Outcome{Error: removed.Error}
		}
		if command.Access != "editor" && command.Access != "viewer" && command.Access != "owner" {
			return sharedListsFailure(400, "invalid access")
		}
		arguments[2] = command.Access
		permission := sqlExecTx(transaction, context, "INSERT INTO server_list_permissions(list_id,target,access) VALUES(?1,?2,?3) ON CONFLICT(list_id,target) DO UPDATE SET access=excluded.access", arguments[:3:3])
		return Outcome{Error: permission.Error}
	}
	if owner != user {
		allowed := false
		membership := sqlQueryRowTx(transaction, context, "SELECT EXISTS(SELECT 1 FROM server_list_invitations WHERE list_id=?1 AND target=?2 AND status='accepted')", arguments[:2:2])
		access := []any{&allowed}
		if sqlScanRow(membership, access) !=
			nil || !allowed || !friendStoreAreFriends(transaction, context, owner, user) {
			return sharedListsFailure(404, "shared list not found")
		}
	}
	if command.Action == "delete" {
		if !sharedListsMemberCanManage(transaction, context, command.List.ID, user, owner) {
			return sharedListsFailure(403, "only an owner may delete")
		}
		changed := sqlExecTx(transaction, context, "UPDATE server_shared_lists SET deleted=1,items='[]',revision=revision+1 WHERE id=?1", arguments[:1:1])
		return Outcome{Error: changed.Error}
	}
	if owner != user && !sharedListsMemberCanEdit(transaction, context, command.List.ID, user) {
		return sharedListsFailure(403, "list is read only")
	}
	if command.Action != "save" || !sharedListsValidList(command.List) {
		return sharedListsFailure(400, "invalid list change")
	}
	if command.List.Revision != revision {
		return sharedListsFailure(409, "list changed; refresh before saving")
	}
	if !sharedListsHasCapacity(transaction, context, owner, command.List.ID, int64(len(command.List.Items))) || !sharedListsHasCapacity(transaction, context, user, command.List.ID, int64(len(command.List.Items))) {
		return sharedListsFailure(409, "shared list limit reached")
	}
	members := sqlQueryTx(transaction, context, "SELECT target FROM server_list_invitations WHERE list_id=?1 AND status='accepted'", arguments[:1:1])
	if members.Error != nil {
		return Outcome{Error: members.Error}
	}
	var memberIDs []string
	for sqlNext(members.Value) {
		member := ""
		destination := []any{&member}
		err := sqlScanRows(members.Value, destination)
		if err != nil {
			sqlCloseRows(members.Value)
			return Outcome{Error: err}
		}
		memberIDs = append(memberIDs, member)
	}
	memberError := sqlRowsError(members.Value)
	sqlCloseRows(members.Value)
	if memberError != nil {
		return Outcome{Error: memberError}
	}
	for _, member := range memberIDs {
		if !sharedListsHasCapacity(transaction, context, member, command.List.ID, int64(len(command.List.Items))) {
			return sharedListsFailure(409, "shared list limit reached")
		}
	}
	payload := jsonMarshal(command.List.Items)
	if payload.Error != nil {
		return Outcome{Error: payload.Error}
	}
	arguments[1] = command.List.Title
	arguments[2] = string(payload.Value)
	changed := sqlExecTx(transaction, context, "UPDATE server_shared_lists SET title=?2,items=?3,revision=revision+1 WHERE id=?1", arguments[:3:3])
	return Outcome{Error: changed.Error}
}

func sharedListsRead(database *Database, context Context, user string) Snapshot {
	var result Snapshot
	result.Lists = make([]List, 0)
	result.Invitations = make([]Invitation, 0)
	arguments := []any{user}
	queried := sqlQuery(database, context, "SELECT l.id,l.owner,COALESCE(u.alias,''),l.title,l.revision,CASE WHEN l.deleted=0 THEN l.items ELSE '[]' END,l.deleted,CASE WHEN l.owner=?1 THEN 'owner' ELSE COALESCE((SELECT access FROM server_list_permissions p WHERE p.list_id=l.id AND p.target=?1),'editor') END FROM server_shared_lists l JOIN server_users u ON u.user_id_hash=l.owner WHERE l.owner=?1 OR (l.deleted=0 AND EXISTS(SELECT 1 FROM server_list_invitations i WHERE i.list_id=l.id AND i.target=?1 AND i.status='accepted') AND EXISTS(SELECT 1 FROM server_friendships f WHERE (f.user_id_a=?1 AND f.user_id_b=l.owner) OR (f.user_id_b=?1 AND f.user_id_a=l.owner))) ORDER BY l.id", arguments)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	for sqlNext(queried.Value) {
		var list List
		payload := ""
		destinations := []any{&list.ID, &list.Owner, &list.Alias, &list.Title, &list.Revision, &payload, &list.Deleted, &list.Access}
		result.Error = sqlScanRows(queried.Value, destinations)
		if result.Error == nil {
			result.Error = jsonUnmarshal([]byte(payload), &list.Items)
		}
		if result.Error != nil {
			sqlCloseRows(queried.Value)
			return result
		}
		result.Lists = append(result.Lists, list)
	}
	result.Error = sqlRowsError(queried.Value)
	sqlCloseRows(queried.Value)
	if result.Error != nil {
		return result
	}
	queried = sqlQuery(database, context, "SELECT i.id,l.id,l.title,l.owner,COALESCE(u.alias,''),i.target,COALESCE(t.alias,''),i.status,COALESCE(p.access,'editor') FROM server_list_invitations i LEFT JOIN server_list_permissions p ON p.list_id=i.list_id AND p.target=i.target JOIN server_shared_lists l ON l.id=i.list_id JOIN server_users u ON u.user_id_hash=l.owner JOIN server_users t ON t.user_id_hash=i.target WHERE l.deleted=0 AND (l.owner=?1 OR (i.target=?1 AND i.status='pending') OR (EXISTS(SELECT 1 FROM server_list_invitations member WHERE member.list_id=l.id AND member.target=?1 AND member.status='accepted') AND EXISTS(SELECT 1 FROM server_friendships f WHERE (f.user_id_a=?1 AND f.user_id_b=l.owner) OR (f.user_id_b=?1 AND f.user_id_a=l.owner)))) ORDER BY i.updated_at DESC,i.id", arguments[:1:1])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	for sqlNext(queried.Value) {
		var invitation Invitation
		destinations := []any{&invitation.ID, &invitation.ListId, &invitation.Title, &invitation.Owner, &invitation.Alias, &invitation.Target, &invitation.TargetAlias, &invitation.Status, &invitation.Access}
		result.Error = sqlScanRows(queried.Value, destinations)
		if result.Error != nil {
			cleanup_return_0 := result
			sqlCloseRows(queried.Value)
			return cleanup_return_0
		}
		result.Invitations = append(result.Invitations, invitation)
	}
	result.Error = sqlRowsError(queried.Value)
	cleanup_return_1 := result
	sqlCloseRows(queried.Value)
	return cleanup_return_1
}

func sharedListsApply(database *Database, context Context, user string, command Command, configuration Config) Outcome {
	if !identityValidResourceID(command.RequestId) || len(command.RequestId) > 36 {
		return sharedListsFailure(400, "request_id required")
	}
	encoded := jsonMarshal(command)
	if encoded.Error != nil {
		return Outcome{Error: encoded.Error}
	}
	opened := sqlBegin(database, context, nil)
	if opened.Error != nil {
		return Outcome{Error: opened.Error}
	}
	digest := signingSHA256Hex(encoded.Value)
	arguments := [3]any{user, command.RequestId, digest}
	previous := ""
	destinations := [1]any{&previous}
	row := sqlQueryRowTx(opened.Value, context, "SELECT body FROM server_list_commands WHERE user_id=?1 AND request_id=?2", arguments[:2:2])
	previousError := sqlScanRow(row, destinations[:1:1])
	if previousError == nil {
		if previous != digest {
			cleanup_return_0 := sharedListsFailure(409, "request_id already used")
			sqlRollback(opened.Value)
			return cleanup_return_0
		}
		cleanup_return_1 := Outcome{}
		sqlRollback(opened.Value)
		return cleanup_return_1
	}
	if !errorsIs(previousError, sqlNoRows()) {
		cleanup_return_2 := Outcome{Error: previousError}
		sqlRollback(opened.Value)
		return cleanup_return_2
	}
	charged := user
	listArguments := [1]any{command.List.ID}
	ownerRow := sqlQueryRowTx(opened.Value, context, "SELECT owner,title FROM server_shared_lists WHERE id=?1", listArguments[:])
	var previousTitle string
	ownerError := ownerRow.Scan(&charged, &previousTitle)
	if ownerError != nil && !errorsIs(ownerError, sqlNoRows()) {
		cleanup_return_3 := Outcome{Error: ownerError}
		sqlRollback(opened.Value)
		return cleanup_return_3
	}
	beforeOwner := accountStorageUsedTx(opened.Value, context, charged)
	beforeActor := accountStorageUsedTx(opened.Value, context, user)
	limitOwner := storagePlanLimitTx(opened.Value, context, charged, configuration.AccountStorageLimitBytes, configuration.StoragePlansEnabled, timeUnix(timeNow()))
	limitActor := storagePlanLimitTx(opened.Value, context, user, configuration.AccountStorageLimitBytes, configuration.StoragePlansEnabled, timeUnix(timeNow()))
	if beforeOwner.Error != nil || beforeActor.Error != nil || limitOwner.Error != nil || limitActor.Error != nil {
		cleanup_return_4 := sharedListsFailure(500, "storage limit unavailable")
		sqlRollback(opened.Value)
		return cleanup_return_4
	}
	result := sharedListsExecute(opened.Value, context, user, command)
	if result.Error != nil {
		cleanup_return_5 := result
		sqlRollback(opened.Value)
		return cleanup_return_5
	}
	receipt := sqlExecTx(opened.Value, context, "INSERT INTO server_list_commands(user_id,request_id,body) VALUES(?1,?2,?3)", arguments[:3:3])
	if receipt.Error != nil {
		cleanup_return_6 := Outcome{Error: receipt.Error}
		sqlRollback(opened.Value)
		return cleanup_return_6
	}
	afterOwner := accountStorageUsedTx(opened.Value, context, charged)
	afterActor := accountStorageUsedTx(opened.Value, context, user)
	if afterOwner.Error != nil || afterActor.Error != nil {
		cleanup_return_7 := sharedListsFailure(500, "storage usage unavailable")
		sqlRollback(opened.Value)
		return cleanup_return_7
	}
	if accountStorageExceeds(beforeOwner.Value, afterOwner.Value, limitOwner.Value) || accountStorageExceeds(beforeActor.Value, afterActor.Value, limitActor.Value) {
		cleanup_return_8 := sharedListsFailure(413, "account storage limit reached")
		sqlRollback(opened.Value)
		return cleanup_return_8
	}
	defer ignoreCleanupError(opened.Value.Rollback)
	// A pending invitation exposes the title, never private item edits.
	notifyPending := command.Action == "delete" || (command.Action == "save" && previousTitle != command.List.Title)
	rows, err := opened.Value.QueryContext(context, NotifyRecipients, command.List.ID, user, command.Target, notifyPending, command.InvitationId)
	if err != nil {
		return Outcome{Error: err}
	}
	defer ignoreCleanupError(rows.Close)
	var recipients []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return Outcome{Error: err}
		}
		recipients = append(recipients, id)
	}
	if err := rows.Err(); err != nil {
		return Outcome{Error: err}
	}
	if err := opened.Value.Commit(); err != nil {
		return Outcome{Error: err}
	}
	return Outcome{Recipients: recipients}
}

func sharedListsHandle(account Accounts, writer ResponseWriter, request *Request) {
	user := httpAuthBearerUser(account.Database, request, account.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, account.Counters, user.Authentication)
		return
	}
	if httpMethod(request) == "POST" {
		read := httpBodyReadJSON(writer, request, 262144)
		var command Command
		if read.Error != nil || (jsonUnmarshal(read.Value, &command) !=
			nil) {
			responseError(writer, 400, "invalid list command")
			return
		}
		outcome := sharedListsApply(account.Database, httpContext(request), user.Value, command, *(account.Configuration))
		if outcome.Error != nil {
			if outcome.Status == 0 {
				outcome.Status = 500
			}
			responseError(writer, outcome.Status, "list change failed")
			return
		}
		if account.Notifications != nil {
			for _, recipient := range outcome.Recipients {
				syncHubPublish(account.Notifications, recipient, 0)
			}
		}
	}
	snapshot := sharedListsRead(account.Database, httpContext(request), user.Value)
	if snapshot.Error != nil {
		responseError(writer, 500, "list refresh failed")
		return
	}
	responseJSON(writer, 200, snapshot)
}

func sharedListsSchemaSQL() string {
	return `CREATE TABLE IF NOT EXISTS server_shared_lists (
 id TEXT PRIMARY KEY, owner TEXT NOT NULL REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
 title TEXT NOT NULL, items TEXT NOT NULL, revision INTEGER NOT NULL, deleted INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS server_list_invitations (
 id TEXT PRIMARY KEY, list_id TEXT NOT NULL REFERENCES server_shared_lists(id) ON DELETE CASCADE,
 target TEXT NOT NULL REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
 status TEXT NOT NULL CHECK(status IN ('pending','accepted','declined')),
 updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP, UNIQUE(list_id,target)
);
CREATE INDEX IF NOT EXISTS server_list_invitations_target ON server_list_invitations(target,status);
CREATE TABLE IF NOT EXISTS server_list_permissions (
 list_id TEXT NOT NULL, target TEXT NOT NULL,
 access TEXT NOT NULL CHECK(access IN ('owner','editor','viewer')),
 PRIMARY KEY(list_id,target),
 FOREIGN KEY(list_id,target) REFERENCES server_list_invitations(list_id,target) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS server_list_commands (
 user_id TEXT NOT NULL REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
 request_id TEXT NOT NULL, body TEXT NOT NULL, PRIMARY KEY(user_id,request_id)
);
`
}
