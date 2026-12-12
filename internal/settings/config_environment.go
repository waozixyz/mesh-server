package settings

import (
	"os"
	"strings"
)

type LookupResult struct {
	Value   string
	Present bool
}

func lookupEnv(key string) LookupResult {
	var result LookupResult
	result.Value, result.Present = os.LookupEnv(key)
	return result
}

func ConfigEnvironmentGet(key string) string {
	result := lookupEnv(key)
	if result.Present {
		return result.Value
	}
	if strings.HasPrefix(key, "MESH_") {
		return lookupEnv(strings.ReplaceAll(key, "MESH_", "DAOCHI_")).Value
	}
	return ""
}
