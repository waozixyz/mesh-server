package wire

import "encoding/json"

type JSONResult struct {
	Value []byte
	Error error
}

func MarshalJSON(value any) JSONResult {
	var result JSONResult
	result.Value, result.Error = json.Marshal(value)
	return result
}
