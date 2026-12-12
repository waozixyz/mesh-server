package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/queries"
	"mesh/internal/records"
	"mesh/internal/settings"
	"mesh/internal/signing"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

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
	Error       error        `json:"-"`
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
	Error      error
}

func sharedListsFailure(status int, message string) Outcome {
	var outcome Outcome
	outcome.Status = status
	outcome.Error = errors.New(message)
	return outcome
}

func sharedListsValidList(list List) bool {
	if !wire.ValidResourceID(list.ID) || len(list.ID) > 36 || strings.TrimSpace(list.Title) == "" || len(list.Title) > 127 || len(list.Items) > 256 {
		return false
	}
	for index := range int64(len(list.Items)) {
		item := list.Items[index]
		if !wire.ValidResourceID(item.ID) || len(item.ID) > 36 || strings.TrimSpace(item.Title) == "" || len(item.Title) > 127 || len(item.Comment) > 511 || (item.Done != 0 && item.Done != 1) {
			return false
		}
		for previous := range index {
			if (list.Items[previous]).ID == item.ID {
				return false
			}
		}
	}
	return true
}

func sharedListsHasCapacity(transaction *sql.Tx, ctx context.Context, user string, listID string, itemCount int64) bool {
	arguments := [2]any{user, listID}
	var lists int64 = 0
	var items int64 = 0
	destinations := [2]any{&lists, &items}
	row := transaction.QueryRowContext(ctx, "SELECT COUNT(*),COALESCE(SUM(json_array_length(l.items)),0) FROM server_shared_lists l WHERE l.deleted=0 AND l.id<>?2 AND (l.owner=?1 OR EXISTS(SELECT 1 FROM server_list_invitations i WHERE i.list_id=l.id AND i.target=?1 AND i.status='accepted'))", arguments[:2:2]...)
	return row.Scan(destinations[:2:2]...) == nil && lists < 32 && items+itemCount <= 256
}

func sharedListsMemberCanEdit(transaction *sql.Tx, ctx context.Context, listID string, user string) bool {
	arguments := [2]any{listID, user}
	allowed := false
	destinations := [1]any{&allowed}
	row := transaction.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM server_list_invitations i LEFT JOIN server_list_permissions p ON p.list_id=i.list_id AND p.target=i.target WHERE i.list_id=?1 AND i.target=?2 AND i.status='accepted' AND COALESCE(p.access,'editor') IN ('owner','editor'))", arguments[:2:2]...)
	return row.Scan(destinations[:1:1]...) == nil && allowed
}

func sharedListsMemberCanManage(transaction *sql.Tx, ctx context.Context, listID string, user string, owner string) bool {
	if user == owner {
		return true
	}
	if !friendStoreAreFriends(transaction, ctx, owner, user) {
		return false
	}
	arguments := [2]any{listID, user}
	allowed := false
	destinations := [1]any{&allowed}
	row := transaction.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM server_list_invitations i JOIN server_list_permissions p ON p.list_id=i.list_id AND p.target=i.target WHERE i.list_id=?1 AND i.target=?2 AND i.status='accepted' AND p.access='owner')", arguments[:2:2]...)
	return row.Scan(destinations[:1:1]...) == nil && allowed
}

func sharedListsExecute(transaction *sql.Tx, ctx context.Context, user string, command Command) Outcome {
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
		row := transaction.QueryRowContext(ctx, "SELECT l.owner,i.target,i.status,l.id FROM server_list_invitations i JOIN server_shared_lists l ON l.id=i.list_id WHERE i.id=?1 AND l.deleted=0", arguments[:1:1]...)
		if row.Scan(destinations[:4:4]...) != nil || target != user {
			return sharedListsFailure(404, "invitation not found")
		}
		wanted := "declined"
		if command.Action == "accept" {
			wanted = "accepted"
			if !friendStoreAreFriends(transaction, ctx, owner, user) {
				return sharedListsFailure(403, "sender is no longer a friend")
			}
			arguments[0] = listID
			var items int64 = 0
			size := [1]any{&items}
			sizeRow := transaction.QueryRowContext(ctx, "SELECT json_array_length(items) FROM server_shared_lists WHERE id=?1", arguments[:1:1]...)
			if sizeRow.Scan(size[:1:1]...) != nil || !sharedListsHasCapacity(transaction, ctx, user, listID, items) {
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
		changed := dbutil.ExecTx(transaction, ctx, "UPDATE server_list_invitations SET status=?2,updated_at=CURRENT_TIMESTAMP WHERE id=?1 AND status='pending'", arguments[:2:2])
		return Outcome{Error: changed.Error}
	}
	owner := ""
	var revision int64 = 0
	title := ""
	destinations := [3]any{&owner, &revision, &title}
	row := transaction.QueryRowContext(ctx, "SELECT owner,revision,title FROM server_shared_lists WHERE id=?1 AND deleted=0", arguments[:1:1]...)
	lookupError := row.Scan(destinations[:3:3]...)
	if command.Action == "invite" {
		access := command.Access
		if access == "" {
			access = "editor"
		}
		if access != "editor" && access != "viewer" && access != "owner" {
			return sharedListsFailure(400, "invalid access")
		}
		if !wire.ValidUserID(command.Target) || user == command.Target || !sharedListsValidList(command.List) || !friendStoreAreFriends(transaction, ctx, user, command.Target) {
			return sharedListsFailure(403, "only existing friends may be invited")
		}
		if errors.Is(lookupError, sql.ErrNoRows) {
			if !sharedListsHasCapacity(transaction, ctx, user, command.List.ID, int64(len(command.List.Items))) {
				return sharedListsFailure(409, "shared list limit reached")
			}
			payload := wire.MarshalJSON(command.List.Items)
			if payload.Error != nil {
				return Outcome{Error: payload.Error}
			}
			arguments[2] = command.List.Title
			arguments[3] = string(payload.Value)
			created := dbutil.ExecTx(transaction, ctx, "INSERT INTO server_shared_lists(id,owner,title,items,revision,deleted) VALUES(?1,?2,?3,?4,1,0)", arguments[:4:4])
			if created.Error != nil {
				return sharedListsFailure(409, "list cannot be shared")
			}
			owner = user
		} else if lookupError != nil {
			return Outcome{Error: lookupError}
		}
		if owner != user {
			if !sharedListsMemberCanEdit(transaction, ctx, command.List.ID, user) || !friendStoreAreFriends(transaction, ctx, owner, user) || !friendStoreAreFriends(transaction, ctx, owner, command.Target) {
				return sharedListsFailure(403, "only the owner or a member may invite the owner's friends")
			}
		}
		if access == "owner" && !sharedListsMemberCanManage(transaction, ctx, command.List.ID, user, owner) {
			return sharedListsFailure(403, "only an owner may grant ownership")
		}
		if command.Target == owner {
			return sharedListsFailure(400, "owner already has access")
		}
		arguments[1] = command.Target
		arguments[2] = command.RequestId
		changed := dbutil.ExecTx(transaction, ctx, "INSERT INTO server_list_invitations(id,list_id,target,status) VALUES(?3,?1,?2,'pending') ON CONFLICT(list_id,target) DO UPDATE SET id=excluded.id,status='pending',updated_at=CURRENT_TIMESTAMP WHERE server_list_invitations.status='declined'", arguments[:3:3])
		if changed.Error != nil {
			return Outcome{Error: changed.Error}
		}
		arguments[3] = access
		permission := dbutil.ExecTx(transaction, ctx, "INSERT INTO server_list_permissions(list_id,target,access) SELECT list_id,target,?4 FROM server_list_invitations WHERE list_id=?1 AND target=?2 AND id=?3 AND status='pending' ON CONFLICT(list_id,target) DO UPDATE SET access=excluded.access", arguments[:4:4])
		return Outcome{Error: permission.Error}
	}
	if lookupError != nil {
		return sharedListsFailure(404, "shared list not found")
	}
	if command.Action == "access" || command.Action == "remove" {
		if !sharedListsMemberCanManage(transaction, ctx, command.List.ID, user, owner) {
			return sharedListsFailure(403, "only an owner may manage access")
		}
		if !wire.ValidUserID(command.Target) || command.Target == owner {
			return sharedListsFailure(400, "invalid collaborator")
		}
		arguments[1] = command.Target
		present := false
		destination := [1]any{&present}
		member := transaction.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM server_list_invitations WHERE list_id=?1 AND target=?2 AND status IN ('pending','accepted'))", arguments[:2:2]...)
		if member.Scan(destination[:1:1]...) != nil || !present {
			return sharedListsFailure(404, "collaborator not found")
		}
		if command.Action == "remove" {
			removed := dbutil.ExecTx(transaction, ctx, "UPDATE server_list_invitations SET status='declined',updated_at=CURRENT_TIMESTAMP WHERE list_id=?1 AND target=?2", arguments[:2:2])
			return Outcome{Error: removed.Error}
		}
		if command.Access != "editor" && command.Access != "viewer" && command.Access != "owner" {
			return sharedListsFailure(400, "invalid access")
		}
		arguments[2] = command.Access
		permission := dbutil.ExecTx(transaction, ctx, "INSERT INTO server_list_permissions(list_id,target,access) VALUES(?1,?2,?3) ON CONFLICT(list_id,target) DO UPDATE SET access=excluded.access", arguments[:3:3])
		return Outcome{Error: permission.Error}
	}
	if owner != user {
		allowed := false
		membership := transaction.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM server_list_invitations WHERE list_id=?1 AND target=?2 AND status='accepted')", arguments[:2:2]...)
		access := []any{&allowed}
		if membership.Scan(access...) != nil || !allowed || !friendStoreAreFriends(transaction, ctx, owner, user) {
			return sharedListsFailure(404, "shared list not found")
		}
	}
	if command.Action == "delete" {
		if !sharedListsMemberCanManage(transaction, ctx, command.List.ID, user, owner) {
			return sharedListsFailure(403, "only an owner may delete")
		}
		changed := dbutil.ExecTx(transaction, ctx, "UPDATE server_shared_lists SET deleted=1,items='[]',revision=revision+1 WHERE id=?1", arguments[:1:1])
		return Outcome{Error: changed.Error}
	}
	if owner != user && !sharedListsMemberCanEdit(transaction, ctx, command.List.ID, user) {
		return sharedListsFailure(403, "list is read only")
	}
	if command.Action != "save" || !sharedListsValidList(command.List) {
		return sharedListsFailure(400, "invalid list change")
	}
	if command.List.Revision != revision {
		return sharedListsFailure(409, "list changed; refresh before saving")
	}
	if !sharedListsHasCapacity(transaction, ctx, owner, command.List.ID, int64(len(command.List.Items))) || !sharedListsHasCapacity(transaction, ctx, user, command.List.ID, int64(len(command.List.Items))) {
		return sharedListsFailure(409, "shared list limit reached")
	}
	members := dbutil.QueryTx(transaction, ctx, "SELECT target FROM server_list_invitations WHERE list_id=?1 AND status='accepted'", arguments[:1:1])
	if members.Error != nil {
		return Outcome{Error: members.Error}
	}
	var memberIDs []string
	for members.Value.Next() {
		member := ""
		destination := []any{&member}
		err := members.Value.Scan(destination...)
		if err != nil {
			_ = members.Value.Close()
			return Outcome{Error: err}
		}
		memberIDs = append(memberIDs, member)
	}
	memberError := members.Value.Err()
	_ = members.Value.Close()
	if memberError != nil {
		return Outcome{Error: memberError}
	}
	for _, member := range memberIDs {
		if !sharedListsHasCapacity(transaction, ctx, member, command.List.ID, int64(len(command.List.Items))) {
			return sharedListsFailure(409, "shared list limit reached")
		}
	}
	payload := wire.MarshalJSON(command.List.Items)
	if payload.Error != nil {
		return Outcome{Error: payload.Error}
	}
	arguments[1] = command.List.Title
	arguments[2] = string(payload.Value)
	changed := dbutil.ExecTx(transaction, ctx, "UPDATE server_shared_lists SET title=?2,items=?3,revision=revision+1 WHERE id=?1", arguments[:3:3])
	return Outcome{Error: changed.Error}
}

func sharedListsRead(database *sql.DB, ctx context.Context, user string) Snapshot {
	var result Snapshot
	result.Lists = make([]List, 0)
	result.Invitations = make([]Invitation, 0)
	arguments := []any{user}
	queried := dbutil.Query(database, ctx, "SELECT l.id,l.owner,COALESCE(u.alias,''),l.title,l.revision,CASE WHEN l.deleted=0 THEN l.items ELSE '[]' END,l.deleted,CASE WHEN l.owner=?1 THEN 'owner' ELSE COALESCE((SELECT access FROM server_list_permissions p WHERE p.list_id=l.id AND p.target=?1),'editor') END FROM server_shared_lists l JOIN server_users u ON u.user_id_hash=l.owner WHERE l.owner=?1 OR (l.deleted=0 AND EXISTS(SELECT 1 FROM server_list_invitations i WHERE i.list_id=l.id AND i.target=?1 AND i.status='accepted') AND EXISTS(SELECT 1 FROM server_friendships f WHERE (f.user_id_a=?1 AND f.user_id_b=l.owner) OR (f.user_id_b=?1 AND f.user_id_a=l.owner))) ORDER BY l.id", arguments)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	for queried.Value.Next() {
		var list List
		payload := ""
		destinations := []any{&list.ID, &list.Owner, &list.Alias, &list.Title, &list.Revision, &payload, &list.Deleted, &list.Access}
		result.Error = queried.Value.Scan(destinations...)
		if result.Error == nil {
			result.Error = json.Unmarshal([]byte(payload), &list.Items)
		}
		if result.Error != nil {
			_ = queried.Value.Close()
			return result
		}
		result.Lists = append(result.Lists, list)
	}
	result.Error = queried.Value.Err()
	_ = queried.Value.Close()
	if result.Error != nil {
		return result
	}
	queried = dbutil.Query(database, ctx, "SELECT i.id,l.id,l.title,l.owner,COALESCE(u.alias,''),i.target,COALESCE(t.alias,''),i.status,COALESCE(p.access,'editor') FROM server_list_invitations i LEFT JOIN server_list_permissions p ON p.list_id=i.list_id AND p.target=i.target JOIN server_shared_lists l ON l.id=i.list_id JOIN server_users u ON u.user_id_hash=l.owner JOIN server_users t ON t.user_id_hash=i.target WHERE l.deleted=0 AND (l.owner=?1 OR (i.target=?1 AND i.status='pending') OR (EXISTS(SELECT 1 FROM server_list_invitations member WHERE member.list_id=l.id AND member.target=?1 AND member.status='accepted') AND EXISTS(SELECT 1 FROM server_friendships f WHERE (f.user_id_a=?1 AND f.user_id_b=l.owner) OR (f.user_id_b=?1 AND f.user_id_a=l.owner)))) ORDER BY i.updated_at DESC,i.id", arguments[:1:1])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(queried.Value.Close)
	for queried.Value.Next() {
		var invitation Invitation
		destinations := []any{&invitation.ID, &invitation.ListId, &invitation.Title, &invitation.Owner, &invitation.Alias, &invitation.Target, &invitation.TargetAlias, &invitation.Status, &invitation.Access}
		result.Error = queried.Value.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		result.Invitations = append(result.Invitations, invitation)
	}
	result.Error = queried.Value.Err()
	return result
}

func sharedListsApply(database *sql.DB, ctx context.Context, user string, command Command, configuration settings.Config) Outcome {
	if !wire.ValidResourceID(command.RequestId) || len(command.RequestId) > 36 {
		return sharedListsFailure(400, "request_id required")
	}
	encoded := wire.MarshalJSON(command)
	if encoded.Error != nil {
		return Outcome{Error: encoded.Error}
	}
	opened := dbutil.Begin(database, ctx, nil)
	if opened.Error != nil {
		return Outcome{Error: opened.Error}
	}
	defer dbutil.IgnoreCleanupError(opened.Value.Rollback)
	digest := signing.SHA256Hex(encoded.Value)
	arguments := [3]any{user, command.RequestId, digest}
	previous := ""
	destinations := [1]any{&previous}
	row := opened.Value.QueryRowContext(ctx, "SELECT body FROM server_list_commands WHERE user_id=?1 AND request_id=?2", arguments[:2:2]...)
	previousError := row.Scan(destinations[:1:1]...)
	if previousError == nil {
		if previous != digest {
			return sharedListsFailure(409, "request_id already used")
		}
		return Outcome{}
	}
	if !errors.Is(previousError, sql.ErrNoRows) {
		return Outcome{Error: previousError}
	}
	charged := user
	listArguments := [1]any{command.List.ID}
	ownerRow := opened.Value.QueryRowContext(ctx, "SELECT owner,title FROM server_shared_lists WHERE id=?1", listArguments[:]...)
	var previousTitle string
	ownerError := ownerRow.Scan(&charged, &previousTitle)
	if ownerError != nil && !errors.Is(ownerError, sql.ErrNoRows) {
		return Outcome{Error: ownerError}
	}
	beforeOwner := accountStorageUsedTx(opened.Value, ctx, charged)
	beforeActor := accountStorageUsedTx(opened.Value, ctx, user)
	limitOwner := storagePlanLimitTx(opened.Value, ctx, charged, configuration.AccountStorageLimitBytes, configuration.StoragePlansEnabled, time.Now().Unix())
	limitActor := storagePlanLimitTx(opened.Value, ctx, user, configuration.AccountStorageLimitBytes, configuration.StoragePlansEnabled, time.Now().Unix())
	if beforeOwner.Error != nil || beforeActor.Error != nil || limitOwner.Error != nil || limitActor.Error != nil {
		return sharedListsFailure(500, "storage limit unavailable")
	}
	result := sharedListsExecute(opened.Value, ctx, user, command)
	if result.Error != nil {
		return result
	}
	receipt := dbutil.ExecTx(opened.Value, ctx, "INSERT INTO server_list_commands(user_id,request_id,body) VALUES(?1,?2,?3)", arguments[:3:3])
	if receipt.Error != nil {
		return Outcome{Error: receipt.Error}
	}
	afterOwner := accountStorageUsedTx(opened.Value, ctx, charged)
	afterActor := accountStorageUsedTx(opened.Value, ctx, user)
	if afterOwner.Error != nil || afterActor.Error != nil {
		return sharedListsFailure(500, "storage usage unavailable")
	}
	if accountStorageExceeds(beforeOwner.Value, afterOwner.Value, limitOwner.Value) || accountStorageExceeds(beforeActor.Value, afterActor.Value, limitActor.Value) {
		return sharedListsFailure(413, "account storage limit reached")
	}
	defer dbutil.IgnoreCleanupError(opened.Value.Rollback)
	// A pending invitation exposes the title, never private item edits.
	notifyPending := command.Action == "delete" || (command.Action == "save" && previousTitle != command.List.Title)
	rows, err := opened.Value.QueryContext(ctx, queries.NotifyRecipients, command.List.ID, user, command.Target, notifyPending, command.InvitationId)
	if err != nil {
		return Outcome{Error: err}
	}
	defer dbutil.IgnoreCleanupError(rows.Close)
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

func sharedListsHandle(account Accounts, writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(account.Database, request, account.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, account.Counters, user.Authentication)
		return
	}
	if request.Method == "POST" {
		read := transport.ReadJSON(writer, request, 262144)
		var command Command
		if read.Error != nil || (json.Unmarshal(read.Value, &command) != nil) {
			transport.WriteError(writer, 400, "invalid list command")
			return
		}
		outcome := sharedListsApply(account.Database, request.Context(), user.Value, command, *(account.Configuration))
		if outcome.Error != nil {
			if outcome.Status == 0 {
				outcome.Status = 500
			}
			transport.WriteError(writer, outcome.Status, "list change failed")
			return
		}
		if account.Notifications != nil {
			for _, recipient := range outcome.Recipients {
				records.SyncHubPublish(account.Notifications, recipient, 0)
			}
		}
	}
	snapshot := sharedListsRead(account.Database, request.Context(), user.Value)
	if snapshot.Error != nil {
		transport.WriteError(writer, 500, "list refresh failed")
		return
	}
	transport.WriteJSON(writer, 200, snapshot)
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
