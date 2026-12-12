package main

type benchMemoryRow struct {
	Profile   string `json:"profile"`
	Writers   int    `json:"retained_writers"`
	Heap      int64  `json:"retained_heap_bytes"`
	Allocated uint64 `json:"allocated_bytes"`
}

type benchMemoryReport struct {
	Go      string           `json:"go"`
	Method  string           `json:"method"`
	Results []benchMemoryRow `json:"results"`
}

func benchMemoryMeasure(data []byte, name string, profile Profile, count int) benchMemoryRow {
	benchSupportGC()
	var before MemStats
	var after MemStats
	benchSupportReadMemStats(&before)
	writers := make([]benchCodecsEncoder, 0, int(count))
	{
		range_first_5 := 0
		range_last_5 := count - 1
		index := range_first_5
		for index <= range_last_5 {
			writer := benchCodecsNew(profile, benchSupportDiscard())
			benchCodecsEncode(&writer, data, true)
			writers = append(writers, writer)
			if index == range_last_5 {
				break
			}
			index++
		}
	}
	benchSupportGC()
	benchSupportReadMemStats(&after)
	benchSupportKeepAlive(any(writers))
	benchSupportKeepAlive(any(data))
	var value_0 benchMemoryRow
	value_0.Profile = name
	value_0.Writers = count
	var value_1 uint64 = benchSupportHeap(&after)
	var value_2 uint64 = benchSupportHeap(&before)
	value_0.Heap = int64(value_1) - int64(value_2)
	value_0.Allocated = benchSupportAllocated(&after) - benchSupportAllocated(&before)
	return value_0
}

func benchMemoryRun(output string) {
	data := benchSupportRead(benchSupportJoin(benchSupportJoin(output, "corpus"), "page-large.bin"))
	names := [4]string{"gzip-1", "zstd-1-entropy", "zstd-3-entropy", "brotli-4"}
	profiles := [4]Profile{Profile{Encoding: "gzip", Level: 1}, Profile{Encoding: "zstd", Level: 1, Entropy: true}, Profile{Encoding: "zstd", Level: 3, Entropy: true}, Profile{Encoding: "br", Level: 4}}
	counts := BenchMemoryTable0
	var rows []benchMemoryRow
	for index := int64(0); index <= 3; index++ {
		it_index := index
		_ = it_index
		for _, count := range counts {
			rows = append(rows, benchMemoryMeasure(data, names[index], profiles[index], count))
		}
	}
	var value_2 benchMemoryReport
	value_2.Go = benchSupportVersion()
	value_2.Results = rows
	value_2.Method = "Retained Go heap increase after GC for closed reusable writers, private 1 MiB zstd window, output io.Discard; payload already resident; excludes decoder, HTTP buffers, database and full process RSS."
	report := value_2
	benchSupportWriteJSON(output, "memory-results.json", any(report))
}

var BenchMemoryTable0 = [2]int{1, 4}
