package main

import (
	base64 "encoding/base64"
	hex "encoding/hex"
	strings "strings"
)

type BinaryFieldOracleEncoding = base64.Encoding

type BinaryFieldOracleBytes struct {
	Value []byte
	Error Error
}

func binaryFieldOracleTestDecodeHexRaw(Value string) BinaryFieldOracleBytes {
	var result BinaryFieldOracleBytes
	result.Value, result.Error = hex.DecodeString(Value)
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

func binaryFieldOracleTestDecodeRaw(Encoding *BinaryFieldOracleEncoding, Value string) BinaryFieldOracleBytes {
	var result BinaryFieldOracleBytes
	result.Value, result.Error = (*base64.Encoding).DecodeString(Encoding, Value)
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

func binaryFieldOracleTestDecode(value string) BinaryField {
	var result BinaryField
	value = strings.TrimSpace(value)
	if value == "" {
		result.Error = "empty binary field"
		return result
	}
	if int64(len(value))%2 == 0 {
		decoded := binaryFieldOracleTestDecodeHexRaw(value)
		_ = decoded
		if decoded.Error == nil {
			value_1 := &(result.Value)
			var value_2 = textFromBytes(decoded.Value)
			(*value_1) = value_2
			return result
		}
	}
	var value_3 [3]*BinaryFieldOracleEncoding
	var value_4 = binaryFieldOracleTestStandardRaw()
	value_3[0] = value_4
	var value_5 = binaryFieldOracleTestRawStandardRaw()
	value_3[1] = value_5
	var value_6 = binaryFieldOracleTestURLRaw()
	value_3[2] = value_6
	encodings := value_3
	_ = encodings
	{
		value_7 := encodings[0:3:3][:]
		loop_view_14 := value_7[0:int64(len(value_7)):int64(len(value_7))]
		loop_count_14 := int64(len(loop_view_14))
		var loop_cursor_14 int64 = 0
		for loop_cursor_14 < loop_count_14 {
			loop_index_14 := loop_cursor_14
			encoding := loop_view_14[loop_index_14]
			decoded := binaryFieldOracleTestDecodeRaw(encoding, value)
			_ = decoded
			if decoded.Error == nil {
				value_8 := &(result.Value)
				var value_9 = textFromBytes(decoded.Value)
				(*value_8) = value_9
				return result
			}
			loop_cursor_14++
		}
	}
	result.Error = "field is neither hex nor base64"
	return result
}
