package main

func recordValidationValidMetadata(item EncryptedRecord) bool {
	if item.FreeBytes < 0 || item.FreeBytes > 524288 {
		return false
	}
	hash := wireTextTrimSpace(item.ContentHash)
	parent := wireTextTrimSpace(item.ParentID)
	if hash != "" && !identityValidUserID(hash) {
		return false
	}
	if parent != "" && !identityValidEncryptedRecordID(parent) {
		return false
	}
	return item.SchemaVersion >= 0 && item.SchemaVersion <= 65535
}

func recordValidationValid(item EncryptedRecord) bool {
	if !identityValidNamespace(wireTextTrimSpace(item.Collection)) || !identityValidEncryptedRecordID(wireTextTrimSpace(item.ID)) {
		return false
	}
	if wireTextTrimSpace(item.UpdatedAt) == "" {
		return false
	}
	if item.DeletedAt == 0 && wireTextTrimSpace(item.Ciphertext) == "" {
		return false
	}
	if (item.PackedNonce == "") != (item.PackedCiphertext == "") || len(item.PackedNonce) > 256 || len(item.PackedCiphertext) > 262144 || (item.DeletedAt != 0 && item.PackedCiphertext != "") {
		return false
	}
	return len(item.Ciphertext) <= 262144 && len(item.Nonce) <= 256 && len(item.KeyID) <= 128 && recordValidationValidMetadata(item)

}

func recordValidationValidForProtocol(item EncryptedRecord, version int) bool {
	if !recordValidationValid(item) {
		return false
	}
	if version < 6 && item.PackedCiphertext != "" {
		return false
	}
	if version >= 5 {
		return identityValidEncryptedHierarchyCollection(item.Collection) || identityValidLegacyEncryptedCollection(item.Collection)
	}
	return true
}

func recordValidationReadableByLegacy(item EncryptedRecord) bool {
	bare := item.DeletedAt != 0 && item.Nonce == "" && item.Ciphertext == ""
	return !bare || textToolsTextHasPrefix(item.Collection, "private.entity.")

}
