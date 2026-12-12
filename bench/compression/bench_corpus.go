package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"time"
)

type Corpus struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Path string `json:"path"`
}

type Timing struct {
	Median      float64 `json:"median_ms"`
	P95         float64 `json:"p95_ms"`
	Samples     int64   `json:"samples"`
	Allocated   float64 `json:"allocated_bytes_per_op"`
	Allocations float64 `json:"allocations_per_op"`
}

type codecRow struct {
	Corpus     string `json:"corpus"`
	Kind       string `json:"kind"`
	Codec      string `json:"codec"`
	Level      int    `json:"level"`
	Input      int64  `json:"input_bytes"`
	Compressed int64  `json:"compressed_bytes"`
	Encode     Timing `json:"encode"`
	Decode     Timing `json:"decode"`
	Roundtrip  bool   `json:"roundtrip"`
}

type codecReport struct {
	Go           string     `json:"go"`
	ZstdModule   string     `json:"zstd_module"`
	BrotliModule string     `json:"brotli_module"`
	ZstdWindow   int        `json:"zstd_window_bytes"`
	Results      []codecRow `json:"results"`
}

func measure(operation func() []byte) Timing {
	operation()
	runtime.GC()
	samples := make([]float64, 0, 2000)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	for len(samples) < 9 || (len(samples) < cap(samples) && time.Since(start) < 45*time.Millisecond) {
		at := time.Now()
		result := operation()
		samples = append(samples, elapsedMS(at))
		runtime.KeepAlive(result)
	}
	runtime.ReadMemStats(&after)
	sort.Float64s(samples)
	count := len(samples)
	return Timing{
		Median:      samples[count/2],
		P95:         samples[int(float64(count)*0.95)],
		Samples:     int64(count),
		Allocated:   float64(after.TotalAlloc-before.TotalAlloc) / float64(count),
		Allocations: float64(after.Mallocs-before.Mallocs) / float64(count),
	}
}

func measureCodec(out string, item Corpus, data []byte, name string, profile Profile) codecRow {
	var buffer bytes.Buffer
	var writer encoder
	compress := func() []byte {
		buffer.Reset()
		if profile.Reuse && writer != nil {
			writer.Reset(&buffer)
		} else {
			writer = newEncoder(profile, &buffer)
		}
		encode(writer, data, profile.Encoding != "gzip")
		return buffer.Bytes()
	}
	encoded := bytes.Clone(compress())
	decompress := func() []byte {
		return decode(profile.Encoding, encoded)
	}
	if !bytes.Equal(decompress(), data) {
		panic("codec roundtrip mismatch")
	}
	mode := "fresh"
	if profile.Reuse {
		mode = "reuse"
	}
	if profile.Encoding != "gzip" {
		dir := filepath.Join(out, "cross-decode", item.Name)
		check(os.MkdirAll(dir, 0o755))
		file := filepath.Join(dir, fmt.Sprintf("%s-%d-%s.bin", name, profile.Level, mode))
		check(os.WriteFile(file, encoded, 0o644))
	}
	return codecRow{
		Corpus:     item.Name,
		Kind:       item.Kind,
		Codec:      name + "-" + mode,
		Level:      profile.Level,
		Input:      int64(len(data)),
		Compressed: int64(len(encoded)),
		Encode:     measure(compress),
		Decode:     measure(decompress),
		Roundtrip:  true,
	}
}

func runCodecs(out string) {
	var corpora []Corpus
	check(json.Unmarshal(readFile(filepath.Join(out, "corpus.json")), &corpora))
	var rows []codecRow
	for _, item := range corpora {
		data := readFile(item.Path)
		compareReuse := func(name string, profile Profile) {
			rows = append(rows, measureCodec(out, item, data, name, profile))
			profile.Reuse = true
			rows = append(rows, measureCodec(out, item, data, name, profile))
		}
		for _, level := range []int{1, 3, 6, 9} {
			compareReuse("gzip-go", Profile{Encoding: "gzip", Level: level})
		}
		for _, level := range []int{1, 3, 7, 11} {
			compareReuse("zstd-go", Profile{Encoding: "zstd", Level: level})
			compareReuse("zstd-go-entropy", Profile{Encoding: "zstd", Level: level, Entropy: true})
		}
		for _, level := range []int{1, 4, 6} {
			compareReuse("brotli-go", Profile{Encoding: "br", Level: level})
		}
		fmt.Println("Codec benchmark completed", item.Name)
	}
	writeJSON(out, "go-results.json", codecReport{
		Go:           runtime.Version(),
		ZstdModule:   "github.com/klauspost/compress@v1.20.3",
		BrotliModule: "github.com/andybalholm/brotli@v1.2.4",
		ZstdWindow:   zstdWindow,
		Results:      rows,
	})
}
