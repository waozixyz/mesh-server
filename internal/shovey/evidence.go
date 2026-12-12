// Package shovey validates the game evidence submitted for Shovey island rewards.
package shovey

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"mesh/internal/dbutil"
	"mesh/internal/wire"
)

type MapRevision struct {
	Level   int32  `json:"level"`
	MapHash string `json:"map_hash"`
	Map     string `json:"map"`
}

type MapRegistration struct {
	Game          string        `json:"game"`
	SourceVersion string        `json:"source_version"`
	Maps          []MapRevision `json:"maps"`
}

type Completion struct {
	Game             string `json:"game"`
	Level            int32  `json:"level"`
	MapHash          string `json:"map_hash"`
	Moves            int32  `json:"moves"`
	Actions          string `json:"actions"`
	Trace            string `json:"trace"`
	EvidenceComplete bool   `json:"evidence_complete"`
}

type EvidenceResult struct {
	ID      string `json:"id"`
	Created bool   `json:"created"`
	Invalid bool   `json:"-"`
	Error   error  `json:"-"`
}

type EvidenceHistory struct {
	Completions []Completion `json:"completions"`
	Map         string       `json:"map"`
	NextOffset  int32        `json:"next_offset"`
	Error       error        `json:"-"`
}

type Eligibility struct {
	Eligible bool
	Error    error
}

var InsertMap = "INSERT INTO game_maps(game,level,map_hash,map,created_at) VALUES(?1,?2,?3,?4,?5) ON CONFLICT DO NOTHING"
var ReadMap = "SELECT map FROM game_maps WHERE game=?1 AND level=?2 AND map_hash=?3"
var InsertSource = "INSERT INTO game_map_sources(game,level,map_hash,source_version,created_at) VALUES(?1,?2,?3,?4,?5) ON CONFLICT DO NOTHING"
var InsertCompletion = "INSERT INTO game_completions(account_id,id,game,level,map_hash,moves,actions,trace,evidence_complete,payload,created_at) VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11) ON CONFLICT DO NOTHING"
var ReadHistory = "SELECT c.payload,m.map FROM game_completions c JOIN game_maps m USING(game,level,map_hash) WHERE c.account_id=?1 AND c.game=?2 AND c.level=?3 AND c.map_hash=?4 ORDER BY c.moves,c.created_at,c.id LIMIT 16 OFFSET ?5"
var ReadEligibility = "WITH RECURSIVE levels(level) AS (SELECT 1 UNION ALL SELECT level+1 FROM levels WHERE level<?2) SELECT COUNT(*) FROM levels WHERE EXISTS(SELECT 1 FROM game_completions c WHERE c.account_id=?1 AND c.game='shovey.classic' AND c.level=levels.level AND c.evidence_complete=1 AND c.moves>=10)"

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:32:32])
}

func gameEvidenceDigit(octet uint8) int32 {
	if octet >= 48 && octet <= 57 {
		return int32(octet) - 48
	}
	if octet >= 97 && octet <= 102 {
		return int32(octet) - 87
	}
	return -1
}

func byteAt(value string, offset int32) int32 {
	return (gameEvidenceDigit(value[offset]) * 16) + gameEvidenceDigit(value[(offset+1)])
}

func hexText(value string, size int32) bool {
	if int64(len(value)) != int64(size) {
		return false
	}
	for index := int64(0); index < int64(len(value)); index++ {
		octet := value[index]
		if gameEvidenceDigit(octet) < 0 {
			return false
		}
	}
	return true
}

func solid(kind int32) bool {
	return kind == 12 || kind == 63 || kind == 76 || kind == 84 || (kind >= 95 && kind <= 98) || kind == 106 || kind == 122 || (kind >= 139 && kind <= 142)
}

func gameEvidenceMovable(kind int32) bool {
	return (kind >= 1 && kind <= 3) || kind == 9 || kind == 19 || kind == 28 || (kind >= 36 && kind <= 38) || kind == 40 || (kind >= 44 && kind <= 46) || (kind >= 53 && kind <= 55) || kind == 72
}

func ground(entries string, cell int32) int32 {
	kind := byteAt(entries, cell*2)
	if kind != 0 && kind != 10 && !gameEvidenceMovable(kind) {
		return kind
	}
	return byteAt(entries, 480+(cell*2))
}

func blocked(entries string, cell int32) bool {
	return solid(ground(entries, cell)) || solid(byteAt(entries, 960+(cell*2)))
}

func portal(kind int32) bool {
	return kind == 8 || (kind >= 85 && kind <= 87)
}

func adjacent(first int32, second int32) bool {
	if first == second-12 || first == second+12 {
		return true
	}
	return first/12 == second/12 && (first == second-1 || first == second+1)
}

func portalPair(entries string, first int32, second int32) bool {
	kind := ground(entries, first)
	if first == second || !portal(kind) || ground(entries, second) != kind {
		return false
	}
	var count int32 = 0
	for cell := int32(0); cell <= 239; cell++ {
		if ground(entries, cell) == kind {
			count++
		}
	}
	return count == 2
}

func MapHash(game string, level int32, entries string) string {
	if game != "shovey.classic" || level < 1 || level > 4096 || !hexText(entries, 1440) {
		return ""
	}
	parts := []string{game, ".map.v1\n", strconv.FormatInt(int64(level), 10), "\n", entries}
	return digest(strings.Join(parts, ""))
}

func ValidateRegistration(registration MapRegistration) error {
	if registration.Game != "shovey.classic" || len(registration.SourceVersion) < 1 || len(registration.SourceVersion) > 128 || len(registration.Maps) < 1 || len(registration.Maps) > 512 {
		return errors.New("invalid map registration")
	}
	for _, entries := range registration.Maps {
		if !hexText(entries.MapHash, 64) || MapHash(registration.Game, entries.Level, entries.Map) != entries.MapHash {
			return errors.New("map hash does not match its exact version")
		}
		var players int32 = 0
		for cell := int32(0); cell <= 239; cell++ {
			if byteAt(entries.Map, cell*2) == 10 {
				players++
			}
		}
		if players != 1 {
			return errors.New("map must have one starting player")
		}
	}
	return nil
}

func Register(database *sql.DB, ctx context.Context, registration MapRegistration) error {
	validation := ValidateRegistration(registration)
	if validation != nil {
		return validation
	}
	opened := dbutil.Begin(database, ctx, nil)
	if opened.Error != nil {
		return opened.Error
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	for _, entries := range registration.Maps {
		arguments := []any{registration.Game, entries.Level, entries.MapHash, entries.Map, time.Now().Unix()}
		inserted := dbutil.ExecTx(transaction, ctx, "INSERT INTO game_maps(game,level,map_hash,map,created_at) VALUES(?1,?2,?3,?4,?5) ON CONFLICT DO NOTHING", arguments)
		if inserted.Error != nil {
			return inserted.Error
		}
		existing := ""
		destinations := [1]any{&existing}
		err := transaction.QueryRowContext(ctx, "SELECT map FROM game_maps WHERE game=?1 AND level=?2 AND map_hash=?3", arguments[:3:3]...).Scan(destinations[:1:1]...)
		if err != nil {
			return err
		}
		if existing != entries.Map {
			return errors.New("immutable map conflict")
		}
		source := []any{registration.Game, entries.Level, entries.MapHash, registration.SourceVersion, time.Now().Unix()}
		written := dbutil.ExecTx(transaction, ctx, "INSERT INTO game_map_sources(game,level,map_hash,source_version,created_at) VALUES(?1,?2,?3,?4,?5) ON CONFLICT DO NOTHING", source)
		if written.Error != nil {
			return written.Error
		}
	}
	return transaction.Commit()
}

func Validate(completion Completion, entries string) error {
	if completion.Game != "shovey.classic" || completion.Level < 1 || completion.Level > 4096 || !hexText(completion.MapHash, 64) || MapHash(completion.Game, completion.Level, entries) != completion.MapHash || completion.Moves < 1 || len(completion.Actions) < 1 || len(completion.Actions) > 60000 || len(completion.Trace) < 2 || len(completion.Trace) > 240000 || int64(len(completion.Trace))%2 != 0 || !hexText(completion.Trace, int32(int64(len(completion.Trace)))) {
		return errors.New("invalid completion evidence")
	}
	for _, action := range completion.Actions {
		if action != 48 && action != 49 && action != 50 && action != 51 && action != 102 && action != 116 {
			return errors.New("invalid completion action")
		}
	}
	var previous int32 = -1
	var steps int32 = 0
	for offset := range int32(int64(len(completion.Trace))) / 2 {
		cell := byteAt(completion.Trace, offset*2)
		if cell > 239 || blocked(entries, cell) {
			return errors.New("completion crosses an immovable solid")
		}
		if previous < 0 {
			if completion.EvidenceComplete && byteAt(entries, cell*2) != 10 {
				return errors.New("complete evidence must start at the original player")
			}
		} else {
			portal := portalPair(entries, previous, cell)
			if !adjacent(previous, cell) && !portal {
				return errors.New("completion contains an impossible jump")
			}
			if !portal {
				steps++
			}
		}
		previous = cell
	}
	if completion.EvidenceComplete {
		home := byteAt(entries, previous*2)
		if home != 7 && home != 148 {
			return errors.New("complete evidence must finish at home")
		}
		if completion.Moves < steps || int64(completion.Moves) > int64(steps)+int64(len(completion.Actions)) {
			return errors.New("move count contradicts recorded actions and cells")
		}
		if !rulesVerify(completion.Level, entries, completion.Actions, completion.Trace, completion.Moves) {
			return errors.New("completion actions do not replay to a win")
		}
	}
	return nil
}

func Put(database *sql.DB, ctx context.Context, account string, completion Completion) EvidenceResult {
	var result EvidenceResult
	arguments := [3]any{completion.Game, completion.Level, completion.MapHash}
	entries := ""
	destinations := [1]any{&entries}
	result.Error = database.QueryRowContext(ctx, "SELECT map FROM game_maps WHERE game=?1 AND level=?2 AND map_hash=?3", arguments[:3:3]...).Scan(destinations[:1:1]...)
	if result.Error != nil {
		result.Invalid = errors.Is(result.Error, sql.ErrNoRows)
		return result
	}
	result.Error = Validate(completion, entries)
	if result.Error != nil {
		result.Invalid = true
		return result
	}
	encoded := wire.MarshalJSON(completion)
	result.Error = encoded.Error
	if result.Error != nil {
		return result
	}
	result.ID = digest(string(encoded.Value))
	values := [11]any{account, result.ID, completion.Game, completion.Level, completion.MapHash, completion.Moves, completion.Actions, completion.Trace, completion.EvidenceComplete, string(encoded.Value), time.Now().Unix()}
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		result.Error = err
		return result
	}
	defer dbutil.IgnoreCleanupError(tx.Rollback)
	written := dbutil.ExecTx(tx, ctx, "INSERT INTO game_completions(account_id,id,game,level,map_hash,moves,actions,trace,evidence_complete,payload,created_at) VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11) ON CONFLICT DO NOTHING", values[:11:11])
	result.Error = written.Error
	if result.Error == nil {
		affected := dbutil.RowsAffected(written.Value)
		result.Error = affected.Error
		result.Created = affected.Value > 0
	}
	if result.Error == nil {
		result.Error = tx.Commit()
	}
	return result
}

func History(database *sql.DB, ctx context.Context, account string, game string, level int32, hash string, offset int32) EvidenceHistory {
	var result EvidenceHistory
	result.Completions = make([]Completion, 0)
	if game != "shovey.classic" || level < 1 || level > 4096 || !hexText(hash, 64) || offset < 0 {
		result.Error = errors.New("invalid history query")
		return result
	}
	values := []any{account, game, level, hash, offset}
	queried := dbutil.Query(database, ctx, "SELECT c.payload,m.map FROM game_completions c JOIN game_maps m USING(game,level,map_hash) WHERE c.account_id=?1 AND c.game=?2 AND c.level=?3 AND c.map_hash=?4 ORDER BY c.moves,c.created_at,c.id LIMIT 16 OFFSET ?5", values)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	for rows.Next() {
		payload := ""
		destinations := []any{&payload, &result.Map}
		result.Error = rows.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		var completion Completion
		result.Error = json.Unmarshal([]byte(payload), &completion)
		if result.Error != nil {
			return result
		}
		result.Completions = append(result.Completions, completion)
	}
	result.Error = rows.Err()
	result.NextOffset = offset + int32(int64(len(result.Completions)))
	return result
}

func Eligible(database *sql.DB, ctx context.Context, account string, reward string) Eligibility {
	var result Eligibility
	var required int64
	if reward == "shovey.secret-chest" {
		required = 28
	} else {
		var maximumLength int64
		if reward == "shovey.campaign-complete" {
			maximumLength = 175
		} else {
			maximumLength = 0
		}
		required = maximumLength
	}
	if required == 0 {
		return result
	}
	var completed int32 = 0
	arguments := [2]any{account, required}
	destinations := [1]any{&completed}
	result.Error = database.QueryRowContext(ctx, "WITH RECURSIVE levels(level) AS (SELECT 1 UNION ALL SELECT level+1 FROM levels WHERE level<?2) SELECT COUNT(*) FROM levels WHERE EXISTS(SELECT 1 FROM game_completions c WHERE c.account_id=?1 AND c.game='shovey.classic' AND c.level=levels.level AND c.evidence_complete=1 AND c.moves>=10)", arguments[:2:2]...).Scan(destinations[:1:1]...)
	result.Eligible = result.Error == nil && int64(completed) == required
	return result
}
