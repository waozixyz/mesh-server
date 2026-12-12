package main

import (
	"os"
	"strings"
)

type LookupResult struct {
	Value   string
	Present bool
}

func configEnvironmentLookupEnv(Key string) LookupResult {
	var result LookupResult
	result.Value, result.Present = os.LookupEnv(Key)
	return result
}

func configEnvironmentGet(key string) string {
	result := configEnvironmentLookupEnv(key)
	if result.Present {
		return result.Value
	}
	if strings.HasPrefix(key, "MESH_") {
		return configEnvironmentLookupEnv(strings.ReplaceAll(key, "MESH_", "DAOCHI_")).
			Value
	}
	return ""
}
