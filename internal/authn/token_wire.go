package authn

import (
	"mesh/internal/signing"
	"mesh/internal/wire"
)

type tokenWireDigest func([]byte, string, []byte) bool

func signToken(secret []byte, payload string, digest tokenWireDigest) wire.BinaryBytes {
	var tag [32]uint8
	if !digest(secret, payload, tag[:32:32]) {
		return wire.BinaryBytes{Error: "digest allocation failed"}
	}
	encodedPayload := wire.BinaryCodecEncodeBase64(payload, true, false)
	encodedTag := wire.BinaryCodecEncodeBase64(string(tag[:32:32]), true, false)
	if encodedPayload.Error != "" || encodedTag.Error != "" {
		return wire.BinaryBytes{Error: "token allocation failed"}
	}
	parts := encodedPayload.Value
	signature := encodedTag.Value
	var output wire.Buffer
	if !output.AppendText(string(parts.Data[0:parts.Count])) || !output.AppendText(".") || !output.AppendText(string(signature.Data[0:signature.Count])) {
		return wire.BinaryBytes{Error: "token allocation failed"}
	}
	return wire.BinaryBytes{Value: output}
}

func tokenWireVerify(secret []byte, token string, digest tokenWireDigest) wire.BinaryBytes {
	parts := wire.Cut(token, 46)
	if !parts.Found || wire.Cut(parts.After, 46).Found || len(secret) == 0 {
		return wire.BinaryBytes{Error: "invalid token"}
	}
	payload := wire.BinaryCodecDecodeBase64(parts.Before, true, false)
	if payload.Error != "" {
		return wire.BinaryBytes{Error: "invalid token payload"}
	}
	signature := wire.BinaryCodecDecodeBase64(parts.After, true, false)
	if signature.Error != "" {
		return wire.BinaryBytes{Error: "invalid token signature"}
	}
	value := payload.Value
	var tag [32]uint8
	if !digest(secret, string(value.Data[0:value.Count]), tag[:32:32]) {
		return wire.BinaryBytes{Error: "digest allocation failed"}
	}
	expected := signature.Value
	if !signing.EqualBytes(expected.Data[0:expected.Count], tag[:32:32]) {
		return wire.BinaryBytes{Error: "invalid token signature"}
	}
	return wire.BinaryBytes{Value: value}
}
