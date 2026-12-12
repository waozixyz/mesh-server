package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"mesh/internal/dbutil"
	"mesh/internal/protocol"
)

type VisibleStatsUser struct {
	UserIDHash    string
	Alias         string
	ProfileIcon   int
	SourceVersion int64
}

type LeaderboardResult struct {
	Value []protocol.FriendStatRow
	Error error
}

type LeaderboardRowResult struct {
	Value protocol.FriendStatRow
	Found bool
	Error error
}

type StreakResult struct {
	Value     int
	Date      int
	UpdatedAt string
	Error     error
}

type AverageResult struct {
	Value float64
	Label string
	Error error
}

type UsersResult struct {
	Value []VisibleStatsUser
	Error error
}

type leaderboardIntegerResult struct {
	Value int
	Error error
}

func leaderboardDateInteger(value string) leaderboardIntegerResult {
	var result leaderboardIntegerResult
	result.Value, result.Error = strconv.Atoi(value)
	return result
}

const CalculationVersion = 5

func leaderboardLess(left protocol.FriendStatRow, right protocol.FriendStatRow) bool {
	if left.Value != right.Value {
		return left.Value > right.Value
	}
	leftName := left.Alias
	if leftName == "" {
		leftName = left.UserIDHash
	}
	rightName := right.Alias
	if rightName == "" {
		rightName = right.UserIDHash
	}
	if leftName != rightName {
		return strings.Compare(leftName, rightName) < 0
	}
	return strings.Compare(left.UserIDHash, right.UserIDHash) < 0
}

func leaderboardSortRows(values []protocol.FriendStatRow) {
	count := int64(len(values))
	if count < 2 {
		return
	}
	scratch := make([]protocol.FriendStatRow, int(count))
	var width int64 = 1
	for width < count {
		var start int64 = 0
		for start < count {
			middle := start + width
			if middle > count {
				middle = count
			}
			end := middle + width
			if end > count {
				end = count
			}
			left := start
			right := middle
			index := start
			for index < end {
				if right >= end || left < middle && !leaderboardLess(values[right], values[left]) {
					scratch[index] = values[left]
					left++
				} else {
					scratch[index] = values[right]
					right++
				}
				index++
			}
			index = start
			for index < end {
				values[index] = scratch[index]
				index++
			}
			start = end
		}
		width *= 2
	}
}

func leaderboardActivity(practice string) int {
	if practice == "meditation" {
		return 1
	}
	if practice == "sun_salutation" {
		return 2
	}
	if practice == "patterns" {
		return 3
	}
	if practice == "tai_chi" {
		return 4
	}
	if practice == "astral_projection" {
		return 5
	}
	if practice == "workout" {
		return 6
	}
	return 0
}

func leaderboardTimeLabel(seconds int) string {
	value := seconds
	if value < 0 {
		value = 0
	}
	return fmt.Sprintf("%d:%02d", int(value/3600), int((value%3600)/60))
}

func leaderboardTodayDate() int {
	return leaderboardDateInteger(time.Now().UTC().Format("20060102")).Value
}

func leaderboardVisibleUsers(database *sql.DB, ctx context.Context, userID string) UsersResult {
	var result UsersResult
	var arguments [1]any
	arguments[0] = userID
	queried := dbutil.Query(database, ctx, `
WITH visible_users AS (
  SELECT u.user_id_hash, COALESCE(u.alias,'') AS alias, u.profile_icon
  FROM server_users u
  WHERE u.user_id_hash=?1
  UNION
  SELECT u.user_id_hash, COALESCE(u.alias,'') AS alias, u.profile_icon
  FROM server_friendships f
  JOIN server_users u ON u.user_id_hash=CASE
      WHEN f.user_id_a=?1 THEN f.user_id_b
      ELSE f.user_id_a
  END
  WHERE f.user_id_a=?1 OR f.user_id_b=?1
)
SELECT vu.user_id_hash, vu.alias, vu.profile_icon, COALESCE(ss.server_version,0)
FROM visible_users vu
LEFT JOIN server_sync_state ss ON ss.user_id_hash=vu.user_id_hash`, arguments[:1:1])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	users := make([]VisibleStatsUser, 0)
	for rows.Next() {
		var user VisibleStatsUser
		var destinations [4]any
		destinations[0] = &user.UserIDHash
		destinations[1] = &user.Alias
		destinations[2] = &user.ProfileIcon
		destinations[3] = &user.SourceVersion
		result.Error = rows.Scan(destinations[:4:4]...)
		if result.Error != nil {
			return result
		}
		users = append(users, user)
	}
	result.Value = users
	result.Error = rows.Err()
	return result
}

func leaderboardCached(database *sql.DB, ctx context.Context, user VisibleStatsUser, app string, practice string, metric string) LeaderboardRowResult {
	var result LeaderboardRowResult
	var sourceVersion int64 = 0
	var calcVersion = 0
	var arguments [4]any
	arguments[0] = user.UserIDHash
	arguments[1] = app
	arguments[2] = practice
	arguments[3] = metric
	var destinations [6]any
	destinations[0] = &sourceVersion
	destinations[1] = &calcVersion
	destinations[2] = &result.Value.Value
	destinations[3] = &result.Value.Label
	destinations[4] = &result.Value.LocalDate
	destinations[5] = &result.Value.UpdatedAt
	result.Error = database.QueryRowContext(ctx, `
SELECT source_version,calc_version,value,label,local_date,updated_at
FROM server_leaderboard_stats
WHERE user_id_hash=?1 AND app=?2 AND practice=?3 AND metric=?4`, arguments[:4:4]...).Scan(destinations[:6:6]...)
	if errors.Is(result.Error,
		sql.ErrNoRows) {
		result.Error = nil
		return result
	}
	if result.Error != nil || sourceVersion != user.SourceVersion || calcVersion != 5 {
		return result
	}
	if metric == "streak" && result.Value.LocalDate !=
		leaderboardTodayDate() {
		return result
	}
	result.Value.UserIDHash = user.UserIDHash
	result.Value.Alias = user.Alias
	result.Value.ProfileIcon = user.ProfileIcon
	result.Value.App = app
	result.Value.Practice = practice
	result.Value.Metric = metric
	result.Found = true
	return result
}

func leaderboardStreak(database *sql.DB, ctx context.Context, userID string, activity int) StreakResult {
	var result StreakResult
	var arguments [2]any
	arguments[0] = userID
	arguments[1] = activity
	queried := dbutil.Query(database, ctx, `
SELECT local_date, updated_at FROM server_sessions
WHERE user_id_hash=?1 AND deleted_at=0 AND activity=?2 AND local_date>0
UNION
SELECT CAST(strftime('%Y%m%d', completed_at) AS INTEGER), completed_at
FROM server_meditation_logs
WHERE user_id_hash=?1 AND ?2=1 AND duration_seconds>0`, arguments[:2:2])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	var seen map[int]bool
	updatedAt := ""
	for rows.Next() {
		var localDate = 0
		updated := ""
		var destinations [2]any
		destinations[0] = &localDate
		destinations[1] = &updated
		result.Error = rows.Scan(destinations[:2:2]...)
		if result.Error != nil {
			return result
		}
		if localDate > 0 {
			if seen == nil {
				seen = make(map[int]bool)
			}
			seen[localDate] = true
		}
		if strings.Compare(updated, updatedAt) > 0 {
			updatedAt = updated
		}
	}
	result.Error = rows.Err()
	if result.Error != nil {
		return result
	}
	today := time.Now().UTC()
	result.Date = leaderboardTodayDate()
	for result.Value <= 370 {
		day := today.AddDate(0, 0, int(-result.Value))
		localDate := leaderboardDateInteger(day.Format("20060102")).Value
		if !seen[localDate] {
			break
		}
		result.Value += 1
	}
	result.UpdatedAt = updatedAt
	return result
}

func leaderboardAverage(database *sql.DB, ctx context.Context, userID string, practice string, metric string) AverageResult {
	var result AverageResult
	result.Label = "0"
	query := ""
	switch metric {
	case "avg_hold":
		if practice != "whm" {
			return result
		}
		query = `
SELECT COALESCE(AVG(sr.hold_seconds),0)
FROM server_sessions s
JOIN server_session_rounds sr ON sr.user_id_hash=s.user_id_hash AND sr.session_id=s.id
WHERE s.user_id_hash=?1 AND s.deleted_at=0 AND s.activity=0 AND sr.hold_seconds>0`
	case "avg_time":
		if practice != "meditation" {
			result.Label = leaderboardTimeLabel(0)
			return result
		}
		query = `
WITH session_totals AS (
  SELECT s.id, SUM(sr.hold_seconds) AS seconds
  FROM server_sessions s
  JOIN server_session_rounds sr ON sr.user_id_hash=s.user_id_hash AND sr.session_id=s.id
  WHERE s.user_id_hash=?1 AND s.deleted_at=0 AND s.activity=1 AND sr.hold_seconds>0
  GROUP BY s.id
),
log_totals AS (
  SELECT ml.session_id AS id, ml.duration_seconds AS seconds
  FROM server_meditation_logs ml
  WHERE ml.user_id_hash=?1 AND ml.duration_seconds>0
    AND NOT EXISTS (SELECT 1 FROM session_totals st WHERE st.id=ml.session_id)
),
all_totals AS (
  SELECT seconds FROM session_totals
  UNION ALL
  SELECT seconds FROM log_totals
)
SELECT COALESCE(AVG(seconds),0) FROM all_totals`
	default:
		return result
	}
	var arguments [1]any
	arguments[0] = userID
	var destinations [1]any
	destinations[0] = &result.Value
	result.Error = database.QueryRowContext(ctx, query, arguments[:1:1]...).Scan(destinations[:1:1]...)
	if metric == "avg_hold" {
		result.Label = fmt.Sprintf("%.0f", float64(result.Value))
	} else {
		result.Label = leaderboardTimeLabel(int((result.Value + 0.5)))
	}
	return result
}

func leaderboardCompute(database *sql.DB, ctx context.Context, user VisibleStatsUser, app string, practice string, metric string) LeaderboardRowResult {
	var result LeaderboardRowResult
	streak := leaderboardStreak(database, ctx, user.UserIDHash, leaderboardActivity(practice))
	result.Error = streak.Error
	if result.Error != nil {
		return result
	}
	result.Value.UserIDHash = user.UserIDHash
	result.Value.Alias = user.Alias
	result.Value.ProfileIcon = user.ProfileIcon
	result.Value.App = app
	result.Value.Practice = practice
	result.Value.Metric = metric
	result.Value.LocalDate = streak.Date
	result.Value.UpdatedAt = streak.UpdatedAt
	if metric == "streak" {
		result.Value.Value = float64(streak.Value)
		result.Value.Label = fmt.Sprintf("%d", int(streak.Value))
	} else {
		average := leaderboardAverage(database, ctx, user.UserIDHash, practice, metric)
		result.Error = average.Error
		if result.Error != nil {
			return result
		}
		result.Value.Value = average.Value
		result.Value.Label = average.Label
	}
	var arguments [10]any
	arguments[0] = user.UserIDHash
	arguments[1] = app
	arguments[2] = practice
	arguments[3] = metric
	arguments[4] = user.SourceVersion
	arguments[5] = 5
	arguments[6] = result.Value.Value
	arguments[7] = result.Value.Label
	arguments[8] = result.Value.LocalDate
	arguments[9] = result.Value.UpdatedAt
	result.Error = dbutil.Exec(database, ctx, `
INSERT INTO server_leaderboard_stats(user_id_hash,app,practice,metric,source_version,calc_version,value,label,local_date,updated_at)
VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10)
ON CONFLICT(user_id_hash,app,practice,metric) DO UPDATE SET
	source_version=excluded.source_version,
	calc_version=excluded.calc_version,
	value=excluded.value,
	label=excluded.label,
	local_date=excluded.local_date,
	updated_at=excluded.updated_at`, arguments[:10:10]).Error
	return result
}

func leaderboardFriends(database *sql.DB, ctx context.Context, userID string, app string, practice string, metric string) LeaderboardResult {
	var result LeaderboardResult
	users := leaderboardVisibleUsers(database, ctx, userID)
	result.Error = users.Error
	if result.Error != nil {
		return result
	}
	items := make([]protocol.FriendStatRow, 0, len(users.Value))
	for _, user := range users.Value {
		if metric == "achievements" || metric == "levels" || metric == "level" || metric == "score" {
			row := leaderboardPublished(database, ctx, user, app, practice, metric)
			result.Error = row.Error
			if result.Error != nil {
				return result
			}
			items = append(items, row.Value)
			continue
		}
		row := leaderboardCached(database, ctx, user, app, practice, metric)
		result.Error = row.Error
		if result.Error != nil {
			return result
		}
		if !row.Found {
			row = leaderboardCompute(database, ctx, user, app, practice, metric)
			result.Error = row.Error
			if result.Error != nil {
				return result
			}
		}
		published := leaderboardPublishedPractice(database, ctx, user.UserIDHash, app, practice, metric)
		result.Error = published.Error
		if result.Error != nil {
			return result
		}
		if published.Found {
			row.Value.Value = published.Value.Value
			row.Value.Label = published.Value.Label
			row.Value.LocalDate = published.Value.LocalDate
			row.Value.UpdatedAt = published.Value.UpdatedAt
		}
		items = append(items, row.Value)
	}
	leaderboardSortRows(items)
	result.Value = items
	return result
}

func leaderboardPublishedPractice(database *sql.DB, ctx context.Context, userID string, app string, practice string, metric string) LeaderboardRowResult {
	var result LeaderboardRowResult
	var arguments [5]any
	arguments[0] = userID
	arguments[1] = app
	arguments[2] = practice
	arguments[3] = metric
	arguments[4] = time.Now().UTC().AddDate(0, 0, int(-30)).Format("2006-01-02T15:04:05Z07:00")
	var value float64 = 0
	var destinations [3]any
	destinations[0] = &value
	destinations[1] = &result.Value.LocalDate
	destinations[2] = &result.Value.UpdatedAt
	result.Error = database.QueryRowContext(ctx, `
SELECT value,local_date,updated_at FROM server_profile_stats
WHERE user_id_hash=?1 AND app=?2 AND practice=?3 AND metric=?4
  AND julianday(updated_at)>=julianday(?5)`, arguments[:5:5]...).Scan(destinations[:3:3]...)
	if errors.Is(result.Error,
		sql.ErrNoRows) {
		result.Error = nil
		return result
	}
	if result.Error != nil {
		return result
	}
	var limit = 100000.0
	switch metric {
	case "avg_hold":
		limit = 3600.0
	case "avg_time":
		limit = 86400.0
	}
	if value < 0.0 || value > limit {
		return result
	}
	switch metric {
	case "streak":
		yesterday := leaderboardDateInteger(time.Now().UTC().AddDate(0, 0, int(-1)).Format("20060102")).Value
		if result.Value.LocalDate < yesterday {
			value = 0.0
		}
		result.Value.Label = fmt.Sprintf("%d", int(value))
	case "avg_hold":
		result.Value.Label = fmt.Sprintf("%.0f", float64(value))
	default:
		result.Value.Label = leaderboardTimeLabel(int((value + 0.5)))
	}
	result.Value.Value = value
	result.Found = true
	return result
}

func leaderboardPublished(database *sql.DB, ctx context.Context, user VisibleStatsUser, app string, practice string, metric string) LeaderboardRowResult {
	var result LeaderboardRowResult
	result.Value.UserIDHash = user.UserIDHash
	result.Value.Alias = user.Alias
	result.Value.ProfileIcon = user.ProfileIcon
	result.Value.App = app
	result.Value.Practice = practice
	result.Value.Metric = metric
	result.Value.Label = "0"
	result.Found = true
	var arguments [4]any
	arguments[0] = user.UserIDHash
	arguments[1] = app
	arguments[2] = practice
	arguments[3] = metric
	var value float64 = 0
	var icon float64 = 0
	var destinations [2]any
	destinations[0] = &value
	destinations[1] = &icon
	result.Error = database.QueryRowContext(ctx, "SELECT value, COALESCE((SELECT appearance.value FROM server_profile_stats appearance WHERE appearance.user_id_hash=?1 AND appearance.app=?2 AND appearance.practice=?3 AND appearance.metric='appearance'),0) FROM server_profile_stats WHERE user_id_hash=?1 AND app=?2 AND practice=?3 AND metric=?4", arguments[:4:4]...).Scan(destinations[:2:2]...)
	if errors.Is(result.Error, sql.ErrNoRows) {
		result.Error = nil
		return result
	}
	if result.Error != nil {
		return result
	}
	if icon >= 1.0 && icon <= 256.0 && icon == float64(int(icon)) {
		result.Value.GameIcon = int(icon)
	}
	var limit float64
	if metric == "levels" || metric == "level" || metric == "score" {
		limit = 100000.0
	} else {
		limit = 512.0
	}
	if value >= 0.0 && value <= limit {
		result.Value.Value = value
		result.Value.Label = fmt.Sprintf("%d", int(value))
	}
	return result
}
