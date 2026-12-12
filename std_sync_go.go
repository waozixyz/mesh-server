package main

import "sync"

type Mutex = sync.Mutex

type Condition = sync.Cond

type ConcurrentMap = sync.Map

type LoadResult struct {
	Value  any
	Loaded bool
}

func syncLoadOrStoreRaw(Mapping *ConcurrentMap, Key any, Value any) LoadResult {
	var result LoadResult
	result.Value, result.Loaded = Mapping.LoadOrStore(Key, Value)
	return result
}

func syncLoadOrStore(mapping *ConcurrentMap, key any, value any) LoadResult {
	return syncLoadOrStoreRaw(mapping, key, value)
}

func syncLock(mutex *Mutex) {
	mutex.Lock()
}

func syncUnlock(mutex *Mutex) {
	mutex.Unlock()
}
