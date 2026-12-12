package records

import "mesh/internal/wire"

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
	return wire.WhitespaceWidth(id, at)
}

func HabitRecoveryNameDisplayName(id string) wire.Buffer {
	var output wire.Buffer
	known := habitRecoveryNameKnownName(id)
	if known != "" {
		if !output.AppendText(known) {
			return wire.Buffer{}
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
		if output.Count != 0 && !output.AppendText(" ") {
			return wire.Buffer{}
		}
		first := id[at]
		at++
		if first >= 128 {
			if !output.AppendText("�") {
				return wire.Buffer{}
			}
		} else {
			if first >= 97 && first <= 122 {
				first -= 32
			}
			if !output.AppendOne(first) {
				return wire.Buffer{}
			}
		}
		start := at
		for at < int64(len(id)) && habitRecoveryNameSeparatorWidth(id, at) == 0 {
			at++
		}
		if !output.AppendText(id[start:at]) {
			return wire.Buffer{}
		}
	}
	if output.Count == 0 && !output.AppendText("Habit") {
		return wire.Buffer{}
	}
	return output
}
