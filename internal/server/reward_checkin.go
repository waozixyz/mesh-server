package server

import (
	"context"
	"database/sql"
	"errors"

	"mesh/internal/dbutil"
)

type CheckInResult struct {
	Days  int64
	Error error
}

const DaySeconds = 86400

var InsertCheckIn = "INSERT INTO reward_checkins(account_id,game,day,created_at) VALUES(?1,?2,?3,?4) ON CONFLICT DO NOTHING"
var CountStreak = `SELECT COUNT(*) FROM (
 SELECT day, ROW_NUMBER() OVER (ORDER BY day DESC) AS position
 FROM reward_checkins WHERE account_id=?1 AND game=?2 AND day<=?3
) WHERE day + position = ?3 + 1
`

func rewardCheckinDay(unixSeconds int64) int64 {
	if unixSeconds < 0 {
		return -1
	}
	return unixSeconds / 86400
}

func rewardCheckinCheckIn(database *sql.DB, ctx context.Context, account string, game string, now int64) CheckInResult {
	var result CheckInResult
	day := rewardCheckinDay(now)
	if day < 0 {
		result.Error = errors.New("invalid check-in time")
		return result
	}
	values := []any{account, game, day, now}
	written := dbutil.Exec(database, ctx, "INSERT INTO reward_checkins(account_id,game,day,created_at) VALUES(?1,?2,?3,?4) ON CONFLICT DO NOTHING", values)
	if written.Error != nil {
		result.Error = written.Error
		return result
	}
	arguments := [3]any{account, game, day}
	destinations := [1]any{&result.Days}
	result.Error = database.QueryRowContext(ctx, `SELECT COUNT(*) FROM (
 SELECT day, ROW_NUMBER() OVER (ORDER BY day DESC) AS position
 FROM reward_checkins WHERE account_id=?1 AND game=?2 AND day<=?3
) WHERE day + position = ?3 + 1
`, arguments[:3:3]...).Scan(destinations[:1:1]...)
	return result
}
