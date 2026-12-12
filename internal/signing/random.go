package signing

import "crypto/rand"

type RandomReadResult struct {
	Count int
	Error error
}

func RandomFill(output []byte) RandomReadResult {
	var result RandomReadResult
	result.Count, result.Error = rand.Read(output)
	return result
}
