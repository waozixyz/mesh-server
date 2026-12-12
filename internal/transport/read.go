package transport

import "io"

type ReadAllResult struct {
	Value []byte
	Error error
}

func ReadAll(reader io.Reader) ReadAllResult {
	var result ReadAllResult
	result.Value, result.Error = io.ReadAll(reader)
	return result
}
