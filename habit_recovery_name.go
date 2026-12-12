package main

func habitRecoveryNameKnownName(id string) string {
	if id == "sun-salutation" {
		return "Sun Salutation"
	}
	if id == "whm" {
		return "Wim Hof"
	}
	if id == "meditation" {
		return "Meditation"
	}
	if id == "yoga" {
		return "Yoga"
	}
	return ""
}

func habitRecoveryNameSeparatorWidth(id string, at int64) int64 {
	if id[at] == 45 {
		return 1
	}
	return wireTextWhitespaceWidth(id, at)
}

func habitRecoveryNameDisplayName(id string) byteBuffer {
	var output byteBuffer
	known := habitRecoveryNameKnownName(id)
	if known != "" {
		if !output.appendText(known) {
			var value_2 byteBuffer
			return value_2
		}
		return output
	}
	var at int64 = 0
	for at < int64(len(id)) {
		width := habitRecoveryNameSeparatorWidth(id, at)
		if width != 0 {
			at += width
			continue
		}
		if output.Count != 0 && !output.appendText(" ") {
			var value_7 byteBuffer
			return value_7
		}
		first := id[at]
		at++
		if first >= 128 {
			if !output.appendText("�") {
				var value_9 byteBuffer
				return value_9
			}
		} else {
			if first >= 97 && first <= 122 {
				first -= 32
			}
			if !output.appendOne(first) {
				var value_14 byteBuffer
				return value_14
			}
		}
		start := at
		for at < int64(len(id)) && habitRecoveryNameSeparatorWidth(id, at) == 0 {
			at++
		}
		if !output.appendText(id[start:at]) {
			var value_18 byteBuffer
			return value_18
		}
	}
	if output.Count == 0 && !output.appendText("Habit") {
		var value_21 byteBuffer
		return value_21
	}
	return output

}
