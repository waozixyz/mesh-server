package main

func textBytesNil(Value []byte) bool {
	return Value == nil
}

func textIsNil(value []byte) bool {
	return textBytesNil(value)
}

func textFromBytes(value []byte) string {
	return string(value)
}
