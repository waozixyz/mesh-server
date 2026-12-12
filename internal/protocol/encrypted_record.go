package protocol

import (
	"errors"
	"strings"

	"mesh/internal/signing"
)

var ContentFreeDeletions = "content-free-deletions"

func EncryptedRecordValidateAccountKey(userID string, publicKey []byte) error {
	if userID != signing.SHA256Hex(publicKey) {
		return errors.New("public key hash mismatch")
	}
	return nil
}

func EncryptedRecordReadableBy(records []EncryptedRecord, capabilities []string) []EncryptedRecord {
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

func EncryptedRecordContentKey(item EncryptedRecord) string {
	parts := []string{item.ContentHash, "\x00", item.Ciphertext}
	return strings.Join(parts, "")
}
