package main

func main() {
	args := benchSupportArgs()
	if len(args) != 3 {
		benchSupportFail("usage: compression-bench codecs|http|memory OUTPUT")
		return
	}
	benchSupportLimitWorkers(1)
	if args[1] == "codecs" {
		benchCorpusRun(args[2])
	} else if args[1] == "http" {
		benchHttpRun(args[2])
	} else if args[1] == "memory" {
		benchMemoryRun(args[2])
	} else {
		benchSupportFail("usage: compression-bench codecs|http|memory OUTPUT")
	}
}
