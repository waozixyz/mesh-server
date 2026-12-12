package authn

import (
	"crypto/hmac"
	"crypto/sha256"
	"hash"
)

type Factory func() hash.Hash

func tokenHmacCreateSHA256() hash.Hash {
	return sha256.New()
}

func tokenHmacCompute(key []byte, payload string, tag []byte) bool {
	if len(key) == 0 || len(tag) != 32 {
		return false
	}
	state := hmac.New(tokenHmacCreateSHA256, key)
	state.Write([]byte(payload))
	digest := state.Sum(tag[:0:0])
	for index := int64(0); index <= 31; index++ {
		tag[index] = digest[index]
	}
	return true
}
