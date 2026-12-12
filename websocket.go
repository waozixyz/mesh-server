package main

import (
	"bufio"
	"io"
	"net/http"
	"strings"
	"unsafe"
)

type BufferedReader = bufio.Reader

type BufferedConnection = bufio.ReadWriter

type AcceptedSocket struct {
	Connection NetConn
	Buffer     *BufferedConnection
	Error      Error
}

type Frame struct {
	Opcode  uint8
	Payload []byte
	Error   Error
}

type HttpHijacker = http.Hijacker

type websocketHijackerResult struct {
	Value   HttpHijacker
	Present bool
}

type websocketWriteResult struct {
	Count int
	Error Error
}

type FrameSource struct {
	Reader *BufferedReader
	Error  Error
}

type FrameSink struct {
	Connection NetConn
	Error      Error
}

func websocketAsHijacker(Value any) websocketHijackerResult {
	var result websocketHijackerResult
	result.Value, result.Present = Value.(HttpHijacker)
	return result
}

func websocketHijack(Value HttpHijacker) AcceptedSocket {
	var result AcceptedSocket
	result.Connection, result.Buffer, result.Error = Value.Hijack()
	return result
}

func websocketWriteString(Buffer *BufferedConnection, Value string) websocketWriteResult {
	var result websocketWriteResult
	result.Count, result.Error = Buffer.WriteString(Value)
	return result
}

func websocketWriteBytes(Connection NetConn, Value []byte) websocketWriteResult {
	var result websocketWriteResult
	result.Count, result.Error = Connection.Write(Value)
	return result
}

func websocketReadFull(Reader *BufferedReader, Value []byte) websocketWriteResult {
	var result websocketWriteResult
	result.Count, result.Error = io.ReadFull(Reader, Value)
	return result
}

func websocketEOF() Error {
	return io.EOF
}

func websocketShortWrite() Error {
	return io.ErrShortWrite
}

func websocketFoldToken(left string, right string) bool {
	return strings.EqualFold(left, right)
}

func websocketFailure(err Error) AcceptedSocket {
	var result AcceptedSocket
	result.Error = err
	return result
}

func websocketFrameFailure(err Error) Frame {
	var result Frame
	result.Error = err
	return result
}

func websocketReadFrameBytes(context *byte, bytes []byte) bool {
	source := (*FrameSource)(unsafe.Pointer(context))
	source.Error = websocketReadFull(source.Reader, bytes).
		Error
	return source.Error == nil
}

func websocketWriteFrameBytes(context *byte, bytes []byte) bool {
	sink := (*FrameSink)(unsafe.Pointer(context))
	result := websocketWriteBytes(sink.Connection, bytes)
	sink.Error = result.Error
	if sink.Error == nil && int64(result.Count) != int64(len(bytes)) {
		sink.Error = websocketShortWrite()
	}
	return sink.Error == nil
}

func websocketAccept(writer ResponseWriter, request *Request) AcceptedSocket {
	headers := httpHeaders(request)
	if !websocketHandshakeUpgradeRequested(httpHeaderValue(headers, "Upgrade"), httpHeaderValue(headers, "Connection")) {
		responseError(writer, 400, "websocket upgrade required")
		return websocketFailure(errorsNew("missing upgrade"))
	}
	key := wireTextTrimSpace(httpHeaderValue(headers, "Sec-WebSocket-Key"))
	if !websocketValidKey(key) || httpHeaderValue(headers, "Sec-WebSocket-Version") != "13" {
		responseError(writer, 400, "invalid websocket handshake")
		return websocketFailure(errorsNew("invalid handshake"))
	}
	reply := websocketHandshakeUpgradeReply(key, httpHeaderValue(headers, "Sec-WebSocket-Protocol"))
	if reply.Count == 0 {
		responseError(writer, 500, "websocket handshake failed")
		return websocketFailure(errorsNew("cannot derive websocket accept key"))
	}
	asserted := websocketAsHijacker(writer)
	if !asserted.Present {
		responseError(writer, 500, "websocket unsupported")
		return websocketFailure(errorsNew("hijack unsupported"))
	}
	hijacked := websocketHijack(asserted.Value)
	if hijacked.Error != nil {
		return websocketFailure(hijacked.Error)
	}
	written := websocketWriteString(hijacked.Buffer, string(reply.Data[0:reply.Count]))
	if written.Error != nil {
		_ = hijacked.Connection.Close()
		return websocketFailure(written.Error)
	}
	err := hijacked.Buffer.Flush()
	if err != nil {
		_ = hijacked.Connection.Close()
		return websocketFailure(err)
	}
	return hijacked

}

func websocketBearerToken(header string) string {
	return websocketHandshakeBearerToken(header)
}

func websocketProtocolRequested(header string, protocol string) bool {
	return websocketHandshakeProtocolRequested(header, protocol)
}

func websocketHeaderContainsToken(header string, token string) bool {
	return wireTextContainsToken(header, token, websocketFoldToken)
}

func websocketValidKey(key string) bool {
	return websocketHandshakeValidKey(key)
}

func websocketAcceptKey(key string) string {
	accepted := websocketHandshakeAcceptKey(key)
	return string(accepted.Data[0:accepted.Count])

}

func websocketAddText(left string, right string) string {
	parts := []string{left, right}
	return strings.Join(parts, "")
}

func websocketWriteJSON(connection NetConn, value any) Error {
	encoded := jsonMarshal(value)
	if encoded.Error != nil {
		return encoded.Error
	}
	return websocketWriteFrame(connection, 1, encoded.Value)
}

func websocketWriteFrame(connection NetConn, opcode uint8, payload []byte) Error {
	sink := FrameSink{Connection: connection}
	websocketFrameWriteFrame((*byte)(unsafe.Pointer(&sink)), websocketWriteFrameBytes, opcode, payload)
	return sink.Error
}

func websocketReadFrame(reader *BufferedReader) Frame {
	return websocketReadMaskedFrame(reader, false)
}

func websocketReadClientFrame(reader *BufferedReader) Frame {
	return websocketReadMaskedFrame(reader, true)
}

func websocketReadMaskedFrame(reader *BufferedReader, requireMask bool) Frame {
	source := FrameSource{Reader: reader}
	frame := websocketFrameReadFrameHeader((*byte)(unsafe.Pointer(&source)), websocketReadFrameBytes, requireMask)
	if frame.ReadFailed {
		return websocketFrameFailure(source.Error)
	}
	decoded := frame.Header
	if decoded.Error != "" {
		return websocketFrameFailure(errorsNew(decoded.Error))
	}
	payload := make([]byte, int(func(value uint64) int { return int(value) }(decoded.Length)))
	err := websocketReadFull(reader, payload).
		Error
	if err != nil {
		return websocketFrameFailure(err)
	}
	if decoded.Masked {
		websocketFrameUnmask(payload, frame.Mask)
	}
	var result Frame
	result.Opcode = decoded.Opcode
	result.Payload = payload
	if decoded.Opcode == 8 {
		result.Error = websocketEOF()
	}
	return result
}
