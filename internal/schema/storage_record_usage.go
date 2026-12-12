package schema

import "mesh/internal/wire"

var BasicCollectionsSQL = "'inbe.habits','inbe.habit_days','private.inbe.v1.habits','private.inbe.v1.habit-days','private.inbe.v1.habit-settings','private.inbe.v1.habit-changes','private.inbe.v1.habit-rewards','private.inbe.v1.habit-coins','private.inbe.v1.app-preferences','private.inbe.v1.app-order','private.inbe.v1.app-installs','private.inbe.v1.achievements','private.entity.v1.game-progress','private.entity.v1.profile'"
var MixedCollectionsSQL = "'inbe.sessions','private.inbe.v1.sessions','private.inbe.v1.habit-entries'"

func storageRecordUsageRecordSizeSQL() wire.Buffer {
	var replacements [2]Replacement
	replacements[0] = Replacement{Marker: "BASIC", Value: "'inbe.habits','inbe.habit_days','private.inbe.v1.habits','private.inbe.v1.habit-days','private.inbe.v1.habit-settings','private.inbe.v1.habit-changes','private.inbe.v1.habit-rewards','private.inbe.v1.habit-coins','private.inbe.v1.app-preferences','private.inbe.v1.app-order','private.inbe.v1.app-installs','private.inbe.v1.achievements','private.entity.v1.game-progress','private.entity.v1.profile'"}
	replacements[1] = Replacement{Marker: "MIXED", Value: "'inbe.sessions','private.inbe.v1.sessions','private.inbe.v1.habit-entries'"}
	var output wire.Buffer
	template := "CASE WHEN ROW.deleted_at<>0 THEN 0 WHEN ROW.collection IN (BASIC) THEN 0 ELSE MAX(0,LENGTH(ROW.collection)+LENGTH(ROW.id)+LENGTH(ROW.key_id)+LENGTH(ROW.nonce)+LENGTH(ROW.ciphertext)+LENGTH(ROW.content_hash)+LENGTH(ROW.parent_id)-CASE WHEN ROW.collection IN (MIXED) THEN MIN(524288,MAX(0,ROW.free_bytes)) ELSE 0 END) END"
	if !sqlFragmentsAppend(&output, template, replacements[:2:2]) {
		return wire.Buffer{}
	}
	return output
}

func storageRecordUsagePackingSizeSQL() wire.Buffer {
	var replacements [2]Replacement
	replacements[0] = Replacement{Marker: "BASIC", Value: "'inbe.habits','inbe.habit_days','private.inbe.v1.habits','private.inbe.v1.habit-days','private.inbe.v1.habit-settings','private.inbe.v1.habit-changes','private.inbe.v1.habit-rewards','private.inbe.v1.habit-coins','private.inbe.v1.app-preferences','private.inbe.v1.app-order','private.inbe.v1.app-installs','private.inbe.v1.achievements','private.entity.v1.game-progress','private.entity.v1.profile'"}
	replacements[1] = Replacement{Marker: "MIXED", Value: "'inbe.sessions','private.inbe.v1.sessions','private.inbe.v1.habit-entries'"}
	var output wire.Buffer
	template := "CASE WHEN ROW.collection IN (BASIC,MIXED) THEN 0 ELSE LENGTH(ROW.nonce)+LENGTH(ROW.ciphertext) END"
	if !sqlFragmentsAppend(&output, template, replacements[:2:2]) {
		return wire.Buffer{}
	}
	return output
}
