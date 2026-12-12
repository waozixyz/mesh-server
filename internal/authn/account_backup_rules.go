package authn

import "strings"

const BackupMaximumBytes = 17664
const BackupFirstLockSeconds = 60
const BackupLongestLockSeconds = 86400

var BackupSealPrefix = "waozi-account-backup-v3\nalgorithm=ML-DSA-44\nkdf=Argon2id\nmemory_kib=65536\npasses=3\nlanes=1\nsalt="

func accountBackupRulesLowerHex(value string, width int64) bool {
	if int64(len(value)) != width {
		return false
	}
	for index := int64(0); index < int64(len(value)); index++ {
		octet := value[index]
		if (octet < 48 || octet > 57) && (octet < 97 || octet > 102) {
			return false
		}
	}
	return true
}

func AccountBackupRulesBackupSealValid(backup string, salt string, verifier string) bool {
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
	if int64(len(backup)) <= cipherStart+32 || !strings.HasPrefix(backup, "waozi-account-backup-v3\nalgorithm=ML-DSA-44\nkdf=Argon2id\nmemory_kib=65536\npasses=3\nlanes=1\nsalt=") || backup[prefixEnd:saltEnd] != salt || backup[saltEnd:nonceStart] != nonceLabel || !accountBackupRulesLowerHex(backup[nonceStart:nonceEnd], 24) || backup[nonceEnd:cipherStart] != cipherLabel {
		return false
	}
	sealed := backup[cipherStart:]
	return int64(len(sealed))%2 == 0 && accountBackupRulesLowerHex(sealed, int64(len(sealed)))
}

func AccountBackupRulesBackupLockSeconds(failures int64) int64 {
	if failures < 5 {
		return 0
	}
	var seconds int64 = 60
	steps := failures - 5
	for steps > 0 && seconds < 86400 {
		seconds *= 2
		steps--
	}
	if seconds <= 86400 {
		return seconds
	}
	return 86400
}
