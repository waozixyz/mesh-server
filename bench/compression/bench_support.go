package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// A failed operation invalidates the whole measurement.
func check(err error) {
	if err != nil {
		panic(err)
	}
}

func readFile(path string) []byte {
	data, err := os.ReadFile(path)
	check(err)
	return data
}

func writeJSON(output, name string, value any) {
	data, err := json.MarshalIndent(value, "", "  ")
	check(err)
	check(os.WriteFile(filepath.Join(output, name), append(data, '\n'), 0o644))
}

func elapsedMS(start time.Time) float64 {
	return float64(time.Since(start)) / float64(time.Millisecond)
}
