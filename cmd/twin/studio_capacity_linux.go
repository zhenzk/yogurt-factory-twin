//go:build linux

package main

import (
	"path/filepath"
	"syscall"
)

func studioDiskBytes(path string) (free, total uint64, known bool) {
	var fs syscall.Statfs_t
	if e := syscall.Statfs(filepath.Dir(path), &fs); e != nil || fs.Bsize <= 0 || fs.Blocks == 0 {
		return 0, 0, false
	}
	// Unknown network filesystem statistics are not interpreted as local capacity.
	// NFS/CIFS/SMB2 are excluded from the local-storage dashboard.
	if fs.Type == 0x6969 || uint64(fs.Type) == 0xff534d42 || uint64(fs.Type) == 0xfe534d42 {
		return 0, 0, false
	}
	b := uint64(fs.Bsize)
	free, total = uint64(fs.Bavail)*b, uint64(fs.Blocks)*b
	return free, total, total > 0 && free <= total
}
