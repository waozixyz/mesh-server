package transport

import (
	base64 "encoding/base64"
	hex "encoding/hex"
	strings "strings"

	"mesh/internal/wire"
)

type BinaryFieldOracleEncoding = base64.Encoding

type BinaryFieldOracleBytes struct {
	Value []byte
	Error error
}

func binaryFieldOracleTestDecodeHexRaw(value string) BinaryFieldOracleBytes {
	var result BinaryFieldOracleBytes
	result.Value, result.Error = hex.DecodeString(value)
	return result
}

func binaryFieldOracleTestStandardRaw() *BinaryFieldOracleEncoding {
	return base64.StdEncoding
}

func binaryFieldOracleTestRawStandardRaw() *BinaryFieldOracleEncoding {
	return base64.RawStdEncoding
}

func binaryFieldOracleTestURLRaw() *BinaryFieldOracleEncoding {
	return base64.URLEncoding
}

func binaryFieldOracleTestDecodeRaw(encoding *BinaryFieldOracleEncoding, value string) BinaryFieldOracleBytes {
	var result BinaryFieldOracleBytes
	result.Value, result.Error = (*base64.Encoding).DecodeString(encoding, value)
	return result
}

func binaryFieldOracleTestEncodeStandard(value []byte) string {
	return (*base64.Encoding).EncodeToString(binaryFieldOracleTestStandardRaw(), value)
}

func binaryFieldOracleTestEncodeRawStandard(value []byte) string {
	return (*base64.Encoding).EncodeToString(binaryFieldOracleTestRawStandardRaw(), value)
}

func binaryFieldOracleTestEncodeURL(value []byte) string {
	return (*base64.Encoding).EncodeToString(binaryFieldOracleTestURLRaw(), value)
}

func binaryFieldOracleTestDecode(value string) wire.BinaryField {
	var result wire.BinaryField
	value = strings.TrimSpace(value)
	if value == "" {
		result.Error = "empty binary field"
		return result
	}
	if int64(len(value))%2 == 0 {
		decoded := binaryFieldOracleTestDecodeHexRaw(value)
		_ = decoded
		if decoded.Error == nil {
			result.Value = string(decoded.Value)
			return result
		}
	}
	var encodings [3]*BinaryFieldOracleEncoding
	var standard = binaryFieldOracleTestStandardRaw()
	encodings[0] = standard
	var urlSafe = binaryFieldOracleTestRawStandardRaw()
	encodings[1] = urlSafe
	var rawURL = binaryFieldOracleTestURLRaw()
	encodings[2] = rawURL
	_ = encodings
	for _, encoding := range encodings[0:3:3][:] {
		decoded := binaryFieldOracleTestDecodeRaw(encoding, value)
		_ = decoded
		if decoded.Error == nil {
			result.Value = string(decoded.Value)
			return result
		}
	}
	result.Error = "field is neither hex nor base64"
	return result
}
