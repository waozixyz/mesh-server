package server

import (
	"context"
	"net/http"
	"time"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type CollectionEvent struct {
	Type       string `json:"type"`
	Collection string `json:"collection"`
	Version    int64  `json:"version"`
}

type CollectionVersion struct {
	Value  int64
	Active bool
}

func delegatedWsCurrent(value Authorizations, ctx context.Context, sessionID string, grantID string, collection string) CollectionVersion {
	var result CollectionVersion
	opened := dbutil.Begin(value.Database, ctx, nil)
	if opened.Error != nil {
		return result
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	now := time.Now().Unix()
	arguments := []any{sessionID, grantID, now}
	locked := dbutil.ExecTx(transaction, ctx, "UPDATE server_authorization_sessions SET session_id=session_id WHERE session_id=?1 AND grant_id=?2 AND expires_at>?3", arguments)
	if locked.Error != nil {
		return result
	}
	changed := dbutil.RowsAffected(locked.Value)
	if changed.Error != nil || changed.Value != 1 {
		return result
	}
	active := authorizationActiveGrant(transaction, ctx, grantID, value.NodeID, value.Configuration.BaseURL, now)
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
	row := transaction.QueryRowContext(ctx, "SELECT COALESCE(MAX(server_version),0) FROM server_encrypted_records WHERE user_id_hash=?1 AND collection=?2 AND key_id=?3", arguments[:3:3]...)
	if row.Scan(destinations[:1:1]...) != nil || (transaction.Commit() != nil) {
		return result
	}
	result.Active = true
	return result
}

func delegatedWsHandle(value Authorizations, writer http.ResponseWriter, request *http.Request) {
	if !authorizationHTTPGuard(value, writer, request) {
		return
	}
	if !sessionSocketHeaders(request) {
		transport.WriteError(writer, 401, "delegate socket proof required")
		return
	}
	ctx := request.Context()
	opened := dbutil.Begin(value.Database, ctx, nil)
	if opened.Error != nil {
		transport.WriteError(writer, 503, "delegate socket unavailable")
		return
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	var empty [0]uint8
	_ = empty
	var emptyBody []byte
	principal := sessionAuthenticateTx(transaction, ctx, request, emptyBody[:], value.NodeID, value.Configuration.BaseURL)
	if principal.Authentication.Error != nil || principal.Authentication.Status != 0 {
		authn.Respond(writer, value.Counters, principal.Authentication)
		return
	}
	collection := request.URL.Query().Get("collection")
	if !authorizationAllowed(principal.Grant, collection, false) {
		transport.WriteError(writer, 403, "delegate socket scope mismatch")
		return
	}
	var proof RequestProof
	decoded := delegatedWsReadProof(request, &proof)
	if !decoded || (transaction.Commit() != nil) {
		transport.WriteError(writer, 503, "delegate socket unavailable")
		return
	}
	accepted := transport.WebSocketAccept(writer, request)
	if accepted.Error != nil {
		return
	}
	defer dbutil.IgnoreCleanupError(accepted.Connection.Close)
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	pings := readSocketPings(child, accepted, cancel)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	var version int64 = -1
	var ticks int64 = 0
	for {
		current := delegatedWsCurrent(value, child, proof.SessionID, principal.Grant.GrantID, collection)
		if !current.Active {
			return
		}
		_ = accepted.Connection.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if current.Value != version {
			event := CollectionEvent{Type: "collection_changed", Collection: collection, Version: current.Value}
			if transport.WebSocketWriteJSON(accepted.Connection, event) != nil {
				return
			}
			version = current.Value
		} else if ticks%60 == 0 {
			var pingPayload []byte
			if transport.WebSocketWriteFrame(accepted.Connection, 9, pingPayload[:]) != nil {
				return
			}
		}
		select {
		case <-child.Done():
			return
		case payload := <-pings:
			if err := transport.WebSocketWriteFrame(accepted.Connection, 10, payload); err != nil {
				return
			}
		case <-ticker.C:
			ticks++
		}
	}
}

func delegatedWsReadProof(request *http.Request, proof *RequestProof) bool {
	return wire.DecodeStrictJSON([]byte(wire.HeaderValue(request.Header, "X-Mesh-Delegate")), proof) == nil
}
