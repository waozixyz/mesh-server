package main

import "sync/atomic"

type Uint64 = atomic.Uint64

func atomicAdd(value *Uint64, delta uint64) uint64 {
	return value.Add(uint64(delta))
}

func atomicLoad(value *Uint64) uint64 {
	return value.Load()
}
