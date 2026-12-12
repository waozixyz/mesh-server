package transport

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"

	"github.com/klauspost/compress/zstd"

	"mesh/internal/dbutil"
	"mesh/internal/settings"
)

type GzipEncoderResult struct {
	Value *gzip.Writer
	Error error
}

type GzipDecoderResult struct {
	Value *gzip.Reader
	Error error
}

type EncoderLease struct {
	Slot     int
	Encoding string
	Writer   io.Writer
	Finished bool
	Error    error
}

type EncoderSlot struct {
	Gzip *gzip.Writer
	Zstd *zstd.Encoder
}

func openGzipDecoder(reader io.Reader) GzipDecoderResult {
	var result GzipDecoderResult
	result.Value, result.Error = gzip.NewReader(reader)
	return result
}

func newGzipEncoder(writer io.Writer, level int) GzipEncoderResult {
	var result GzipEncoderResult
	result.Value, result.Error = gzip.NewWriterLevel(writer, level)
	return result
}

func discard() io.Writer {
	return io.Discard
}

var slots [4]EncoderSlot

// Each permit identifies an encoder slot that can be reused by one request at a time.
var permits = newEncoderPermits()

func newEncoderPermits() chan int {
	available := make(chan int, len(slots))
	for index := range slots {
		available <- index
	}
	return available
}

func getenv(key string) string {
	return settings.ConfigEnvironmentGet(key)
}

func returnPermit(slot int) {
	permits <- slot
}

func zstdResponsesEnabled() bool {
	return settings.Bool(getenv("MESH_HTTP_ZSTD_RESPONSES"),
		true)
}

func ZstdRequestsEnabled() bool {
	return settings.Bool(getenv("MESH_HTTP_ZSTD_REQUESTS"),
		true)
}

func SelectEncoding(header string) string {
	return encodingPreferencesSelect(header, zstdResponsesEnabled())
}

func AcceptsGzip(header string) bool {
	return acceptsGzip(header)
}

func contentCodingAcceptsIdentity(header string) bool {
	return encodingPreferencesAcceptsIdentity(header)
}

func AcquireEncoder(requestContext context.Context, writer io.Writer, encoding string) EncoderLease {
	var lease EncoderLease
	lease.Slot = int(-1)
	lease.Encoding = encoding
	if encoding != "gzip" && encoding != "zstd" {
		lease.Error = errors.New("unsupported encoder")
		return lease
	}
	select {
	case <-requestContext.Done():
		lease.Error = requestContext.Err()
		return lease
	case lease.Slot = <-permits:
	}
	lease.Error = requestContext.Err()
	if lease.Error != nil {
		returnPermit(lease.Slot)
		lease.Slot = int(-1)
		return lease
	}
	slot := &(slots[lease.Slot])
	if encoding == "gzip" {
		slot.Zstd = nil
		if slot.Gzip == nil {
			opened := newGzipEncoder(writer, 1)
			slot.Gzip = opened.Value
			lease.Error = opened.Error
		} else {
			slot.Gzip.Reset(writer)
		}
		lease.Writer = io.Writer(slot.Gzip)
	} else {
		slot.Gzip = nil
		if slot.Zstd == nil {
			opened := zstdNewEncoder(writer, 1, 1048576, true)
			slot.Zstd = opened.Value
			lease.Error = opened.Error
		} else {
			zstdReset(slot.Zstd, writer)
		}
		lease.Writer = io.Writer(slot.Zstd)
	}
	if lease.Error != nil {
		returnPermit(lease.Slot)
		lease.Slot = int(-1)
	}
	return lease
}

func finishEncoder(lease *EncoderLease) error {
	if lease.Slot < 0 || lease.Finished {
		return errors.New("inactive encoder")
	}
	slot := &(slots[lease.Slot])
	var err error
	if lease.Encoding == "gzip" {
		err = slot.Gzip.Close()
	} else {
		err = zstdCloseEncoder(slot.Zstd)
	}
	lease.Finished = err == nil
	return err
}

func ReleaseEncoder(lease *EncoderLease) {
	if lease.Slot < 0 {
		return
	}
	index := lease.Slot
	lease.Slot = int(-1)
	defer returnPermit(int(index))
	slot := &(slots[index])
	if !lease.Finished {
		slot.Gzip = nil
		slot.Zstd = nil
		return
	}
	if lease.Encoding == "gzip" {
		slot.Gzip.Reset(discard())
	} else {
		zstdReset(slot.Zstd,
			discard())
	}
}

func decodeGzip(input []byte, limit int64) ReadAllResult {
	var result ReadAllResult
	if limit < 0 || limit == 9223372036854775807 {
		result.Error = errors.New("invalid decoded body limit")
		return result
	}
	opened := openGzipDecoder(bytes.NewReader(input))
	if opened.Error != nil {
		result.Error = errors.New("invalid gzip body")
		return result
	}
	defer dbutil.IgnoreCleanupError(opened.Value.Close)
	result = ReadAll(io.LimitReader(io.Reader(opened.Value), limit+1))
	if result.Error != nil || int64(len(result.Value)) > limit {
		var empty []byte
		result.Value = empty
		result.Error = errors.New("invalid or oversized gzip body")
	}
	return result
}

func DecodeZstd(input []byte, limit int64) ReadAllResult {
	return zstdDecodeLimited(input, limit, 8388608)
}
