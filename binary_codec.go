package main

import (
	"encoding/base64"
	"encoding/hex"
	"strings"
)

type BinaryBytes struct {
	Value byteBuffer
	Error string
}

func binaryCodecIsHex(value string) bool {
	for i := 0; i < len(value); i++ {
		c := value[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

func base64Encoding(url, padded bool) *base64.Encoding {
	if url {
		if padded {
			return base64.URLEncoding
		}
		return base64.RawURLEncoding
	}
	if padded {
		return base64.StdEncoding
	}
	return base64.RawStdEncoding
}

func binaryCodecDecodeBase64(value string, url, padded bool) BinaryBytes {
	data, err := base64Encoding(url, padded).DecodeString(value)
	if err != nil {
		return BinaryBytes{Error: "invalid base64"}
	}
	return BinaryBytes{Value: bufferFromBytes(data)}
}

// Shipped clients send hex, padded or unpadded standard Base64, or padded
// URL Base64. The order matters for strings valid in multiple alphabets.
func binaryCodecDecodeBinaryField(input string) BinaryBytes {
	value := strings.TrimSpace(input)
	if value == "" {
		return BinaryBytes{Error: "empty binary field"}
	}
	if len(value)%2 == 0 && binaryCodecIsHex(value) {
		data, _ := hex.DecodeString(value)
		return BinaryBytes{Value: bufferFromBytes(data)}
	}
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding} {
		if data, err := encoding.DecodeString(value); err == nil {
			return BinaryBytes{Value: bufferFromBytes(data)}
		}
	}
	return BinaryBytes{Error: "field is neither hex nor base64"}
}

func binaryCodecEncodeBase64(value string, url, padded bool) BinaryBytes {
	data := base64Encoding(url, padded).AppendEncode(nil, []byte(value))
	return BinaryBytes{Value: bufferFromBytes(data)}
}
