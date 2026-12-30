//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"syscall"
)

func studioLocalOwner(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Geteuid())
}
func studioLocalSafeDir(_ string, info os.FileInfo) bool {
	return info != nil && info.IsDir() && info.Mode().Perm() == 0700 && studioLocalOwner(info)
}
func studioLocalSafeFile(_ string, info os.FileInfo) bool {
	if info == nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || !studioLocalOwner(info) {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Nlink == 1
}
func studioLocalSamePath(a, b string) bool             { return filepath.Clean(a) == filepath.Clean(b) }
func studioLocalSecureDir(_ string) error              { return nil }
func studioLocalProtectKey(k []byte) ([]byte, error)   { return k, nil }
func studioLocalUnprotectKey(k []byte) ([]byte, error) { return k, nil }
func studioLocalMove(from, to string, replace bool) error {
	if replace {
		return os.Rename(from, to)
	}
	return os.Link(from, to)
}
func studioLocalSyncDirectory(dir string) error {
	f, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}
