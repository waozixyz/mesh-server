package main

import (
	"io"
	"path/filepath"
	"runtime"
)

type memoryRow struct {
	Profile   string `json:"profile"`
	Writers   int    `json:"retained_writers"`
	Heap      int64  `json:"retained_heap_bytes"`
	Allocated uint64 `json:"allocated_bytes"`
}

type memoryReport struct {
	Go      string      `json:"go"`
	Method  string      `json:"method"`
	Results []memoryRow `json:"results"`
}

func measureMemory(data []byte, test namedProfile, count int) memoryRow {
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	writers := make([]encoder, 0, count)
	for range count {
		writer := newEncoder(test.profile, io.Discard)
		encode(writer, data, true)
		writers = append(writers, writer)
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(writers)
	runtime.KeepAlive(data)
	return memoryRow{
		Profile:   test.name,
		Writers:   count,
		Heap:      int64(after.HeapAlloc) - int64(before.HeapAlloc),
		Allocated: after.TotalAlloc - before.TotalAlloc,
	}
}

func runMemory(output string) {
	data := readFile(filepath.Join(output, "corpus", "page-large.bin"))
	profiles := []namedProfile{
		{"gzip-1", Profile{Encoding: "gzip", Level: 1}},
		{"zstd-1-entropy", Profile{Encoding: "zstd", Level: 1, Entropy: true}},
		{"zstd-3-entropy", Profile{Encoding: "zstd", Level: 3, Entropy: true}},
		{"brotli-4", Profile{Encoding: "br", Level: 4}},
	}
	var rows []memoryRow
	for _, test := range profiles {
		for _, count := range []int{1, 4} {
			rows = append(rows, measureMemory(data, test, count))
		}
	}
	writeJSON(output, "memory-results.json", memoryReport{
		Go:      runtime.Version(),
		Results: rows,
		Method:  "Retained Go heap increase after GC for closed reusable writers, private 1 MiB zstd window, output io.Discard; payload already resident; excludes decoder, HTTP buffers, database and full process RSS.",
	})
}
