package wire

import "strings"

type ExportedKey struct {
	PublicID    [64]uint8
	HasPublicID bool
	Encrypted   bool
	PrivateKey  Buffer
	Error       string
}

var EncryptedHeader = "mesh-account-key-encrypted-v1"
var EncryptedPrefix = "mesh-account-key-encrypted-v1\nalgorithm=ML-DSA-44\npublic_id="
var EncryptedKDF = "\nkdf=Argon2id\nmemory_kib=65536\npasses=3\nlanes=1\nsalt="

func exportedAccountKeyLowerHex(value string) bool {
	for offsetIndex := int64(0); offsetIndex < int64(len(value)); offsetIndex++ {
		octet := value[offsetIndex]
		if (octet < 48 || octet > 57) && (octet < 97 || octet > 102) {
			return false
		}
	}
	return true
}

func exportedAccountKeyParseEncrypted(value string) ExportedKey {
	idStart := int64(len("mesh-account-key-encrypted-v1\nalgorithm=ML-DSA-44\npublic_id="))
	idEnd := idStart + 64
	saltStart := idEnd + int64(len("\nkdf=Argon2id\nmemory_kib=65536\npasses=3\nlanes=1\nsalt="))
	saltEnd := saltStart + 32
	nonceLine := "\nnonce="
	nonceStart := saltEnd + int64(len(nonceLine))
	nonceEnd := nonceStart + 48
	ciphertextLine := "\nciphertext="
	ciphertextStart := nonceEnd + int64(len(ciphertextLine))
	ciphertextEnd := ciphertextStart + 5152
	if int64(len(value)) == ciphertextEnd+1 && value[ciphertextEnd:] == "\n" {
		value = value[:ciphertextEnd]
	}
	if int64(len(value)) != ciphertextEnd || !strings.HasPrefix(value, "mesh-account-key-encrypted-v1\nalgorithm=ML-DSA-44\npublic_id=") || !exportedAccountKeyLowerHex(value[idStart:idEnd]) || value[idEnd:saltStart] != "\nkdf=Argon2id\nmemory_kib=65536\npasses=3\nlanes=1\nsalt=" || !exportedAccountKeyLowerHex(value[saltStart:saltEnd]) || value[saltEnd:nonceStart] != nonceLine || !exportedAccountKeyLowerHex(value[nonceStart:nonceEnd]) || value[nonceEnd:ciphertextStart] != ciphertextLine || !exportedAccountKeyLowerHex(value[ciphertextStart:ciphertextEnd]) {
		return ExportedKey{Error: "invalid encrypted account key file"}
	}
	var result ExportedKey
	for index := int64(0); index <= 63; index++ {
		result.PublicID[index] = value[(idStart + index)]
	}
	result.HasPublicID = true
	result.Encrypted = true
	return result
}

func ExportedAccountKeyTrimLegacyWhitespace(value string) string {
	trimmed := TrimSpace(value)
	if TrimSpace(Cut(trimmed, 10).Before) == "mesh-account-key-encrypted-v1" {
		return value
	}
	return trimmed
}

func ExportedAccountKeyParse(value string) ExportedKey {
	first := Cut(value, 10)
	if first.Before == "mesh-account-key-encrypted-v1" {
		return exportedAccountKeyParseEncrypted(value)
	}
	header := TrimSpace(first.Before)
	if header != "ksync-account-key-v1" && header != "lyra-account-key-v1" && header != "account-key-v1" && header != "inbe-sync-key-v1" {
		return ExportedKey{Error: "invalid account key file"}
	}
	algorithm := ""
	publicID := ""
	privateKey := ""
	remaining := first.After
	for remaining != "" {
		line := Cut(remaining, 10)
		remaining = line.After
		entry := Cut(line.Before, 61)
		if !entry.Found {
			continue
		}
		key := TrimSpace(entry.Before)
		field := TrimSpace(entry.After)
		switch key {
		case "algorithm":
			algorithm = field
		case "public_id":
			publicID = field
		case "private_key":
			privateKey = field
		}
	}
	if algorithm != "ML-DSA-44" {
		return ExportedKey{Error: "account key algorithm must be ML-DSA-44"}
	}
	var id [64]uint8
	if publicID != "" && !normalizeUserID(publicID, id[:64:64]) {
		return ExportedKey{Error: "invalid public_id"}
	}
	decoded := binaryCodecDecodeBinaryField(privateKey)
	if decoded.Error != "" {
		return ExportedKey{Error: "invalid private_key"}
	}
	err := ""
	if decoded.Value.Count == 2560 {
		err = ""
	} else {
		err = "wrong private_key size"
	}
	return ExportedKey{PublicID: id, HasPublicID: (publicID != ""), PrivateKey: decoded.Value, Error: err}
}
