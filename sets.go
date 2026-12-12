package main

import "strings"

type StringSet = map[string]bool

func setsFromEnvironment(raw string) StringSet {
	result := make(StringSet)
	remaining := raw
	for remaining != "" {
		part := wireTextCut(remaining, 44)
		item := wireTextTrimSpace(part.Before)
		if item != "" {
			result[item] = true
		}
		remaining = part.After
	}
	return result
}

func setsNormalize(values []string) StringSet {
	result := make(StringSet)
	for _, value := range values {
		item := strings.ToLower(wireTextTrimSpace(value))
		if item != "" {
			result[item] = true
		}
	}
	return result
}
