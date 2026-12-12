package server

// Original device HTTP handlers retained as an independent migration oracle.

import (
	"encoding/json"
	"errors"
	"net/http"

	"mesh/internal/authn"
	"mesh/internal/transport"
)

func (s *Server) baselineHandleAccountDevices(w http.ResponseWriter, r *http.Request) {
	accountID, ok := s.baselineBearerUser(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		listed := authn.DeviceKeysList(s.Store.Database, r.Context(), accountID)
		devices, err := listed.Value, listed.Error
		if err != nil {
			transport.WriteError(w, http.StatusInternalServerError, "device list failed")
			return
		}
		transport.WriteJSON(w, http.StatusOK, map[string]any{"devices": devices})
		return
	case http.MethodDelete:
		s.baselineHandleDeviceRevocation(w, r, accountID)
		return
	}
	bodyResult := transport.ReadJSON(w, r, s.Cfg.MaxBodyBytes)
	body, err := bodyResult.Value, bodyResult.Error
	if err != nil {
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	var request authn.DeviceRegistrationRequest
	if err := json.Unmarshal(body, &request); err != nil {
		transport.WriteError(w, http.StatusBadRequest, "invalid device registration")
		return
	}
	authn.DeviceKeysNormalizeRegistration(&request)
	if err := s.baselineVerifyDeviceRegistration(r.Context(), accountID, request); err != nil {
		s.baselineWriteAuthError(w, err)
		return
	}
	device := authn.DeviceKey{
		AccountID: accountID,
		AppID:     request.AppID,
		KeyID:     request.KeyID,
		ClientID:  request.ClientID,
		PublicKey: request.PublicKey,
	}
	if err := authn.DeviceKeysRegister(s.Store.Database, r.Context(), device, request.Nonce, errSignedTxReplay); err != nil {
		if errors.Is(err, errSignedTxReplay) {
			transport.WriteError(w, http.StatusConflict, "device registration replay")
			return
		}
		transport.WriteError(w, http.StatusInternalServerError, "device registration failed")
		return
	}
	transport.WriteJSON(w, http.StatusOK, device)
}

func (s *Server) baselineHandleDeviceRevocation(w http.ResponseWriter, r *http.Request, accountID string) {
	bodyResult := transport.ReadJSON(w, r, s.Cfg.MaxBodyBytes)
	body, err := bodyResult.Value, bodyResult.Error
	if err != nil {
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	var request authn.DeviceRevocationRequest
	if err := json.Unmarshal(body, &request); err != nil {
		transport.WriteError(w, http.StatusBadRequest, "invalid device revocation")
		return
	}
	authn.DeviceKeysNormalizeRevocation(&request)
	if err := s.baselineVerifyDeviceRevocation(r.Context(), accountID, request); err != nil {
		s.baselineWriteAuthError(w, err)
		return
	}
	if err := authn.DeviceKeysRevoke(s.Store.Database, r.Context(), accountID, request, errSignedTxReplay); err != nil {
		if errors.Is(err, errSignedTxReplay) {
			transport.WriteError(w, http.StatusConflict, "device revocation replay")
			return
		}
		transport.WriteError(w, http.StatusInternalServerError, "device revocation failed")
		return
	}
	transport.WriteJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}
