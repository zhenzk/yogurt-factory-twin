//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func studioLocalAttributes(path string) (uint32, error) {
	p, e := windows.UTF16PtrFromString(path)
	if e != nil {
		return 0, e
	}
	return windows.GetFileAttributes(p)
}
func studioLocalSafeDir(path string, info os.FileInfo) bool {
	a, e := studioLocalAttributes(path)
	return e == nil && info != nil && info.IsDir() && a&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0
}
func studioLocalSafeFile(path string, info os.FileInfo) bool {
	a, e := studioLocalAttributes(path)
	return e == nil && info != nil && info.Mode().IsRegular() && a&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0
}
func studioLocalSamePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}
func studioLocalSecureDir(path string) error {
	// Protect directory ACL from inherited broad permissions. SYSTEM and the
	// current process identity can manage it; DPAPI additionally wraps the key
	// for the current Windows user account (never machine-wide).
	owner, e := windows.GetCurrentProcessToken().GetTokenUser()
	if e != nil {
		return e
	}
	sd, e := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;" + owner.User.Sid.String() + ")")
	if e != nil {
		return e
	}
	acl, _, e := sd.DACL()
	if e != nil {
		return e
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}
func studioLocalProtectKey(k []byte) ([]byte, error)   { return studioLocalDPAPI(k, true) }
func studioLocalUnprotectKey(k []byte) ([]byte, error) { return studioLocalDPAPI(k, false) }
func studioLocalDPAPI(k []byte, protect bool) ([]byte, error) {
	if len(k) == 0 {
		return nil, errStudioLocalConfig
	}
	input := windows.DataBlob{Size: uint32(len(k)), Data: &k[0]}
	var output windows.DataBlob
	var e error
	if protect {
		e = windows.CryptProtectData(&input, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &output)
	} else {
		e = windows.CryptUnprotectData(&input, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &output)
	}
	if e != nil {
		return nil, e
	}
	if output.Data == nil || output.Size == 0 {
		return nil, errStudioLocalConfig
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(output.Data))))
	return append([]byte(nil), unsafe.Slice(output.Data, int(output.Size))...), nil
}
func studioLocalMove(from, to string, replace bool) error {
	src, e := windows.UTF16PtrFromString(from)
	if e != nil {
		return e
	}
	dst, e := windows.UTF16PtrFromString(to)
	if e != nil {
		return e
	}
	flags := uint32(windows.MOVEFILE_WRITE_THROUGH)
	if replace {
		flags |= windows.MOVEFILE_REPLACE_EXISTING
	}
	return windows.MoveFileEx(src, dst, flags)
}
func studioLocalSyncDirectory(_ string) error { return nil } // MoveFileEx WRITE_THROUGH above.
