package transport

import "mesh/internal/wire"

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

func parseQuality(value string) int32 {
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
	if value[0] == 49 {
		return int32(1000)
	}
	return result
}

func recordWeight(weight *int32, coding wire.CutResult) {
	var quality int32 = 1000
	if coding.Found {
		parameter := wire.Cut(wire.TrimSpace(coding.After), 61)
		if parameter.Found && wire.MatchesToken(wire.TrimSpace(parameter.Before), "q") {
			quality = parseQuality(wire.TrimSpace(parameter.After))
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

func parseWeights(header string) EncodingWeights {
	weights := EncodingWeights{Gzip: -1, Zstd: -1, Identity: -1, Wildcard: -1}
	for len(header) > 0 {
		entry := wire.Cut(header, 44)
		coding := wire.Cut(entry.Before, 59)
		name := wire.TrimSpace(coding.Before)
		if wire.MatchesToken(name, "gzip") {
			recordWeight(&weights.Gzip, coding)
		} else if wire.MatchesToken(name, "zstd") {
			recordWeight(&weights.Zstd, coding)
		} else if wire.MatchesToken(name, "identity") {
			recordWeight(&weights.Identity, coding)
		} else if name == "*" {
			recordWeight(&weights.Wildcard, coding)
		}
		header = entry.After
	}
	return weights
}

func weight(explicit int32, fallback int32) int32 {
	if explicit >= 0 {
		return explicit
	}
	return fallback
}

func parseRequestCoding(header string) RequestCoding {
	value := wire.TrimSpace(header)
	if len(value) == 0 || len(value) == 8 && wire.TextStartsWithFoldASCII(value, "identity") {
		return RequestCodingIdentity
	}
	if len(value) == 4 {
		if wire.TextStartsWithFoldASCII(value, "gzip") {
			return RequestCodingGzip
		}
		if wire.TextStartsWithFoldASCII(value, "zstd") {
			return RequestCodingZstd
		}
	}
	return RequestCodingUnsupported
}

func encodingPreferencesSelect(header string, zstdEnabled bool) string {
	if len(header) > 4096 {
		return ""
	}
	weights := parseWeights(header)
	gzipQuality := weight(weights.Gzip, weights.Wildcard)
	zstdQuality := weight(weights.Zstd, weights.Wildcard)
	if !zstdEnabled {
		zstdQuality = 0
	}
	selected := "identity"
	var quality int32 = 0
	if gzipQuality > 0 {
		selected = "gzip"
		quality = gzipQuality
	}
	if zstdQuality > 0 && zstdQuality >= quality {
		selected = "zstd"
		quality = zstdQuality
	}
	if weights.Identity > quality {
		return "identity"
	}
	if quality == 0 && (weights.Identity == 0 || (weights.Identity < 0 && weights.Wildcard == 0)) {
		return ""
	}
	return selected
}

func acceptsGzip(header string) bool {
	if len(header) > 4096 {
		return false
	}
	weights := parseWeights(header)
	return weight(weights.Gzip, weights.Wildcard) > 0
}

func encodingPreferencesAcceptsIdentity(header string) bool {
	if len(header) > 4096 {
		return false
	}
	weights := parseWeights(header)
	var defaultWeight int32
	if weights.Wildcard == 0 {
		defaultWeight = int32(0)
	} else {
		defaultWeight = int32(1000)
	}
	return weight(weights.Identity, defaultWeight) > 0
}
