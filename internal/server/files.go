package server

import "os"

type FileReadResult struct {
	Value []byte
	Error error
}

func fileReadFile(path string) FileReadResult {
	var result FileReadResult
	result.Value, result.Error = os.ReadFile(path)
	return result
}
