package main

type BinaryField struct {
	Value string
	Error string
}

const mlDSA44PublicKeySize = 1312
const mlDSA44PrivateKeySize = 2560
const mlDSA44SignatureSize = 2420
const ClientCompatibilityThrough = 1828655999

func codecClientKeySize(size int64, now int64) bool {
	return size == 1312 || (size == 32 && now >= 0 && now <= 1828655999)
}

func codecClientProofSize(keySize int64, proofSize int64, now int64) bool {
	if keySize == 1312 {
		return proofSize == 2420
	}
	return codecClientKeySize(keySize, now) && proofSize == 64
}

func codecClientKeyHex(value string, now int64) bool {
	return int64(len(value))%2 == 0 && codecClientKeySize(int64(len(value))/2, now) && binaryCodecIsHex(value)

}

func codecToString(result BinaryBytes) BinaryField {
	return BinaryField{Value: string(result.Value.Data), Error: result.Error}
}

func codecIsHex(value string) bool {
	return binaryCodecIsHex(value)
}

func codecDecodeBase64(value string, url bool, padded bool) BinaryField {
	return codecToString(binaryCodecDecodeBase64(value, url, padded))
}

func codecDecodeBinaryField(input string) BinaryField {
	return codecToString(binaryCodecDecodeBinaryField(input))
}

func codecEncodeBase64(value string, url bool, padded bool) BinaryField {
	return codecToString(binaryCodecEncodeBase64(value, url, padded))
}
