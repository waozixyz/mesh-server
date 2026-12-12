package server

import (
	"net/http"
	"strconv"

	"mesh/internal/authn"
	"mesh/internal/shovey"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type gameEvidenceHTTPIntegerResult struct {
	Value int64
	Error error
}

func gameEvidenceHTTPParseInteger(text string, base int, bits int) gameEvidenceHTTPIntegerResult {
	var result gameEvidenceHTTPIntegerResult
	result.Value, result.Error = strconv.ParseInt(text, base, bits)
	return result
}

func gameEvidenceHTTPInteger(text string) gameEvidenceHTTPIntegerResult {
	return gameEvidenceHTTPParseInteger(text, 10, 32)
}

func gameEvidenceHTTPRegisterMaps(accounts Accounts, writer http.ResponseWriter, request *http.Request) {
	if !authn.RequireAdmin(writer, request, accounts.Configuration.AdminToken) {
		return
	}
	read := transport.ReadJSON(writer, request, 1048576)
	var registration shovey.MapRegistration
	if read.Error != nil || (wire.DecodeStrictJSON(read.Value, &registration) != nil) || (shovey.ValidateRegistration(registration) != nil) {
		transport.WriteError(writer, 400, "invalid map registration")
		return
	}
	err := shovey.Register(accounts.Database, request.Context(), registration)
	if err != nil {
		transport.WriteError(writer, 503, "map archive unavailable")
		return
	}
	transport.WriteJSON(writer, 200, registration)
}

func gameEvidenceHTTPHandle(accounts Accounts, writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(accounts.Database, request, accounts.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, accounts.Counters, user.Authentication)
		return
	}
	writer.Header().Set("Cache-Control", "private, no-store")
	if request.Method == "POST" {
		read := transport.ReadJSON(writer, request, 1048576)
		var completion shovey.Completion
		if read.Error != nil || (wire.DecodeStrictJSON(read.Value, &completion) != nil) {
			transport.WriteError(writer, 400, "invalid completion evidence")
			return
		}
		saved := shovey.Put(accounts.Database, request.Context(), user.Value, completion)
		if saved.Error != nil {
			if saved.Invalid {
				transport.WriteError(writer, 400, "invalid completion or unknown map version")
			} else {
				transport.WriteError(writer, 503, "completion archive unavailable")
			}
			return
		}
		transport.WriteJSON(writer, 200, saved)
		return
	}
	query := request.URL.Query()
	game := query.Get("game")
	level := gameEvidenceHTTPInteger(query.Get("level"))
	offsetText := query.Get("offset")
	if offsetText == "" {
		offsetText = "0"
	}
	offset := gameEvidenceHTTPInteger(offsetText)
	if game != "shovey.classic" || level.Error != nil || level.Value < 1 || level.Value > 4096 || offset.Error != nil || offset.Value < 0 || offset.Value > 2147483647 {
		transport.WriteError(writer, 400, "invalid completion history query")
		return
	}
	history := shovey.History(accounts.Database, request.Context(), user.Value, game, int32(level.Value), query.Get("map_hash"), int32(offset.Value))
	if history.Error != nil {
		transport.WriteError(writer, 400, "completion history unavailable or invalid map version")
		return
	}
	transport.WriteJSON(writer, 200, history)
}
