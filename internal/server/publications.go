package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"mesh/internal/dbutil"
	"mesh/internal/protocol"
	"mesh/internal/settings"
)

type PublicationAuthor struct {
	Alias    string `json:"alias"`
	PublicId string `json:"public_id"`
}

type PublicationMeta struct {
	ID         string            `json:"id"`
	Author     PublicationAuthor `json:"author"`
	Format     string            `json:"format"`
	Title      string            `json:"title"`
	Levels     int64             `json:"levels"`
	Visibility string            `json:"visibility"`
	UpdatedAt  int64             `json:"updated_at"`
	Mine       bool              `json:"mine"`
}

type PublicationDraft struct {
	ID         string          `json:"id"`
	Format     string          `json:"format"`
	Title      string          `json:"title"`
	Visibility string          `json:"visibility"`
	Document   json.RawMessage `json:"document"`
}

type PublicationResult struct {
	Value    PublicationMeta
	Document json.RawMessage
	Status   int
	Storage  AccountStorage
	Error    error
}

type PublicationListResult struct {
	Value []PublicationMeta
	Error error
}

type PublicationOwner struct {
	Value string
	Found bool
	Error error
}

type PublicationCount struct {
	Value int64
	Error error
}

const MaximumPublicationTitleBytes = 80
const MaximumPublicationFormatBytes = 64

var PublicationColumns = "SELECT p.id,p.author,COALESCE(u.alias,''),p.format,p.title,p.levels,p.visibility,p.updated_at"
var PublicationSource = " FROM server_publications p JOIN server_users u ON u.user_id_hash=p.author"
var PublicationOrder = " ORDER BY p.updated_at DESC,p.rowid DESC LIMIT 50"

func publicationsRefusal(status int, message string) PublicationResult {
	var result PublicationResult
	result.Status = status
	result.Error = errors.New(message)
	return result
}

func publicationsFailed(err error) PublicationResult {
	var result PublicationResult
	result.Error = err
	return result
}

func publicationsValidVisibility(value string) bool {
	return value == "public" || value == "friends" || value == "private"
}

func publicationsValidTitle(value string) bool {
	if len(value) < 1 || len(value) > 80 || strings.TrimSpace(value) == "" || !utf8.ValidString(value) {
		return false
	}
	var index int64 = 0
	for index < int64(len(value)) {
		octet := value[index]
		if octet < 32 || octet == 127 {
			return false
		}
		if octet == 194 && index+1 < int64(len(value)) {
			next := value[(index + 1)]
			if next >= 128 && next <= 159 {
				return false
			}
		}
		index++
	}
	return true
}

func publicationsValidPublicationID(value string) bool {
	if len(value) != 32 {
		return false
	}
	for offsetIndex := int64(0); offsetIndex < int64(len(value)); offsetIndex++ {
		octet := value[offsetIndex]
		if (octet < 48 || octet > 57) && (octet < 97 || octet > 102) {
			return false
		}
	}
	return true
}

func publicationsValidDocument(document json.RawMessage) bool {
	bytes := []byte(document)
	return len(bytes) > 0 && bytes[0] == 123
}

func publicationsMetaDestinations(meta *PublicationMeta) [8]any {
	var values [8]any
	values[0] = &meta.ID
	values[1] = &meta.Author.PublicId
	values[2] = &meta.Author.Alias
	values[3] = &meta.Format
	values[4] = &meta.Title
	values[5] = &meta.Levels
	values[6] = &meta.Visibility
	values[7] = &meta.UpdatedAt
	return values
}

func publicationsVisible(transaction *sql.Tx, ctx context.Context, viewer string, author string, visibility string) bool {
	if viewer == author || visibility == "public" {
		return true
	}
	if visibility == "friends" {
		return friendStoreAreFriends(transaction, ctx, viewer, author)
	}
	return false
}

func publicationsAuthorOf(transaction *sql.Tx, ctx context.Context, id string) PublicationOwner {
	var result PublicationOwner
	arguments := [1]any{id}
	destinations := [1]any{&result.Value}
	row := transaction.QueryRowContext(ctx, "SELECT author FROM server_publications WHERE id=?1", arguments[:1:1]...)
	result.Error = row.Scan(destinations[:1:1]...)
	if errors.Is(result.Error,
		sql.ErrNoRows) {
		result.Error = nil
		return result
	}
	result.Found = result.Error == nil
	return result
}

func publicationsLevels(transaction *sql.Tx, ctx context.Context, document string) PublicationCount {
	var result PublicationCount
	arguments := [1]any{document}
	destinations := [1]any{&result.Value}
	row := transaction.QueryRowContext(ctx, "SELECT CASE WHEN json_type(?1,'$.levels')='array' THEN json_array_length(?1,'$.levels') ELSE 0 END", arguments[:1:1]...)
	result.Error = row.Scan(destinations[:1:1]...)
	return result
}

func publicationsReadMeta(transaction *sql.Tx, ctx context.Context, viewer string, id string) PublicationResult {
	var result PublicationResult
	parts := [3]string{"SELECT p.id,p.author,COALESCE(u.alias,''),p.format,p.title,p.levels,p.visibility,p.updated_at", " FROM server_publications p JOIN server_users u ON u.user_id_hash=p.author", " WHERE p.id=?1"}
	arguments := [1]any{id}
	destinations := publicationsMetaDestinations(&result.Value)
	row := transaction.QueryRowContext(ctx, strings.Join(parts[:3:3], ""), arguments[:1:1]...)
	result.Error = row.Scan(destinations[:8:8]...)
	result.Value.Mine = result.Value.Author.PublicId == viewer
	return result
}

func publicationsReadList(transaction *sql.Tx, ctx context.Context, viewer string, query string, arguments []any) PublicationListResult {
	var result PublicationListResult
	result.Value = make([]PublicationMeta, 0)
	queried := dbutil.QueryTx(transaction, ctx, query, arguments)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(queried.Value.Close)
	for queried.Value.Next() {
		var meta PublicationMeta
		destinations := publicationsMetaDestinations(&meta)
		result.Error = queried.Value.Scan(destinations[:8:8]...)
		if result.Error != nil {
			return result
		}
		meta.Mine = meta.Author.PublicId == viewer
		result.Value = append(result.Value, meta)
	}
	result.Error = queried.Value.Err()
	return result
}

func publicationsValidFormat(value string) bool {
	if len(value) < 1 || len(value) > 64 {
		return false
	}
	for offsetIndex := int64(0); offsetIndex < int64(len(value)); offsetIndex++ {
		octet := value[offsetIndex]
		lower := octet >= 97 && octet <= 122
		digit := octet >= 48 && octet <= 57
		mark := octet == 46 || octet == 45
		if !lower && !digit && !mark {
			return false
		}
	}
	return true
}

func publicationsPublish(database *sql.DB, ctx context.Context, configuration settings.Config, author string, draft PublicationDraft) PublicationResult {
	if !publicationsValidFormat(draft.Format) || !publicationsValidTitle(draft.Title) || !publicationsValidVisibility(draft.Visibility) || !publicationsValidDocument(draft.Document) {
		return publicationsRefusal(400, "invalid publication")
	}
	replacing := draft.ID != ""
	if replacing && !publicationsValidPublicationID(draft.ID) {
		return publicationsRefusal(404, "publication not found")
	}
	opened := dbutil.Begin(database, ctx, nil)
	if opened.Error != nil {
		return publicationsFailed(opened.Error)
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	id := draft.ID
	if replacing {
		owner := publicationsAuthorOf(transaction, ctx, id)
		if owner.Error != nil {
			return publicationsFailed(owner.Error)
		}
		if !owner.Found || owner.Value != author {
			return publicationsRefusal(404, "publication not found")
		}
	} else {
		generated := protocol.ResourceIdNew()
		if generated.Error != nil {
			return publicationsFailed(generated.Error)
		}
		id = generated.Value
	}
	now := time.Now().Unix()
	before := accountStorageUsedTx(transaction, ctx, author)
	if before.Error != nil {
		return publicationsFailed(before.Error)
	}
	limit := storagePlanLimitTx(transaction, ctx, author, configuration.AccountStorageLimitBytes, configuration.StoragePlansEnabled, now)
	if limit.Error != nil {
		return publicationsFailed(limit.Error)
	}
	document := string([]byte(draft.Document))
	levels := publicationsLevels(transaction, ctx, document)
	if levels.Error != nil {
		return publicationsRefusal(400, "invalid publication")
	}
	arguments := [8]any{id, author, draft.Format, draft.Title, draft.Visibility, levels.Value, document, now}
	statement := "INSERT INTO server_publications(id,author,format,title,visibility,levels,document,created_at,updated_at) VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?8)"
	if replacing {
		statement = "UPDATE server_publications SET format=?3,title=?4,visibility=?5,levels=?6,document=?7,updated_at=?8 WHERE id=?1 AND author=?2"
	}
	written := dbutil.ExecTx(transaction, ctx, statement, arguments[:8:8])
	if written.Error != nil {
		return publicationsFailed(written.Error)
	}
	after := accountStorageUsedTx(transaction, ctx, author)
	if after.Error != nil {
		return publicationsFailed(after.Error)
	}
	if accountStorageExceeds(before.Value, after.Value, limit.Value) {
		var refused PublicationResult
		refused.Status = 413
		refused.Error = ErrStorageFull
		refused.Storage = accountStorageReport(before.Value, limit.Value)
		return refused
	}
	result := publicationsReadMeta(transaction, ctx, author, id)
	if result.Error != nil {
		return result
	}
	result.Error = transaction.Commit()
	return result
}

func publicationsUnpublish(database *sql.DB, ctx context.Context, author string, id string) PublicationResult {
	if !publicationsValidPublicationID(id) {
		return publicationsRefusal(404, "publication not found")
	}
	opened := dbutil.Begin(database, ctx, nil)
	if opened.Error != nil {
		return publicationsFailed(opened.Error)
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	owner := publicationsAuthorOf(transaction, ctx, id)
	if owner.Error != nil {
		return publicationsFailed(owner.Error)
	}
	if !owner.Found || owner.Value != author {
		return publicationsRefusal(404, "publication not found")
	}
	arguments := []any{id, author}
	removed := dbutil.ExecTx(transaction, ctx, "DELETE FROM server_publications WHERE id=?1 AND author=?2", arguments)
	if removed.Error != nil {
		return publicationsFailed(removed.Error)
	}
	var result PublicationResult
	result.Error = transaction.Commit()
	return result
}

func publicationsRecent(database *sql.DB, ctx context.Context, viewer string, format string) PublicationListResult {
	opened := dbutil.Begin(database, ctx, nil)
	if opened.Error != nil {
		var result PublicationListResult
		result.Error = opened.Error
		return result
	}
	defer dbutil.IgnoreCleanupError(opened.Value.Rollback)
	parts := [4]string{"SELECT p.id,p.author,COALESCE(u.alias,''),p.format,p.title,p.levels,p.visibility,p.updated_at", " FROM server_publications p JOIN server_users u ON u.user_id_hash=p.author", " WHERE p.visibility='public' AND (?1='' OR p.format=?1)", " ORDER BY p.updated_at DESC,p.rowid DESC LIMIT 50"}
	arguments := []any{format}
	return publicationsReadList(opened.Value, ctx, viewer, strings.Join(parts[:4:4], ""), arguments)
}

func publicationsByAuthor(database *sql.DB, ctx context.Context, viewer string, author string, format string) PublicationListResult {
	opened := dbutil.Begin(database, ctx, nil)
	if opened.Error != nil {
		var result PublicationListResult
		result.Error = opened.Error
		return result
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	mine := viewer == author
	friends := !mine && friendStoreAreFriends(transaction, ctx, viewer, author)
	parts := [4]string{"SELECT p.id,p.author,COALESCE(u.alias,''),p.format,p.title,p.levels,p.visibility,p.updated_at", " FROM server_publications p JOIN server_users u ON u.user_id_hash=p.author", " WHERE p.author=?1 AND (?2='' OR p.format=?2) AND (p.visibility='public' OR (p.visibility='friends' AND ?3) OR ?4)", " ORDER BY p.updated_at DESC,p.rowid DESC LIMIT 50"}
	arguments := []any{author, format, friends, mine}
	return publicationsReadList(transaction, ctx, viewer, strings.Join(parts[:4:4], ""), arguments)
}

func publicationsFetch(database *sql.DB, ctx context.Context, viewer string, id string) PublicationResult {
	if !publicationsValidPublicationID(id) {
		return publicationsRefusal(404, "publication not found")
	}
	opened := dbutil.Begin(database, ctx, nil)
	if opened.Error != nil {
		return publicationsFailed(opened.Error)
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	result := publicationsReadMeta(transaction, ctx, viewer, id)
	if errors.Is(result.Error, sql.ErrNoRows) {
		return publicationsRefusal(404, "publication not found")
	}
	if result.Error != nil {
		return result
	}
	if !publicationsVisible(transaction, ctx, viewer, result.Value.Author.PublicId, result.Value.Visibility) {
		return publicationsRefusal(404, "publication not found")
	}
	document := ""
	arguments := [1]any{id}
	destinations := [1]any{&document}
	row := transaction.QueryRowContext(ctx, "SELECT document FROM server_publications WHERE id=?1", arguments[:1:1]...)
	result.Error = row.Scan(destinations[:1:1]...)
	if result.Error != nil {
		return result
	}
	result.Document = json.RawMessage([]byte(document))
	return result
}
