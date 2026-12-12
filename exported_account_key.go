package main

type ExportedKey struct {
	PublicID    [64]uint8
	HasPublicID bool
	Encrypted   bool
	PrivateKey  byteBuffer
	Error       string
}

var EncryptedHeader = "mesh-account-key-encrypted-v1"
var EncryptedPrefix = "mesh-account-key-encrypted-v1\nalgorithm=ML-DSA-44\npublic_id="
var EncryptedKDF = "\nkdf=Argon2id\nmemory_kib=65536\npasses=3\nlanes=1\nsalt="

func exportedAccountKeyLowerHex(value string) bool {
	for it_index := int64(0); it_index < int64(len(value)); it_index++ {
		octet := value[it_index]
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
	if int64(len(value)) != ciphertextEnd || !textToolsTextHasPrefix(value, "mesh-account-key-encrypted-v1\nalgorithm=ML-DSA-44\npublic_id=") || !exportedAccountKeyLowerHex(value[idStart:idEnd]) || value[idEnd:saltStart] != "\nkdf=Argon2id\nmemory_kib=65536\npasses=3\nlanes=1\nsalt=" || !exportedAccountKeyLowerHex(value[saltStart:saltEnd]) || value[saltEnd:nonceStart] != nonceLine || !exportedAccountKeyLowerHex(value[nonceStart:nonceEnd]) || value[nonceEnd:ciphertextStart] != ciphertextLine || !exportedAccountKeyLowerHex(value[ciphertextStart:ciphertextEnd]) {
		return ExportedKey{Error: "invalid encrypted account key file"}
	}
	var result ExportedKey
	for index := int64(0); index <= 63; index++ {
		result.PublicID[index] = value[(idStart + index)]
	}
	result.HasPublicID = true
	result.Encrypted = true
	var value_18 = result
	for value_19 := 0; value_19 < len((result).PublicID); value_19++ {
	}
	var value_20 = value_18
	for value_21 := 0; value_21 < len((result).PublicID); value_21++ {
	}
	return value_20
}

func exportedAccountKeyTrimLegacyWhitespace(value string) string {
	trimmed := wireTextTrimSpace(value)
	if wireTextTrimSpace(wireTextCut(trimmed, 10).
		Before) == "mesh-account-key-encrypted-v1" {
		return value
	}
	return trimmed
}

func exportedAccountKeyParse(value string) ExportedKey {
	first := wireTextCut(value, 10)
	if first.Before == "mesh-account-key-encrypted-v1" {
		return exportedAccountKeyParseEncrypted(value)
	}
	header := wireTextTrimSpace(first.Before)
	if header != "ksync-account-key-v1" && header != "lyra-account-key-v1" && header != "account-key-v1" && header != "inbe-sync-key-v1" {
		return ExportedKey{Error: "invalid account key file"}
	}
	algorithm := ""
	publicID := ""
	privateKey := ""
	remaining := first.After
	for remaining != "" {
		line := wireTextCut(remaining, 10)
		remaining = line.After
		entry := wireTextCut(line.Before, 61)
		if !entry.Found {
			continue
		}
		key := wireTextTrimSpace(entry.Before)
		field := wireTextTrimSpace(entry.After)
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
	if publicID != "" && !identityNormalizeUserID(publicID, id[:64:64]) {
		return ExportedKey{Error: "invalid public_id"}
	}
	decoded := binaryCodecDecodeBinaryField(privateKey)
	if decoded.Error != "" {
		return ExportedKey{Error: "invalid private_key"}
	}
	value_4 := ""
	if decoded.Value.Count == 2560 {
		value_4 = ""
	} else {
		value_4 = "wrong private_key size"
	}
	err := value_4
	var value_5 = decoded.Value
	return ExportedKey{PublicID: id, HasPublicID: (publicID != ""), PrivateKey: value_5, Error: err}

}
