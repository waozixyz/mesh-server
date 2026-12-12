package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"mesh/internal/authn"
	"mesh/internal/settings"
	"mesh/internal/transport"
)

type Devices struct {
	Database      *sql.DB
	Configuration *settings.Config
	Counters      *transport.ServerMetrics
	Verify        authn.VerifySignature
	ReplayError   error
	Limiter       *transport.RateLimiter
}

type DevicesResponse struct {
	Devices []authn.DeviceKey `json:"devices"`
}

type DeviceRevocationResponse struct {
	Status string `json:"status"`
}

func deviceHTTPRoute(devices Devices, writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(devices.Database, request, devices.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, devices.Counters, user.Authentication)
		return
	}
	method := request.Method
	if method == "GET" {
		listed := authn.DeviceKeysList(devices.Database, request.Context(), user.Value)
		if listed.Error != nil {
			transport.WriteError(writer, 500, "device list failed")
			return
		}
		var value DevicesResponse
		value.Devices = listed.Value
		transport.WriteJSON(writer, 200, value)
		return
	}
	if method == "DELETE" {
		deviceHTTPRevoke(devices, writer, request, user.Value)
		return
	}
	if !verifyTwoFactor(devices.Database, request.Context(), devices.Limiter, request, devices.Configuration.TokenSecret, user.Value, "", time.Now().Unix(), writer) {
		return
	}
	body := transport.ReadJSON(writer, request, devices.Configuration.MaxBodyBytes)
	if body.Error != nil {
		transport.WriteError(writer, 400, body.Error.Error())
		return
	}
	var registration authn.DeviceRegistrationRequest
	if json.Unmarshal(body.Value, &registration) != nil {
		transport.WriteError(writer, 400, "invalid device registration")
		return
	}
	authn.DeviceKeysNormalizeRegistration(&registration)
	ctx := request.Context()
	verified := authn.DeviceKeysVerifyRegistration(devices.Database, ctx, user.Value, registration, devices.Verify)
	if verified.Error != nil || verified.Status != 0 {
		authn.Respond(writer, devices.Counters, verified)
		return
	}
	var device authn.DeviceKey
	device.AccountID = user.Value
	device.AppID = registration.AppID
	device.KeyID = registration.KeyID
	device.ClientID = registration.ClientID
	device.PublicKey = registration.PublicKey
	err := authn.DeviceKeysRegister(devices.Database, ctx, device, registration.Nonce, devices.ReplayError)
	if err != nil {
		if errors.Is(err, devices.ReplayError) {
			transport.WriteError(writer, 409, "device registration replay")
			return
		}
		if errors.Is(err, authn.ErrDeviceKeyRevoked) {
			transport.WriteError(writer, 409, err.Error())
			return
		}
		transport.WriteError(writer, 500, "device registration failed")
		return
	}
	transport.WriteJSON(writer, 200, device)
}

func deviceHTTPRevoke(devices Devices, writer http.ResponseWriter, request *http.Request, accountID string) {
	body := transport.ReadJSON(writer, request, devices.Configuration.MaxBodyBytes)
	if body.Error != nil {
		transport.WriteError(writer, 400, body.Error.Error())
		return
	}
	var revocation authn.DeviceRevocationRequest
	if json.Unmarshal(body.Value, &revocation) != nil {
		transport.WriteError(writer, 400, "invalid device revocation")
		return
	}
	authn.DeviceKeysNormalizeRevocation(&revocation)
	ctx := request.Context()
	verified := authn.DeviceKeysVerifyRevocation(devices.Database, ctx, accountID, revocation, devices.Verify)
	if verified.Error != nil || verified.Status != 0 {
		authn.Respond(writer, devices.Counters, verified)
		return
	}
	err := authn.DeviceKeysRevoke(devices.Database, ctx, accountID, revocation, devices.ReplayError)
	if err != nil {
		if errors.Is(err, devices.ReplayError) {
			transport.WriteError(writer, 409, "device revocation replay")
			return
		}
		transport.WriteError(writer, 500, "device revocation failed")
		return
	}
	var value DeviceRevocationResponse
	value.Status = "revoked"
	transport.WriteJSON(writer, 200, value)
}
