package protocol

const MaxBytes = 16777216

func BlobRulesValidHash(hash string) bool {
	if len(hash) != 64 {
		return false
	}
	for index := int64(0); index < int64(len(hash)); index++ {
		octet := hash[index]
		if (octet < 48 || octet > 57) && (octet < 97 || octet > 102) {
			return false
		}
	}
	return true
}
