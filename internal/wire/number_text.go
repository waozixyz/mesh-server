package wire

func FormatInteger(value int64, output []byte) string {
	end := int64(len(output)) - 1
	output[end] = 0
	negative := value < 0
	var remaining int64
	if negative {
		remaining = value
	} else {
		remaining = 0 - value
	}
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
	return untilNul(output[end:int64(len(output)):int64(len(output))])
}
