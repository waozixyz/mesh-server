package main

const BackupMaximumBytes = 17664
const BackupFirstLockSeconds = 60
const BackupLongestLockSeconds = 86400

var BackupSealPrefix = "waozi-account-backup-v3\nalgorithm=ML-DSA-44\nkdf=Argon2id\nmemory_kib=65536\npasses=3\nlanes=1\nsalt="

func accountBackupRulesLowerHex(value string, width int64) bool {
	if int64(len(value)) != width {
		return false
	}
	for it_index := int64(0); it_index < int64(len(value)); it_index++ {
		octet := value[it_index]
		if (octet < 48 || octet > 57) && (octet < 97 || octet > 102) {
			return false
		}
	}
	return true
}

func accountBackupRulesBackupSealValid(backup string, salt string, verifier string) bool {
	if len(backup) > 17664 || !accountBackupRulesLowerHex(salt, 32) || !accountBackupRulesLowerHex(verifier, 64) {
		return false
	}
	prefixEnd := int64(len("waozi-account-backup-v3\nalgorithm=ML-DSA-44\nkdf=Argon2id\nmemory_kib=65536\npasses=3\nlanes=1\nsalt="))
	saltEnd := prefixEnd + int64(len(salt))
	nonceLabel := "\nnonce="
	nonceStart := saltEnd + int64(len(nonceLabel))
	nonceEnd := nonceStart + 24
	cipherLabel := "\nciphertext="
	cipherStart := nonceEnd + int64(len(cipherLabel))
	if int64(len(backup)) <= cipherStart+32 || !textToolsTextHasPrefix(backup, "waozi-account-backup-v3\nalgorithm=ML-DSA-44\nkdf=Argon2id\nmemory_kib=65536\npasses=3\nlanes=1\nsalt=") || backup[prefixEnd:saltEnd] != salt || backup[saltEnd:nonceStart] != nonceLabel || !accountBackupRulesLowerHex(backup[nonceStart:nonceEnd], 24) || backup[nonceEnd:cipherStart] != cipherLabel {
		return false
	}
	sealed := backup[cipherStart:]
	return int64(len(sealed))%2 == 0 && accountBackupRulesLowerHex(sealed, int64(len(sealed)))

}

func accountBackupRulesBackupLockSeconds(failures int64) int64 {
	if failures < 5 {
		return 0
	}
	var seconds int64 = 60
	steps := failures - 5
	for steps > 0 && seconds < 86400 {
		seconds *= 2
		steps--
	}
	var value_0 int64
	if seconds <= 86400 {
		value_0 = seconds
	} else {
		value_0 = 86400
	}
	return value_0
}
