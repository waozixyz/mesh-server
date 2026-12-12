package main

type WarningCounts struct {
	LegacyClients  int64
	QueuedPayloads int64
	PayloadBytes   int64
	FullSnapshots  int64
}

func inspectTextAppendID(output *byteBuffer, value string, full bool) {
	if full || len(value) <= 16 {
		_ = output.appendText(value)
		return
	}
	_ = output.appendText(value[:12])
	_ = output.appendText("...")
	_ = output.appendText(value[(int64(len(value)) - 8):])

}

func inspectTextLowerHex(value string) byteBuffer {
	var result byteBuffer
	for it_index := int64(0); it_index < int64(len(value)); it_index++ {
		octet := value[it_index]
		_ = result.appendOne(textLowerASCII(octet))
	}
	return result

}

func inspectTextUserListLine(id string, hexKey string, created string, seen string, full bool) byteBuffer {
	key := inspectTextLowerHex(hexKey)
	var output byteBuffer
	inspectTextAppendID(&output, id, full)
	_ = output.appendText("  key=")
	inspectTextAppendID(&output, string(key.Data[0:key.Count]), full)
	formatAppendOverload1(&output, "  created=")
	formatAppendOverload1(&output, created)
	formatAppendOverload1(&output, "  last_seen=")
	formatAppendOverload1(&output, seen)
	formatAppendOverload1(&output, "\n")
	return output

}

func inspectTextClientLine(id string, protocol int64, login string, sync string, seen int64, clock int64) byteBuffer {
	value_0 := ""
	if protocol > 0 && protocol < 5 {
		value_0 = "legacy"
	} else {
		value_0 = "current"
	}
	status := value_0
	var output byteBuffer
	formatAppendOverload1(&output, id)
	formatAppendOverload1(&output, " protocol=")
	formatAppendOverload2(&output, protocol)
	formatAppendOverload1(&output, " status=")
	formatAppendOverload1(&output, status)
	formatAppendOverload1(&output, " last_login=")
	formatAppendOverload1(&output, inspectTextDashIfEmpty(login))
	formatAppendOverload1(&output, " last_sync=")
	formatAppendOverload1(&output, inspectTextDashIfEmpty(sync))
	formatAppendOverload1(&output, " seen=")
	formatAppendOverload2(&output, seen)
	formatAppendOverload1(&output, " clock=")
	formatAppendOverload2(&output, clock)
	formatAppendOverload1(&output, "\n")
	return output

}

func inspectTextAuditLine(id string, protocol int64, version int64, remoteOps int64, fullSnapshot bool, reason string, encrypted bool, bytes int64, created string) byteBuffer {
	var output byteBuffer
	formatAppendOverload1(&output, id)
	formatAppendOverload1(&output, " protocol=")
	formatAppendOverload2(&output, protocol)
	formatAppendOverload1(&output, " version=")
	formatAppendOverload2(&output, version)
	formatAppendOverload1(&output, " remote_ops=")
	formatAppendOverload2(&output, remoteOps)
	formatAppendOverload1(&output, " full_snapshot=")
	formatAppendOverload5(&output, fullSnapshot)
	formatAppendOverload1(&output, " reason=")
	formatAppendOverload1(&output, inspectTextDashIfEmpty(reason))
	formatAppendOverload1(&output, " encrypted_payload=")
	formatAppendOverload5(&output, encrypted)
	formatAppendOverload1(&output, " bytes=")
	formatAppendOverload2(&output, bytes)
	formatAppendOverload1(&output, " at=")
	formatAppendOverload1(&output, created)
	formatAppendOverload1(&output, "\n")
	return output

}

func inspectTextHabitLine(id string, quotedName string, mode int64, activity int64, deleted int64, updated string) byteBuffer {
	var output byteBuffer
	formatAppendOverload1(&output, id)
	formatAppendOverload1(&output, "  ")
	formatAppendOverload1(&output, quotedName)
	formatAppendOverload1(&output, "  sync=")
	formatAppendOverload2(&output, mode)
	formatAppendOverload1(&output, "/")
	formatAppendOverload2(&output, activity)
	formatAppendOverload1(&output, "  deleted=")
	formatAppendOverload2(&output, deleted)
	formatAppendOverload1(&output, "  updated=")
	formatAppendOverload1(&output, updated)
	formatAppendOverload1(&output, "\n")
	return output

}

func inspectTextSessionLine(id string, started string, date int64, topic string, activity int64, deleted int64, updated string) byteBuffer {
	var output byteBuffer
	formatAppendOverload1(&output, id)
	formatAppendOverload1(&output, "  started=")
	formatAppendOverload1(&output, started)
	formatAppendOverload1(&output, "  local_date=")
	formatAppendOverload2(&output, date)
	formatAppendOverload1(&output, "  topic=")
	formatAppendOverload1(&output, topic)
	formatAppendOverload1(&output, "  activity=")
	formatAppendOverload2(&output, activity)
	formatAppendOverload1(&output, "  deleted=")
	formatAppendOverload2(&output, deleted)
	formatAppendOverload1(&output, "  updated=")
	formatAppendOverload1(&output, updated)
	formatAppendOverload1(&output, "\n")
	return output

}

func inspectTextDashIfEmpty(value string) string {
	value_0 := ""
	if value == "" {
		value_0 = "-"
	} else {
		value_0 = value
	}
	return value_0
}

func inspectTextCountLine(table string, doctor bool, count int64) byteBuffer {
	var output byteBuffer
	_ = output.appendText(table)
	padding := "                            "
	var value_2 int64
	if doctor {
		value_2 = int64(len(padding))
	} else {
		value_2 = 24
	}
	width := value_2
	if int64(len(table)) < width {
		_ = output.appendText(padding[:(width - int64(len(table)))])
	}
	formatAppendOverload1(&output, " ")
	formatAppendOverload2(&output, count)
	formatAppendOverload1(&output, "\n")
	return output

}

func inspectTextAppendWarnings(output *byteBuffer, counts WarningCounts) [5]int64 {
	var ends [5]int64
	_ = output.appendText("\nWarnings\n")
	ends[0] = output.Count
	if counts.LegacyClients > 0 {
		formatAppendOverload1(output, "- ")
		formatAppendOverload2(output, counts.LegacyClients)
		formatAppendOverload1(output, " legacy clients below protocol 5 seen recently\n")
	}
	ends[1] = output.Count
	if counts.QueuedPayloads > 1000 {
		formatAppendOverload1(output, "- ")
		formatAppendOverload2(output, counts.QueuedPayloads)
		formatAppendOverload1(output, " encrypted payloads queued; consider pagination/retention tuning\n")
	}
	ends[2] = output.Count
	if counts.PayloadBytes > 67108864 {
		formatAppendOverload1(output, "- ")
		formatAppendOverload2(output, counts.PayloadBytes)
		formatAppendOverload1(output, " encrypted payload bytes stored; check account quota/retention\n")
	}
	ends[3] = output.Count
	if counts.FullSnapshots >= 3 {
		formatAppendOverload1(output, "- ")
		formatAppendOverload2(output, counts.FullSnapshots)
		formatAppendOverload1(output, " recent syncs required full snapshots\n")
	}
	if output.Count == ends[0] {
		_ = output.appendText("- none\n")
	}
	ends[4] = output.Count
	return ends
}
