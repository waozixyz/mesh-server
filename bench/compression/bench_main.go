// Command compression-bench measures codec, loopback HTTP and retained memory costs.
package main

import (
	"os"
	"runtime"
)

const usage = "usage: compression-bench codecs|http|memory OUTPUT"

func main() {
	if len(os.Args) != 3 {
		panic(usage)
	}
	runtime.GOMAXPROCS(1)
	out := os.Args[2]
	switch os.Args[1] {
	case "codecs":
		runCodecs(out)
	case "http":
		runHTTP(out)
	case "memory":
		runMemory(out)
	default:
		panic(usage)
	}
}
