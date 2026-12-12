package wire

import "strings"

func LastIndex(text string, needle string) int64 {
	return int64(strings.LastIndex(text, needle))
}
