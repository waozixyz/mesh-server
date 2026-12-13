package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func gameCoinChangeAt(id string, amount int64, balance int64, occurredAt int64) GameCoinChange {
	return GameCoinChange{ID: id, Amount: amount, Reason: "play", Balance: balance, OccurredAt: occurredAt}
}

func gameCoinBody(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func gameCoinPost(t *testing.T, handler http.Handler, token string, body []byte, status int) GameCoinStored {
	t.Helper()
	response := tokenJSONRequest(t, handler, http.MethodPost, "/api/v1/game-coins", token, body)
	if response.Code != status {
		t.Fatalf("post coin events: %d %s", response.Code, response.Body.String())
	}
	var stored GameCoinStored
	if status == http.StatusOK {
		if err := json.Unmarshal(response.Body.Bytes(), &stored); err != nil {
			t.Fatal(err)
		}
		if response.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal("coin log response may be cached")
		}
	}
	return stored
}

func gameCoinGet(t *testing.T, handler http.Handler, token string, query string, status int) GameCoinPage {
	t.Helper()
	response := tokenJSONRequest(t, handler, http.MethodGet, "/api/v1/game-coins?"+query, token, nil)
	if response.Code != status {
		t.Fatalf("get coin log %q: %d %s", query, response.Code, response.Body.String())
	}
	var page GameCoinPage
	if status == http.StatusOK {
		if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
	}
	return page
}

func TestGameCoinLogRequiresAccount(t *testing.T) {
	server, _, _ := testServer(t)
	handler := server.Routes()
	now := time.Now().Unix()
	body := gameCoinBody(t, GameCoinBatch{Game: "shovey", Events: []GameCoinChange{gameCoinChangeAt("a", 5, 25, now)}})
	gameCoinPost(t, handler, "", body, http.StatusUnauthorized)
	gameCoinPost(t, handler, "not-a-token", body, http.StatusUnauthorized)
	gameCoinGet(t, handler, "", "game=shovey", http.StatusUnauthorized)
}

func TestGameCoinLogRejectsMalformedEvents(t *testing.T) {
	server, store, _ := testServer(t)
	handler := server.Routes()
	player := newTestIdentity(t, handler, 0xc1)
	now := time.Now().Unix()
	valid := gameCoinChangeAt("device-1:7", -20, 0, now)
	tooMany := make([]GameCoinChange, GameCoinBatchLimit+1)
	for index := range tooMany {
		tooMany[index] = gameCoinChangeAt(fmt.Sprintf("event-%d", index), 1, int64(index), now)
	}
	change := func(edit func(*GameCoinChange)) []GameCoinChange {
		copied := valid
		edit(&copied)
		return []GameCoinChange{copied}
	}
	cases := map[string][]byte{
		"not json":          []byte("{"),
		"unknown field":     []byte(`{"game":"shovey","events":[],"extra":1}`),
		"server time":       []byte(fmt.Sprintf(`{"game":"shovey","events":[{"id":"a","amount":1,"reason":"play","balance":1,"occurred_at":%d,"created_at":1}]}`, now)),
		"duplicate field":   []byte(fmt.Sprintf(`{"game":"shovey","game":"wurm","events":[{"id":"a","amount":1,"reason":"play","balance":1,"occurred_at":%d}]}`, now)),
		"fractional amount": []byte(fmt.Sprintf(`{"game":"shovey","events":[{"id":"a","amount":1.5,"reason":"play","balance":1,"occurred_at":%d}]}`, now)),
		"no events":         gameCoinBody(t, GameCoinBatch{Game: "shovey", Events: []GameCoinChange{}}),
		"too many events":   gameCoinBody(t, GameCoinBatch{Game: "shovey", Events: tooMany}),
		"uppercase game":    gameCoinBody(t, GameCoinBatch{Game: "Shovey", Events: []GameCoinChange{valid}}),
		"missing game":      gameCoinBody(t, GameCoinBatch{Events: []GameCoinChange{valid}}),
		"empty id":          gameCoinBody(t, GameCoinBatch{Game: "shovey", Events: change(func(c *GameCoinChange) { c.ID = "" })}),
		"long id":           gameCoinBody(t, GameCoinBatch{Game: "shovey", Events: change(func(c *GameCoinChange) { c.ID = strings.Repeat("a", 65) })}),
		"slash in id":       gameCoinBody(t, GameCoinBatch{Game: "shovey", Events: change(func(c *GameCoinChange) { c.ID = "a/b" })}),
		"uppercase reason":  gameCoinBody(t, GameCoinBatch{Game: "shovey", Events: change(func(c *GameCoinChange) { c.Reason = "Play" })}),
		"huge gain":         gameCoinBody(t, GameCoinBatch{Game: "shovey", Events: change(func(c *GameCoinChange) { c.Amount = GameCoinAmountLimit + 1 })}),
		"huge loss":         gameCoinBody(t, GameCoinBatch{Game: "shovey", Events: change(func(c *GameCoinChange) { c.Amount = -GameCoinAmountLimit - 1 })}),
		"negative balance":  gameCoinBody(t, GameCoinBatch{Game: "shovey", Events: change(func(c *GameCoinChange) { c.Balance = -1 })}),
		"huge balance":      gameCoinBody(t, GameCoinBatch{Game: "shovey", Events: change(func(c *GameCoinChange) { c.Balance = GameCoinBalanceLimit + 1 })}),
		"ancient time":      gameCoinBody(t, GameCoinBatch{Game: "shovey", Events: change(func(c *GameCoinChange) { c.OccurredAt = GameCoinEarliestTime - 1 })}),
		"future time":       gameCoinBody(t, GameCoinBatch{Game: "shovey", Events: change(func(c *GameCoinChange) { c.OccurredAt = now + 2*GameCoinFutureSlack })}),
		"milliseconds":      gameCoinBody(t, GameCoinBatch{Game: "shovey", Events: change(func(c *GameCoinChange) { c.OccurredAt = now * 1000 })}),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			gameCoinPost(t, handler, player.Token, body, http.StatusBadRequest)
		})
	}
	for _, query := range []string{"", "game=Shovey", "game=shovey&limit=0", "game=shovey&limit=101", "game=shovey&limit=x", "game=shovey&before=abc", "game=shovey&before=-1:a", "game=shovey&before=5:A"} {
		gameCoinGet(t, handler, player.Token, query, http.StatusBadRequest)
	}
	var count int
	if err := store.Database.QueryRow("SELECT COUNT(*) FROM game_coin_events").Scan(&count); err != nil || count != 0 {
		t.Fatalf("rejected events were stored: %d %v", count, err)
	}
}

func TestGameCoinLogStoresReplaysAndPagesPerAccount(t *testing.T) {
	server, _, _ := testServer(t)
	handler := server.Routes()
	player := newTestIdentity(t, handler, 0xc2)
	other := newTestIdentity(t, handler, 0xc3)
	now := time.Now().Unix()
	first := GameCoinBatch{Game: "shovey", Events: []GameCoinChange{
		{ID: "phone:1", Amount: 20, Reason: "guest", Balance: 20, OccurredAt: now - 30},
		{ID: "phone:2", Amount: 15, Reason: "play", Balance: 35, OccurredAt: now - 20},
	}}
	stored := gameCoinPost(t, handler, player.Token, gameCoinBody(t, first), http.StatusOK)
	if stored.Stored != 2 || stored.Known != 0 {
		t.Fatalf("first batch: %#v", stored)
	}
	changed := first
	changed.Events = append([]GameCoinChange{}, first.Events...)
	changed.Events[1].Amount = -35
	changed.Events[1].Balance = 0
	changed.Events = append(changed.Events, GameCoinChange{ID: "laptop:1", Amount: -10, Reason: "shop", Balance: 25, OccurredAt: now - 10})
	stored = gameCoinPost(t, handler, player.Token, gameCoinBody(t, changed), http.StatusOK)
	if stored.Stored != 1 || stored.Known != 2 {
		t.Fatalf("replayed batch: %#v", stored)
	}
	stored = gameCoinPost(t, handler, other.Token, gameCoinBody(t, first), http.StatusOK)
	if stored.Stored != 2 || stored.Known != 0 {
		t.Fatalf("another account shares ids: %#v", stored)
	}
	wurm := GameCoinBatch{Game: "wurm", Events: []GameCoinChange{gameCoinChangeAt("phone:1", 3, 3, now)}}
	stored = gameCoinPost(t, handler, player.Token, gameCoinBody(t, wurm), http.StatusOK)
	if stored.Stored != 1 {
		t.Fatalf("another game shares ids: %#v", stored)
	}

	page := gameCoinGet(t, handler, player.Token, "game=shovey&limit=2", http.StatusOK)
	if page.Game != "shovey" || len(page.Events) != 2 || page.Events[0].ID != "laptop:1" || page.Events[1].ID != "phone:2" {
		t.Fatalf("first page: %#v", page)
	}
	if page.Events[1].Amount != 15 || page.Events[1].Balance != 35 || page.Events[1].CreatedAt < now {
		t.Fatalf("a replay changed a stored event: %#v", page.Events[1])
	}
	if page.NextBefore == "" {
		t.Fatal("first page has no cursor")
	}
	page = gameCoinGet(t, handler, player.Token, "game=shovey&limit=2&before="+page.NextBefore, http.StatusOK)
	if len(page.Events) != 1 || page.Events[0].ID != "phone:1" || page.Events[0].Reason != "guest" || page.NextBefore != "" {
		t.Fatalf("last page: %#v", page)
	}
	page = gameCoinGet(t, handler, other.Token, "game=shovey", http.StatusOK)
	if len(page.Events) != 2 || page.Events[0].ID != "phone:2" || page.Events[0].Amount != 15 {
		t.Fatalf("other account log: %#v", page)
	}
	page = gameCoinGet(t, handler, player.Token, "game=missing", http.StatusOK)
	if page.Events == nil || len(page.Events) != 0 || page.NextBefore != "" {
		t.Fatalf("empty log: %#v", page)
	}
}

func TestGameCoinLogRefusesBatchWhenFull(t *testing.T) {
	server, store, _ := testServer(t)
	handler := server.Routes()
	player := newTestIdentity(t, handler, 0xc4)
	now := time.Now().Unix()
	transaction, err := store.Database.Begin()
	if err != nil {
		t.Fatal(err)
	}
	statement, err := transaction.Prepare("INSERT INTO game_coin_events(account_id,game,id,amount,reason,balance,occurred_at,created_at) VALUES(?1,'shovey',?2,1,'play',?3,?4,?4)")
	if err != nil {
		t.Fatal(err)
	}
	for index := 0; index < GameCoinRowsPerGame-1; index++ {
		if _, err := statement.Exec(player.UserID, fmt.Sprintf("seed-%d", index), index, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := statement.Close(); err != nil {
		t.Fatal(err)
	}
	if err := transaction.Commit(); err != nil {
		t.Fatal(err)
	}
	two := GameCoinBatch{Game: "shovey", Events: []GameCoinChange{gameCoinChangeAt("late-1", 1, 1, now), gameCoinChangeAt("late-2", 1, 2, now)}}
	response := tokenJSONRequest(t, handler, http.MethodPost, "/api/v1/game-coins", player.Token, gameCoinBody(t, two))
	if response.Code != http.StatusRequestEntityTooLarge || !strings.Contains(response.Body.String(), "coin log full") {
		t.Fatalf("over-limit batch: %d %s", response.Code, response.Body.String())
	}
	var count int
	if err := store.Database.QueryRow("SELECT COUNT(*) FROM game_coin_events WHERE id LIKE 'late-%'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("a refused batch stored %d events: %v", count, err)
	}
	one := GameCoinBatch{Game: "shovey", Events: two.Events[:1]}
	if stored := gameCoinPost(t, handler, player.Token, gameCoinBody(t, one), http.StatusOK); stored.Stored != 1 {
		t.Fatalf("last free row: %#v", stored)
	}
	if stored := gameCoinPost(t, handler, player.Token, gameCoinBody(t, one), http.StatusOK); stored.Known != 1 {
		t.Fatalf("replay into a full log: %#v", stored)
	}
	gameCoinPost(t, handler, player.Token, gameCoinBody(t, two), http.StatusRequestEntityTooLarge)
	other := GameCoinBatch{Game: "wurm", Events: two.Events}
	if stored := gameCoinPost(t, handler, player.Token, gameCoinBody(t, other), http.StatusOK); stored.Stored != 2 {
		t.Fatalf("a full game blocked another game: %#v", stored)
	}
}

func TestGameCoinLogIsExportedAndDeletedWithAccount(t *testing.T) {
	server, store, _ := testServer(t)
	handler := server.Routes()
	player := newTestIdentity(t, handler, 0xc5)
	other := newTestIdentity(t, handler, 0xc6)
	now := time.Now().Unix()
	batch := GameCoinBatch{Game: "shovey", Events: []GameCoinChange{gameCoinChangeAt("phone:1", 20, 20, now)}}
	gameCoinPost(t, handler, player.Token, gameCoinBody(t, batch), http.StatusOK)
	gameCoinPost(t, handler, other.Token, gameCoinBody(t, batch), http.StatusOK)

	exported := accountExportExport(store.Database, t.Context(), player.UserID)
	rows := exported.Value.Tables["game_coin_events"]
	if exported.Error != nil || len(rows) != 1 {
		t.Fatalf("coin log export: %#v", exported)
	}
	row := rows[0]
	if row["game"] != "shovey" || row["id"] != "phone:1" || row["reason"] != "play" || fmt.Sprint(row["amount"]) != "20" || fmt.Sprint(row["balance"]) != "20" {
		t.Fatalf("exported row: %#v", row)
	}
	if _, present := row["account_id"]; present {
		t.Fatal("export repeats the account id")
	}

	if err := store.DeleteAccount(t.Context(), player.UserID); err != nil {
		t.Fatal(err)
	}
	var mine, theirs int
	if err := store.Database.QueryRow("SELECT COUNT(*) FROM game_coin_events WHERE account_id=?1", player.UserID).Scan(&mine); err != nil {
		t.Fatal(err)
	}
	if err := store.Database.QueryRow("SELECT COUNT(*) FROM game_coin_events WHERE account_id=?1", other.UserID).Scan(&theirs); err != nil {
		t.Fatal(err)
	}
	if mine != 0 || theirs != 1 {
		t.Fatalf("after deletion: deleted account %d rows, other account %d rows", mine, theirs)
	}
}
