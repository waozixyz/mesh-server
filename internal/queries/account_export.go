package queries

type TableQuery struct {
	Name      string
	Query     string
	JsonField string
	SkipEmpty bool
}

var ProfileSQL = "SELECT alias,profile_icon FROM server_users WHERE user_id_hash=?1"

func AccountExportTables() [22]TableQuery {
	var tables [22]TableQuery
	tables[0] = TableQuery{Name: "users", Query: "SELECT user_id_hash, alias, profile_icon, created_at, last_seen_at FROM server_users WHERE user_id_hash=?1"}
	tables[1] = TableQuery{Name: "clients", Query: "SELECT client_id, created_at, last_seen_at, last_login_at, last_sync_at, last_since_server_version, last_seen_server_version, protocol_version, last_client_clock FROM server_clients WHERE user_id_hash=?1 ORDER BY last_seen_at DESC, client_id"}
	tables[2] = TableQuery{Name: "sync_state", Query: "SELECT server_version FROM server_sync_state WHERE user_id_hash=?1"}
	tables[3] = TableQuery{Name: "sync_compaction", Query: "SELECT compacted_through_version, updated_at FROM server_sync_compaction WHERE user_id_hash=?1"}
	tables[4] = TableQuery{Name: "habits", Query: "SELECT id, name, color_r, color_g, color_b, sync_mode, sync_activity, counter_enabled, sort_order, deleted_at, updated_at, server_version FROM server_habits WHERE user_id_hash=?1 ORDER BY sort_order, id"}
	tables[5] = TableQuery{Name: "habit_days", Query: "SELECT habit_id, local_date, completed, count, updated_at, server_version FROM server_habit_days WHERE user_id_hash=?1 ORDER BY local_date DESC, habit_id"}
	tables[6] = TableQuery{Name: "sessions", Query: "SELECT id, started_at, local_date, topic, activity, source, rounds_hash, mood_before, mood_after, energy, stress, note, tags, deleted_at, updated_at, server_version FROM server_sessions WHERE user_id_hash=?1 ORDER BY started_at DESC, id"}
	tables[7] = TableQuery{Name: "session_rounds", Query: "SELECT session_id, round_index, breaths, hold_seconds FROM server_session_rounds WHERE user_id_hash=?1 ORDER BY session_id, round_index"}
	tables[8] = TableQuery{Name: "meditation_logs", Query: "SELECT id, session_id, duration_seconds, completed_at, server_version, created_at FROM server_meditation_logs WHERE user_id_hash=?1 ORDER BY completed_at DESC, id"}
	tables[9] = TableQuery{Name: "social_snapshots", Query: "SELECT kind, json, updated_at, server_version FROM server_social_snapshots WHERE user_id_hash=?1 ORDER BY kind", JsonField: "json"}
	tables[10] = TableQuery{Name: "encrypted_records", Query: "SELECT collection, id, key_id, nonce, ciphertext, updated_at, deleted_at, content_hash, schema_version, parent_id, server_version FROM server_encrypted_records WHERE user_id_hash=?1 ORDER BY collection, id"}
	tables[11] = TableQuery{Name: "sync_ops", Query: "SELECT op_id, client_id, seq, entity_type, entity_id, local_date, op_type, payload_json, created_at, server_version FROM server_sync_ops WHERE user_id_hash=?1 ORDER BY server_version, client_id, seq", JsonField: "payload_json"}
	tables[12] = TableQuery{Name: "encrypted_payloads", Query: "SELECT id, client_id, payload_json, created_at, server_version FROM server_encrypted_payloads WHERE user_id_hash=?1 ORDER BY server_version, id", JsonField: "payload_json"}
	tables[13] = TableQuery{Name: "sync_audit", Query: "SELECT id, client_id, app_id, protocol_version, since_server_version, client_clock, server_version, applied_json, remote_ops, full_snapshot_required, snapshot_reason, encrypted_payload, encrypted_payload_bytes, created_at FROM server_sync_audit WHERE user_id_hash=?1 ORDER BY id DESC LIMIT 200", JsonField: "applied_json"}
	tables[14] = TableQuery{Name: "friend_requests", Query: "SELECT id, requester_user_id_hash, target_user_id_hash, status, created_at, updated_at FROM server_friend_requests WHERE requester_user_id_hash=?1 OR target_user_id_hash=?1 ORDER BY updated_at DESC, id"}
	tables[15] = TableQuery{Name: "friendships", Query: "SELECT user_id_a, user_id_b, created_at FROM server_friendships WHERE user_id_a=?1 OR user_id_b=?1 ORDER BY created_at DESC, user_id_a, user_id_b"}
	tables[16] = TableQuery{Name: "profile_stats", Query: "SELECT app, practice, metric, value, label, local_date, updated_at FROM server_profile_stats WHERE user_id_hash=?1 ORDER BY app, practice, metric"}
	tables[17] = TableQuery{Name: "leaderboard_stats", Query: "SELECT app, practice, metric, source_version, calc_version, value, label, local_date, updated_at FROM server_leaderboard_stats WHERE user_id_hash=?1 ORDER BY app, practice, metric"}
	tables[18] = TableQuery{Name: "app_grants", Query: "SELECT id, source_app_id, target_app_id, collection_prefix, permission, status, created_at, updated_at, revoked_at FROM server_app_grants WHERE user_id_hash=?1 ORDER BY updated_at DESC, id"}
	tables[19] = TableQuery{Name: "game_completions", Query: "SELECT id, game, level, map_hash, moves, actions, trace, evidence_complete, payload, created_at FROM game_completions WHERE account_id=?1 ORDER BY created_at, id", JsonField: "payload", SkipEmpty: true}
	tables[20] = TableQuery{Name: "reward_checkins", Query: "SELECT game, day, created_at FROM reward_checkins WHERE account_id=?1 ORDER BY game, day", SkipEmpty: true}
	tables[21] = TableQuery{Name: "game_coin_events", Query: "SELECT game, id, amount, reason, balance, occurred_at, created_at FROM game_coin_events WHERE account_id=?1 ORDER BY game, occurred_at, id", SkipEmpty: true}
	return tables
}
