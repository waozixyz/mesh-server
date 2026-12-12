package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"mesh/internal/authn"
	"mesh/internal/protocol"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type SyncRequestResult struct {
	Body  []byte
	Value SyncRequest
	Error error
}

type LoginRequestResult struct {
	Body  []byte
	Value protocol.LoginRequest
	Error error
}

type DeleteRequestResult struct {
	Body  []byte
	Value protocol.DeleteRequest
	Error error
}

type DeleteWithKeyRequestResult struct {
	Body  []byte
	Value protocol.DeleteWithKeyRequest
	Error error
}

type RequestSignature struct {
	Value   string
	Context string
}

type ExportedAccountKey struct {
	PublicID   string
	Encrypted  bool
	PrivateKey []byte
}

type ExportedAccountKeyResult struct {
	Value ExportedAccountKey
	Error error
}

type PayloadLimitResult struct {
	Value int
	Error error
}

type EnvelopeHeader struct {
	V          int    `json:"v"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

func syncRequestAtoi(value string) PayloadLimitResult {
	var result PayloadLimitResult
	result.Value, result.Error = strconv.Atoi(value)
	return result
}

func syncRequestApplyHeaderUser(request *http.Request, bodyUser *string) error {
	header := authn.UserHeader(request)
	if header.Value == "" {
		return errors.New("missing X-Mesh-User")
	}
	if *(bodyUser) == "" {
		*(bodyUser) = header.Value
		return nil
	}
	*bodyUser = strings.ToLower(strings.TrimSpace(*(bodyUser)))
	if *(bodyUser) != header.Value {
		parts := []string{header.Name, " does not match user_id_hash"}
		return errors.New(strings.Join(parts, ""))
	}
	return nil
}

func syncRequestSignatureHeader(request *http.Request) RequestSignature {
	var result RequestSignature
	result.Context = "ksync-sync-v1"
	headers := request.Header
	names := [4]string{"X-Mesh-Signature", "X-Daochi-Signature", "X-Ksync-Signature", "X-Inbe-Signature"}
	contexts := [4]string{"mesh-sync-v1", "daochi-sync-v1", "ksync-sync-v1", "inbe-sync-v1"}
	var index int64 = 0
	for index < 4 {
		value := strings.TrimSpace(wire.HeaderValue(headers, names[index]))
		if value != "" {
			result.Value = value
			result.Context = contexts[index]
			return result
		}
		index++
	}
	return result
}

func syncRequestParseSync(bytes []byte) SyncRequestResult {
	var result SyncRequestResult
	if json.Unmarshal(bytes, &result.Value) != nil {
		result.Error = errors.New("invalid json")
		return result
	}
	result.Value.UserIDHash = strings.ToLower(strings.TrimSpace(result.Value.UserIDHash))
	result.Value.AppID = strings.TrimSpace(result.Value.AppID)
	result.Value.PublicKey = strings.TrimSpace(result.Value.PublicKey)
	result.Value.ClientID = strings.TrimSpace(result.Value.ClientID)
	var index int64 = 0
	for index < int64(len(result.Value.EncryptedRecords)) {
		item := &(result.Value.EncryptedRecords[index])
		item.Collection = strings.TrimSpace(item.Collection)
		item.ID = strings.TrimSpace(item.ID)
		item.KeyID = strings.TrimSpace(item.KeyID)
		item.Nonce = strings.TrimSpace(item.Nonce)
		item.UpdatedAt = strings.TrimSpace(item.UpdatedAt)
		item.ContentHash = strings.ToLower(strings.TrimSpace(item.ContentHash))
		item.ParentID = strings.TrimSpace(item.ParentID)
		index++
	}
	return result
}

func syncRequestReadSync(writer http.ResponseWriter, request *http.Request, limit int64) SyncRequestResult {
	var result SyncRequestResult
	read := transport.ReadJSON(writer, request, limit)
	if read.Error != nil {
		result.Error = read.Error
		return result
	}
	result = syncRequestParseSync(read.Value)
	result.Body = read.Value
	return result
}

func syncRequestIsEncryptedEnvelope(bytes []byte) bool {
	var envelope EnvelopeHeader
	if !json.Valid(bytes) || (json.Unmarshal(bytes, &envelope) != nil) {
		return false
	}
	return (envelope.V == 1 || envelope.V == 2) && strings.TrimSpace(envelope.Nonce) != "" && strings.TrimSpace(envelope.Ciphertext) != ""
}

func syncRequestEmptyChanges() SyncChanges {
	var result SyncChanges
	result.Habits = make([]protocol.Habit, 0)
	result.HabitDays = make([]protocol.HabitDay, 0)
	result.Sessions = make([]protocol.Session, 0)
	result.MeditationLogs = make([]protocol.MeditationLog, 0)
	result.SocialCache = make([]SocialSnapshot, 0)
	result.EncryptedRecords = make([]protocol.EncryptedRecord, 0)
	return result
}

func syncRequestReadLogin(writer http.ResponseWriter, request *http.Request, limit int64) LoginRequestResult {
	var result LoginRequestResult
	read := transport.ReadJSON(writer, request, limit)
	if read.Error != nil {
		result.Error = read.Error
		return result
	}
	if json.Unmarshal(read.Value, &result.Value) != nil {
		result.Error = errors.New("invalid json")
		return result
	}
	result.Value.UserIDHash = strings.ToLower(strings.TrimSpace(result.Value.UserIDHash))
	result.Value.PublicKey = strings.TrimSpace(result.Value.PublicKey)
	result.Value.ClientID = strings.TrimSpace(result.Value.ClientID)
	result.Body = read.Value
	return result
}

func syncRequestReadDelete(writer http.ResponseWriter, request *http.Request, limit int64) DeleteRequestResult {
	var result DeleteRequestResult
	read := transport.ReadJSON(writer, request, limit)
	if read.Error != nil {
		result.Error = read.Error
		return result
	}
	if json.Unmarshal(read.Value, &result.Value) != nil {
		result.Error = errors.New("invalid json")
		return result
	}
	result.Value.UserIDHash = strings.ToLower(strings.TrimSpace(result.Value.UserIDHash))
	result.Body = read.Value
	return result
}

func syncRequestReadDeleteWithKey(writer http.ResponseWriter, request *http.Request, limit int64) DeleteWithKeyRequestResult {
	var result DeleteWithKeyRequestResult
	read := transport.ReadJSON(writer, request, limit)
	if read.Error != nil {
		result.Error = read.Error
		return result
	}
	if json.Unmarshal(read.Value, &result.Value) != nil {
		result.Error = errors.New("invalid json")
		return result
	}
	result.Value.UserIDHash = strings.ToLower(strings.TrimSpace(result.Value.UserIDHash))
	result.Value.ExportedKey = wire.ExportedAccountKeyTrimLegacyWhitespace(result.Value.ExportedKey)
	if !wire.ValidUserID(result.Value.UserIDHash) {
		result.Error = errors.New("invalid user_id_hash")
		return result
	}
	if result.Value.ExportedKey == "" {
		result.Error = errors.New("exported_key required")
	}
	result.Body = read.Value
	return result
}

func syncRequestNormalizeMeditationDurations(logs []protocol.MeditationLog) {
	var index int64 = 0
	for index < int64(len(logs)) {
		if (logs[index]).DurationSeconds == 0 && (logs[index]).Duration != 0 {
			(logs[index]).DurationSeconds = (logs[index]).Duration
		}
		index++
	}
}

func syncRequestParseExportedKey(value string) ExportedAccountKeyResult {
	var result ExportedAccountKeyResult
	parsed := wire.ExportedAccountKeyParse(value)
	if parsed.Error != "" {
		result.Error = errors.New(parsed.Error)
		return result
	}
	if parsed.HasPublicID {
		result.Value.PublicID = string(parsed.PublicID[:64:64])
	}
	result.Value.Encrypted = parsed.Encrypted
	result.Value.PrivateKey = parsed.PrivateKey.Data[0:parsed.PrivateKey.Count]
	return result
}

func syncRequestEncryptedPayloadLimit(request *http.Request, configuredMax int) PayloadLimitResult {
	var result PayloadLimitResult
	result.Value = configuredMax
	names := []string{"X-Mesh-Limit", "X-Ksync-Limit"}
	value := authn.HeaderAlias(request, names)
	if value != "" {
		parsed := syncRequestAtoi(value)
		if parsed.Error != nil || parsed.Value <= 0 {
			result.Value = 0
			result.Error = errors.New("invalid X-Mesh-Limit")
			return result
		}
		result.Value = parsed.Value
	}
	if configuredMax > 0 && (result.Value == 0 || result.Value > configuredMax) {
		result.Value = configuredMax
	}
	return result
}

func syncRequestTransitionMode(request SyncRequest) string {
	if request.ProtocolVersion >= 5 {
		return "encrypted_primary"
	}
	if request.ProtocolVersion >= 4 {
		return "dual_write"
	}
	return ""
}

func syncRequestIncludeLegacyPrivateData(request SyncRequest) bool {
	return request.ProtocolVersion < 5 || request.IncludeLegacyData
}

func syncRequestHasLocalChanges(request SyncRequest) bool {
	return request.FullSyncRequested || len(request.MeditationLogs) > 0 || len(request.Habits) > 0 || len(request.HabitDays) > 0 || len(request.Sessions) > 0 || len(request.EncryptedRecords) > 0 || len(request.Ops) > 0
}

func syncRequestPublicKey(request SyncRequest) wire.JSONResult {
	var result wire.JSONResult
	if strings.TrimSpace(request.PublicKey) == "" {
		return result
	}
	decoded := wire.DecodeBinaryField(request.PublicKey)
	if decoded.Error != "" {
		result.Error = errors.New("invalid public_key")
		return result
	}
	if len(decoded.Value) != 1312 {
		result.Error = errors.New("wrong public_key size")
		return result
	}
	key := []byte(decoded.Value)
	if protocol.EncryptedRecordValidateAccountKey(request.UserIDHash, key) != nil {
		result.Error = errors.New("public_key does not match user_id_hash")
		return result
	}
	result.Value = key
	return result
}
