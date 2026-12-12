package main

func formatAppendOverload1(builder *byteBuffer, text string) {
	_ = builder.appendText(text)

}

func formatAppendOverload2(builder *byteBuffer, value int64) {
	var digits [24]uint8
	_ = builder.appendText(numberTextFormatInteger(value, digits[:24:24]))

}

func formatAppendOverload5(builder *byteBuffer, value bool) {
	if value {
		_ = builder.appendText("true")
	} else {
		_ = builder.appendText("false")
	}
}
