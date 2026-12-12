package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"time"
)

type httpRow struct {
	Corpus      string  `json:"corpus"`
	Profile     string  `json:"profile"`
	Concurrency int     `json:"concurrency"`
	Requests    int     `json:"requests"`
	Input       int64   `json:"input_bytes"`
	Compressed  int64   `json:"compressed_bytes"`
	Median      float64 `json:"median_ms"`
	P95         float64 `json:"p95_ms"`
	FirstByte   float64 `json:"first_response_byte_median_ms"`
	Throughput  float64 `json:"uncompressed_mib_per_second"`
	Allocated   float64 `json:"allocated_bytes_per_request"`
	Roundtrip   bool    `json:"roundtrip"`
}

type httpReport struct {
	Go      string    `json:"go"`
	Method  string    `json:"method"`
	Results []httpRow `json:"results"`
}

type responder struct {
	data    []byte
	profile Profile
	pool    sync.Pool
}

func (handler *responder) ServeHTTP(writer http.ResponseWriter, _ *http.Request) {
	if handler.profile.Encoding == "identity" {
		_, err := writer.Write(handler.data)
		check(err)
		return
	}
	writer.Header().Set("Content-Encoding", handler.profile.Encoding)
	var compressor encoder
	if handler.profile.Reuse {
		compressor, _ = handler.pool.Get().(encoder)
	}
	if compressor == nil {
		compressor = newEncoder(handler.profile, writer)
	} else {
		compressor.Reset(writer)
	}
	encode(compressor, handler.data, true)
	if handler.profile.Reuse {
		handler.pool.Put(compressor)
	}
}

type sample struct {
	latencyMS   float64
	firstByteMS float64
	wireBytes   int64
}

func measureRequest(client *http.Client, url, encoding string, data []byte) sample {
	start := time.Now()
	var firstByte float64
	request, err := http.NewRequest(http.MethodGet, url, nil)
	check(err)
	request.Header.Set("Accept-Encoding", encoding)
	trace := &httptrace.ClientTrace{
		GotFirstResponseByte: func() {
			firstByte = elapsedMS(start)
		},
	}
	request = request.WithContext(httptrace.WithClientTrace(request.Context(), trace))
	response, err := client.Do(request)
	check(err)
	body, err := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	check(err)
	check(closeErr)
	if !bytes.Equal(decode(encoding, body), data) {
		panic("HTTP roundtrip mismatch")
	}
	return sample{latencyMS: elapsedMS(start), firstByteMS: firstByte, wireBytes: int64(len(body))}
}

func measureHTTP(data []byte, test namedProfile, concurrency int, corpus string) httpRow {
	server := httptest.NewServer(&responder{data: data, profile: test.profile})
	defer server.Close()
	transport := &http.Transport{
		DisableCompression:  true,
		MaxIdleConns:        concurrency,
		MaxIdleConnsPerHost: concurrency,
		MaxConnsPerHost:     concurrency,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 30 * time.Second}
	request := func() sample {
		return measureRequest(client, server.URL, test.profile.Encoding, data)
	}
	for range 4 {
		request()
	}
	const requests = 24
	var samples [requests]sample
	var workers sync.WaitGroup
	jobs := make(chan int)
	for range concurrency {
		workers.Go(func() {
			for index := range jobs {
				samples[index] = request()
			}
		})
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	for index := range samples {
		jobs <- index
	}
	close(jobs)
	workers.Wait()
	elapsed := elapsedMS(start)
	runtime.ReadMemStats(&after)
	var latency, first [requests]float64
	for index, measured := range samples {
		latency[index] = measured.latencyMS
		first[index] = measured.firstByteMS
	}
	sort.Float64s(latency[:])
	sort.Float64s(first[:])
	return httpRow{
		Corpus:      corpus,
		Profile:     test.name,
		Concurrency: concurrency,
		Requests:    requests,
		Input:       int64(len(data)),
		Compressed:  samples[requests-1].wireBytes,
		Median:      latency[requests/2],
		P95:         latency[requests*95/100],
		FirstByte:   first[requests/2],
		Throughput:  float64(len(data)*requests) * 1000 / elapsed / (1 << 20),
		Allocated:   float64(after.TotalAlloc-before.TotalAlloc) / requests,
		Roundtrip:   true,
	}
}

func runHTTP(out string) {
	profiles := []namedProfile{
		{"identity", Profile{Encoding: "identity"}},
		{"gzip-1-fresh", Profile{Encoding: "gzip", Level: 1}},
		{"gzip-1-reuse", Profile{Encoding: "gzip", Level: 1, Reuse: true}},
		{"zstd-1-reuse", Profile{Encoding: "zstd", Level: 1, Reuse: true}},
		{"zstd-3-reuse", Profile{Encoding: "zstd", Level: 3, Reuse: true}},
		{"zstd-1-entropy-reuse", Profile{Encoding: "zstd", Level: 1, Reuse: true, Entropy: true}},
		{"zstd-3-entropy-reuse", Profile{Encoding: "zstd", Level: 3, Reuse: true, Entropy: true}},
		{"brotli-4-reuse", Profile{Encoding: "br", Level: 4, Reuse: true}},
	}
	var rows []httpRow
	for _, corpus := range []string{"control", "page-medium", "page-large"} {
		data := readFile(filepath.Join(out, "corpus", corpus+".bin"))
		for _, test := range profiles {
			for _, count := range []int{1, 4} {
				rows = append(rows, measureHTTP(data, test, count, corpus))
			}
		}
		fmt.Println("HTTP benchmark completed", corpus)
	}
	writeJSON(out, "http-results.json", httpReport{
		Go:      runtime.Version(),
		Results: rows,
		Method:  "Private loopback HTTP, warm keepalive, 24 requests per case, GOMAXPROCS=1; completion includes decompression and byte comparison. First response byte measures HTTP headers.",
	})
}
