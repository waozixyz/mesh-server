package main

import "strings"

var ContentFreeDeletions = "content-free-deletions"

func encryptedRecordValidateAccountKey(userID string, publicKey []byte) Error {
	if userID != signingSHA256Hex(publicKey) {
		return errorsNew("public key hash mismatch")
	}
	return nil
}

func encryptedRecordReadableBy(records []EncryptedRecord, capabilities []string) []EncryptedRecord {
	for _, capability := range capabilities {
		if capability == "content-free-deletions" {
			return records
		}
	}
	readable := make([]EncryptedRecord, 0, len(records))
	for _, item := range records {
		if recordValidationReadableByLegacy(item) {
			readable = append(readable, item)
		}
	}
	return readable
}

func encryptedRecordContentKey(item EncryptedRecord) string {
	parts := []string{item.ContentHash, "\x00", item.Ciphertext}
	return strings.Join(parts, "")
}
