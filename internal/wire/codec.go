// Package wire encodes and decodes the binary, text and JSON fields used in
// protocol messages.
package wire

type BinaryField struct {
	Value string
	Error string
}

const MLDSA44PublicKeySize = 1312
const MLDSA44PrivateKeySize = 2560
const MLDSA44SignatureSize = 2420
const ClientCompatibilityThrough = 1828655999

func ClientKeySize(size int64, now int64) bool {
	return size == 1312 || (size == 32 && now >= 0 && now <= 1828655999)
}

func ClientProofSize(keySize int64, proofSize int64, now int64) bool {
	if keySize == 1312 {
		return proofSize == 2420
	}
	return ClientKeySize(keySize, now) && proofSize == 64
}

func ClientKeyHex(value string, now int64) bool {
	return int64(len(value))%2 == 0 && ClientKeySize(int64(len(value))/2, now) && BinaryCodecIsHex(value)
}

func toString(result BinaryBytes) BinaryField {
	return BinaryField{Value: string(result.Value.Data), Error: result.Error}
}

func IsHex(value string) bool {
	return BinaryCodecIsHex(value)
}

func DecodeBase64(value string, url bool, padded bool) BinaryField {
	return toString(BinaryCodecDecodeBase64(value, url, padded))
}

func DecodeBinaryField(input string) BinaryField {
	return toString(binaryCodecDecodeBinaryField(input))
}

func EncodeBase64(value string, url bool, padded bool) BinaryField {
	return toString(BinaryCodecEncodeBase64(value, url, padded))
}
