package wire

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
)

func strictJsonCanonicalField(key string) bool {
	if len(key) == 0 {
		return false
	}
	for index := int64(0); index < int64(len(key)); index++ {
		octet := key[index]
		if (octet < 97 || octet > 122) && (octet < 48 || octet > 57) && octet != 95 {
			return false
		}
	}
	return true
}

func strictJsonUniqueValueEnd(document string, at int32, depth int32) int32 {
	at = jsonScanSpace(document, at)
	if depth > 32 || at < 0 || int64(at) >= int64(len(document)) {
		return -1
	}
	octet := document[at]
	if octet != 123 && octet != 91 {
		return jsonScanValueEnd(document, at, depth)
	}
	object := octet == 123
	var ending uint8
	if object {
		ending = 125
	} else {
		ending = 93
	}
	cursor := jsonScanSpace(document, at+1)
	var keys map[string]bool
	for int64(cursor) < int64(len(document)) && document[cursor] != ending {
		if object {
			span := jsonScanReadString(document, cursor)
			var keyBytes [128]uint8
			count := jsonScanReadStringText(document, cursor, keyBytes[:128:128])
			if !span.Valid || count < 0 {
				return -1
			}
			key := string(keyBytes[0:count:count])
			if !strictJsonCanonicalField(key) || keys[key] {
				return -1
			}
			if keys == nil {
				keys = make(map[string]bool)
			}
			keys[key] = true
			cursor = jsonScanSpace(document, span.After)
			if int64(cursor) >= int64(len(document)) || document[cursor] != 58 {
				return -1
			}
			cursor = jsonScanSpace(document, cursor+1)
		}
		cursor = strictJsonUniqueValueEnd(document, cursor, depth+1)
		if cursor < 0 {
			return -1
		}
		cursor = jsonScanSpace(document, cursor)
		if int64(cursor) < int64(len(document)) && document[cursor] == 44 {
			cursor = jsonScanSpace(document, cursor+1)
		} else {
			break
		}
	}
	if int64(cursor) >= int64(len(document)) || document[cursor] != ending {
		return -1
	}
	return cursor + 1
}

func ValidStrictJSON(document string) bool {
	if len(document) == 0 || len(document) > 1048576 || !json.Valid([]byte(document)) {
		return false
	}
	end := strictJsonUniqueValueEnd(document, 0, 0)
	return end >= 0 && (int64(jsonScanSpace(document, end)) == int64(len(document)))
}

func DecodeStrictJSON(raw []byte, target any) error {
	document := string(raw)
	if !ValidStrictJSON(document) {
		return errors.New("invalid or duplicate JSON fields")
	}
	decoder := json.NewDecoder(io.Reader(strings.NewReader(document)))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}
