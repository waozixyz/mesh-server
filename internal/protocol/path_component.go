package protocol

import (
	"errors"
	"path/filepath"
)

type ComponentResult struct {
	Value string
	Error error
}

func PathComponentValidate(value string) ComponentResult {
	if !pathNameValid(value) || !filepath.IsLocal(value) {
		return ComponentResult{Error: errors.New("invalid filesystem component")}
	}
	return ComponentResult{Value: value}
}
