package wire

type Buffer struct {
	Data     []byte
	Count    int64
	Capacity int64
}

func BufferFromString(text string) Buffer {
	return BufferFromBytes([]byte(text))
}

func BufferFromBytes(data []byte) Buffer {
	return Buffer{Data: data, Count: int64(len(data)), Capacity: int64(cap(data))}
}

func (buf *Buffer) AppendText(text string) bool {
	buf.Data = append(buf.Data, text...)
	buf.Count = int64(len(buf.Data))
	buf.Capacity = int64(cap(buf.Data))
	return true
}

func (buf *Buffer) AppendOne(value byte) bool {
	buf.Data = append(buf.Data, value)
	buf.Count = int64(len(buf.Data))
	buf.Capacity = int64(cap(buf.Data))
	return true
}
