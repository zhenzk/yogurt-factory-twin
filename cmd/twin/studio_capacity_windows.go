//go:build windows

package main

import (
	"path/filepath"
	"syscall"
	"unsafe"
)

var studioKernel32 = syscall.NewLazyDLL("kernel32.dll")
var studioDiskSpace = studioKernel32.NewProc("GetDiskFreeSpaceExW")
var studioDriveType = studioKernel32.NewProc("GetDriveTypeW")

func studioDiskBytes(path string) (free, total uint64, known bool) {
	// Only local fixed/removable volumes; avoid probing UNC or remote mapped disks.
	volume := filepath.VolumeName(path)
	if len(volume) != 2 || volume[1] != ':' {
		return 0, 0, false
	}
	root, e := syscall.UTF16PtrFromString(volume + "\\")
	if e != nil {
		return 0, 0, false
	}
	typ, _, _ := studioDriveType.Call(uintptr(unsafe.Pointer(root)))
	if typ != 2 && typ != 3 {
		return 0, 0, false
	}
	p, e := syscall.UTF16PtrFromString(filepath.Dir(path))
	if e != nil {
		return 0, 0, false
	}
	var freeTotal uint64
	ret, _, _ := studioDiskSpace.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&free)), uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&freeTotal)))
	return free, total, ret != 0 && total > 0 && free <= total
}
