package server

import (
	"encoding/hex"
	"errors"
	"strconv"
	"strings"

	"mesh/internal/signing"
	"mesh/internal/wire"
)

type RecordWriterRole int64

const (
	RecordWriterRoleWRITER_UNKNOWN        = 0
	RecordWriterRoleWRITER_TRANSPORT_ONLY = 1
	RecordWriterRoleWRITER_DELEGATED      = 2
)

type RecordProvenanceMutation struct {
	AccountID   string `json:"account_id"`
	AppID       string `json:"app_id"`
	Collection  string `json:"collection"`
	ID          string `json:"id"`
	Version     int64  `json:"version"`
	ContentHash string `json:"content_hash"`
	Timestamp   int64  `json:"timestamp"`
	Tombstone   bool   `json:"tombstone"`
	Signature   string `json:"signature,omitempty"`
}

type RecordProvenanceAuthorization struct {
	Role                     RecordWriterRole `json:"role"`
	AccountID                string           `json:"account_id"`
	AppID                    string           `json:"app_id"`
	Collection               string           `json:"collection"`
	DelegatedWriterID        string           `json:"delegated_writer_id,omitempty"`
	DelegatedWriterExpiresAt int64            `json:"delegated_writer_expires_at,omitempty"`
	Now                      int64            `json:"now"`
}

type RecordProvenanceState struct {
	AccountID  string `json:"account_id"`
	AppID      string `json:"app_id"`
	Collection string `json:"collection"`
	ID         string `json:"id"`
	Version    int64  `json:"version"`
	Timestamp  int64  `json:"timestamp"`
	Signed     bool   `json:"signed"`
}

type RecordProvenanceResult struct {
	Verified bool
	State    RecordProvenanceState
	Error    error
}

type recordProvenanceHexResult struct {
	Value []byte
	Error error
}

func recordProvenanceDecodeHex(value string) recordProvenanceHexResult {
	var result recordProvenanceHexResult
	result.Value, result.Error = hex.DecodeString(value)
	return result
}

var RecordProvenanceDomain = "mesh-record-provenance-v1"
var LegacyRecordProvenanceDomain = "daochi-record-provenance-v1"

const RecordProvenanceMaxFutureSeconds = 300

var RecordMutation = "record"
var TombstoneMutation = "tombstone"

func recordProvenanceValidContentHash(value string) bool {
	if !wire.ValidUserID(value) {
		return false
	}
	return wire.ValidUserID(wire.TrimSpace(value))
}

func recordProvenanceValidMutation(mutation RecordProvenanceMutation) bool {
	if !wire.ValidUserID(mutation.AccountID) || !wire.ValidNamespace(mutation.AppID) || !wire.ValidNamespace(mutation.Collection) || !wire.ValidEncryptedRecordID(mutation.ID) || !recordProvenanceValidContentHash(mutation.ContentHash) {
		return false
	}
	return mutation.Version > 0 && mutation.Timestamp > 0
}

func recordProvenanceValidAuthorizationScope(mutation RecordProvenanceMutation, authorization RecordProvenanceAuthorization) bool {
	if !wire.ValidUserID(authorization.AccountID) || !wire.ValidNamespace(authorization.AppID) || !wire.ValidNamespace(authorization.Collection) {
		return false
	}
	return authorization.AccountID == mutation.AccountID && authorization.AppID == mutation.AppID && authorization.Collection == mutation.Collection
}

func recordProvenanceValidMutationTime(mutation RecordProvenanceMutation, authorization RecordProvenanceAuthorization) bool {
	if authorization.Now <= 0 {
		return false
	}
	return mutation.Timestamp <= authorization.Now+300
}

func recordProvenanceSameRecord(mutation RecordProvenanceMutation, state RecordProvenanceState) bool {
	return mutation.AccountID == state.AccountID && mutation.AppID == state.AppID && mutation.Collection == state.Collection && mutation.ID == state.ID
}

func recordProvenanceValidDelegatedWriter(authorization RecordProvenanceAuthorization) bool {
	if !wire.ValidNamespace(authorization.DelegatedWriterID) {
		return false
	}
	return authorization.Now > 0 && authorization.DelegatedWriterExpiresAt > authorization.Now
}

func recordProvenanceStateFor(mutation RecordProvenanceMutation, signed bool) RecordProvenanceState {
	var state RecordProvenanceState
	state.AccountID = mutation.AccountID
	state.AppID = mutation.AppID
	state.Collection = mutation.Collection
	state.ID = mutation.ID
	state.Version = mutation.Version
	state.Timestamp = mutation.Timestamp
	state.Signed = signed
	return state
}

func recordProvenanceCanonicalRecordProvenanceMessageWithDomain(domain string, mutation RecordProvenanceMutation) string {
	kind := "record"
	if mutation.Tombstone {
		kind = "tombstone"
	}
	parts := []string{domain, kind, mutation.AccountID, mutation.AppID, mutation.Collection, mutation.ID, strconv.FormatInt(int64(mutation.Version), 10), mutation.ContentHash, strconv.FormatInt(int64(mutation.Timestamp), 10), ""}
	return strings.Join(parts, "\n")
}

func recordProvenanceCanonicalRecordProvenanceMessage(mutation RecordProvenanceMutation) string {
	return recordProvenanceCanonicalRecordProvenanceMessageWithDomain("mesh-record-provenance-v1", mutation)
}

func recordProvenanceVerifyRecordProvenance(mutation RecordProvenanceMutation, publicKeyText string, authorization RecordProvenanceAuthorization, previous *RecordProvenanceState) RecordProvenanceResult {
	var result RecordProvenanceResult
	if !recordProvenanceValidMutation(mutation) {
		result.Error = errors.New("invalid record provenance mutation")
		return result
	}
	if !recordProvenanceValidAuthorizationScope(mutation, authorization) {
		result.Error = errors.New("record provenance scope is not authorized")
		return result
	}
	if !recordProvenanceValidMutationTime(mutation, authorization) {
		result.Error = errors.New("record provenance time is invalid")
		return result
	}
	if RecordWriterRole(authorization.Role) != RecordWriterRole(1) && RecordWriterRole(authorization.Role) != RecordWriterRole(2) {
		result.Error = errors.New("record writer role is unknown")
		return result
	}
	if RecordWriterRole(authorization.Role) == RecordWriterRole(2) && !recordProvenanceValidDelegatedWriter(authorization) {
		result.Error = errors.New("delegated writer trust is not explicit")
		return result
	}
	decodedKey := recordProvenanceDecodeHex(wire.TrimSpace(publicKeyText))
	if decodedKey.Error != nil || len(decodedKey.Value) != 1312 {
		result.Error = errors.New("invalid record owner public key")
		return result
	}
	if signing.SHA256Hex(decodedKey.Value) != mutation.AccountID {
		result.Error = errors.New("record owner key does not match account")
		return result
	}
	if previous != nil {
		if !recordProvenanceSameRecord(mutation, *(previous)) {
			result.Error = errors.New("record provenance state targets another record")
			return result
		}
		if mutation.Version <= previous.Version {
			result.Error = errors.New("record provenance version replay or rollback")
			return result
		}
		if mutation.Timestamp < previous.Timestamp {
			result.Error = errors.New("record provenance timestamp rollback")
			return result
		}
	}
	signed := wire.TrimSpace(mutation.Signature) != ""
	if RecordWriterRole(authorization.Role) == RecordWriterRole(1) && !signed {
		result.Error = errors.New("transport-only writer requires an owner signature")
		return result
	}
	if previous != nil && previous.Signed && !signed {
		result.Error = errors.New("signed record provenance cannot downgrade to delegated unsigned")
		return result
	}
	if signed {
		decodedSignature := wire.DecodeBinaryField(mutation.Signature)
		if decodedSignature.Error != "" {
			result.Error = errors.New("invalid record provenance signature encoding")
			return result
		}
		signatureBytes := []byte(decodedSignature.Value)
		if len(signatureBytes) != 2420 {
			result.Error = errors.New("wrong record provenance signature size")
			return result
		}
		message := []byte(recordProvenanceCanonicalRecordProvenanceMessage(mutation))
		if !mlDsa44Verify(decodedKey.Value, message, signatureBytes) && (authorization.Now > 1826928000 || !mlDsa44Verify(decodedKey.Value, []byte(recordProvenanceCanonicalRecordProvenanceMessageWithDomain("daochi-record-provenance-v1", mutation)), signatureBytes)) {
			result.Error = errors.New("record provenance signature rejected")
			return result
		}
	}
	result.State = recordProvenanceStateFor(mutation, signed)
	result.Verified = true
	return result
}
