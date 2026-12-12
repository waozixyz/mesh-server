package main

import "encoding/hex"

func accountSigningMessageCanonical(context string, nonce []byte, upperMethod string, path string, digest [32]byte) byteBuffer {
	// The trailing newline and the order of these fields are signed by installed clients.
	data := []byte(context + "\n" + upperMethod + "\n" + path + "\n")
	data = hex.AppendEncode(data, digest[:])
	data = append(data, '\n')
	data = hex.AppendEncode(data, nonce)
	return bufferFromBytes(append(data, '\n'))
}
