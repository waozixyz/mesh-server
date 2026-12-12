package schema

var UsageSQL = "SELECT COALESCE((SELECT used_bytes FROM server_storage_usage WHERE user_id_hash=?1),0)"

func StorageUsageRulesExceeds(before int64, after int64, limit int64) bool {
	if limit <= 0 {
		return false
	}
	return after > limit && after > before
}

func StorageUsageRulesRoomForPacking(used int64, limit int64, additional int64) bool {
	return used <= limit && additional <= limit-used
}
