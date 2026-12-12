package signing

import "crypto/subtle"

func EqualBytes(left, right []byte) bool {
	return subtle.ConstantTimeCompare(left, right) == 1
}

func EqualText(left, right string) bool {
	return subtle.ConstantTimeCompare([]byte(left), []byte(right)) == 1
}
