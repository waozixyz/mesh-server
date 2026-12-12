package main

import (
	"os"
	"path/filepath"
)

type FileMode = os.FileMode

type FileReadResult struct {
	Value []byte
	Error Error
}

func fileReadRaw(Path string) FileReadResult {
	var result FileReadResult
	result.Value, result.Error = os.ReadFile(Path)
	return result
}

func fileNotExistRaw() Error {
	return os.ErrNotExist
}

func fileReadFile(path string) FileReadResult {
	return fileReadRaw(path)
}

func fileMkdirAll(path string, mode FileMode) Error {
	return os.MkdirAll(path, mode)
}

func fileRename(oldPath string, newPath string) Error {
	return os.Rename(oldPath, newPath)
}

func fileRemove(path string) Error {
	return os.Remove(path)
}

func fileDir(path string) string {
	return filepath.Dir(path)
}

func fileNotExist() Error {
	return fileNotExistRaw()
}
