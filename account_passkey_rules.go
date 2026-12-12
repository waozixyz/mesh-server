package main

const PasskeyWrapperMaximum = 17800

var PasskeyWrapperPrefix = "waozi-account-passkey-v1\nalgorithm=ML-DSA-44\nkdf=WebAuthn-PRF-SHA-256\ncredential="

const MaximumAccountPasskeys = 8

func accountPasskeyRulesLowerHex64(value string) bool {
	if len(value) != 64 {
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

func accountPasskeyRulesPasskeyLabelValid(label string) bool {
	if len(label) > 40 {
		return false
	}
	for it_index := int64(0); it_index < int64(len(label)); it_index++ {
		octet := label[it_index]
		lower := octet >= 97 && octet <= 122
		upper := octet >= 65 && octet <= 90
		digit := octet >= 48 && octet <= 57
		if !lower && !upper && !digit && octet != 32 && octet != 45 && octet != 95 {
			return false
		}
	}
	return true
}

func accountPasskeyRulesPasskeyWrapperValid(wrapper string, credential string) bool {
	if len(wrapper) > 17800 || !accountPasskeyRulesLowerHex64(credential) {
		return false
	}
	start := int64(len("waozi-account-passkey-v1\nalgorithm=ML-DSA-44\nkdf=WebAuthn-PRF-SHA-256\ncredential="))
	end := start + int64(len(credential))
	return int64(len(wrapper)) > end+1 && textToolsTextHasPrefix(wrapper, "waozi-account-passkey-v1\nalgorithm=ML-DSA-44\nkdf=WebAuthn-PRF-SHA-256\ncredential=") && wrapper[start:end] == credential && wrapper[end] == 10
}
