package settings

import (
	"strings"

	"mesh/internal/wire"
)

type StringSet = map[string]bool

func SetsFromEnvironment(raw string) StringSet {
	result := make(StringSet)
	remaining := raw
	for remaining != "" {
		part := wire.Cut(remaining, 44)
		item := wire.TrimSpace(part.Before)
		if item != "" {
			result[item] = true
		}
		remaining = part.After
	}
	return result
}

func SetsNormalize(values []string) StringSet {
	result := make(StringSet)
	for _, value := range values {
		item := strings.ToLower(wire.TrimSpace(value))
		if item != "" {
			result[item] = true
		}
	}
	return result
}
