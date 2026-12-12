package main

import "encoding/json"

type JsonEncoder = json.Encoder

type JsonDecoder = json.Decoder

type JSONResult struct {
	Value []byte
	Error Error
}

func jsonMarshalRaw(Value any) JSONResult {
	var result JSONResult
	result.Value, result.Error = json.Marshal(Value)
	return result
}

func jsonMarshal(value any) JSONResult {
	return jsonMarshalRaw(value)
}

func jsonUnmarshal(data []byte, value any) Error {
	return json.Unmarshal(data, value)
}

func jsonValid(data []byte) bool {
	return json.Valid(data)
}

func jsonNewEncoder(writer Writer) *JsonEncoder {
	return json.NewEncoder(writer)
}

func jsonEncode(encoder *JsonEncoder, value any) Error {
	return encoder.Encode(value)
}

func jsonNewDecoder(reader Reader) *JsonDecoder {
	return json.NewDecoder(reader)
}

func jsonDecode(decoder *JsonDecoder, value any) Error {
	return decoder.Decode(value)
}
