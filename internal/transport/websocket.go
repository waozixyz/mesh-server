package transport

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"unsafe"

	"mesh/internal/netutil"
	"mesh/internal/wire"
)

type AcceptedSocket struct {
	Connection net.Conn
	Buffer     *bufio.ReadWriter
	Error      error
}

type Frame struct {
	Opcode  uint8
	Payload []byte
	Error   error
}

type websocketHijackerResult struct {
	Value   http.Hijacker
	Present bool
}

type websocketWriteResult struct {
	Count int
	Error error
}

type FrameSource struct {
	Reader *bufio.Reader
	Error  error
}

type FrameSink struct {
	Connection net.Conn
	Error      error
}

func websocketAsHijacker(value any) websocketHijackerResult {
	var result websocketHijackerResult
	result.Value, result.Present = value.(http.Hijacker)
	return result
}

func websocketHijack(value http.Hijacker) AcceptedSocket {
	var result AcceptedSocket
	result.Connection, result.Buffer, result.Error = value.Hijack()
	return result
}

func websocketWriteString(buffer *bufio.ReadWriter, value string) websocketWriteResult {
	var result websocketWriteResult
	result.Count, result.Error = buffer.WriteString(value)
	return result
}

func websocketWriteBytes(connection net.Conn, value []byte) websocketWriteResult {
	var result websocketWriteResult
	result.Count, result.Error = connection.Write(value)
	return result
}

func websocketReadFull(reader *bufio.Reader, value []byte) websocketWriteResult {
	var result websocketWriteResult
	result.Count, result.Error = io.ReadFull(reader, value)
	return result
}

func websocketEOF() error {
	return io.EOF
}

func websocketShortWrite() error {
	return io.ErrShortWrite
}

func websocketFoldToken(left string, right string) bool {
	return strings.EqualFold(left, right)
}

func websocketFailure(err error) AcceptedSocket {
	var result AcceptedSocket
	result.Error = err
	return result
}

func websocketFrameFailure(err error) Frame {
	var result Frame
	result.Error = err
	return result
}

func websocketReadFrameBytes(context *byte, bytes []byte) bool {
	source := (*FrameSource)(unsafe.Pointer(context))
	source.Error = websocketReadFull(source.Reader, bytes).Error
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

func WebSocketAccept(writer http.ResponseWriter, request *http.Request) AcceptedSocket {
	headers := request.Header
	if !netutil.WebSocketHandshakeUpgradeRequested(headers.Get("Upgrade"), headers.Get("Connection")) {
		WriteError(writer, 400, "websocket upgrade required")
		return websocketFailure(errors.New("missing upgrade"))
	}
	key := wire.TrimSpace(headers.Get("Sec-WebSocket-Key"))
	if !WebSocketValidKey(key) || headers.Get("Sec-WebSocket-Version") != "13" {
		WriteError(writer, 400, "invalid websocket handshake")
		return websocketFailure(errors.New("invalid handshake"))
	}
	reply := netutil.WebSocketHandshakeUpgradeReply(key, headers.Get("Sec-WebSocket-Protocol"))
	if reply.Count == 0 {
		WriteError(writer, 500, "websocket handshake failed")
		return websocketFailure(errors.New("cannot derive websocket accept key"))
	}
	asserted := websocketAsHijacker(writer)
	if !asserted.Present {
		WriteError(writer, 500, "websocket unsupported")
		return websocketFailure(errors.New("hijack unsupported"))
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

func WebSocketBearerToken(header string) string {
	return netutil.WebSocketHandshakeBearerToken(header)
}

func WebSocketProtocolRequested(header string, protocol string) bool {
	return netutil.WebSocketHandshakeProtocolRequested(header, protocol)
}

func WebSocketHeaderContainsToken(header string, token string) bool {
	return wire.ContainsToken(header, token, websocketFoldToken)
}

func WebSocketValidKey(key string) bool {
	return netutil.WebSocketHandshakeValidKey(key)
}

func WebSocketAcceptKey(key string) string {
	accepted := netutil.WebSocketHandshakeAcceptKey(key)
	return string(accepted.Data[0:accepted.Count])
}

func WebSocketAddText(left string, right string) string {
	parts := []string{left, right}
	return strings.Join(parts, "")
}

func WebSocketWriteJSON(connection net.Conn, value any) error {
	encoded := wire.MarshalJSON(value)
	if encoded.Error != nil {
		return encoded.Error
	}
	return WebSocketWriteFrame(connection, 1, encoded.Value)
}

func WebSocketWriteFrame(connection net.Conn, opcode uint8, payload []byte) error {
	sink := FrameSink{Connection: connection}
	netutil.WebSocketFrameWriteFrame((*byte)(unsafe.Pointer(&sink)), websocketWriteFrameBytes, opcode, payload)
	return sink.Error
}

func WebSocketReadFrame(reader *bufio.Reader) Frame {
	return WebSocketReadMaskedFrame(reader, false)
}

func WebSocketReadClientFrame(reader *bufio.Reader) Frame {
	return WebSocketReadMaskedFrame(reader, true)
}

func WebSocketReadMaskedFrame(reader *bufio.Reader, requireMask bool) Frame {
	source := FrameSource{Reader: reader}
	frame := netutil.WebSocketFrameReadFrameHeader((*byte)(unsafe.Pointer(&source)), websocketReadFrameBytes, requireMask)
	if frame.ReadFailed {
		return websocketFrameFailure(source.Error)
	}
	decoded := frame.Header
	if decoded.Error != "" {
		return websocketFrameFailure(errors.New(decoded.Error))
	}
	payload := make([]byte, int(int(decoded.Length)))
	err := websocketReadFull(reader, payload).Error
	if err != nil {
		return websocketFrameFailure(err)
	}
	if decoded.Masked {
		netutil.WebSocketFrameUnmask(payload, frame.Mask)
	}
	var result Frame
	result.Opcode = decoded.Opcode
	result.Payload = payload
	if decoded.Opcode == 8 {
		result.Error = websocketEOF()
	}
	return result
}
