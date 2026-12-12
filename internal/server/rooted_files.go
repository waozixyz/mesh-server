package server

import (
	"errors"
	"io"
	"os"

	"mesh/internal/dbutil"
	"mesh/internal/transport"
)

type RootResult struct {
	Value *os.Root
	Error error
}

type rootedFilesFileResult struct {
	Value *os.File
	Error error
}

type rootedFilesInfoResult struct {
	Value os.FileInfo
	Error error
}

func rootedFilesOpenRootRaw(path string) RootResult {
	var result RootResult
	result.Value, result.Error = os.OpenRoot(path)
	return result
}

func rootedFilesLstat(root *os.Root, name string) rootedFilesInfoResult {
	var result rootedFilesInfoResult
	result.Value, result.Error = root.Lstat(name)
	return result
}

func rootedFilesStatRoot(root *os.Root, name string) rootedFilesInfoResult {
	var result rootedFilesInfoResult
	result.Value, result.Error = root.Stat(name)
	return result
}

func rootedFilesStatFile(file *os.File) rootedFilesInfoResult {
	var result rootedFilesInfoResult
	result.Value, result.Error = file.Stat()
	return result
}

func rootedFilesOpenChild(root *os.Root, name string) RootResult {
	var result RootResult
	result.Value, result.Error = root.OpenRoot(name)
	return result
}

func rootedFilesOpen(root *os.Root, name string) rootedFilesFileResult {
	var result rootedFilesFileResult
	result.Value, result.Error = root.Open(name)
	return result
}

func rootedFilesOpenFile(root *os.Root, name string, flags int, mode os.FileMode) rootedFilesFileResult {
	var result rootedFilesFileResult
	result.Value, result.Error = root.OpenFile(name, flags, mode)
	return result
}

func rootedFilesExists() error {
	return os.ErrExist
}

func rootedFilesCreateFlag() int {
	return os.O_CREATE
}

func rootedFilesExclusiveFlag() int {
	return os.O_EXCL
}

func rootedFilesWriteOnlyFlag() int {
	return os.O_WRONLY
}

func rootedFilesOpenRoot(path string) RootResult {
	return rootedFilesOpenRootRaw(path)
}

func rootedFilesRemove(root *os.Root, name string) error {
	return root.Remove(name)
}

func rootedFilesChild(root *os.Root, name string, create bool) RootResult {
	if create {
		err := root.Mkdir(name, os.FileMode(448))
		if err != nil && !errors.Is(err, rootedFilesExists()) {
			return RootResult{Error: err}
		}
	}
	before := rootedFilesLstat(root, name)
	if before.Error != nil {
		return RootResult{Error: before.Error}
	}
	if !before.Value.IsDir() {
		return RootResult{Error: errors.New("invalid storage directory")}
	}
	opened := rootedFilesOpenChild(root, name)
	if opened.Error != nil {
		return opened
	}
	after := rootedFilesStatRoot(opened.Value, ".")
	if after.Error != nil || !os.SameFile(before.Value, after.Value) {
		_ = opened.Value.Close()
		return RootResult{Error: errors.New("storage directory changed while opening")}
	}
	return opened
}

func rootedFilesOpenChildDirectory(path string, name string) RootResult {
	parent := rootedFilesOpenRoot(path)
	if parent.Error != nil {
		return parent
	}
	defer dbutil.IgnoreCleanupError(parent.Value.Close)
	return rootedFilesChild(parent.Value, name, false)
}

func rootedFilesRegular(root *os.Root, name string) bool {
	entry := rootedFilesLstat(root, name)
	return entry.Error == nil && entry.Value.Mode().IsRegular()
}

func rootedFilesOpenRegular(root *os.Root, name string) rootedFilesFileResult {
	before := rootedFilesLstat(root, name)
	if before.Error != nil {
		return rootedFilesFileResult{Error: before.Error}
	}
	if !before.Value.Mode().IsRegular() {
		return rootedFilesFileResult{Error: errors.New("invalid storage file")}
	}
	opened := rootedFilesOpen(root, name)
	if opened.Error != nil {
		return rootedFilesFileResult{Error: errors.New("could not open storage file")}
	}
	after := rootedFilesStatFile(opened.Value)
	if after.Error != nil || !os.SameFile(before.Value, after.Value) {
		_ = opened.Value.Close()
		return rootedFilesFileResult{Error: errors.New("storage file changed while opening")}
	}
	return opened
}

func rootedFilesReadFile(root *os.Root, name string) FileReadResult {
	opened := rootedFilesOpenRegular(root, name)
	if opened.Error != nil {
		return FileReadResult{Error: opened.Error}
	}
	defer dbutil.IgnoreCleanupError(opened.Value.Close)
	read := transport.ReadAll(io.Reader(opened.Value))
	return FileReadResult(read)
}

func rootedFilesCreate(root *os.Root, name string) rootedFilesFileResult {
	return rootedFilesOpenFile(root, name, int((rootedFilesWriteOnlyFlag()|rootedFilesCreateFlag())|rootedFilesExclusiveFlag()), os.FileMode(384))
}
