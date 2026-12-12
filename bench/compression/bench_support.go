package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"time"
)

type Buffer = bytes.Buffer

type MemStats = runtime.MemStats

type FileMode = os.FileMode

func benchSupportArgsRaw() []string {
	return os.Args
}

func benchSupportReadBytes(Path string) ReadAllResult {
	var result ReadAllResult
	result.Value, result.Error = os.ReadFile(Path)
	return result
}

func benchSupportDiscardRaw() Writer {
	return io.Discard
}

func benchSupportHeapRaw(Stats *MemStats) uint64 {
	return Stats.HeapAlloc
}

func benchSupportAllocatedRaw(Stats *MemStats) uint64 {
	return Stats.TotalAlloc
}

func benchSupportAllocationsRaw(Stats *MemStats) uint64 {
	return Stats.Mallocs
}

func benchSupportMarshalIndent(Value any, Prefix string, Indent string) JSONResult {
	var result JSONResult
	result.Value, result.Error = json.MarshalIndent(Value, Prefix, Indent)
	return result
}

func benchSupportArgs() []string {
	return benchSupportArgsRaw()
}

func benchSupportWriteBytes(path string, data []byte, mode FileMode) Error {
	return os.WriteFile(path, data, mode)
}

func benchSupportMkdirAll(path string, mode FileMode) Error {
	return os.MkdirAll(path, mode)
}

func benchSupportJoin(first string, second string) string {
	return filepath.Join(first, second)
}

func benchSupportDiscard() Writer {
	return benchSupportDiscardRaw()
}

func benchSupportResetBuffer(buffer *Buffer) {
	buffer.Reset()
}

func benchSupportBufferBytes(buffer *Buffer) []byte {
	return buffer.Bytes()
}

func benchSupportClone(data []byte) []byte {
	return bytes.Clone(data)
}

func benchSupportEqual(data []byte, expected []byte) bool {
	return bytes.Equal(data, expected)
}

func benchSupportFail(message string) {
	panic(message)
}

func benchSupportLimitWorkers(count int) int {
	return runtime.GOMAXPROCS(int(count))
}

func benchSupportVersion() string {
	return runtime.Version()
}

func benchSupportGC() {
	runtime.GC()
}

func benchSupportReadMemStats(stats *MemStats) {
	runtime.ReadMemStats(stats)
}

func benchSupportHeap(stats *MemStats) uint64 {
	return benchSupportHeapRaw(stats)
}

func benchSupportAllocated(stats *MemStats) uint64 {
	return benchSupportAllocatedRaw(stats)
}

func benchSupportAllocations(stats *MemStats) uint64 {
	return benchSupportAllocationsRaw(stats)
}

func benchSupportKeepAlive(value any) {
	runtime.KeepAlive(value)
}

func benchSupportElapsed(start Time) Duration {
	return time.Since(start)
}

func benchSupportNanos(duration Duration) int64 {
	return duration.Nanoseconds()
}

func benchSupportSortTimes(times []float64) {
	sort.Float64s(times)
}

func benchSupportNewTimes(count int, capacity int) []float64 {
	return make([]float64, int(count), int(capacity))
}

func benchSupportAppendTime(times []float64, value float64) []float64 {
	return append(times, float64(value))
}

func benchSupportPrintProgress(message string, corpus string) {
	fmt.Println(message, corpus)
}

func benchSupportCheck(err Error) {
	if err != nil {
		panic(any(err))
	}
}

func benchSupportRead(path string) []byte {
	result := benchSupportReadBytes(path)
	benchSupportCheck(result.Error)
	return result.Value
}

func benchSupportWriteJSON(output string, name string, value any) {
	result := benchSupportMarshalIndent(value, "", "  ")
	benchSupportCheck(result.Error)
	benchSupportCheck(os.WriteFile(filepath.Join(output, name), append(result.Value, uint8(10)), FileMode(420)))
}

func benchSupportElapsedMS(start Time) float64 {
	return float64(time.Since(start).Nanoseconds()) / 1000000.0
}
