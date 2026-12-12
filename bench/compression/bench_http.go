package main

import (
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"reflect"
	"sync"
)

type Transport = http.Transport

type RoundTripper = http.RoundTripper

type Server = httptest.Server

type Handler = http.Handler

type Pool = sync.Pool

type WaitGroup = sync.WaitGroup

type ClientTrace = httptrace.ClientTrace

type TraceCallback func()

type TimedTraceCallback func(Time, *float64)

type Responder struct {
	Data    []byte
	Profile Profile
	Pool    Pool
}

type Sample struct {
	Ms    float64
	First float64
	Wire  int64
}

type Work struct {
	Jobs      Channel
	Samples   []Sample
	Completed *WaitGroup
	Client    *Client
	Url       string
	Encoding  string
	Data      []byte
}

type CachedEncoder struct {
	Value *benchCodecsEncoder
	Ok    bool
}

type Received struct {
	Value Channel
	Ok    bool
}

type benchHttpRow struct {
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

type benchHttpReport struct {
	Go      string         `json:"go"`
	Method  string         `json:"method"`
	Results []benchHttpRow `json:"results"`
}

type WorkFunction func(Work)

func benchHttpServerURL(Server *Server) string {
	return Server.URL
}

func benchHttpSetAutomaticCompression(Transport *Transport, Disabled bool) {
	Transport.DisableCompression = Disabled
}

func benchHttpSetIdleLimit(Transport *Transport, Count int) {
	Transport.MaxIdleConns = Count
}

func benchHttpSetIdleHostLimit(Transport *Transport, Count int) {
	Transport.MaxIdleConnsPerHost = Count
}

func benchHttpSetHostLimit(Transport *Transport, Count int) {
	Transport.MaxConnsPerHost = Count
}

func benchHttpSetTransport(Client *Client, Transport RoundTripper) {
	Client.Transport = Transport
}

func benchHttpSetFirstByteCallback(Value *ClientTrace, Callback TraceCallback) {
	Value.GotFirstResponseByte = Callback
}

func benchHttpBindTrace(Callback TimedTraceCallback, Started Time, Elapsed *float64) TraceCallback {
	return func() {
		Callback(Started, Elapsed)
	}
}

func benchHttpAsEncoder(Value any) CachedEncoder {
	var result CachedEncoder
	result.Value, result.Ok = Value.(*benchCodecsEncoder)
	return result
}

func benchHttpReceive(Queue Channel) Received {
	var result Received
	result.Value, result.Ok = Queue.Recv()
	return result
}

func benchHttpSpawn(Callback WorkFunction, Work Work) {
	go Callback(Work)
}

func benchHttpRecordFirstByte(started Time, elapsed *float64) {
	value_0 := &(*(elapsed))
	(*value_0) = benchSupportElapsedMS(started)

}

func benchHttpFirstByte(request *Request, started Time, elapsed *float64) *Request {
	value := new(ClientTrace)
	benchHttpSetFirstByteCallback(value, benchHttpBindTrace(benchHttpRecordFirstByte, started, elapsed))
	return request.WithContext(httptrace.WithClientTrace(httpContext(request), value))
}

func benchHttpServe(handler *Responder, writer ResponseWriter, request *Request) {
	if handler.Profile.Encoding == "identity" {
		benchCodecsWrite(Writer(writer), handler.Data)
		return
	}
	httpSetHeader(httpResponseHeaders(writer),
		"Content-Encoding", handler.Profile.Encoding)
	output := Writer(writer)
	var encoder *benchCodecsEncoder
	if handler.Profile.Reuse {
		cached := benchHttpAsEncoder(handler.Pool.Get())
		if cached.Ok {
			encoder = cached.Value
			benchCodecsReset(encoder, output)
		}
	}
	if encoder == nil {
		encoder = new(benchCodecsEncoder)
		value_1 := &(*(encoder))
		(*value_1) = benchCodecsNew(handler.Profile, output)
	}
	benchCodecsEncode(encoder, handler.Data, true)
	if handler.Profile.Reuse {
		handler.Pool.Put(any(encoder))
	}
}

func (receiver *Responder) ServeHTTP(argument1 ResponseWriter, argument2 *Request) {
	benchHttpServe(receiver, argument1, argument2)
}

func benchHttpOne(work Work) Sample {
	start := timeNow()
	var first float64 = 0.0
	var empty Reader
	request := httpNewRequest(contextBackground(), "GET", work.Url, empty)
	benchSupportCheck(request.Error)
	httpSetHeader(httpHeaders(request.Value), "Accept-Encoding", work.Encoding)
	response := httpDo(work.Client, benchHttpFirstByte(request.Value, start, &first))
	benchSupportCheck(response.Error)
	body := httpResponseBody(response.Value)
	data := ioReadAll(Reader(body))
	close_error := ioClose(body)
	benchSupportCheck(data.Error)
	benchSupportCheck(close_error)
	if !benchSupportEqual(benchCodecsDecode(work.Encoding, data.Value), work.Data) {
		benchSupportFail("HTTP roundtrip mismatch")
	}
	var value_1 Sample
	value_1.Ms = benchSupportElapsedMS(start)
	value_1.First = first
	value_1.Wire = int64(len(data.Value))
	return value_1
}

func benchHttpWorker(work Work) {
	defer work.Completed.Done()
	received := benchHttpReceive(work.Jobs)
	for received.Ok {
		value_1 := &(work.Samples[received.Value.Int()])
		(*value_1) = benchHttpOne(work)
		received = benchHttpReceive(work.Jobs)
	}
}

func benchHttpRunCase(data []byte, name string, profile Profile, concurrency int, corpus string) benchHttpRow {
	responder := Responder{Data: data, Profile: profile}
	server := httptest.NewServer(Handler(&responder))
	defer server.Close()
	var transport Transport
	benchHttpSetAutomaticCompression(&transport, true)
	benchHttpSetIdleLimit(&transport, int(concurrency))
	benchHttpSetIdleHostLimit(&transport, int(concurrency))
	benchHttpSetHostLimit(&transport, int(concurrency))
	defer transport.CloseIdleConnections()
	client := httpNewClient(Duration(30000000000))
	benchHttpSetTransport(client, RoundTripper(&transport))
	var samples [24]Sample
	var workers WaitGroup
	var first_job int64 = 0
	jobs := channelNew(any(first_job), 0)
	var value_0 Work
	value_0.Jobs = jobs
	value_0.Samples = samples[:24:24]
	value_0.Completed = &workers
	value_0.Client = client
	value_0.Url = benchHttpServerURL(server)
	value_0.Encoding = profile.Encoding
	value_0.Data = data
	work := value_0
	for index := int64(0); index <= 3; index++ {
		benchHttpOne(work)
	}
	workers.Add(int(concurrency))
	{
		range_first_20 := 0
		range_last_20 := concurrency - 1
		index := range_first_20
		for index <= range_last_20 {
			benchHttpSpawn(benchHttpWorker, work)
			if index == range_last_20 {
				break
			}
			index++
		}
	}
	var before MemStats
	var after MemStats
	benchSupportGC()
	benchSupportReadMemStats(&before)
	start := timeNow()
	{
		var range_first_28 int64 = 0
		var range_last_28 int64 = 23
		index := range_first_28
		for index <= range_last_28 {
			jobs.Send(reflect.ValueOf(any(index)))
			if index == range_last_28 {
				break
			}
			index++
		}
	}
	channelClose(jobs)
	workers.Wait()
	elapsed := benchSupportElapsedMS(start)
	benchSupportReadMemStats(&after)
	var latency [24]float64
	var first [24]float64
	for index := int64(0); index <= 23; index++ {
		latency[index] = (samples[index]).Ms
		first[index] = (samples[index]).First
	}
	benchSupportSortTimes(latency[:24:24])
	benchSupportSortTimes(first[:24:24])
	var value_4 benchHttpRow
	value_4.Corpus = corpus
	value_4.Profile = name
	value_4.Concurrency = concurrency
	value_4.Requests = 24
	value_4.Input = int64(len(data))
	value_4.Compressed = (samples[23]).Wire
	value_4.Median = latency[12]
	value_4.P95 = latency[22]
	value_4.FirstByte = first[12]
	value_4.Throughput = ((float64((int64(len(data)) * 24)) * 1000.0) / elapsed) / 1048576.0
	value_4.Allocated = float64(benchSupportAllocated(&after)-benchSupportAllocated(&before)) / 24.0
	value_4.Roundtrip = true
	return value_4
}

func benchHttpRun(out string) {
	names := [8]string{"identity", "gzip-1-fresh", "gzip-1-reuse", "zstd-1-reuse", "zstd-3-reuse", "zstd-1-entropy-reuse", "zstd-3-entropy-reuse", "brotli-4-reuse"}
	profiles := [8]Profile{Profile{Encoding: "identity"}, Profile{Encoding: "gzip", Level: 1}, Profile{Encoding: "gzip", Level: 1, Reuse: true}, Profile{Encoding: "zstd", Level: 1, Reuse: true}, Profile{Encoding: "zstd", Level: 3, Reuse: true}, Profile{Encoding: "zstd", Level: 1, Reuse: true, Entropy: true}, Profile{Encoding: "zstd", Level: 3, Reuse: true, Entropy: true}, Profile{Encoding: "br", Level: 4, Reuse: true}}
	corpora := [3]string{"control", "page-medium", "page-large"}
	files := [3]string{"control.bin", "page-medium.bin", "page-large.bin"}
	counts := BenchHttpTable0
	var rows []benchHttpRow
	for corpus := int64(0); corpus <= 2; corpus++ {
		it_index := corpus
		_ = it_index
		data := benchSupportRead(benchSupportJoin(benchSupportJoin(out, "corpus"), files[corpus]))
		for index := int64(0); index <= 7; index++ {
			it_index := index
			_ = it_index
			for _, count := range counts {
				rows = append(rows, benchHttpRunCase(data, names[index], profiles[index], count, corpora[corpus]))
			}
		}
		benchSupportPrintProgress("HTTP benchmark completed", corpora[corpus])
	}
	var value_4 benchHttpReport
	value_4.Go = benchSupportVersion()
	value_4.Results = rows
	value_4.Method = "Private loopback HTTP, warm keepalive, 24 requests per case, GOMAXPROCS=1; completion includes decompression and byte comparison. First response byte measures HTTP headers."
	report := value_4
	benchSupportWriteJSON(out, "http-results.json", any(report))
}

var BenchHttpTable0 = [2]int{1, 4}
