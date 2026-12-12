//go:build mesh_embedded

package server

import (
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"mesh/internal/dbutil"
	configsrc "mesh/internal/settings"
	"mesh/internal/signing"
	"mesh/internal/transport"
	"mesh/native"
)

type embeddedProfileFileResult struct {
	Value *os.File
	Error error
}

type ProfileResult struct {
	Value string
	Error error
}

type embeddedProfileInfoResult struct {
	Value os.FileInfo
	Error error
}

type embeddedProfileWriteResult struct {
	Count int
	Error error
}

type ConfigResult struct {
	Value configsrc.Config
	Error error
}

func embeddedProfileJoinRaw(parts []string) string {
	return filepath.Join(parts...)
}

func embeddedProfileLstat(path string) embeddedProfileInfoResult {
	var result embeddedProfileInfoResult
	result.Value, result.Error = os.Lstat(path)
	return result
}

func embeddedProfileStatFile(file *os.File) embeddedProfileInfoResult {
	var result embeddedProfileInfoResult
	result.Value, result.Error = file.Stat()
	return result
}

func embeddedProfileOpen(path string) embeddedProfileFileResult {
	var result embeddedProfileFileResult
	result.Value, result.Error = os.Open(path)
	return result
}

func embeddedProfileOpenFile(path string, flags int, mode os.FileMode) embeddedProfileFileResult {
	var result embeddedProfileFileResult
	result.Value, result.Error = os.OpenFile(path, flags, mode)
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

func embeddedProfileWrite(file *os.File, data []byte) embeddedProfileWriteResult {
	var result embeddedProfileWriteResult
	result.Count, result.Error = file.Write(data)
	return result
}

const PrivateMode = 384
const PrivateDirectoryMode = 448
const SecretSize = 32

func embeddedProfilePrivate(info os.FileInfo) bool {
	return (uint32(floatToInt(float64(info.Mode().Perm()), 32, false)) & 63) == 0
}

func embeddedProfileReadSecret(path string) FileReadResult {
	opened := embeddedProfileOpenFile(path, int(embeddedProfileNoFollow()), os.FileMode(0))
	if opened.Error != nil {
		return FileReadResult{Error: opened.Error}
	}
	defer dbutil.IgnoreCleanupError(opened.Value.Close)
	info := embeddedProfileStatFile(opened.Value)
	if info.Error != nil || !info.Value.Mode().IsRegular() || !embeddedProfilePrivate(info.Value) || info.Value.Size() != 32 {
		return FileReadResult{Error: errors.New("invalid private node secret")}
	}
	bytes := transport.ReadAll(io.LimitReader(io.Reader(opened.Value), 33))
	if bytes.Error != nil || len(bytes.Value) != 32 {
		return FileReadResult{Error: errors.New("invalid private node secret")}
	}
	return FileReadResult{Value: bytes.Value}
}

func embeddedProfileCreateSecret(path string) FileReadResult {
	bytes := make([]byte, 32)
	filled := signing.RandomFill(bytes)
	if filled.Error != nil {
		return FileReadResult{Error: filled.Error}
	}
	opened := embeddedProfileOpenFile(path, int((embeddedProfileWriteOnlyFlag()|embeddedProfileCreateFlag())|embeddedProfileExclusiveFlag()), os.FileMode(384))
	if opened.Error != nil {
		return FileReadResult{Error: opened.Error}
	}
	written := embeddedProfileWrite(opened.Value, bytes)
	synced := opened.Value.Sync()
	closed := embeddedProfileClose(opened.Value)
	if written.Error != nil || written.Count != 32 || synced != nil || closed != nil {
		_ = os.Remove(path)
		return FileReadResult{Error: errors.New("cannot persist node secret")}
	}
	directory := embeddedProfileOpen(filepath.Dir(path))
	if directory.Error != nil {
		return FileReadResult{Error: directory.Error}
	}
	defer dbutil.IgnoreCleanupError(directory.Value.Close)
	err := directory.Value.Sync()
	if err != nil {
		return FileReadResult{Error: err}
	}
	return FileReadResult{Value: bytes}
}

func embeddedProfileSecret(path string) FileReadResult {
	info := embeddedProfileLstat(path)
	if errors.Is(info.Error, os.ErrNotExist) {
		return embeddedProfileCreateSecret(path)
	}
	if info.Error != nil {
		return FileReadResult{Error: info.Error}
	}
	if !info.Value.Mode().IsRegular() || !embeddedProfilePrivate(info.Value) || info.Value.Size() != 32 {
		return FileReadResult{Error: errors.New("invalid private node secret")}
	}
	return embeddedProfileReadSecret(path)
}

func embeddedProfileClose(file *os.File) error {
	return file.Close()
}

func embeddedProfileChmodPrivate(path string) error {
	return os.Chmod(path, os.FileMode(384))
}

func embeddedProfileJoin(root string, name string) string {
	parts := []string{root, name}
	return embeddedProfileJoinRaw(parts)
}

func embeddedProfileStateFileError(path string) error {
	info := embeddedProfileLstat(path)
	if errors.Is(info.Error, os.ErrNotExist) {
		return nil
	}
	if info.Error != nil {
		return info.Error
	}
	if !info.Value.Mode().IsRegular() || !embeddedProfilePrivate(info.Value) {
		return errors.New("private node state required")
	}
	return nil
}

func embeddedProfileProfile(root string) ProfileResult {
	if !filepath.IsAbs(root) {
		return ProfileResult{Error: errors.New("absolute private profile required")}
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
			return ProfileResult{Error: errors.New("profile symlinks are not allowed")}
		}
	}
	info, err := os.Lstat(cleaned)
	if err != nil || !embeddedProfilePrivate(info) {
		return ProfileResult{Error: errors.New("profile must be private")}
	}
	return ProfileResult{Value: cleaned}
}

func embeddedProfileLease(root string) embeddedProfileFileResult {
	opened := embeddedProfileOpenFile(embeddedProfileJoin(root, "node.lock"), int((embeddedProfileCreateFlag()|embeddedProfileReadWriteFlag())|embeddedProfileNoFollow()), os.FileMode(384))
	if opened.Error != nil {
		return opened
	}
	info := embeddedProfileStatFile(opened.Value)
	if info.Error != nil || !info.Value.Mode().IsRegular() || !embeddedProfilePrivate(info.Value) {
		_ = embeddedProfileClose(opened.Value)
		return embeddedProfileFileResult{Error: errors.New("private node lock required")}
	}
	err := native.LockFile(opened.Value, int(embeddedProfileExclusiveLock()|embeddedProfileNonblockingLock()))
	if err != nil {
		_ = embeddedProfileClose(opened.Value)
		return embeddedProfileFileResult{Error: errors.New("profile node already has an owner")}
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
	keyPath := embeddedProfileJoin(root, "node-key")
	dbPath := embeddedProfileJoin(root, "mesh.sqlite")
	err := embeddedProfileStateFileError(keyPath)
	if err != nil {
		return ConfigResult{Error: err}
	}
	err = embeddedProfileStateFileError(dbPath)
	if err != nil {
		return ConfigResult{Error: err}
	}
	key := nodeIdentityLoadOrCreateKey(keyPath)
	if key.Error != nil {
		return ConfigResult{Error: key.Error}
	}
	networks := make([]string, 2)
	networks[0] = "127.0.0.0/8"
	networks[1] = "::1/128"
	var settings configsrc.Config
	settings.Addr = "127.0.0.1:0"
	settings.DBPath = dbPath
	settings.TokenSecret = secret.Value
	settings.AdminToken = hex.EncodeToString(admin.Value)
	settings.NodeIdentityPrivateKey = key.Value
	settings.NodeDisplayName = "Private app node"
	settings.ChallengeTTL = time.Minute
	settings.TokenTTL = time.Hour
	settings.MaxBodyBytes = 1048576
	settings.NodeSyncInterval = 30 * time.Second
	settings.NodeSyncBatchLimit = 128
	settings.NodeLANOnly = true
	settings.NodeLANNetworks = networks
	return ConfigResult{Value: settings}
}
