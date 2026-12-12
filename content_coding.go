package main

import (
	"compress/gzip"
	"io"
)

type GzipEncoder = gzip.Writer

type GzipDecoder = gzip.Reader

type GzipEncoderResult struct {
	Value *GzipEncoder
	Error Error
}

type GzipDecoderResult struct {
	Value *GzipDecoder
	Error Error
}

type EncoderLease struct {
	Slot     int
	Encoding string
	Writer   Writer
	Finished bool
	Error    Error
}

type EncoderSlot struct {
	Gzip *GzipEncoder
	Zstd *ZstdEncoder
}

type PermitCleanup func(int)

func contentCodingOpenGzipDecoder(Reader Reader) GzipDecoderResult {
	var result GzipDecoderResult
	result.Value, result.Error = gzip.NewReader(Reader)
	return result
}

func contentCodingNewGzipEncoder(Writer Writer, Level int) GzipEncoderResult {
	var result GzipEncoderResult
	result.Value, result.Error = gzip.NewWriterLevel(Writer, Level)
	return result
}

func contentCodingDiscard() Writer {
	return io.Discard
}

func contentCodingReturnPermitAtReturn(Callback PermitCleanup, Slot int) {
	Callback(Slot)
}

var slots [4]EncoderSlot
var permits Channel
var pool_ready bool
var pool_lock Mutex

func contentCodingGetenv(key string) string {
	return configEnvironmentGet(key)
}

func contentCodingPermitChannel() Channel {
	syncLock(&pool_lock)
	defer pool_lock.Unlock()
	if !pool_ready {
		permits = channelNew(0, 4)
		{
			range_first_4 := 0
			var range_last_4 = 3
			index := range_first_4
			for index <= range_last_4 {
				channelTrySend(permits, index)
				if index == range_last_4 {
					break
				}
				index++
			}
		}
		pool_ready = true
	}
	return permits
}

func contentCodingReturnPermit(slot int) {
	channelTrySend(permits, slot)
}

func contentCodingZstdResponsesEnabled() bool {
	return configValuesBool(contentCodingGetenv("MESH_HTTP_ZSTD_RESPONSES"),
		true)
}

func contentCodingZstdRequestsEnabled() bool {
	return configValuesBool(contentCodingGetenv("MESH_HTTP_ZSTD_REQUESTS"),
		true)
}

func contentCodingSelectEncoding(header string) string {
	return encodingPreferencesSelect(header, contentCodingZstdResponsesEnabled())
}

func contentCodingAcceptsGzip(header string) bool {
	return encodingPreferencesAcceptsGzip(header)
}

func contentCodingAcceptsIdentity(header string) bool {
	return encodingPreferencesAcceptsIdentity(header)
}

func contentCodingAcquireEncoder(request_context Context, writer Writer, encoding string) EncoderLease {
	var lease EncoderLease
	lease.Slot = int(-1)
	lease.Encoding = encoding
	if encoding != "gzip" && encoding != "zstd" {
		lease.Error = errorsNew("unsupported encoder")
		return lease
	}
	channel := contentCodingPermitChannel()
	var value_3 [2]ReflectSelectCase
	value_3[0] = selectReceive(channelInterface(channel))
	value_3[1] = selectReceive(contextDone(request_context))
	cases := value_3
	chosen := selectSelect(cases[:2:2])
	if chosen.Chosen == 1 {
		lease.Error = request_context.Err()
		return lease
	}
	lease.Slot = int(chosen.Value.Int())
	lease.Error = request_context.Err()
	if lease.Error != nil {
		contentCodingReturnPermit(lease.Slot)
		lease.Slot = int(-1)
		return lease
	}
	slot := &(slots[lease.Slot])
	if encoding == "gzip" {
		slot.Zstd = nil
		if slot.Gzip == nil {
			opened := contentCodingNewGzipEncoder(writer, 1)
			slot.Gzip = opened.Value
			lease.Error = opened.Error
		} else {
			slot.Gzip.Reset(writer)
		}
		lease.Writer = Writer(slot.Gzip)
	} else {
		slot.Gzip = nil
		if slot.Zstd == nil {
			opened := zstdNewEncoder(writer, 1, 1048576, true)
			slot.Zstd = opened.Value
			lease.Error = opened.Error
		} else {
			zstdReset(slot.Zstd, writer)
		}
		lease.Writer = Writer(slot.Zstd)
	}
	if lease.Error != nil {
		contentCodingReturnPermit(lease.Slot)
		lease.Slot = int(-1)
	}
	return lease
}

func contentCodingFinishEncoder(lease *EncoderLease) Error {
	if lease.Slot < 0 || lease.Finished {
		return errorsNew("inactive encoder")
	}
	slot := &(slots[lease.Slot])
	var err Error
	if lease.Encoding == "gzip" {
		err = slot.Gzip.Close()
	} else {
		err = zstdCloseEncoder(slot.Zstd)
	}
	lease.Finished = err == nil
	return err
}

func contentCodingReleaseEncoder(lease *EncoderLease) {
	if lease.Slot < 0 {
		return
	}
	index := lease.Slot
	lease.Slot = int(-1)
	defer contentCodingReturnPermitAtReturn(contentCodingReturnPermit, int(index))
	slot := &(slots[index])
	if !lease.Finished {
		slot.Gzip = nil
		slot.Zstd = nil
		return
	}
	if lease.Encoding == "gzip" {
		slot.Gzip.
			Reset(contentCodingDiscard())
	} else {
		zstdReset(slot.Zstd,
			contentCodingDiscard())
	}
}

func contentCodingDecodeGzip(input []byte, limit int64) ReadAllResult {
	var result ReadAllResult
	if limit < 0 || limit == 9223372036854775807 {
		result.Error = errorsNew("invalid decoded body limit")
		return result
	}
	opened := contentCodingOpenGzipDecoder(ioFromBytes(input))
	if opened.Error != nil {
		result.Error = errorsNew("invalid gzip body")
		return result
	}
	defer ignoreCleanupError(opened.Value.Close)
	result = ioReadAll(ioLimitReader(Reader(opened.Value), limit+1))
	if result.Error != nil || int64(len(result.Value)) > limit {
		var empty []byte
		result.Value = empty
		result.Error = errorsNew("invalid or oversized gzip body")
	}
	return result
}

func contentCodingDecodeZstd(input []byte, limit int64) ReadAllResult {
	return zstdDecodeLimited(input, limit, 8388608)
}
