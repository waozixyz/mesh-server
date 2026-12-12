package protocol

import (
	"encoding/hex"

	"mesh/internal/signing"
)

type ResourceIDResult struct {
	Value string
	Error error
}

func ResourceIdNew() ResourceIDResult {
	var result ResourceIDResult
	var bytes [16]uint8
	filled := signing.RandomFill(bytes[:16:16])
	result.Error = filled.Error
	if filled.Error != nil {
		return result
	}
	result.Value = hex.EncodeToString(bytes[:16:16])
	return result
}
