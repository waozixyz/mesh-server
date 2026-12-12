package server

import "sync"

type LoadResult struct {
	Value  any
	Loaded bool
}

func syncLoadOrStore(mapping *sync.Map, key any, value any) LoadResult {
	var result LoadResult
	result.Value, result.Loaded = mapping.LoadOrStore(key, value)
	return result
}
