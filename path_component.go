package main

import "path/filepath"

type ComponentResult struct {
	Value string
	Error Error
}

func pathComponentValidate(value string) ComponentResult {
	if !pathNameValid(value) || !filepath.IsLocal(value) {
		var value_3 ComponentResult
		value_3.Error = errorsNew("invalid filesystem component")
		return value_3
	}
	return ComponentResult{Value: value}
}
