package server

import (
	"net/http"
	"time"

	"mesh/internal/authn"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type UnlockCommand struct {
	Product       string `json:"product"`
	SpendStars    int64  `json:"spend_stars,omitempty"`
	ExpectedStars *int64 `json:"expected_stars,omitempty"`
	ExpectedUnits int64  `json:"expected_units,omitempty"`
}

func unlockHTTPReadCommand(writer http.ResponseWriter, request *http.Request) UnlockCommand {
	var command UnlockCommand
	read := transport.ReadJSON(writer, request, 1024)
	if read.Error != nil || (wire.DecodeStrictJSON(read.Value, &command) != nil) || !wire.ValidNamespace(command.Product) {
		command.Product = ""
	}
	return command
}

func unlockHTTPHandle(accounts Accounts, writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(accounts.Database, request, accounts.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, accounts.Counters, user.Authentication)
		return
	}
	writer.Header().Set("Cache-Control", "private, no-store")
	now := time.Now().Unix()
	trialUntil := accounts.Configuration.UnlockTrialUntil
	if request.Method == "POST" {
		command := unlockHTTPReadCommand(writer, request)
		if command.Product == "" {
			transport.WriteError(writer, 400, "invalid unlock")
			return
		}
		offer := unlockFind(command.Product)
		var unlocked UnlockResult
		if cost := starPrices[command.Product]; cost > 0 {
			if command.SpendStars <= 0 || command.SpendStars > cost || command.ExpectedUnits != 0 || command.ExpectedStars != nil {
				transport.WriteError(writer, 400, "invalid star spend")
				return
			}
			unlocked = spendStars(accounts, request.Context(), user.Value, command)
		} else if command.SpendStars != 0 {
			transport.WriteError(writer, 400, "unexpected star spend")
			return
		} else if offer.Stars > 0 {
			if command.ExpectedStars == nil || *command.ExpectedStars < 0 {
				transport.WriteError(writer, 400, "invalid star total")
				return
			}
			unlocked = buyStars(accounts, request.Context(), user.Value, offer, command)
		} else if command.ExpectedStars != nil {
			transport.WriteError(writer, 400, "unexpected star total")
			return
		} else {
			unlocked = unlockConfirmed(accounts.Database, request.Context(), accounts.Configuration.WaoziIssuerPrivateKey, user.Value, command.Product, now, trialUntil, accounts.Configuration.ShoveyIslandLaunchAt, command.ExpectedUnits)
		}
		if unlocked.Error != nil {
			if unlocked.Error.Error() == "unknown product" {
				transport.WriteError(writer, 404, "unknown product")
			} else if unlocked.Error == errStarTotalChanged {
				transport.WriteError(writer, 409, errStarTotalChanged.Error())
			} else if unlocked.Error.Error() == "insufficient balance" {
				transport.WriteError(writer, 402, "insufficient balance")
			} else if unlocked.Error.Error() == "price changed; confirm a fresh quote" {
				transport.WriteError(writer, 409, "price changed; confirm a fresh quote")
			} else {
				transport.WriteError(writer, 503, "unlock unavailable")
			}
			return
		}
		transport.WriteJSON(writer, 200, unlocked)
		return
	}
	listed := unlockList(accounts.Database, request.Context(), user.Value, now, trialUntil)
	if listed.Error != nil {
		transport.WriteError(writer, 503, "unlocks unavailable")
		return
	}
	listed.Products = unlockProductsAt(now, trialUntil, accounts.Configuration.ShoveyIslandLaunchAt)
	transport.WriteJSON(writer, 200, listed)
}

func unlockHTTPPrices(accounts Accounts, writer http.ResponseWriter, request *http.Request) {
	writer.Header().Set("Cache-Control", "no-store")
	var reply UnlockPrices
	reply.Products = unlockProductsAt(time.Now().Unix(),
		accounts.Configuration.UnlockTrialUntil, accounts.Configuration.ShoveyIslandLaunchAt)
	transport.WriteJSON(writer, 200, reply)
}

func unlockHTTPGrant(accounts Accounts, writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(accounts.Database, request, accounts.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, accounts.Counters, user.Authentication)
		return
	}
	writer.Header().Set("Cache-Control", "private, no-store")
	command := unlockHTTPReadCommand(writer, request)
	if command.Product == "" {
		transport.WriteError(writer, 400, "invalid grant request")
		return
	}
	owned := unlockOwned(accounts.Database, request.Context(), user.Value, command.Product)
	if owned.Error != nil {
		transport.WriteError(writer, 503, "pack grants unavailable")
		return
	}
	if !owned.Value {
		transport.WriteError(writer, 403, "product not unlocked")
		return
	}
	issued := packGrantIssue(accounts.Configuration.WaoziIssuerPrivateKey,
		command.Product, time.Now().Unix()+3600, errDewIssuerUnavailable)
	if issued.Error != nil {
		transport.WriteError(writer, 503, "pack grants unavailable")
		return
	}
	transport.WriteJSON(writer, 200, issued)
}
