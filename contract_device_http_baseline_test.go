package main

// Original device HTTP handlers retained as an independent migration oracle.

import (
	"encoding/json"
	"errors"
	"net/http"
)

func (s *Server) baselineHandleAccountDevices(w http.ResponseWriter, r *http.Request) {
	accountID, ok := s.baselineBearerUser(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		listed := deviceKeysList(s.Store.Database, r.Context(), accountID)
		devices, err := listed.Value, listed.Error
		if err != nil {
			responseError(w, http.StatusInternalServerError, "device list failed")
			return
		}
		responseJSON(w, http.StatusOK, map[string]any{"devices": devices})
		return
	case http.MethodDelete:
		s.baselineHandleDeviceRevocation(w, r, accountID)
		return
	}
	bodyResult := httpBodyReadJSON(w, r, s.Cfg.MaxBodyBytes)
	body, err := bodyResult.Value, bodyResult.Error
	if err != nil {
		responseError(w, http.StatusBadRequest, err.Error())
		return
	}
	var request DeviceRegistrationRequest
	if err := json.Unmarshal(body, &request); err != nil {
		responseError(w, http.StatusBadRequest, "invalid device registration")
		return
	}
	deviceKeysNormalizeRegistration(&request)
	if err := s.baselineVerifyDeviceRegistration(r.Context(), accountID, request); err != nil {
		s.baselineWriteAuthError(w, err)
		return
	}
	device := DeviceKey{
		AccountID: accountID,
		AppID:     request.AppID,
		KeyID:     request.KeyID,
		ClientID:  request.ClientID,
		PublicKey: request.PublicKey,
	}
	if err := deviceKeysRegister(s.Store.Database, r.Context(), device, request.Nonce, errSignedTxReplay); err != nil {
		if errors.Is(err, errSignedTxReplay) {
			responseError(w, http.StatusConflict, "device registration replay")
			return
		}
		responseError(w, http.StatusInternalServerError, "device registration failed")
		return
	}
	responseJSON(w, http.StatusOK, device)
}

func (s *Server) baselineHandleDeviceRevocation(w http.ResponseWriter, r *http.Request, accountID string) {
	bodyResult := httpBodyReadJSON(w, r, s.Cfg.MaxBodyBytes)
	body, err := bodyResult.Value, bodyResult.Error
	if err != nil {
		responseError(w, http.StatusBadRequest, err.Error())
		return
	}
	var request DeviceRevocationRequest
	if err := json.Unmarshal(body, &request); err != nil {
		responseError(w, http.StatusBadRequest, "invalid device revocation")
		return
	}
	deviceKeysNormalizeRevocation(&request)
	if err := s.baselineVerifyDeviceRevocation(r.Context(), accountID, request); err != nil {
		s.baselineWriteAuthError(w, err)
		return
	}
	if err := deviceKeysRevoke(s.Store.Database, r.Context(), accountID, request, errSignedTxReplay); err != nil {
		if errors.Is(err, errSignedTxReplay) {
			responseError(w, http.StatusConflict, "device revocation replay")
			return
		}
		responseError(w, http.StatusInternalServerError, "device revocation failed")
		return
	}
	responseJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}
