package main

import "os"

type Root = os.Root

type RootResult struct {
	Value *Root
	Error Error
}

type rootedFilesFileResult struct {
	Value *OsFile
	Error Error
}

type rootedFilesInfoResult struct {
	Value OsFileInfo
	Error Error
}

func rootedFilesOpenRootRaw(Path string) RootResult {
	var result RootResult
	result.Value, result.Error = os.OpenRoot(Path)
	return result
}

func rootedFilesLstat(Root *Root, Name string) rootedFilesInfoResult {
	var result rootedFilesInfoResult
	result.Value, result.Error = Root.Lstat(Name)
	return result
}

func rootedFilesStatRoot(Root *Root, Name string) rootedFilesInfoResult {
	var result rootedFilesInfoResult
	result.Value, result.Error = Root.Stat(Name)
	return result
}

func rootedFilesStatFile(File *OsFile) rootedFilesInfoResult {
	var result rootedFilesInfoResult
	result.Value, result.Error = File.Stat()
	return result
}

func rootedFilesOpenChild(Root *Root, Name string) RootResult {
	var result RootResult
	result.Value, result.Error = Root.OpenRoot(Name)
	return result
}

func rootedFilesOpen(Root *Root, Name string) rootedFilesFileResult {
	var result rootedFilesFileResult
	result.Value, result.Error = Root.Open(Name)
	return result
}

func rootedFilesOpenFile(Root *Root, Name string, Flags int, Mode FileMode) rootedFilesFileResult {
	var result rootedFilesFileResult
	result.Value, result.Error = Root.OpenFile(Name, Flags, Mode)
	return result
}

func rootedFilesExists() Error {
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

func rootedFilesRemove(root *Root, name string) Error {
	return root.Remove(name)
}

func rootedFilesChild(root *Root, name string, create bool) RootResult {
	if create {
		err := root.Mkdir(name, FileMode(448))
		if err != nil && !errorsIs(err, rootedFilesExists()) {
			return RootResult{Error: err}
		}
	}
	before := rootedFilesLstat(root, name)
	if before.Error != nil {
		return RootResult{Error: before.Error}
	}
	if !before.Value.IsDir() {
		var value_4 RootResult
		value_4.Error = errorsNew("invalid storage directory")
		return value_4
	}
	opened := rootedFilesOpenChild(root, name)
	if opened.Error != nil {
		return opened
	}
	after := rootedFilesStatRoot(opened.Value, ".")
	if after.Error != nil || !os.SameFile(before.Value, after.Value) {
		_ = opened.Value.Close()
		var value_9 RootResult
		value_9.Error = errorsNew("storage directory changed while opening")
		return value_9
	}
	return opened
}

func rootedFilesOpenChildDirectory(path string, name string) RootResult {
	parent := rootedFilesOpenRoot(path)
	if parent.Error != nil {
		return parent
	}
	defer ignoreCleanupError(parent.Value.Close)
	return rootedFilesChild(parent.Value, name, false)
}

func rootedFilesRegular(root *Root, name string) bool {
	entry := rootedFilesLstat(root, name)
	return entry.Error == nil && entry.Value.Mode().IsRegular()

}

func rootedFilesOpenRegular(root *Root, name string) rootedFilesFileResult {
	before := rootedFilesLstat(root, name)
	if before.Error != nil {
		return rootedFilesFileResult{Error: before.Error}
	}
	if !before.Value.Mode().IsRegular() {
		var value_1 rootedFilesFileResult
		value_1.Error = errorsNew("invalid storage file")
		return value_1
	}
	opened := rootedFilesOpen(root, name)
	if opened.Error != nil {
		var value_3 rootedFilesFileResult
		value_3.Error = errorsNew("could not open storage file")
		return value_3
	}
	after := rootedFilesStatFile(opened.Value)
	if after.Error != nil || !os.SameFile(before.Value, after.Value) {
		_ = opened.Value.Close()
		var value_8 rootedFilesFileResult
		value_8.Error = errorsNew("storage file changed while opening")
		return value_8
	}
	return opened
}

func rootedFilesReadFile(root *Root, name string) FileReadResult {
	opened := rootedFilesOpenRegular(root, name)
	if opened.Error != nil {
		return FileReadResult{Error: opened.Error}
	}
	defer ignoreCleanupError(opened.Value.Close)
	read := ioReadAll(Reader(opened.Value))
	return FileReadResult(read)
}

func rootedFilesCreate(root *Root, name string) rootedFilesFileResult {
	return rootedFilesOpenFile(root, name, int((rootedFilesWriteOnlyFlag()|rootedFilesCreateFlag())|rootedFilesExclusiveFlag()), FileMode(384))
}
