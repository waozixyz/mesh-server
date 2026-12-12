package main

import "fmt"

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

type benchCorpusRow struct {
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

type benchCorpusReport struct {
	Go           string           `json:"go"`
	ZstdModule   string           `json:"zstd_module"`
	BrotliModule string           `json:"brotli_module"`
	ZstdWindow   int              `json:"zstd_window_bytes"`
	Results      []benchCorpusRow `json:"results"`
}

type Case struct {
	Profile Profile
	Input   []byte
	Encoded []byte
	Output  Buffer
	Encoder benchCodecsEncoder
}

type Operation func(*Case) []byte

func benchCorpusEncode(run *Case) []byte {
	benchSupportResetBuffer(&run.Output)
	output := Writer(&run.Output)
	if run.Profile.Reuse && benchCodecsReady(&run.Encoder) {
		benchCodecsReset(&run.Encoder, output)
	} else {
		run.Encoder = benchCodecsNew(run.Profile, output)
	}
	benchCodecsEncode(&run.Encoder, run.Input, run.Profile.Encoding != "gzip")
	return benchSupportBufferBytes(&run.Output)
}

func benchCorpusDecode(run *Case) []byte {
	return benchCodecsDecode(run.Profile.Encoding, run.Encoded)
}

func benchCorpusMeasure(run *Case, operation Operation) Timing {
	operation(run)
	benchSupportGC()
	samples := benchSupportNewTimes(0, 2000)
	var before MemStats
	var after MemStats
	benchSupportReadMemStats(&before)
	start := timeNow()
	for {
		if !(len(samples) < 9 || len(samples) < 2000 && benchSupportNanos(benchSupportElapsed(start)) < 45000000) {
			break
		}
		at := timeNow()
		result := operation(run)
		samples = benchSupportAppendTime(samples, benchSupportElapsedMS(at))
		benchSupportKeepAlive(any(result))
	}
	benchSupportReadMemStats(&after)
	benchSupportSortTimes(samples)
	count := int64(len(samples))
	p95 := int64(floatToInt((float64(count) * 0.95), 64, true))
	var value_5 Timing
	value_5.Median = samples[(count / 2)]
	value_5.P95 = samples[p95]
	value_5.Samples = count
	value_5.Allocated = float64(benchSupportAllocated(&after)-benchSupportAllocated(&before)) / float64(count)
	value_5.Allocations = float64(benchSupportAllocations(&after)-benchSupportAllocations(&before)) / float64(count)
	return value_5
}

func benchCorpusRunCase(out string, item Corpus, data []byte, name string, profile Profile) benchCorpusRow {
	run := Case{Profile: profile, Input: data}
	run.Encoded = benchSupportClone(benchCorpusEncode(&run))
	if !benchSupportEqual(benchCorpusDecode(&run), data) {
		benchSupportFail("codec roundtrip mismatch")
	}
	value_3 := ""
	if profile.Reuse {
		value_3 = "reuse"
	} else {
		value_3 = "fresh"
	}
	mode := value_3
	if profile.Encoding != "gzip" {
		dir := benchSupportJoin(benchSupportJoin(out, "cross-decode"), item.Name)
		benchSupportCheck(benchSupportMkdirAll(dir, FileMode(493)))
		file := benchSupportJoin(dir, fmt.Sprintf("%s-%d-%s.bin", name, int(profile.Level), mode))
		benchSupportCheck(benchSupportWriteBytes(file, run.Encoded, FileMode(420)))
	}
	var value_4 benchCorpusRow
	value_4.Corpus = item.Name
	value_4.Kind = item.Kind
	value_4.Codec = fmt.Sprintf("%s-%s", name, mode)
	value_4.Level = profile.Level
	value_4.Input = int64(len(data))
	value_4.Compressed = int64(len(run.Encoded))
	value_4.Encode = benchCorpusMeasure(&run, benchCorpusEncode)
	value_4.Decode = benchCorpusMeasure(&run, benchCorpusDecode)
	value_4.Roundtrip = true
	return value_4
}

func benchCorpusRun(out string) {
	var corpora []Corpus
	benchSupportCheck(jsonUnmarshal(benchSupportRead(benchSupportJoin(out, "corpus.json")), any(&corpora)))
	var rows []benchCorpusRow
	gzip_levels := BenchCorpusTable0
	zstd_levels := BenchCorpusTable1
	brotli_levels := BenchCorpusTable2
	choices := BenchCorpusTable3
	{
		loop_view_7 := corpora[:len(corpora):len(corpora)]
		loop_count_7 := int64(len(loop_view_7))
		var loop_cursor_7 int64 = 0
		for loop_cursor_7 < loop_count_7 {
			loop_index_7 := loop_cursor_7
			item := loop_view_7[loop_index_7]
			it_index := loop_index_7
			_ = it_index
			data := benchSupportRead(item.Path)
			{
				loop_view_9 := gzip_levels[:4:4]
				loop_count_9 := int64(len(loop_view_9))
				var loop_cursor_9 int64 = 0
				for loop_cursor_9 < loop_count_9 {
					loop_index_9 := loop_cursor_9
					level := loop_view_9[loop_index_9]
					it_index := loop_index_9
					_ = it_index
					for it_index := int64(0); it_index < 2; it_index++ {
						reuse := choices[it_index]
						profile := Profile{Encoding: "gzip", Level: level, Reuse: reuse}
						rows = append(rows, benchCorpusRunCase(out, item, data, "gzip-go", profile))
					}
					loop_cursor_9++
				}
			}
			{
				loop_view_15 := zstd_levels[:4:4]
				loop_count_15 := int64(len(loop_view_15))
				var loop_cursor_15 int64 = 0
				for loop_cursor_15 < loop_count_15 {
					loop_index_15 := loop_cursor_15
					level := loop_view_15[loop_index_15]
					it_index := loop_index_15
					_ = it_index
					{
						loop_view_16 := choices[:2:2]
						loop_count_16 := int64(len(loop_view_16))
						var loop_cursor_16 int64 = 0
						for loop_cursor_16 < loop_count_16 {
							loop_index_16 := loop_cursor_16
							entropy := loop_view_16[loop_index_16]
							it_index := loop_index_16
							_ = it_index
							value_1 := ""
							if entropy {
								value_1 = "zstd-go-entropy"
							} else {
								value_1 = "zstd-go"
							}
							name := value_1
							for it_index := int64(0); it_index < 2; it_index++ {
								reuse := choices[it_index]
								profile := Profile{Encoding: "zstd", Level: level, Reuse: reuse, Entropy: entropy}
								rows = append(rows, benchCorpusRunCase(out, item, data, name, profile))
							}
							loop_cursor_16++
						}
					}
					loop_cursor_15++
				}
			}
			{
				loop_view_24 := brotli_levels[:3:3]
				loop_count_24 := int64(len(loop_view_24))
				var loop_cursor_24 int64 = 0
				for loop_cursor_24 < loop_count_24 {
					loop_index_24 := loop_cursor_24
					level := loop_view_24[loop_index_24]
					it_index := loop_index_24
					_ = it_index
					for it_index := int64(0); it_index < 2; it_index++ {
						reuse := choices[it_index]
						profile := Profile{Encoding: "br", Level: level, Reuse: reuse}
						rows = append(rows, benchCorpusRunCase(out, item, data, "brotli-go", profile))
					}
					loop_cursor_24++
				}
			}
			benchSupportPrintProgress("Codec benchmark completed", item.Name)
			loop_cursor_7++
		}
	}
	var value_2 benchCorpusReport
	value_2.Go = benchSupportVersion()
	value_2.ZstdModule = "github.com/klauspost/compress@v1.20.3"
	value_2.BrotliModule = "github.com/andybalholm/brotli@v1.2.4"
	value_2.ZstdWindow = 1048576
	value_2.Results = rows
	report := value_2
	benchSupportWriteJSON(out, "go-results.json", any(report))
}

var BenchCorpusTable0 = [4]int{1, 3, 6, 9}

var BenchCorpusTable1 = [4]int{1, 3, 7, 11}

var BenchCorpusTable2 = [3]int{1, 4, 6}

var BenchCorpusTable3 = [2]bool{false, true}

// floatToInt converts x to a w-bit integer, panicking when it does not fit.
func floatToInt(x float64, w uint, signed bool) uint64 {
	bits := w
	if signed {
		bits--
	}
	bound := float64(uint64(1)<<(bits-1)) * 2
	lower := float64(0)
	if signed {
		lower = -bound
	}
	if !(x >= lower && x < bound) {
		panic("float conversion out of range")
	}
	if signed {
		return uint64(int64(x))
	}
	return uint64(x)
}
