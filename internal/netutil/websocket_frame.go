package netutil

type websocketFrameHeader struct {
	Opcode        uint8
	Finished      bool
	Masked        bool
	Length        uint64
	ExtendedBytes int64
	Error         string
}

type EncodedHeader struct {
	Bytes [10]uint8
	Count int64
}

type ReadExact func(*byte, []byte) bool

type WriteExact func(*byte, []byte) bool

type FrameHeader struct {
	Header     websocketFrameHeader
	Mask       [4]uint8
	ReadFailed bool
}

const MaxPayloadBytes = 1048576

func websocketFrameValidOpcode(opcode uint8) bool {
	return opcode == 0 || opcode == 1 || opcode == 2 || opcode == 8 || opcode == 9 || opcode == 10
}

func websocketFrameReadPrefix(first uint8, second uint8, requireMask bool) websocketFrameHeader {
	if (first & 112) != 0 {
		return websocketFrameHeader{Error: "websocket reserved bits set"}
	}
	opcode := first & 15
	if !websocketFrameValidOpcode(opcode) {
		return websocketFrameHeader{Error: "websocket unsupported opcode"}
	}
	masked := (second & 128) != 0
	if requireMask && !masked {
		return websocketFrameHeader{Error: "websocket client frame not masked"}
	}
	header := websocketFrameHeader{Opcode: opcode, Finished: ((first & 128) != 0), Masked: masked, Length: uint64((second & 127))}
	switch header.Length {
	case 126:
		header.ExtendedBytes = 2
	case 127:
		header.ExtendedBytes = 8
	}
	return header
}

func websocketFrameReadLength(header websocketFrameHeader, extended []byte) websocketFrameHeader {
	if header.Error != "" {
		return header
	}
	if int64(len(extended)) != header.ExtendedBytes {
		return websocketFrameHeader{Error: "websocket invalid length"}
	}
	if len(extended) > 0 {
		header.Length = 0
		for _, octet := range extended {
			header.Length = (header.Length << 8) | uint64(octet)
		}
	}
	if header.Length >= 9223372036854775808 {
		return websocketFrameHeader{Error: "websocket invalid length"}
	}
	if header.Opcode >= 8 && (!header.Finished || header.Length > 125) {
		return websocketFrameHeader{Error: "websocket invalid control frame"}
	}
	if !header.Finished {
		return websocketFrameHeader{Error: "websocket fragmented frames unsupported"}
	}
	if header.Length > 1048576 {
		return websocketFrameHeader{Error: "websocket frame too large"}
	}
	return header
}

func WebSocketFrameReadFrameHeader(context *byte, read ReadExact, requireMask bool) FrameHeader {
	var prefix [2]uint8
	if !read(context, prefix[:2:2]) {
		return FrameHeader{ReadFailed: true}
	}
	header := websocketFrameReadPrefix(prefix[0], prefix[1], requireMask)
	if header.Error != "" {
		return FrameHeader{Header: header}
	}
	var extended [8]uint8
	readFailed := header.ExtendedBytes != 0
	if readFailed {
		var extendedSize = header.ExtendedBytes
		readFailed = !read(context, extended[0:extendedSize:extendedSize])
	}
	if readFailed {
		return FrameHeader{ReadFailed: true}
	}
	var extendedSize = header.ExtendedBytes
	header = websocketFrameReadLength(header, extended[0:extendedSize:extendedSize])
	result := FrameHeader{Header: header}
	if header.Error == "" && header.Masked && !read(context, result.Mask[:4:4]) {
		result.ReadFailed = true
	}
	return result
}

func websocketFrameEncode(opcode uint8, length uint64) EncodedHeader {
	var header EncodedHeader
	header.Bytes[0] = 128 | opcode
	if length < 126 {
		header.Bytes[1] = uint8(length)
		header.Count = 2
		return header
	}
	if length <= 65535 {
		header.Bytes[1] = 126
		header.Bytes[2] = uint8((length >> 8))
		header.Bytes[3] = uint8(length)
		header.Count = 4
		return header
	}
	header.Bytes[1] = 127
	for index := int64(0); index <= 7; index++ {
		header.Bytes[(index + 2)] = uint8((length >> shiftCount(uint64(uint64(((7-index)*8))), 64)))
	}
	header.Count = 10
	return header
}

func WebSocketFrameWriteFrame(context *byte, write WriteExact, opcode uint8, payload []byte) bool {
	header := websocketFrameEncode(opcode, uint64(int64(len(payload))))
	var headerSize = header.Count
	return write(context, header.Bytes[0:headerSize:headerSize]) && write(context, payload)
}

func WebSocketFrameUnmask(payload []byte, mask [4]uint8) {
	for index, octet := range payload {
		payload[index] = octet ^ mask[(index%4)]
	}
}

// shiftCount returns s, panicking unless it is below the width w.
func shiftCount(s, w uint64) uint64 {
	if s >= w {
		panic("invalid shift count")
	}
	return s
}
