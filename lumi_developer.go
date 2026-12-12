package main

import "strings"

type Turn struct {
	ID        string `json:"id"`
	Text      string `json:"text,omitempty"`
	Reply     string `json:"reply,omitempty"`
	AccountId string `json:"account_id,omitempty"`
}

func lumiDeveloperReady(service chatChat, writer ResponseWriter) bool {
	if !identityValidUserID(service.Configuration.LumiOwnerID) || len(service.Configuration.LumiDeveloperToken) < 32 {
		responseError(writer, 503, "developer chat unavailable")
		return false
	}
	return true
}

func lumiDeveloperOpen(service chatChat, writer ResponseWriter, request *Request) bool {
	var value_0 = httpContext(request)
	value_1 := `CREATE TABLE IF NOT EXISTS server_lumi_developer_turns (
    account_id TEXT NOT NULL REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
    id TEXT NOT NULL,
    text TEXT NOT NULL,
    reply TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY(account_id,id)
);
`
	created := sqlExec(service.Database, value_0, value_1, nil)
	if created.Error != nil {
		responseError(writer, 503, "developer chat unavailable")
		return false
	}
	return true
}

func lumiDeveloperValidID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for it_index := int64(0); it_index < int64(len(id)); it_index++ {
		octet := id[it_index]
		if (octet < 48 || octet > 57) && (octet < 97 || octet > 102) {
			return false
		}
	}
	return true
}

func lumiDeveloperReadTurn(writer ResponseWriter, request *Request, turn *Turn) bool {
	received := httpBodyReadJSON(writer, request, 65536)
	if received.Error != nil || (jsonUnmarshal(received.Value, turn) !=
		nil) || !lumiDeveloperValidID(turn.ID) {
		responseError(writer, 400, "invalid developer turn")
		return false
	}
	return true
}

func lumiDeveloperAccount(service chatChat, writer ResponseWriter, request *Request) {
	user := httpAuthBearerUser(service.Database, request, service.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, service.Counters, user.Authentication)
		return
	}
	if !lumiDeveloperReady(service, writer) {
		return
	}
	if user.Value != service.Configuration.LumiOwnerID {
		responseError(writer, 403, "owner account required")
		return
	}
	var input Turn
	if !lumiDeveloperReadTurn(writer, request, &input) {
		return
	}
	if input.AccountId != "" || input.Reply != "" || len(input.Text) > 8192 || input.Text != "" && strings.TrimSpace(input.Text) == "" {
		responseError(writer, 400, "invalid developer message")
		return
	}
	if !lumiDeveloperOpen(service, writer, request) {
		return
	}
	context := httpContext(request)
	arguments := [3]any{user.Value, input.ID, input.Text}
	if input.Text != "" {
		tx, err := service.Database.BeginTx(context, nil)
		if err == nil {
			defer ignoreCleanupError(tx.Rollback)
			_, err = tx.ExecContext(context, "DELETE FROM server_lumi_developer_turns WHERE account_id=?1 AND created_at<datetime('now','-7 days')", user.Value)
			if err == nil {
				_, err = tx.ExecContext(context, `INSERT INTO server_lumi_developer_turns(account_id,id,text)
 SELECT ?1,?2,?3 WHERE (SELECT COUNT(*) FROM server_lumi_developer_turns WHERE account_id=?1 AND reply='')<8
 ON CONFLICT(account_id,id) DO NOTHING`, arguments[:]...)
			}
			if err == nil {
				err = tx.Commit()
			}
		}
		if err != nil {
			responseError(writer, 503, "developer chat unavailable")
			return
		}
	}
	saved_text := ""
	var result Turn
	result.ID = input.ID
	values := [2]any{&saved_text, &result.Reply}
	row := sqlQueryRow(service.Database, context, "SELECT text,reply FROM server_lumi_developer_turns WHERE account_id=?1 AND id=?2", arguments[:2:2])
	scanned := sqlScanRow(row, values[:2:2])
	if errorsIs(scanned, sqlNoRows()) {
		if input.Text != "" {
			responseError(writer, 429, "developer chat queue full")
		} else {
			responseError(writer, 404, "unknown developer turn")
		}
		return
	}
	if scanned != nil {
		responseError(writer, 503, "developer chat unavailable")
		return
	}
	if input.Text != "" && input.Text != saved_text {
		responseError(writer, 409, "developer turn already exists")
		return
	}
	responseJSON(writer, 200, result)
}

func lumiDeveloperWork(service chatChat, writer ResponseWriter, request *Request, finishing bool) {
	if !httpAuthDirectLocalRequest(request) {
		responseError(writer, 403, "developer relay requires loopback")
		return
	}
	if !lumiDeveloperReady(service, writer) || !httpAuthRequireAdmin(writer, request, service.Configuration.LumiDeveloperToken) || !lumiDeveloperOpen(service, writer, request) {
		return
	}
	context := httpContext(request)
	account := service.Configuration.LumiOwnerID
	if !finishing {
		var result Turn
		arguments := [1]any{account}
		values := [2]any{&result.ID, &result.Text}
		row := sqlQueryRow(service.Database, context, "SELECT id,text FROM server_lumi_developer_turns WHERE account_id=?1 AND reply='' AND created_at>=datetime('now','-7 days') ORDER BY rowid LIMIT 1", arguments[:1:1])
		scanned := sqlScanRow(row, values[:2:2])
		if scanned != nil && !errorsIs(scanned, sqlNoRows()) {
			responseError(writer, 503, "developer chat unavailable")
			return
		}
		result.AccountId = account
		responseJSON(writer, 200, result)
		return
	}
	var input Turn
	if !lumiDeveloperReadTurn(writer, request, &input) {
		return
	}
	if input.AccountId != account || input.Text != "" || len(input.Reply) > 8192 || strings.TrimSpace(input.Reply) == "" {
		responseError(writer, 400, "invalid developer reply")
		return
	}
	arguments := []any{account, input.ID, input.Reply}
	written := sqlExec(service.Database, context, "UPDATE server_lumi_developer_turns SET reply=?3 WHERE account_id=?1 AND id=?2 AND (reply='' OR reply=?3)", arguments)
	if written.Error != nil {
		responseError(writer, 503, "developer chat unavailable")
		return
	}
	changed := sqlRowsAffected(written.Value)
	if changed.Error != nil || changed.Value != 1 {
		responseError(writer, 409, "developer turn unavailable")
		return
	}
	var result Turn
	result.ID = input.ID
	responseJSON(writer, 200, result)
}
