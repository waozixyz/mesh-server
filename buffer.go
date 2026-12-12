package main

type byteBuffer struct {
	Data     []byte
	Count    int64
	Capacity int64
}

func bufferFromString(text string) byteBuffer {
	return bufferFromBytes([]byte(text))
}

func bufferFromBytes(data []byte) byteBuffer {
	return byteBuffer{Data: data, Count: int64(len(data)), Capacity: int64(cap(data))}
}

func (buf *byteBuffer) appendText(text string) bool {
	buf.Data = append(buf.Data, text...)
	buf.Count = int64(len(buf.Data))
	buf.Capacity = int64(cap(buf.Data))
	return true
}

func (buf *byteBuffer) appendOne(value byte) bool {
	buf.Data = append(buf.Data, value)
	buf.Count = int64(len(buf.Data))
	buf.Capacity = int64(cap(buf.Data))
	return true
}
