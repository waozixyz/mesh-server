package main

type CollectionEvent struct {
	Type       string `json:"type"`
	Collection string `json:"collection"`
	Version    int64  `json:"version"`
}

type CollectionVersion struct {
	Value  int64
	Active bool
}

func delegatedWsCurrent(value Authorizations, context Context, sessionID string, grantID string, collection string) CollectionVersion {
	var result CollectionVersion
	opened := sqlBegin(value.Database, context, nil)
	if opened.Error != nil {
		return result
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	now := timeUnix(timeNow())
	arguments := []any{sessionID, grantID, now}
	locked := sqlExecTx(transaction, context, "UPDATE server_authorization_sessions SET session_id=session_id WHERE session_id=?1 AND grant_id=?2 AND expires_at>?3", arguments)
	if locked.Error != nil {
		return result
	}
	changed := sqlRowsAffected(locked.Value)
	if changed.Error != nil || changed.Value != 1 {
		return result
	}
	active := authorizationActiveGrant(transaction, context, grantID, value.NodeID, value.Configuration.BaseURL, now)
	if active.Authentication.Error != nil || active.Authentication.Status != 0 || !authorizationAllowed(active.Value, collection, false) {
		return result
	}
	arguments[0] = active.Value.AccountID
	arguments[1] = collection
	for _, scope := range active.Value.Scopes {
		if scope.Collection == collection {
			arguments[2] = scope.KeyID
		}
	}
	destinations := [1]any{&result.Value}
	row := sqlQueryRowTx(transaction, context, "SELECT COALESCE(MAX(server_version),0) FROM server_encrypted_records WHERE user_id_hash=?1 AND collection=?2 AND key_id=?3", arguments[:3:3])
	if sqlScanRow(row, destinations[:1:1]) !=
		nil || (sqlCommit(transaction) !=
		nil) {
		return result
	}
	result.Active = true
	return result
}

func delegatedWsHandle(value Authorizations, writer ResponseWriter, request *Request) {
	if !authorizationHttpGuard(value, writer, request) {
		return
	}
	if !sessionSocketHeaders(request) {
		responseError(writer, 401, "delegate socket proof required")
		return
	}
	context := httpContext(request)
	opened := sqlBegin(value.Database, context, nil)
	if opened.Error != nil {
		responseError(writer, 503, "delegate socket unavailable")
		return
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	var empty [0]uint8
	_ = empty
	var value_2 []byte
	principal := sessionAuthenticateTx(transaction, context, request, value_2[:len(value_2):len(value_2)], value.NodeID, value.Configuration.BaseURL)
	if principal.Authentication.Error != nil || principal.Authentication.Status != 0 {
		httpAuthRespond(writer, value.Counters, principal.Authentication)
		return
	}
	collection := urlValue(urlQuery(httpRequestURL(request)), "collection")
	if !authorizationAllowed(principal.Grant, collection, false) {
		responseError(writer, 403, "delegate socket scope mismatch")
		return
	}
	var proof RequestProof
	decoded := delegatedWsReadProof(request, &proof)
	if !decoded || (sqlCommit(transaction) !=
		nil) {
		responseError(writer, 503, "delegate socket unavailable")
		return
	}
	accepted := websocketAccept(writer, request)
	if accepted.Error != nil {
		return
	}
	defer ignoreCleanupError(accepted.Connection.Close)
	child := contextWithCancel(context)
	defer child.Cancel()
	pings := readSocketPings(child.Value, accepted, child.Cancel)
	ticker := timeNewTicker(Duration(500000000))
	defer ticker.Stop()
	var version int64 = -1
	var ticks int64 = 0
	for {
		current := delegatedWsCurrent(value, child.Value, proof.SessionID, principal.Grant.GrantID, collection)
		if !current.Active {
			return
		}
		_ = accepted.Connection.SetWriteDeadline(timeAdd(timeNow(), Duration(10000000000)))
		if current.Value != version {
			event := CollectionEvent{Type: "collection_changed", Collection: collection, Version: current.Value}
			if websocketWriteJSON(accepted.Connection, event) !=
				nil {
				return
			}
			version = current.Value
		} else if ticks%60 == 0 {
			var value_8 []byte
			if websocketWriteFrame(accepted.Connection, 9, value_8[:len(value_8):len(value_8)]) !=
				nil {
				return
			}
		}
		select {
		case <-child.Value.Done():
			return
		case payload := <-pings:
			if err := websocketWriteFrame(accepted.Connection, 10, payload); err != nil {
				return
			}
		case <-ticker.C:
			ticks++
		}
	}
}

func delegatedWsReadProof(request *Request, proof *RequestProof) bool {
	return strictJsonDecode([]byte(wireHeadersValue(httpHeaders(request), "X-Mesh-Delegate")), proof) ==
		nil
}
