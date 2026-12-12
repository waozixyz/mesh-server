package signing

import (
	"encoding/hex"

	"mesh/internal/wire"
)

func accountSigningMessageCanonical(context string, nonce []byte, upperMethod string, path string, digest [32]byte) wire.Buffer {
	// The trailing newline and the order of these fields are signed by installed clients.
	data := []byte(context + "\n" + upperMethod + "\n" + path + "\n")
	data = hex.AppendEncode(data, digest[:])
	data = append(data, '\n')
	data = hex.AppendEncode(data, nonce)
	return wire.BufferFromBytes(append(data, '\n'))
}
