package wire

func AppendText(builder *Buffer, text string) {
	_ = builder.AppendText(text)

}

func AppendInt(builder *Buffer, value int64) {
	var digits [24]uint8
	_ = builder.AppendText(FormatInteger(value, digits[:24:24]))

}

func AppendBool(builder *Buffer, value bool) {
	if value {
		_ = builder.AppendText("true")
	} else {
		_ = builder.AppendText("false")
	}
}
