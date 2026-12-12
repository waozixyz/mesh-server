package main

type Devices struct {
	Database      *Database
	Configuration *Config
	Counters      *ServerMetrics
	Verify        VerifySignature
	ReplayError   Error
	Limiter       *RateLimiter
}

type DevicesResponse struct {
	Devices []DeviceKey `json:"devices"`
}

type DeviceRevocationResponse struct {
	Status string `json:"status"`
}

func deviceHttpRoute(devices Devices, writer ResponseWriter, request *Request) {
	user := httpAuthBearerUser(devices.Database, request, devices.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, devices.Counters, user.Authentication)
		return
	}
	method := httpMethod(request)
	if method == "GET" {
		listed := deviceKeysList(devices.Database, httpContext(request), user.Value)
		if listed.Error != nil {
			responseError(writer, 500, "device list failed")
			return
		}
		var value DevicesResponse
		value.Devices = listed.Value
		responseJSON(writer, 200, value)
		return
	}
	if method == "DELETE" {
		deviceHttpRevoke(devices, writer, request, user.Value)
		return
	}
	if !verifyTwoFactor(devices.Database, httpContext(request), devices.Limiter, request, devices.Configuration.TokenSecret, user.Value, "", timeUnix(timeNow()), writer) {
		return
	}
	body := httpBodyReadJSON(writer, request, devices.Configuration.MaxBodyBytes)
	if body.Error != nil {
		responseError(writer, 400, errorsMessage(body.Error))
		return
	}
	var registration DeviceRegistrationRequest
	if jsonUnmarshal(body.Value, &registration) !=
		nil {
		responseError(writer, 400, "invalid device registration")
		return
	}
	deviceKeysNormalizeRegistration(&registration)
	context := httpContext(request)
	verified := deviceKeysVerifyRegistration(devices.Database, context, user.Value, registration, devices.Verify)
	if verified.Error != nil || verified.Status != 0 {
		httpAuthRespond(writer, devices.Counters, verified)
		return
	}
	var device DeviceKey
	device.AccountID = user.Value
	device.AppID = registration.AppID
	device.KeyID = registration.KeyID
	device.ClientID = registration.ClientID
	device.PublicKey = registration.PublicKey
	err := deviceKeysRegister(devices.Database, context, device, registration.Nonce, devices.ReplayError)
	if err != nil {
		if errorsIs(err, devices.ReplayError) {
			responseError(writer, 409, "device registration replay")
			return
		}
		if errorsIs(err, ErrDeviceKeyRevoked) {
			responseError(writer, 409, errorsMessage(err))
			return
		}
		responseError(writer, 500, "device registration failed")
		return
	}
	responseJSON(writer, 200, device)
}

func deviceHttpRevoke(devices Devices, writer ResponseWriter, request *Request, accountID string) {
	body := httpBodyReadJSON(writer, request, devices.Configuration.MaxBodyBytes)
	if body.Error != nil {
		responseError(writer, 400, errorsMessage(body.Error))
		return
	}
	var revocation DeviceRevocationRequest
	if jsonUnmarshal(body.Value, &revocation) !=
		nil {
		responseError(writer, 400, "invalid device revocation")
		return
	}
	deviceKeysNormalizeRevocation(&revocation)
	context := httpContext(request)
	verified := deviceKeysVerifyRevocation(devices.Database, context, accountID, revocation, devices.Verify)
	if verified.Error != nil || verified.Status != 0 {
		httpAuthRespond(writer, devices.Counters, verified)
		return
	}
	err := deviceKeysRevoke(devices.Database, context, accountID, revocation, devices.ReplayError)
	if err != nil {
		if errorsIs(err, devices.ReplayError) {
			responseError(writer, 409, "device revocation replay")
			return
		}
		responseError(writer, 500, "device revocation failed")
		return
	}
	var value DeviceRevocationResponse
	value.Status = "revoked"
	responseJSON(writer, 200, value)
}
