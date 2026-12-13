package server

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

const (
	GameCoinBatchLimit   = 100
	GameCoinRowsPerGame  = 20000
	GameCoinPageLimit    = 100
	GameCoinAmountLimit  = 1000000
	GameCoinBalanceLimit = 1000000000
	GameCoinEarliestTime = 1577836800
	GameCoinFutureSlack  = 86400
	gameCoinBodyLimit    = 65536
)

var errGameCoinLogFull = errors.New("coin log full")

type GameCoinChange struct {
	ID         string `json:"id"`
	Amount     int64  `json:"amount"`
	Reason     string `json:"reason"`
	Balance    int64  `json:"balance"`
	OccurredAt int64  `json:"occurred_at"`
}

type GameCoinBatch struct {
	Game   string           `json:"game"`
	Events []GameCoinChange `json:"events"`
}

type GameCoinEvent struct {
	ID         string `json:"id"`
	Amount     int64  `json:"amount"`
	Reason     string `json:"reason"`
	Balance    int64  `json:"balance"`
	OccurredAt int64  `json:"occurred_at"`
	CreatedAt  int64  `json:"created_at"`
}

type GameCoinStored struct {
	Stored int64 `json:"stored"`
	Known  int64 `json:"known"`
}

type GameCoinPage struct {
	Game       string          `json:"game"`
	Events     []GameCoinEvent `json:"events"`
	NextBefore string          `json:"next_before"`
}

type gameCoinCursor struct {
	OccurredAt int64
	ID         string
}

type gameCoinStoreResult struct {
	Value GameCoinStored
	Error error
}

type gameCoinPageResult struct {
	Value GameCoinPage
	Error error
}

func gameCoinName(value string) bool {
	if !wire.ValidNamespace(value) {
		return false
	}
	return value == strings.ToLower(value)
}

func gameCoinValidChange(change GameCoinChange, now int64) bool {
	if !gameCoinName(change.ID) || !gameCoinName(change.Reason) {
		return false
	}
	if change.Amount < -GameCoinAmountLimit || change.Amount > GameCoinAmountLimit {
		return false
	}
	if change.Balance < 0 || change.Balance > GameCoinBalanceLimit {
		return false
	}
	if change.OccurredAt < GameCoinEarliestTime || change.OccurredAt > now+GameCoinFutureSlack {
		return false
	}
	return true
}

func gameCoinValidBatch(batch GameCoinBatch, now int64) bool {
	if !gameCoinName(batch.Game) {
		return false
	}
	if len(batch.Events) == 0 || len(batch.Events) > GameCoinBatchLimit {
		return false
	}
	for _, change := range batch.Events {
		if !gameCoinValidChange(change, now) {
			return false
		}
	}
	return true
}

func gameCoinStore(database *sql.DB, ctx context.Context, account string, batch GameCoinBatch, now int64) gameCoinStoreResult {
	var result gameCoinStoreResult
	opened := dbutil.Begin(database, ctx, nil)
	if opened.Error != nil {
		result.Error = opened.Error
		return result
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	for _, change := range batch.Events {
		inserted := dbutil.ExecTx(transaction, ctx, `INSERT INTO game_coin_events(account_id,game,id,amount,reason,balance,occurred_at,created_at)
VALUES(?1,?2,?3,?4,?5,?6,?7,?8) ON CONFLICT DO NOTHING`, []any{account, batch.Game, change.ID, change.Amount, change.Reason, change.Balance, change.OccurredAt, now})
		if inserted.Error != nil {
			result.Error = inserted.Error
			return result
		}
		affected, err := inserted.Value.RowsAffected()
		if err != nil {
			result.Error = err
			return result
		}
		if affected == 1 {
			result.Value.Stored++
		} else {
			result.Value.Known++
		}
	}
	var count int64
	err := transaction.QueryRowContext(ctx, "SELECT COUNT(*) FROM game_coin_events WHERE account_id=?1 AND game=?2", account, batch.Game).Scan(&count)
	if err != nil {
		result.Error = err
		return result
	}
	if result.Value.Stored > 0 && count > GameCoinRowsPerGame {
		result.Error = errGameCoinLogFull
		return result
	}
	result.Error = transaction.Commit()
	return result
}

func gameCoinParseCursor(text string) (gameCoinCursor, bool) {
	cursor := gameCoinCursor{OccurredAt: math.MaxInt64}
	if text == "" {
		return cursor, true
	}
	timeText, id, found := strings.Cut(text, ":")
	if !found || !gameCoinName(id) {
		return cursor, false
	}
	occurredAt, err := strconv.ParseInt(timeText, 10, 64)
	if err != nil || occurredAt < 0 {
		return cursor, false
	}
	cursor.OccurredAt = occurredAt
	cursor.ID = id
	return cursor, true
}

func gameCoinFormatCursor(event GameCoinEvent) string {
	return strconv.FormatInt(event.OccurredAt, 10) + ":" + event.ID
}

func gameCoinRead(database *sql.DB, ctx context.Context, account string, game string, cursor gameCoinCursor, limit int64) gameCoinPageResult {
	var result gameCoinPageResult
	result.Value.Game = game
	result.Value.Events = make([]GameCoinEvent, 0)
	queried := dbutil.Query(database, ctx, `SELECT id,amount,reason,balance,occurred_at,created_at FROM game_coin_events
WHERE account_id=?1 AND game=?2 AND (occurred_at<?3 OR (occurred_at=?3 AND id<?4))
ORDER BY occurred_at DESC, id DESC LIMIT ?5`, []any{account, game, cursor.OccurredAt, cursor.ID, limit + 1})
	if queried.Error != nil {
		result.Error = queried.Error
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	for rows.Next() {
		var event GameCoinEvent
		err := rows.Scan(&event.ID, &event.Amount, &event.Reason, &event.Balance, &event.OccurredAt, &event.CreatedAt)
		if err != nil {
			result.Error = err
			return result
		}
		result.Value.Events = append(result.Value.Events, event)
	}
	result.Error = rows.Err()
	if result.Error != nil {
		return result
	}
	if int64(len(result.Value.Events)) > limit {
		result.Value.Events = result.Value.Events[:limit]
		last := result.Value.Events[limit-1]
		result.Value.NextBefore = gameCoinFormatCursor(last)
	}
	return result
}

func gameCoinHTTPPost(accounts Accounts, writer http.ResponseWriter, request *http.Request, account string) {
	now := time.Now().Unix()
	read := transport.ReadJSON(writer, request, gameCoinBodyLimit)
	var batch GameCoinBatch
	if read.Error != nil || wire.DecodeStrictJSON(read.Value, &batch) != nil || !gameCoinValidBatch(batch, now) {
		transport.WriteError(writer, 400, "invalid coin events")
		return
	}
	saved := gameCoinStore(accounts.Database, request.Context(), account, batch, now)
	if errors.Is(saved.Error, errGameCoinLogFull) {
		transport.WriteError(writer, 413, "coin log full: "+strconv.Itoa(GameCoinRowsPerGame)+" events for this game")
		return
	}
	if saved.Error != nil {
		transport.WriteError(writer, 503, "coin log unavailable")
		return
	}
	transport.WriteJSON(writer, 200, saved.Value)
}

func gameCoinHTTPGet(accounts Accounts, writer http.ResponseWriter, request *http.Request, account string) {
	query := request.URL.Query()
	game := query.Get("game")
	limit := int64(GameCoinPageLimit)
	limitText := query.Get("limit")
	if limitText != "" {
		parsed, err := strconv.ParseInt(limitText, 10, 64)
		if err != nil || parsed < 1 || parsed > GameCoinPageLimit {
			transport.WriteError(writer, 400, "invalid coin log query")
			return
		}
		limit = parsed
	}
	cursor, valid := gameCoinParseCursor(query.Get("before"))
	if !valid || !gameCoinName(game) {
		transport.WriteError(writer, 400, "invalid coin log query")
		return
	}
	page := gameCoinRead(accounts.Database, request.Context(), account, game, cursor, limit)
	if page.Error != nil {
		transport.WriteError(writer, 503, "coin log unavailable")
		return
	}
	transport.WriteJSON(writer, 200, page.Value)
}

func gameCoinHTTPHandle(accounts Accounts, writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(accounts.Database, request, accounts.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, accounts.Counters, user.Authentication)
		return
	}
	writer.Header().Set("Cache-Control", "private, no-store")
	if request.Method == http.MethodPost {
		gameCoinHTTPPost(accounts, writer, request, user.Value)
		return
	}
	gameCoinHTTPGet(accounts, writer, request, user.Value)
}
