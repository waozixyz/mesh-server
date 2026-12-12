package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type Turn struct {
	ID        string `json:"id"`
	Text      string `json:"text,omitempty"`
	Reply     string `json:"reply,omitempty"`
	AccountId string `json:"account_id,omitempty"`
}

func lumiDeveloperReady(service ChatService, writer http.ResponseWriter) bool {
	if !wire.ValidUserID(service.Configuration.LumiOwnerID) || len(service.Configuration.LumiDeveloperToken) < 32 {
		transport.WriteError(writer, 503, "developer chat unavailable")
		return false
	}
	return true
}

func lumiDeveloperOpen(service ChatService, writer http.ResponseWriter, request *http.Request) bool {
	var ctx = request.Context()
	schemaSQL := `CREATE TABLE IF NOT EXISTS server_lumi_developer_turns (
    account_id TEXT NOT NULL REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
    id TEXT NOT NULL,
    text TEXT NOT NULL,
    reply TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY(account_id,id)
);
`
	created := dbutil.Exec(service.Database, ctx, schemaSQL, nil)
	if created.Error != nil {
		transport.WriteError(writer, 503, "developer chat unavailable")
		return false
	}
	return true
}

func lumiDeveloperValidID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for index := int64(0); index < int64(len(id)); index++ {
		octet := id[index]
		if (octet < 48 || octet > 57) && (octet < 97 || octet > 102) {
			return false
		}
	}
	return true
}

func lumiDeveloperReadTurn(writer http.ResponseWriter, request *http.Request, turn *Turn) bool {
	received := transport.ReadJSON(writer, request, 65536)
	if received.Error != nil || (json.Unmarshal(received.Value, turn) != nil) || !lumiDeveloperValidID(turn.ID) {
		transport.WriteError(writer, 400, "invalid developer turn")
		return false
	}
	return true
}

func lumiDeveloperAccount(service ChatService, writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(service.Database, request, service.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, service.Counters, user.Authentication)
		return
	}
	if !lumiDeveloperReady(service, writer) {
		return
	}
	if user.Value != service.Configuration.LumiOwnerID {
		transport.WriteError(writer, 403, "owner account required")
		return
	}
	var input Turn
	if !lumiDeveloperReadTurn(writer, request, &input) {
		return
	}
	if input.AccountId != "" || input.Reply != "" || len(input.Text) > 8192 || input.Text != "" && strings.TrimSpace(input.Text) == "" {
		transport.WriteError(writer, 400, "invalid developer message")
		return
	}
	if !lumiDeveloperOpen(service, writer, request) {
		return
	}
	ctx := request.Context()
	arguments := [3]any{user.Value, input.ID, input.Text}
	if input.Text != "" {
		tx, err := service.Database.BeginTx(ctx, nil)
		if err == nil {
			defer dbutil.IgnoreCleanupError(tx.Rollback)
			_, err = tx.ExecContext(ctx, "DELETE FROM server_lumi_developer_turns WHERE account_id=?1 AND created_at<datetime('now','-7 days')", user.Value)
			if err == nil {
				_, err = tx.ExecContext(ctx, `INSERT INTO server_lumi_developer_turns(account_id,id,text)
 SELECT ?1,?2,?3 WHERE (SELECT COUNT(*) FROM server_lumi_developer_turns WHERE account_id=?1 AND reply='')<8
 ON CONFLICT(account_id,id) DO NOTHING`, arguments[:]...)
			}
			if err == nil {
				err = tx.Commit()
			}
		}
		if err != nil {
			transport.WriteError(writer, 503, "developer chat unavailable")
			return
		}
	}
	savedText := ""
	var result Turn
	result.ID = input.ID
	values := [2]any{&savedText, &result.Reply}
	row := service.Database.QueryRowContext(ctx, "SELECT text,reply FROM server_lumi_developer_turns WHERE account_id=?1 AND id=?2", arguments[:2:2]...)
	scanned := row.Scan(values[:2:2]...)
	if errors.Is(scanned, sql.ErrNoRows) {
		if input.Text != "" {
			transport.WriteError(writer, 429, "developer chat queue full")
		} else {
			transport.WriteError(writer, 404, "unknown developer turn")
		}
		return
	}
	if scanned != nil {
		transport.WriteError(writer, 503, "developer chat unavailable")
		return
	}
	if input.Text != "" && input.Text != savedText {
		transport.WriteError(writer, 409, "developer turn already exists")
		return
	}
	transport.WriteJSON(writer, 200, result)
}

func lumiDeveloperWork(service ChatService, writer http.ResponseWriter, request *http.Request, finishing bool) {
	if !authn.DirectLocalRequest(request) {
		transport.WriteError(writer, 403, "developer relay requires loopback")
		return
	}
	if !lumiDeveloperReady(service, writer) || !authn.RequireAdmin(writer, request, service.Configuration.LumiDeveloperToken) || !lumiDeveloperOpen(service, writer, request) {
		return
	}
	ctx := request.Context()
	account := service.Configuration.LumiOwnerID
	if !finishing {
		var result Turn
		arguments := [1]any{account}
		values := [2]any{&result.ID, &result.Text}
		row := service.Database.QueryRowContext(ctx, "SELECT id,text FROM server_lumi_developer_turns WHERE account_id=?1 AND reply='' AND created_at>=datetime('now','-7 days') ORDER BY rowid LIMIT 1", arguments[:1:1]...)
		scanned := row.Scan(values[:2:2]...)
		if scanned != nil && !errors.Is(scanned, sql.ErrNoRows) {
			transport.WriteError(writer, 503, "developer chat unavailable")
			return
		}
		result.AccountId = account
		transport.WriteJSON(writer, 200, result)
		return
	}
	var input Turn
	if !lumiDeveloperReadTurn(writer, request, &input) {
		return
	}
	if input.AccountId != account || input.Text != "" || len(input.Reply) > 8192 || strings.TrimSpace(input.Reply) == "" {
		transport.WriteError(writer, 400, "invalid developer reply")
		return
	}
	arguments := []any{account, input.ID, input.Reply}
	written := dbutil.Exec(service.Database, ctx, "UPDATE server_lumi_developer_turns SET reply=?3 WHERE account_id=?1 AND id=?2 AND (reply='' OR reply=?3)", arguments)
	if written.Error != nil {
		transport.WriteError(writer, 503, "developer chat unavailable")
		return
	}
	changed := dbutil.RowsAffected(written.Value)
	if changed.Error != nil || changed.Value != 1 {
		transport.WriteError(writer, 409, "developer turn unavailable")
		return
	}
	var result Turn
	result.ID = input.ID
	transport.WriteJSON(writer, 200, result)
}
