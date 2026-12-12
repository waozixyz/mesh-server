package main

import (
	"compress/gzip"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
)

type Profile struct {
	Encoding string
	Level    int
	Reuse    bool
	Entropy  bool
}

type GzipWriter = gzip.Writer

type GzipReader = gzip.Reader

type BrotliWriter = brotli.Writer

type BrotliReader = brotli.Reader

type benchCodecsEncoder struct {
	Gzip   *GzipWriter
	Zstd   *ZstdEncoder
	Brotli *BrotliWriter
}

type OpenedGzipWriter struct {
	Writer *GzipWriter
	Error  Error
}

type OpenedGzipReader struct {
	Reader *GzipReader
	Error  Error
}

type Written struct {
	Count int
	Error Error
}

func benchCodecsOpenGzipWriter(Writer Writer, Level int) OpenedGzipWriter {
	var result OpenedGzipWriter
	result.Writer, result.Error = gzip.NewWriterLevel(Writer, Level)
	return result
}

func benchCodecsOpenGzipReader(Reader Reader) OpenedGzipReader {
	var result OpenedGzipReader
	result.Reader, result.Error = gzip.NewReader(Reader)
	return result
}

func benchCodecsOpenDefaultZstd(Writer Writer, Level EncoderOption, Workers EncoderOption, Window EncoderOption) EncoderResult {
	var result EncoderResult
	result.Value, result.Error = zstd.NewWriter(Writer, Level, Workers, Window)
	return result
}

func benchCodecsOpenZstdReader(Reader Reader, Workers DecoderOption, Memory DecoderOption) DecoderResult {
	var result DecoderResult
	result.Value, result.Error = zstd.NewReader(Reader, Workers, Memory)
	return result
}

func benchCodecsWriteRaw(Writer Writer, Data []byte) Written {
	var result Written
	result.Count, result.Error = Writer.Write(Data)
	return result
}

func benchCodecsWriter(encoder *benchCodecsEncoder) Writer {
	if encoder.Gzip != nil {
		return Writer(encoder.Gzip)
	}
	if encoder.Zstd != nil {
		return Writer(encoder.Zstd)
	}
	return Writer(encoder.Brotli)
}

func benchCodecsClose(encoder *benchCodecsEncoder) {
	if encoder.Gzip != nil {
		benchSupportCheck(encoder.Gzip.Close())
	} else if encoder.Zstd != nil {
		benchSupportCheck(zstdCloseEncoder(encoder.Zstd))
	} else {
		benchSupportCheck(encoder.Brotli.Close())
	}
}

func benchCodecsNew(profile Profile, output Writer) benchCodecsEncoder {
	var encoder benchCodecsEncoder
	if profile.Encoding == "gzip" {
		opened := benchCodecsOpenGzipWriter(output, int(profile.Level))
		benchSupportCheck(opened.Error)
		encoder.Gzip = opened.Writer
	} else if profile.Encoding == "zstd" {
		var opened EncoderResult
		if profile.Entropy {
			opened = zstdNewEncoder(output, profile.Level, 1048576, true)
		} else {
			opened = benchCodecsOpenDefaultZstd(output, zstd.WithEncoderLevel(zstd.EncoderLevelFromZstd(int(profile.Level))), zstd.WithEncoderConcurrency(1), zstd.WithWindowSize(1048576))
		}
		benchSupportCheck(opened.Error)
		encoder.Zstd = opened.Value
	} else if profile.Encoding == "br" {
		encoder.Brotli = brotli.NewWriterLevel(output, int(profile.Level))
	} else {
		benchSupportFail("unknown encoder")
	}
	return encoder
}

func benchCodecsReady(encoder *benchCodecsEncoder) bool {
	return encoder.Gzip != nil || encoder.Zstd != nil || encoder.Brotli != nil
}

func benchCodecsReset(encoder *benchCodecsEncoder, output Writer) {
	if encoder.Gzip != nil {
		encoder.Gzip.Reset(output)
	} else if encoder.Zstd != nil {
		zstdReset(encoder.Zstd, output)
	} else {
		encoder.Brotli.Reset(output)
	}
}

func benchCodecsWrite(output Writer, data []byte) {
	benchSupportCheck(benchCodecsWriteRaw(output, data).
		Error)
}

func benchCodecsEncode(encoder *benchCodecsEncoder, input []byte, chunked bool) {
	output := benchCodecsWriter(encoder)
	if chunked {
		var offset int64 = 0
		for offset < int64(len(input)) {
			next := offset + 32768
			if next > int64(len(input)) {
				next = int64(len(input))
			}
			benchCodecsWrite(output, input[offset:next:next])
			offset = next
		}
	} else {
		benchCodecsWrite(output, input)
	}
	benchCodecsClose(encoder)
}

func benchCodecsDecode(encoding string, input []byte) []byte {
	if encoding == "identity" {
		return input
	}
	reader := ioFromBytes(input)
	var result ReadAllResult
	if encoding == "gzip" {
		opened := benchCodecsOpenGzipReader(reader)
		benchSupportCheck(opened.Error)
		result = ioReadAll(Reader(opened.Reader))
		benchSupportCheck(result.Error)
		benchSupportCheck(opened.Reader.Close())
	} else if encoding == "zstd" {
		opened := benchCodecsOpenZstdReader(reader, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(uint64(8388608)))
		benchSupportCheck(opened.Error)
		defer opened.Value.Close()
		result = ioReadAll(Reader(opened.Value))
	} else {
		result = ioReadAll(Reader(brotli.NewReader(reader)))
	}
	benchSupportCheck(result.Error)
	return result.Value
}
