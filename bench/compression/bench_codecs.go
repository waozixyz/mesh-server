package main

import (
	"bytes"
	"compress/gzip"
	"io"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
)

const zstdWindow = 1 << 20

type Profile struct {
	Encoding string
	Level    int
	Reuse    bool
	Entropy  bool
}

type namedProfile struct {
	name    string
	profile Profile
}

type encoder interface {
	io.WriteCloser
	Reset(io.Writer)
}

func newEncoder(profile Profile, output io.Writer) encoder {
	switch profile.Encoding {
	case "gzip":
		writer, err := gzip.NewWriterLevel(output, profile.Level)
		check(err)
		return writer
	case "zstd":
		options := []zstd.EOption{
			zstd.WithEncoderLevel(zstd.EncoderLevelFromZstd(profile.Level)),
			zstd.WithEncoderConcurrency(1),
			zstd.WithWindowSize(zstdWindow),
		}
		if profile.Entropy {
			options = append(options, zstd.WithAllLitEntropyCompression(true))
		}
		writer, err := zstd.NewWriter(output, options...)
		check(err)
		return writer
	case "br":
		return brotli.NewWriterLevel(output, profile.Level)
	default:
		panic("unknown encoder")
	}
}

func encode(writer encoder, input []byte, chunked bool) {
	if chunked {
		for len(input) > 0 {
			size := min(len(input), 32<<10)
			_, err := writer.Write(input[:size:size])
			check(err)
			input = input[size:]
		}
	} else {
		_, err := writer.Write(input)
		check(err)
	}
	check(writer.Close())
}

func decode(encoding string, input []byte) []byte {
	reader := bytes.NewReader(input)
	var decoded io.Reader
	switch encoding {
	case "identity":
		return input
	case "gzip":
		gzipReader, err := gzip.NewReader(reader)
		check(err)
		defer func() { check(gzipReader.Close()) }()
		decoded = gzipReader
	case "zstd":
		zstdReader, err := zstd.NewReader(reader, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(8<<20))
		check(err)
		defer zstdReader.Close()
		decoded = zstdReader
	case "br":
		decoded = brotli.NewReader(reader)
	default:
		panic("unknown encoding")
	}
	data, err := io.ReadAll(decoded)
	check(err)
	return data
}
