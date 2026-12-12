package authn

var SetIconSQL = "UPDATE server_users SET profile_icon=?2,last_seen_at=?3 WHERE user_id_hash=?1"

func AccountProfileRulesValidIcon(value int64) bool {
	return (value >= 0 && value <= 11) || (value >= 41 && value <= 65) || (value >= 124 && value <= 129)
}
