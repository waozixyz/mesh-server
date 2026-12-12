package main

type RequestCoding int64

const (
	RequestCodingIdentity    = 0
	RequestCodingGzip        = 1
	RequestCodingZstd        = 2
	RequestCodingUnsupported = 3
)

type EncodingWeights struct {
	Gzip     int32
	Zstd     int32
	Identity int32
	Wildcard int32
}

const ResponseZstdWindowLog = 20
const MaxZstdWindow = 8388608
const MaximumHeaderBytes = 4096

func encodingPreferencesQuality(value string) int32 {
	if value == "0" {
		return 0
	}
	if value == "1" {
		return 1000
	}
	if len(value) < 2 || len(value) > 5 || value[1] != 46 || (value[0] != 48 && value[0] != 49) {
		return -1
	}
	var result int32 = 0
	var multiplier int32 = 100
	for index := int64(2); index < int64(len(value)); index++ {
		digit := value[index]
		if digit < 48 || digit > 57 || (value[0] == 49 && digit != 48) {
			return -1
		}
		result += (int32((digit - 48)) * multiplier)
		multiplier /= 10
	}
	var value_0 int32
	if value[0] == 49 {
		value_0 = int32(1000)
	} else {
		value_0 = result
	}
	return value_0
}

func encodingPreferencesRecordWeight(weight *int32, coding wireTextCutResult) {
	var quality int32 = 1000
	if coding.Found {
		parameter := wireTextCut(wireTextTrimSpace(coding.After), 61)
		if parameter.Found && wireTextMatchesToken(wireTextTrimSpace(parameter.Before), "q") {
			quality = encodingPreferencesQuality(wireTextTrimSpace(parameter.After))
		} else {
			quality = 0
		}
		if quality < 0 {
			quality = 0
		}
	}
	if *(weight) < 0 || quality < *(weight) {
		*(weight) = quality
	}
}

func encodingPreferencesParseWeights(header string) EncodingWeights {
	weights := EncodingWeights{Gzip: -1, Zstd: -1, Identity: -1, Wildcard: -1}
	for len(header) > 0 {
		entry := wireTextCut(header, 44)
		coding := wireTextCut(entry.Before, 59)
		name := wireTextTrimSpace(coding.Before)
		if wireTextMatchesToken(name, "gzip") {
			encodingPreferencesRecordWeight(&weights.Gzip, coding)
		} else if wireTextMatchesToken(name, "zstd") {
			encodingPreferencesRecordWeight(&weights.Zstd, coding)
		} else if wireTextMatchesToken(name, "identity") {
			encodingPreferencesRecordWeight(&weights.Identity, coding)
		} else if name == "*" {
			encodingPreferencesRecordWeight(&weights.Wildcard, coding)
		}
		header = entry.After
	}
	return weights
}

func encodingPreferencesWeight(explicit int32, fallback int32) int32 {
	var value_0 int32
	if explicit >= 0 {
		value_0 = explicit
	} else {
		value_0 = fallback
	}
	return value_0
}

func encodingPreferencesRequest(header string) RequestCoding {
	value := wireTextTrimSpace(header)
	if len(value) == 0 || len(value) == 8 && textStartsWithFoldASCII(value, "identity") {
		return RequestCodingIdentity
	}
	if len(value) == 4 {
		if textStartsWithFoldASCII(value, "gzip") {
			return RequestCodingGzip
		}
		if textStartsWithFoldASCII(value, "zstd") {
			return RequestCodingZstd
		}
	}
	return RequestCodingUnsupported
}

func encodingPreferencesSelect(header string, zstd_enabled bool) string {
	if len(header) > 4096 {
		return ""
	}
	weights := encodingPreferencesParseWeights(header)
	gzip_quality := encodingPreferencesWeight(weights.Gzip, weights.Wildcard)
	zstd_quality := encodingPreferencesWeight(weights.Zstd, weights.Wildcard)
	if !zstd_enabled {
		zstd_quality = 0
	}
	selected := "identity"
	var quality int32 = 0
	if gzip_quality > 0 {
		selected = "gzip"
		quality = gzip_quality
	}
	if zstd_quality > 0 && zstd_quality >= quality {
		selected = "zstd"
		quality = zstd_quality
	}
	if weights.Identity > quality {
		return "identity"
	}
	if quality == 0 && (weights.Identity == 0 || (weights.Identity < 0 && weights.Wildcard == 0)) {
		return ""
	}
	return selected
}

func encodingPreferencesAcceptsGzip(header string) bool {
	if len(header) > 4096 {
		return false
	}
	weights := encodingPreferencesParseWeights(header)
	return encodingPreferencesWeight(weights.Gzip, weights.Wildcard) > 0
}

func encodingPreferencesAcceptsIdentity(header string) bool {
	if len(header) > 4096 {
		return false
	}
	weights := encodingPreferencesParseWeights(header)
	var value_0 int32
	if weights.Wildcard == 0 {
		value_0 = int32(0)
	} else {
		value_0 = int32(1000)
	}
	return encodingPreferencesWeight(weights.Identity, value_0) > 0
}
