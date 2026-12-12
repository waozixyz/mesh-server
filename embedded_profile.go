//go:build mesh_embedded

package main

import (
	"encoding/hex"
	"mesh/native"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

type embeddedProfileFileResult struct {
	Value *OsFile
	Error Error
}

type ProfileResult struct {
	Value string
	Error Error
}

type embeddedProfileInfoResult struct {
	Value OsFileInfo
	Error Error
}

type embeddedProfileWriteResult struct {
	Count int
	Error Error
}

type ConfigResult struct {
	Value Config
	Error Error
}

func embeddedProfileJoinRaw(Parts []string) string {
	return filepath.Join(Parts...)
}

func embeddedProfileLstat(Path string) embeddedProfileInfoResult {
	var result embeddedProfileInfoResult
	result.Value, result.Error = os.Lstat(Path)
	return result
}

func embeddedProfileStatFile(File *OsFile) embeddedProfileInfoResult {
	var result embeddedProfileInfoResult
	result.Value, result.Error = File.Stat()
	return result
}

func embeddedProfileOpen(Path string) embeddedProfileFileResult {
	var result embeddedProfileFileResult
	result.Value, result.Error = os.Open(Path)
	return result
}

func embeddedProfileOpenFile(Path string, Flags int, Mode FileMode) embeddedProfileFileResult {
	var result embeddedProfileFileResult
	result.Value, result.Error = os.OpenFile(Path, Flags, Mode)
	return result
}

func embeddedProfileNoFollow() int {
	return syscall.O_NOFOLLOW
}

func embeddedProfileCreateFlag() int {
	return os.O_CREATE
}

func embeddedProfileExclusiveFlag() int {
	return os.O_EXCL
}

func embeddedProfileReadWriteFlag() int {
	return os.O_RDWR
}

func embeddedProfileWriteOnlyFlag() int {
	return os.O_WRONLY
}

func embeddedProfileExclusiveLock() int {
	return syscall.LOCK_EX
}

func embeddedProfileNonblockingLock() int {
	return syscall.LOCK_NB
}

func embeddedProfileWrite(File *OsFile, Data []byte) embeddedProfileWriteResult {
	var result embeddedProfileWriteResult
	result.Count, result.Error = File.Write(Data)
	return result
}

const PrivateMode = 384
const PrivateDirectoryMode = 448
const SecretSize = 32

func embeddedProfilePrivate(info OsFileInfo) bool {
	return (uint32(floatToInt(float64(info.Mode().Perm()), 32, false)) & 63) == 0
}

func embeddedProfileReadSecret(path string) FileReadResult {
	opened := embeddedProfileOpenFile(path, int(embeddedProfileNoFollow()), FileMode(0))
	if opened.Error != nil {
		return FileReadResult{Error: opened.Error}
	}
	defer ignoreCleanupError(opened.Value.Close)
	info := embeddedProfileStatFile(opened.Value)
	if info.Error != nil || !info.Value.Mode().IsRegular() || !embeddedProfilePrivate(info.Value) || info.Value.Size() != 32 {
		var value_9 FileReadResult
		value_9.Error = errorsNew("invalid private node secret")
		return value_9
	}
	bytes := ioReadAll(ioLimitReader(Reader(opened.Value), 33))
	if bytes.Error != nil || len(bytes.Value) != 32 {
		var value_11 FileReadResult
		value_11.Error = errorsNew("invalid private node secret")
		return value_11
	}
	return FileReadResult{Value: bytes.Value}
}

func embeddedProfileCreateSecret(path string) FileReadResult {
	bytes := make([]byte, 32)
	filled := randomFill(bytes)
	if filled.Error != nil {
		return FileReadResult{Error: filled.Error}
	}
	opened := embeddedProfileOpenFile(path, int((embeddedProfileWriteOnlyFlag()|embeddedProfileCreateFlag())|embeddedProfileExclusiveFlag()), FileMode(384))
	if opened.Error != nil {
		return FileReadResult{Error: opened.Error}
	}
	written := embeddedProfileWrite(opened.Value, bytes)
	synced := opened.Value.Sync()
	closed := embeddedProfileClose(opened.Value)
	if written.Error != nil || written.Count != 32 || synced != nil || closed != nil {
		fileRemove(path)
		var value_0 FileReadResult
		value_0.Error = errorsNew("cannot persist node secret")
		return value_0
	}
	directory := embeddedProfileOpen(fileDir(path))
	if directory.Error != nil {
		return FileReadResult{Error: directory.Error}
	}
	defer ignoreCleanupError(directory.Value.Close)
	err := directory.Value.Sync()
	if err != nil {
		return FileReadResult{Error: err}
	}
	return FileReadResult{Value: bytes}
}

func embeddedProfileSecret(path string) FileReadResult {
	info := embeddedProfileLstat(path)
	if errorsIs(info.Error, fileNotExist()) {
		return embeddedProfileCreateSecret(path)
	}
	if info.Error != nil {
		return FileReadResult{Error: info.Error}
	}
	if !info.Value.Mode().IsRegular() || !embeddedProfilePrivate(info.Value) || info.Value.Size() != 32 {
		var value_5 FileReadResult
		value_5.Error = errorsNew("invalid private node secret")
		return value_5
	}
	return embeddedProfileReadSecret(path)
}

func embeddedProfileClose(file *OsFile) Error {
	return file.Close()
}

func embeddedProfileChmodPrivate(path string) Error {
	return os.Chmod(path, FileMode(384))
}

func embeddedProfileJoin(root string, name string) string {
	parts := []string{root, name}
	return embeddedProfileJoinRaw(parts)
}

func embeddedProfileStateFileError(path string) Error {
	info := embeddedProfileLstat(path)
	if errorsIs(info.Error, fileNotExist()) {
		return nil
	}
	if info.Error != nil {
		return info.Error
	}
	if !info.Value.Mode().IsRegular() || !embeddedProfilePrivate(info.Value) {
		return errorsNew("private node state required")
	}
	return nil
}

func embeddedProfileProfile(root string) ProfileResult {
	if !filepath.IsAbs(root) {
		return ProfileResult{Error: errorsNew("absolute private profile required")}
	}
	// Check each existing component before creating anything below it.
	cleaned := filepath.Clean(root)
	current := string(filepath.Separator)
	for _, part := range strings.Split(cleaned, current) {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			if err = os.Mkdir(current, 0700); err != nil && !os.IsExist(err) {
				return ProfileResult{Error: err}
			}
			info, err = os.Lstat(current)
		}
		if err != nil || !info.IsDir() {
			return ProfileResult{Error: errorsNew("profile symlinks are not allowed")}
		}
	}
	info, err := os.Lstat(cleaned)
	if err != nil || !embeddedProfilePrivate(info) {
		return ProfileResult{Error: errorsNew("profile must be private")}
	}
	return ProfileResult{Value: cleaned}
}

func embeddedProfileLease(root string) embeddedProfileFileResult {
	opened := embeddedProfileOpenFile(embeddedProfileJoin(root, "node.lock"), int((embeddedProfileCreateFlag()|embeddedProfileReadWriteFlag())|embeddedProfileNoFollow()), FileMode(384))
	if opened.Error != nil {
		return opened
	}
	info := embeddedProfileStatFile(opened.Value)
	if info.Error != nil || !info.Value.Mode().IsRegular() || !embeddedProfilePrivate(info.Value) {
		embeddedProfileClose(opened.Value)
		var value_6 embeddedProfileFileResult
		value_6.Error = errorsNew("private node lock required")
		return value_6
	}
	err := native.LockFile(opened.Value, int(embeddedProfileExclusiveLock()|embeddedProfileNonblockingLock()))
	if err != nil {
		embeddedProfileClose(opened.Value)
		var value_8 embeddedProfileFileResult
		value_8.Error = errorsNew("profile node already has an owner")
		return value_8
	}
	return opened
}

func embeddedProfileConfiguration(root string) ConfigResult {
	secret := embeddedProfileSecret(embeddedProfileJoin(root, "token-secret"))
	if secret.Error != nil {
		return ConfigResult{Error: secret.Error}
	}
	admin := embeddedProfileSecret(embeddedProfileJoin(root, "admin-secret"))
	if admin.Error != nil {
		return ConfigResult{Error: admin.Error}
	}
	key_path := embeddedProfileJoin(root, "node-key")
	db_path := embeddedProfileJoin(root, "mesh.sqlite")
	err := embeddedProfileStateFileError(key_path)
	if err != nil {
		return ConfigResult{Error: err}
	}
	err = embeddedProfileStateFileError(db_path)
	if err != nil {
		return ConfigResult{Error: err}
	}
	key := nodeIdentityLoadOrCreateKey(key_path)
	if key.Error != nil {
		return ConfigResult{Error: key.Error}
	}
	networks := make([]string, 2)
	networks[0] = "127.0.0.0/8"
	networks[1] = "::1/128"
	var value_2 Config
	value_2.Addr = "127.0.0.1:0"
	value_2.DBPath = db_path
	value_2.TokenSecret = secret.Value
	value_2.AdminToken = hex.EncodeToString(admin.Value)
	value_2.NodeIdentityPrivateKey = key.Value
	value_2.NodeDisplayName = "Private app node"
	value_2.ChallengeTTL = Duration(60000000000)
	value_2.TokenTTL = Duration(3600000000000)
	value_2.MaxBodyBytes = 1048576
	value_2.NodeSyncInterval = Duration(30000000000)
	value_2.NodeSyncBatchLimit = 128
	value_2.NodeLANOnly = true
	value_2.NodeLANNetworks = networks
	settings := value_2
	return ConfigResult{Value: settings}
}
