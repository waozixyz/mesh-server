package main

import (
	"strings"
	"unicode/utf8"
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
	ID         string  `json:"id"`
	Format     string  `json:"format"`
	Title      string  `json:"title"`
	Visibility string  `json:"visibility"`
	Document   RawJSON `json:"document"`
}

type PublicationResult struct {
	Value    PublicationMeta
	Document RawJSON
	Status   int
	Storage  AccountStorage
	Error    Error
}

type PublicationListResult struct {
	Value []PublicationMeta
	Error Error
}

type PublicationOwner struct {
	Value string
	Found bool
	Error Error
}

type PublicationCount struct {
	Value int64
	Error Error
}

const MaximumPublicationTitleBytes = 80
const MaximumPublicationFormatBytes = 64

var PublicationColumns = "SELECT p.id,p.author,COALESCE(u.alias,''),p.format,p.title,p.levels,p.visibility,p.updated_at"
var PublicationSource = " FROM server_publications p JOIN server_users u ON u.user_id_hash=p.author"
var PublicationOrder = " ORDER BY p.updated_at DESC,p.rowid DESC LIMIT 50"

func publicationsRefusal(status int, message string) PublicationResult {
	var result PublicationResult
	result.Status = status
	result.Error = errorsNew(message)
	return result
}

func publicationsFailed(err Error) PublicationResult {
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
	for it_index := int64(0); it_index < int64(len(value)); it_index++ {
		octet := value[it_index]
		if (octet < 48 || octet > 57) && (octet < 97 || octet > 102) {
			return false
		}
	}
	return true
}

func publicationsValidDocument(document RawJSON) bool {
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

func publicationsVisible(transaction *SQLTransaction, context Context, viewer string, author string, visibility string) bool {
	if viewer == author || visibility == "public" {
		return true
	}
	if visibility == "friends" {
		return friendStoreAreFriends(transaction, context, viewer, author)
	}
	return false
}

func publicationsAuthorOf(transaction *SQLTransaction, context Context, id string) PublicationOwner {
	var result PublicationOwner
	arguments := [1]any{id}
	destinations := [1]any{&result.Value}
	row := sqlQueryRowTx(transaction, context, "SELECT author FROM server_publications WHERE id=?1", arguments[:1:1])
	result.Error = sqlScanRow(row, destinations[:1:1])
	if errorsIs(result.Error,
		sqlNoRows()) {
		result.Error = nil
		return result
	}
	result.Found = result.Error == nil
	return result
}

func publicationsLevels(transaction *SQLTransaction, context Context, document string) PublicationCount {
	var result PublicationCount
	arguments := [1]any{document}
	destinations := [1]any{&result.Value}
	row := sqlQueryRowTx(transaction, context, "SELECT CASE WHEN json_type(?1,'$.levels')='array' THEN json_array_length(?1,'$.levels') ELSE 0 END", arguments[:1:1])
	result.Error = sqlScanRow(row, destinations[:1:1])
	return result
}

func publicationsReadMeta(transaction *SQLTransaction, context Context, viewer string, id string) PublicationResult {
	var result PublicationResult
	parts := [3]string{"SELECT p.id,p.author,COALESCE(u.alias,''),p.format,p.title,p.levels,p.visibility,p.updated_at", " FROM server_publications p JOIN server_users u ON u.user_id_hash=p.author", " WHERE p.id=?1"}
	arguments := [1]any{id}
	destinations := publicationsMetaDestinations(&result.Value)
	row := sqlQueryRowTx(transaction, context, strings.Join(parts[:3:3], ""), arguments[:1:1])
	result.Error = sqlScanRow(row, destinations[:8:8])
	result.Value.Mine = result.Value.Author.PublicId == viewer
	return result
}

func publicationsReadList(transaction *SQLTransaction, context Context, viewer string, query string, arguments []any) PublicationListResult {
	var result PublicationListResult
	result.Value = make([]PublicationMeta, 0)
	queried := sqlQueryTx(transaction, context, query, arguments)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	for sqlNext(queried.Value) {
		var meta PublicationMeta
		destinations := publicationsMetaDestinations(&meta)
		result.Error = sqlScanRows(queried.Value, destinations[:8:8])
		if result.Error != nil {
			cleanup_return_0 := result
			sqlCloseRows(queried.Value)
			return cleanup_return_0
		}
		meta.Mine = meta.Author.PublicId == viewer
		result.Value = append(result.Value, meta)
	}
	result.Error = sqlRowsError(queried.Value)
	cleanup_return_1 := result
	sqlCloseRows(queried.Value)
	return cleanup_return_1
}

func publicationsValidFormat(value string) bool {
	if len(value) < 1 || len(value) > 64 {
		return false
	}
	for it_index := int64(0); it_index < int64(len(value)); it_index++ {
		octet := value[it_index]
		lower := octet >= 97 && octet <= 122
		digit := octet >= 48 && octet <= 57
		mark := octet == 46 || octet == 45
		if !lower && !digit && !mark {
			return false
		}
	}
	return true
}

func publicationsPublish(database *Database, context Context, configuration Config, author string, draft PublicationDraft) PublicationResult {
	if !publicationsValidFormat(draft.Format) || !publicationsValidTitle(draft.Title) || !publicationsValidVisibility(draft.Visibility) || !publicationsValidDocument(draft.Document) {
		return publicationsRefusal(400, "invalid publication")
	}
	replacing := draft.ID != ""
	if replacing && !publicationsValidPublicationID(draft.ID) {
		return publicationsRefusal(404, "publication not found")
	}
	opened := sqlBegin(database, context, nil)
	if opened.Error != nil {
		return publicationsFailed(opened.Error)
	}
	transaction := opened.Value
	id := draft.ID
	if replacing {
		owner := publicationsAuthorOf(transaction, context, id)
		if owner.Error != nil {
			cleanup_return_0 := publicationsFailed(owner.Error)
			sqlRollback(transaction)
			return cleanup_return_0
		}
		if !owner.Found || owner.Value != author {
			cleanup_return_1 := publicationsRefusal(404, "publication not found")
			sqlRollback(transaction)
			return cleanup_return_1
		}
	} else {
		generated := resourceIdNew()
		if generated.Error != nil {
			cleanup_return_2 := publicationsFailed(generated.Error)
			sqlRollback(transaction)
			return cleanup_return_2
		}
		id = generated.Value
	}
	now := timeUnix(timeNow())
	before := accountStorageUsedTx(transaction, context, author)
	if before.Error != nil {
		cleanup_return_3 := publicationsFailed(before.Error)
		sqlRollback(transaction)
		return cleanup_return_3
	}
	limit := storagePlanLimitTx(transaction, context, author, configuration.AccountStorageLimitBytes, configuration.StoragePlansEnabled, now)
	if limit.Error != nil {
		cleanup_return_4 := publicationsFailed(limit.Error)
		sqlRollback(transaction)
		return cleanup_return_4
	}
	document := string([]byte(draft.Document))
	levels := publicationsLevels(transaction, context, document)
	if levels.Error != nil {
		cleanup_return_5 := publicationsRefusal(400, "invalid publication")
		sqlRollback(transaction)
		return cleanup_return_5
	}
	arguments := [8]any{id, author, draft.Format, draft.Title, draft.Visibility, levels.Value, document, now}
	statement := "INSERT INTO server_publications(id,author,format,title,visibility,levels,document,created_at,updated_at) VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?8)"
	if replacing {
		statement = "UPDATE server_publications SET format=?3,title=?4,visibility=?5,levels=?6,document=?7,updated_at=?8 WHERE id=?1 AND author=?2"
	}
	written := sqlExecTx(transaction, context, statement, arguments[:8:8])
	if written.Error != nil {
		cleanup_return_6 := publicationsFailed(written.Error)
		sqlRollback(transaction)
		return cleanup_return_6
	}
	after := accountStorageUsedTx(transaction, context, author)
	if after.Error != nil {
		cleanup_return_7 := publicationsFailed(after.Error)
		sqlRollback(transaction)
		return cleanup_return_7
	}
	if accountStorageExceeds(before.Value, after.Value, limit.Value) {
		var refused PublicationResult
		refused.Status = 413
		refused.Error = ErrStorageFull
		refused.Storage = accountStorageReport(before.Value, limit.Value)
		cleanup_return_8 := refused
		sqlRollback(transaction)
		return cleanup_return_8
	}
	result := publicationsReadMeta(transaction, context, author, id)
	if result.Error != nil {
		cleanup_return_9 := result
		sqlRollback(transaction)
		return cleanup_return_9
	}
	result.Error = sqlCommit(transaction)
	cleanup_return_10 := result
	sqlRollback(transaction)
	return cleanup_return_10
}

func publicationsUnpublish(database *Database, context Context, author string, id string) PublicationResult {
	if !publicationsValidPublicationID(id) {
		return publicationsRefusal(404, "publication not found")
	}
	opened := sqlBegin(database, context, nil)
	if opened.Error != nil {
		return publicationsFailed(opened.Error)
	}
	transaction := opened.Value
	owner := publicationsAuthorOf(transaction, context, id)
	if owner.Error != nil {
		cleanup_return_0 := publicationsFailed(owner.Error)
		sqlRollback(transaction)
		return cleanup_return_0
	}
	if !owner.Found || owner.Value != author {
		cleanup_return_1 := publicationsRefusal(404, "publication not found")
		sqlRollback(transaction)
		return cleanup_return_1
	}
	arguments := []any{id, author}
	removed := sqlExecTx(transaction, context, "DELETE FROM server_publications WHERE id=?1 AND author=?2", arguments)
	if removed.Error != nil {
		cleanup_return_2 := publicationsFailed(removed.Error)
		sqlRollback(transaction)
		return cleanup_return_2
	}
	var result PublicationResult
	result.Error = sqlCommit(transaction)
	cleanup_return_3 := result
	sqlRollback(transaction)
	return cleanup_return_3
}

func publicationsRecent(database *Database, context Context, viewer string, format string) PublicationListResult {
	opened := sqlBegin(database, context, nil)
	if opened.Error != nil {
		var result PublicationListResult
		result.Error = opened.Error
		return result
	}
	parts := [4]string{"SELECT p.id,p.author,COALESCE(u.alias,''),p.format,p.title,p.levels,p.visibility,p.updated_at", " FROM server_publications p JOIN server_users u ON u.user_id_hash=p.author", " WHERE p.visibility='public' AND (?1='' OR p.format=?1)", " ORDER BY p.updated_at DESC,p.rowid DESC LIMIT 50"}
	arguments := []any{format}
	cleanup_return_0 := publicationsReadList(opened.Value, context, viewer, strings.Join(parts[:4:4], ""), arguments)
	sqlRollback(opened.Value)
	return cleanup_return_0
}

func publicationsByAuthor(database *Database, context Context, viewer string, author string, format string) PublicationListResult {
	opened := sqlBegin(database, context, nil)
	if opened.Error != nil {
		var result PublicationListResult
		result.Error = opened.Error
		return result
	}
	transaction := opened.Value
	mine := viewer == author
	friends := !mine && friendStoreAreFriends(transaction, context, viewer, author)
	parts := [4]string{"SELECT p.id,p.author,COALESCE(u.alias,''),p.format,p.title,p.levels,p.visibility,p.updated_at", " FROM server_publications p JOIN server_users u ON u.user_id_hash=p.author", " WHERE p.author=?1 AND (?2='' OR p.format=?2) AND (p.visibility='public' OR (p.visibility='friends' AND ?3) OR ?4)", " ORDER BY p.updated_at DESC,p.rowid DESC LIMIT 50"}
	arguments := []any{author, format, friends, mine}
	cleanup_return_0 := publicationsReadList(transaction, context, viewer, strings.Join(parts[:4:4], ""), arguments)
	sqlRollback(transaction)
	return cleanup_return_0
}

func publicationsFetch(database *Database, context Context, viewer string, id string) PublicationResult {
	if !publicationsValidPublicationID(id) {
		return publicationsRefusal(404, "publication not found")
	}
	opened := sqlBegin(database, context, nil)
	if opened.Error != nil {
		return publicationsFailed(opened.Error)
	}
	transaction := opened.Value
	result := publicationsReadMeta(transaction, context, viewer, id)
	if errorsIs(result.Error, sqlNoRows()) {
		cleanup_return_0 := publicationsRefusal(404, "publication not found")
		sqlRollback(transaction)
		return cleanup_return_0
	}
	if result.Error != nil {
		cleanup_return_1 := result
		sqlRollback(transaction)
		return cleanup_return_1
	}
	if !publicationsVisible(transaction, context, viewer, result.Value.Author.PublicId, result.Value.Visibility) {
		cleanup_return_2 := publicationsRefusal(404, "publication not found")
		sqlRollback(transaction)
		return cleanup_return_2
	}
	document := ""
	arguments := [1]any{id}
	destinations := [1]any{&document}
	row := sqlQueryRowTx(transaction, context, "SELECT document FROM server_publications WHERE id=?1", arguments[:1:1])
	result.Error = sqlScanRow(row, destinations[:1:1])
	if result.Error != nil {
		cleanup_return_3 := result
		sqlRollback(transaction)
		return cleanup_return_3
	}
	result.Document = RawJSON([]byte(document))
	cleanup_return_4 := result
	sqlRollback(transaction)
	return cleanup_return_4
}
