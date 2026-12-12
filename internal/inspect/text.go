package inspect

import "mesh/internal/wire"

type WarningCounts struct {
	LegacyClients  int64
	QueuedPayloads int64
	PayloadBytes   int64
	FullSnapshots  int64
}

func AppendID(output *wire.Buffer, value string, full bool) {
	if full || len(value) <= 16 {
		_ = output.AppendText(value)
		return
	}
	_ = output.AppendText(value[:12])
	_ = output.AppendText("...")
	_ = output.AppendText(value[(int64(len(value)) - 8):])

}

func lowerHex(value string) wire.Buffer {
	var result wire.Buffer
	for index := int64(0); index < int64(len(value)); index++ {
		octet := value[index]
		_ = result.AppendOne(wire.TextLowerASCII(octet))
	}
	return result
}

func UserListLine(id string, hexKey string, created string, seen string, full bool) wire.Buffer {
	key := lowerHex(hexKey)
	var output wire.Buffer
	AppendID(&output, id, full)
	_ = output.AppendText("  key=")
	AppendID(&output, string(key.Data[0:key.Count]), full)
	wire.AppendText(&output, "  created=")
	wire.AppendText(&output, created)
	wire.AppendText(&output, "  last_seen=")
	wire.AppendText(&output, seen)
	wire.AppendText(&output, "\n")
	return output
}

func ClientLine(id string, protocol int64, login string, sync string, seen int64, clock int64) wire.Buffer {
	status := ""
	if protocol > 0 && protocol < 5 {
		status = "legacy"
	} else {
		status = "current"
	}
	var output wire.Buffer
	wire.AppendText(&output, id)
	wire.AppendText(&output, " protocol=")
	wire.AppendInt(&output, protocol)
	wire.AppendText(&output, " status=")
	wire.AppendText(&output, status)
	wire.AppendText(&output, " last_login=")
	wire.AppendText(&output, dashIfEmpty(login))
	wire.AppendText(&output, " last_sync=")
	wire.AppendText(&output, dashIfEmpty(sync))
	wire.AppendText(&output, " seen=")
	wire.AppendInt(&output, seen)
	wire.AppendText(&output, " clock=")
	wire.AppendInt(&output, clock)
	wire.AppendText(&output, "\n")
	return output
}

func AuditLine(id string, protocol int64, version int64, remoteOps int64, fullSnapshot bool, reason string, encrypted bool, bytes int64, created string) wire.Buffer {
	var output wire.Buffer
	wire.AppendText(&output, id)
	wire.AppendText(&output, " protocol=")
	wire.AppendInt(&output, protocol)
	wire.AppendText(&output, " version=")
	wire.AppendInt(&output, version)
	wire.AppendText(&output, " remote_ops=")
	wire.AppendInt(&output, remoteOps)
	wire.AppendText(&output, " full_snapshot=")
	wire.AppendBool(&output, fullSnapshot)
	wire.AppendText(&output, " reason=")
	wire.AppendText(&output, dashIfEmpty(reason))
	wire.AppendText(&output, " encrypted_payload=")
	wire.AppendBool(&output, encrypted)
	wire.AppendText(&output, " bytes=")
	wire.AppendInt(&output, bytes)
	wire.AppendText(&output, " at=")
	wire.AppendText(&output, created)
	wire.AppendText(&output, "\n")
	return output
}

func HabitLine(id string, quotedName string, mode int64, activity int64, deleted int64, updated string) wire.Buffer {
	var output wire.Buffer
	wire.AppendText(&output, id)
	wire.AppendText(&output, "  ")
	wire.AppendText(&output, quotedName)
	wire.AppendText(&output, "  sync=")
	wire.AppendInt(&output, mode)
	wire.AppendText(&output, "/")
	wire.AppendInt(&output, activity)
	wire.AppendText(&output, "  deleted=")
	wire.AppendInt(&output, deleted)
	wire.AppendText(&output, "  updated=")
	wire.AppendText(&output, updated)
	wire.AppendText(&output, "\n")
	return output
}

func SessionLine(id string, started string, date int64, topic string, activity int64, deleted int64, updated string) wire.Buffer {
	var output wire.Buffer
	wire.AppendText(&output, id)
	wire.AppendText(&output, "  started=")
	wire.AppendText(&output, started)
	wire.AppendText(&output, "  local_date=")
	wire.AppendInt(&output, date)
	wire.AppendText(&output, "  topic=")
	wire.AppendText(&output, topic)
	wire.AppendText(&output, "  activity=")
	wire.AppendInt(&output, activity)
	wire.AppendText(&output, "  deleted=")
	wire.AppendInt(&output, deleted)
	wire.AppendText(&output, "  updated=")
	wire.AppendText(&output, updated)
	wire.AppendText(&output, "\n")
	return output
}

func dashIfEmpty(value string) string {
	if value == "" {
		return "-"
	}
	return value
}

func CountLine(table string, doctor bool, count int64) wire.Buffer {
	var output wire.Buffer
	_ = output.AppendText(table)
	padding := "                            "
	var width int64
	if doctor {
		width = int64(len(padding))
	} else {
		width = 24
	}
	if int64(len(table)) < width {
		_ = output.AppendText(padding[:(width - int64(len(table)))])
	}
	wire.AppendText(&output, " ")
	wire.AppendInt(&output, count)
	wire.AppendText(&output, "\n")
	return output
}

func AppendWarnings(output *wire.Buffer, counts WarningCounts) [5]int64 {
	var ends [5]int64
	_ = output.AppendText("\nWarnings\n")
	ends[0] = output.Count
	if counts.LegacyClients > 0 {
		wire.AppendText(output, "- ")
		wire.AppendInt(output, counts.LegacyClients)
		wire.AppendText(output, " legacy clients below protocol 5 seen recently\n")
	}
	ends[1] = output.Count
	if counts.QueuedPayloads > 1000 {
		wire.AppendText(output, "- ")
		wire.AppendInt(output, counts.QueuedPayloads)
		wire.AppendText(output, " encrypted payloads queued; consider pagination/retention tuning\n")
	}
	ends[2] = output.Count
	if counts.PayloadBytes > 67108864 {
		wire.AppendText(output, "- ")
		wire.AppendInt(output, counts.PayloadBytes)
		wire.AppendText(output, " encrypted payload bytes stored; check account quota/retention\n")
	}
	ends[3] = output.Count
	if counts.FullSnapshots >= 3 {
		wire.AppendText(output, "- ")
		wire.AppendInt(output, counts.FullSnapshots)
		wire.AppendText(output, " recent syncs required full snapshots\n")
	}
	if output.Count == ends[0] {
		_ = output.AppendText("- none\n")
	}
	ends[4] = output.Count
	return ends
}
