package transport

import (
	"bytes"
	"errors"
	"io"

	"github.com/klauspost/compress/zstd"
)

type EncoderResult struct {
	Value *zstd.Encoder
	Error error
}

type DecoderResult struct {
	Value *zstd.Decoder
	Error error
}

func zstdOpenEncoder(writer io.Writer, level zstd.EOption, workers zstd.EOption, window zstd.EOption, literals zstd.EOption) EncoderResult {
	var result EncoderResult
	result.Value, result.Error = zstd.NewWriter(writer, level, workers, window, literals)
	return result
}

func zstdOpenDecoder(reader io.Reader, workers zstd.DOption, window zstd.DOption, memory zstd.DOption) DecoderResult {
	var result DecoderResult
	result.Value, result.Error = zstd.NewReader(reader, workers, window, memory)
	return result
}

func zstdNewEncoder(writer io.Writer, level int, windowBytes int, literalEntropy bool) EncoderResult {
	return zstdOpenEncoder(writer, zstd.WithEncoderLevel(zstd.EncoderLevelFromZstd(int(level))), zstd.WithEncoderConcurrency(1), zstd.WithWindowSize(int(windowBytes)), zstd.WithAllLitEntropyCompression(literalEntropy))
}

func zstdReset(encoder *zstd.Encoder, writer io.Writer) {
	encoder.Reset(writer)
}

func zstdCloseEncoder(encoder *zstd.Encoder) error {
	return encoder.Close()
}

func zstdDecodeLimited(input []byte, limit int64, windowBytes uint64) ReadAllResult {
	var result ReadAllResult
	if len(input) == 0 || limit < 0 || limit == 9223372036854775807 || windowBytes < 1024 || windowBytes > 134217728 {
		result.Error = errors.New("invalid zstd decode limit")
		return result
	}
	opened := zstdOpenDecoder(bytes.NewReader(input), zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxWindow(uint64(windowBytes)), zstd.WithDecoderMaxMemory(uint64(windowBytes)))
	if opened.Error != nil {
		result.Error = opened.Error
		return result
	}
	defer opened.Value.Close()
	result = ReadAll(io.LimitReader(io.Reader(opened.Value), limit+1))
	if result.Error != nil || int64(len(result.Value)) > limit {
		var empty []byte
		result.Value = empty
		if result.Error == nil {
			result.Error = errors.New("decoded data too large")
		}
	}
	return result
}
