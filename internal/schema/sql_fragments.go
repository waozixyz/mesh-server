package schema

import "mesh/internal/wire"

type Replacement struct {
	Marker string
	Value  string
}

func sqlFragmentsAppend(output *wire.Buffer, template string, replacements []Replacement) bool {
	var start int64 = 0
	var cursor int64 = 0
	for cursor < int64(len(template)) {
		matched := false
		for _, replacement := range replacements {
			count := int64(len(replacement.Marker))
			if count > 0 && count <= int64(len(template))-cursor && template[cursor:(cursor+count)] == replacement.Marker {
				if !output.AppendText(template[start:cursor]) || !output.AppendText(replacement.Value) {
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
	return output.AppendText(template[start:])
}

func sqlFragmentsReplace(template string, marker string, value string) wire.Buffer {
	var output wire.Buffer
	replacements := [1]Replacement{Replacement{Marker: marker, Value: value}}
	if !sqlFragmentsAppend(&output, template, replacements[:1:1]) {
		return wire.Buffer{}
	}
	return output
}
