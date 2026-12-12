package main

import (
	"bytes"
	"io"
)

type Reader = io.Reader

type ReadCloser = io.ReadCloser

type Writer = io.Writer

type BytesReader = bytes.Reader

type ReadAllResult struct {
	Value []byte
	Error Error
}

func ioReadAllRaw(Reader Reader) ReadAllResult {
	var result ReadAllResult
	result.Value, result.Error = io.ReadAll(Reader)
	return result
}

func ioReadAll(reader Reader) ReadAllResult {
	return ioReadAllRaw(reader)
}

func ioClose(reader ReadCloser) Error {
	return reader.Close()
}

func ioLimitReader(reader Reader, count int64) Reader {
	return io.LimitReader(reader, int64(count))
}

func ioFromBytes(data []byte) Reader {
	return Reader(bytes.NewReader(data))
}
