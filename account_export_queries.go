package main

type TableQuery struct {
	Name      string
	Query     string
	JsonField string
	SkipEmpty bool
}

var ProfileSQL = "SELECT alias,profile_icon FROM server_users WHERE user_id_hash=?1"

func accountExportQueriesTables() [21]TableQuery {
	var value_0 [21]TableQuery
	value_1 := "SELECT user_id_hash, alias, profile_icon, created_at, last_seen_at FROM server_users WHERE user_id_hash=?1"
	value_0[0] = TableQuery{Name: "users", Query: value_1}
	value_2 := "SELECT client_id, created_at, last_seen_at, last_login_at, last_sync_at, last_since_server_version, last_seen_server_version, protocol_version, last_client_clock FROM server_clients WHERE user_id_hash=?1 ORDER BY last_seen_at DESC, client_id"
	value_0[1] = TableQuery{Name: "clients", Query: value_2}
	value_0[2] = TableQuery{Name: "sync_state", Query: "SELECT server_version FROM server_sync_state WHERE user_id_hash=?1"}
	value_4 := "SELECT compacted_through_version, updated_at FROM server_sync_compaction WHERE user_id_hash=?1"
	value_0[3] = TableQuery{Name: "sync_compaction", Query: value_4}
	value_5 := "SELECT id, name, color_r, color_g, color_b, sync_mode, sync_activity, counter_enabled, sort_order, deleted_at, updated_at, server_version FROM server_habits WHERE user_id_hash=?1 ORDER BY sort_order, id"
	value_0[4] = TableQuery{Name: "habits", Query: value_5}
	value_6 := "SELECT habit_id, local_date, completed, count, updated_at, server_version FROM server_habit_days WHERE user_id_hash=?1 ORDER BY local_date DESC, habit_id"
	value_0[5] = TableQuery{Name: "habit_days", Query: value_6}
	value_7 := "SELECT id, started_at, local_date, topic, activity, source, rounds_hash, mood_before, mood_after, energy, stress, note, tags, deleted_at, updated_at, server_version FROM server_sessions WHERE user_id_hash=?1 ORDER BY started_at DESC, id"
	value_0[6] = TableQuery{Name: "sessions", Query: value_7}
	value_8 := "SELECT session_id, round_index, breaths, hold_seconds FROM server_session_rounds WHERE user_id_hash=?1 ORDER BY session_id, round_index"
	value_0[7] = TableQuery{Name: "session_rounds", Query: value_8}
	value_9 := "SELECT id, session_id, duration_seconds, completed_at, server_version, created_at FROM server_meditation_logs WHERE user_id_hash=?1 ORDER BY completed_at DESC, id"
	value_0[8] = TableQuery{Name: "meditation_logs", Query: value_9}
	value_10 := "SELECT kind, json, updated_at, server_version FROM server_social_snapshots WHERE user_id_hash=?1 ORDER BY kind"
	value_0[9] = TableQuery{Name: "social_snapshots", Query: value_10, JsonField: "json"}
	value_11 := "SELECT collection, id, key_id, nonce, ciphertext, updated_at, deleted_at, content_hash, schema_version, parent_id, server_version FROM server_encrypted_records WHERE user_id_hash=?1 ORDER BY collection, id"
	value_0[10] = TableQuery{Name: "encrypted_records", Query: value_11}
	value_12 := "SELECT op_id, client_id, seq, entity_type, entity_id, local_date, op_type, payload_json, created_at, server_version FROM server_sync_ops WHERE user_id_hash=?1 ORDER BY server_version, client_id, seq"
	value_0[11] = TableQuery{Name: "sync_ops", Query: value_12, JsonField: "payload_json"}
	value_13 := "SELECT id, client_id, payload_json, created_at, server_version FROM server_encrypted_payloads WHERE user_id_hash=?1 ORDER BY server_version, id"
	value_0[12] = TableQuery{Name: "encrypted_payloads", Query: value_13, JsonField: "payload_json"}
	value_15 := "SELECT id, client_id, app_id, protocol_version, since_server_version, client_clock, server_version, applied_json, remote_ops, full_snapshot_required, snapshot_reason, encrypted_payload, encrypted_payload_bytes, created_at FROM server_sync_audit WHERE user_id_hash=?1 ORDER BY id DESC LIMIT 200"
	value_0[13] = TableQuery{Name: "sync_audit", Query: value_15, JsonField: "applied_json"}
	value_16 := "SELECT id, requester_user_id_hash, target_user_id_hash, status, created_at, updated_at FROM server_friend_requests WHERE requester_user_id_hash=?1 OR target_user_id_hash=?1 ORDER BY updated_at DESC, id"
	value_0[14] = TableQuery{Name: "friend_requests", Query: value_16}
	value_17 := "SELECT user_id_a, user_id_b, created_at FROM server_friendships WHERE user_id_a=?1 OR user_id_b=?1 ORDER BY created_at DESC, user_id_a, user_id_b"
	value_0[15] = TableQuery{Name: "friendships", Query: value_17}
	value_18 := "SELECT app, practice, metric, value, label, local_date, updated_at FROM server_profile_stats WHERE user_id_hash=?1 ORDER BY app, practice, metric"
	value_0[16] = TableQuery{Name: "profile_stats", Query: value_18}
	value_19 := "SELECT app, practice, metric, source_version, calc_version, value, label, local_date, updated_at FROM server_leaderboard_stats WHERE user_id_hash=?1 ORDER BY app, practice, metric"
	value_0[17] = TableQuery{Name: "leaderboard_stats", Query: value_19}
	value_20 := "SELECT id, source_app_id, target_app_id, collection_prefix, permission, status, created_at, updated_at, revoked_at FROM server_app_grants WHERE user_id_hash=?1 ORDER BY updated_at DESC, id"
	value_0[18] = TableQuery{Name: "app_grants", Query: value_20}
	value_21 := "SELECT id, game, level, map_hash, moves, actions, trace, evidence_complete, payload, created_at FROM game_completions WHERE account_id=?1 ORDER BY created_at, id"
	value_0[19] = TableQuery{Name: "game_completions", Query: value_21, JsonField: "payload", SkipEmpty: true}
	value_23 := "SELECT game, day, created_at FROM reward_checkins WHERE account_id=?1 ORDER BY game, day"
	value_0[20] = TableQuery{Name: "reward_checkins", Query: value_23, SkipEmpty: true}
	tables := value_0
	return tables
}
