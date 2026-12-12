package main

type ResultOfInt64Int64 struct {
	Value0 int64
	Value1 int64
}

func numberTextFormatInteger(value int64, output []byte) string {
	end := int64(len(output)) - 1
	output[end] = 0
	negative := value < 0
	var value_1 int64
	if negative {
		value_1 = value
	} else {
		value_1 = 0 - value
	}
	remaining := value_1
	if remaining == 0 {
		end--
		output[end] = 48
	}
	for remaining < 0 {
		end--
		output[end] = uint8((48 - int32((remaining % 10))))
		remaining = remaining / 10
	}
	if negative {
		end--
		output[end] = 45
	}
	return textBufferTextUntilNul(output[end:int64(len(output)):int64(len(output))])
}
