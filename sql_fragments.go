package main

type Replacement struct {
	Marker string
	Value  string
}

func sqlFragmentsAppend(output *byteBuffer, template string, replacements []Replacement) bool {
	var start int64 = 0
	var cursor int64 = 0
	for cursor < int64(len(template)) {
		matched := false
		for _, replacement := range replacements {
			count := int64(len(replacement.Marker))
			if count > 0 && count <= int64(len(template))-cursor && template[cursor:(cursor+count)] == replacement.Marker {
				if !output.appendText(template[start:cursor]) || !output.appendText(replacement.Value) {
					return false
				}
				cursor += count
				start = cursor
				matched = true
				break
			}
		}
		if !matched {
			cursor++
		}
	}
	return output.appendText(template[start:])

}

func sqlFragmentsReplace(template string, marker string, value string) byteBuffer {
	var output byteBuffer
	replacements := [1]Replacement{Replacement{Marker: marker, Value: value}}
	if !sqlFragmentsAppend(&output, template, replacements[:1:1]) {
		var value_3 byteBuffer
		return value_3
	}
	return output

}
