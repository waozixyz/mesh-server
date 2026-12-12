package main

type tokenWireDigest func([]byte, string, []byte) bool

func tokenWireSign(secret []byte, payload string, digest tokenWireDigest) BinaryBytes {
	var tag [32]uint8
	if !digest(secret, payload, tag[:32:32]) {
		return BinaryBytes{Error: "digest allocation failed"}
	}
	encodedPayload := binaryCodecEncodeBase64(payload, true, false)
	encodedTag := binaryCodecEncodeBase64(string(tag[:32:32]), true, false)
	if encodedPayload.Error != "" || encodedTag.Error != "" {
		return BinaryBytes{Error: "token allocation failed"}
	}
	parts := encodedPayload.Value
	signature := encodedTag.Value
	var output byteBuffer
	if !output.appendText(string(parts.Data[0:parts.Count])) || !output.appendText(".") || !output.appendText(string(signature.Data[0:signature.Count])) {
		return BinaryBytes{Error: "token allocation failed"}
	}
	var value_19 = output
	return BinaryBytes{Value: value_19}

}

func tokenWireVerify(secret []byte, token string, digest tokenWireDigest) BinaryBytes {
	parts := wireTextCut(token, 46)
	if !parts.Found || wireTextCut(parts.After, 46).
		Found || len(secret) == 0 {
		return BinaryBytes{Error: "invalid token"}
	}
	payload := binaryCodecDecodeBase64(parts.Before, true, false)
	if payload.Error != "" {
		return BinaryBytes{Error: "invalid token payload"}
	}
	signature := binaryCodecDecodeBase64(parts.After, true, false)
	if signature.Error != "" {
		return BinaryBytes{Error: "invalid token signature"}
	}
	value := payload.Value
	var tag [32]uint8
	if !digest(secret, string(value.Data[0:value.Count]), tag[:32:32]) {
		return BinaryBytes{Error: "digest allocation failed"}
	}
	expected := signature.Value
	if !constantTimeConstantTimeEqual(expected.Data[0:expected.Count], tag[:32:32]) {
		return BinaryBytes{Error: "invalid token signature"}
	}
	var value_16 = value
	return BinaryBytes{Value: value_16}

}
