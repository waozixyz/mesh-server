package main

import "encoding/hex"

type ResourceIDResult struct {
	Value string
	Error Error
}

func resourceIdNew() ResourceIDResult {
	var result ResourceIDResult
	var bytes [16]uint8
	filled := randomFill(bytes[:16:16])
	result.Error = filled.Error
	if filled.Error != nil {
		return result
	}
	result.Value = hex.EncodeToString(bytes[:16:16])
	return result
}
