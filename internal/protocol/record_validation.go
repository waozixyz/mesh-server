package protocol

import (
	"strings"

	"mesh/internal/wire"
)

func recordValidationValidMetadata(item EncryptedRecord) bool {
	if item.FreeBytes < 0 || item.FreeBytes > 524288 {
		return false
	}
	hash := wire.TrimSpace(item.ContentHash)
	parent := wire.TrimSpace(item.ParentID)
	if hash != "" && !wire.ValidUserID(hash) {
		return false
	}
	if parent != "" && !wire.ValidEncryptedRecordID(parent) {
		return false
	}
	return item.SchemaVersion >= 0 && item.SchemaVersion <= 65535
}

func RecordValidationValid(item EncryptedRecord) bool {
	if !wire.ValidNamespace(wire.TrimSpace(item.Collection)) || !wire.ValidEncryptedRecordID(wire.TrimSpace(item.ID)) {
		return false
	}
	if wire.TrimSpace(item.UpdatedAt) == "" {
		return false
	}
	if item.DeletedAt == 0 && wire.TrimSpace(item.Ciphertext) == "" {
		return false
	}
	if (item.PackedNonce == "") != (item.PackedCiphertext == "") || len(item.PackedNonce) > 256 || len(item.PackedCiphertext) > 262144 || (item.DeletedAt != 0 && item.PackedCiphertext != "") {
		return false
	}
	return len(item.Ciphertext) <= 262144 && len(item.Nonce) <= 256 && len(item.KeyID) <= 128 && recordValidationValidMetadata(item)
}

func RecordValidationValidForProtocol(item EncryptedRecord, version int) bool {
	if !RecordValidationValid(item) {
		return false
	}
	if version < 6 && item.PackedCiphertext != "" {
		return false
	}
	if version >= 5 {
		return wire.ValidEncryptedHierarchyCollection(item.Collection) || wire.ValidLegacyEncryptedCollection(item.Collection)
	}
	return true
}

func recordValidationReadableByLegacy(item EncryptedRecord) bool {
	bare := item.DeletedAt != 0 && item.Nonce == "" && item.Ciphertext == ""
	return !bare || strings.HasPrefix(item.Collection, "private.entity.")
}
