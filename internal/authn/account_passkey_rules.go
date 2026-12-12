package authn

import "strings"

const PasskeyWrapperMaximum = 17800

var PasskeyWrapperPrefix = "waozi-account-passkey-v1\nalgorithm=ML-DSA-44\nkdf=WebAuthn-PRF-SHA-256\ncredential="

const MaximumAccountPasskeys = 8

func AccountPasskeyRulesLowerHex64(value string) bool {
	if len(value) != 64 {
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

func AccountPasskeyRulesPasskeyLabelValid(label string) bool {
	if len(label) > 40 {
		return false
	}
	for index := int64(0); index < int64(len(label)); index++ {
		octet := label[index]
		lower := octet >= 97 && octet <= 122
		upper := octet >= 65 && octet <= 90
		digit := octet >= 48 && octet <= 57
		if !lower && !upper && !digit && octet != 32 && octet != 45 && octet != 95 {
			return false
		}
	}
	return true
}

func AccountPasskeyRulesPasskeyWrapperValid(wrapper string, credential string) bool {
	if len(wrapper) > 17800 || !AccountPasskeyRulesLowerHex64(credential) {
		return false
	}
	start := int64(len("waozi-account-passkey-v1\nalgorithm=ML-DSA-44\nkdf=WebAuthn-PRF-SHA-256\ncredential="))
	end := start + int64(len(credential))
	return int64(len(wrapper)) > end+1 && strings.HasPrefix(wrapper, "waozi-account-passkey-v1\nalgorithm=ML-DSA-44\nkdf=WebAuthn-PRF-SHA-256\ncredential=") && wrapper[start:end] == credential && wrapper[end] == 10
}
