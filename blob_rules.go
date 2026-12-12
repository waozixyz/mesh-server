package main

const MaxBytes = 16777216

func blobRulesValidHash(hash string) bool {
	if len(hash) != 64 {
		return false
	}
	for it_index := int64(0); it_index < int64(len(hash)); it_index++ {
		octet := hash[it_index]
		if (octet < 48 || octet > 57) && (octet < 97 || octet > 102) {
			return false
		}
	}
	return true
}
