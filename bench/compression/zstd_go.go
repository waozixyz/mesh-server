package main

import "github.com/klauspost/compress/zstd"

type ZstdEncoder = zstd.Encoder

type ZstdDecoder = zstd.Decoder

type EncoderOption = zstd.EOption

type DecoderOption = zstd.DOption

type EncoderLevel = zstd.EncoderLevel

type EncoderResult struct {
	Value *ZstdEncoder
	Error Error
}

type DecoderResult struct {
	Value *ZstdDecoder
	Error Error
}

func zstdOpenEncoder(Writer Writer, Level EncoderOption, Workers EncoderOption, Window EncoderOption, Literals EncoderOption) EncoderResult {
	var result EncoderResult
	result.Value, result.Error = zstd.NewWriter(Writer, Level, Workers, Window, Literals)
	return result
}

func zstdOpenDecoder(Reader Reader, Workers DecoderOption, Window DecoderOption, Memory DecoderOption) DecoderResult {
	var result DecoderResult
	result.Value, result.Error = zstd.NewReader(Reader, Workers, Window, Memory)
	return result
}

func zstdNewEncoder(writer Writer, level int, window_bytes int, literal_entropy bool) EncoderResult {
	return zstdOpenEncoder(writer, zstd.WithEncoderLevel(zstd.EncoderLevelFromZstd(int(level))), zstd.WithEncoderConcurrency(1), zstd.WithWindowSize(int(window_bytes)), zstd.WithAllLitEntropyCompression(literal_entropy))
}

func zstdReset(encoder *ZstdEncoder, writer Writer) {
	encoder.Reset(writer)
}

func zstdCloseEncoder(encoder *ZstdEncoder) Error {
	return encoder.Close()
}

func zstdDecodeLimited(input []byte, limit int64, window_bytes uint64) ReadAllResult {
	var result ReadAllResult
	if len(input) == 0 || limit < 0 || limit >= 9223372036854775807 || window_bytes < 1024 || window_bytes > 134217728 {
		result.Error = errorsNew("invalid zstd decode limit")
		return result
	}
	opened := zstdOpenDecoder(ioFromBytes(input), zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxWindow(uint64(window_bytes)), zstd.WithDecoderMaxMemory(uint64(window_bytes)))
	if opened.Error != nil {
		result.Error = opened.Error
		return result
	}
	defer opened.Value.Close()
	result = ioReadAll(ioLimitReader(Reader(opened.Value), limit+1))
	if result.Error != nil || int64(len(result.Value)) > limit {
		var empty []byte
		result.Value = empty
		if result.Error == nil {
			result.Error = errorsNew("decoded data too large")
		}
	}
	return result
}
