package main

import "crypto/rand"

type stdRandomGoReadResult struct {
	Count int
	Error Error
}

func randomReadRaw(Output []byte) stdRandomGoReadResult {
	var result stdRandomGoReadResult
	result.Count, result.Error = rand.Read(Output)
	return result
}

func randomFill(output []byte) stdRandomGoReadResult {
	return randomReadRaw(output)
}
