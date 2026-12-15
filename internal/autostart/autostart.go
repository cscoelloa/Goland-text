//go:build windows

// Package autostart registers the program under the current user's Run key.
// It needs no administrator rights and no scheduled task or service.
package autostart

import (
	"errors"
	"syscall"
	"unsafe"

	"autocorrector-es/internal/winapi"
)

const (
	runKey = `Software\Microsoft\Windows\CurrentVersion\Run`
	name   = "AutocorrectorES"

	hkeyCurrentUser   = 0x80000001
	keyQueryValue     = 0x0001
	keySetValue       = 0x0002
	regSZ             = 1
	errorFileNotFound = syscall.Errno(2)
)

var (
	advapi32         = winapi.SystemDLL("advapi32.dll")
	pRegCreateKeyEx  = advapi32.NewProc("RegCreateKeyExW")
	pRegOpenKeyEx    = advapi32.NewProc("RegOpenKeyExW")
	pRegSetValueEx   = advapi32.NewProc("RegSetValueExW")
	pRegDeleteValue  = advapi32.NewProc("RegDeleteValueW")
	pRegQueryValueEx = advapi32.NewProc("RegQueryValueExW")
	pRegCloseKey     = advapi32.NewProc("RegCloseKey")
)

func ptr(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

// status turns a registry LSTATUS into an error.
func status(r uintptr) error {
	if r == 0 {
		return nil
	}
	return syscall.Errno(r)
}

// Enable starts exe at every logon of the current user.
func Enable(exe string) error {
	var key uintptr
	if err := status(callCreate(&key)); err != nil {
		return err
	}
	defer pRegCloseKey.Call(key)
	val, err := syscall.UTF16FromString(`"` + exe + `"`)
	if err != nil {
		return err
	}
	r, _, _ := pRegSetValueEx.Call(key, uintptr(unsafe.Pointer(ptr(name))), 0, regSZ,
		uintptr(unsafe.Pointer(&val[0])), uintptr(len(val)*2))
	return status(r)
}

func callCreate(key *uintptr) uintptr {
	r, _, _ := pRegCreateKeyEx.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(ptr(runKey))), 0, 0, 0,
		keySetValue, 0, uintptr(unsafe.Pointer(key)), 0)
	return r
}

func open(access uintptr) (uintptr, error) {
	var key uintptr
	r, _, _ := pRegOpenKeyEx.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(ptr(runKey))), 0, access,
		uintptr(unsafe.Pointer(&key)))
	return key, status(r)
}

// Disable removes the startup entry (not an error if it was absent).
func Disable() error {
	key, err := open(keySetValue)
	if err != nil {
		if errors.Is(err, errorFileNotFound) {
			return nil
		}
		return err
	}
	defer pRegCloseKey.Call(key)
	r, _, _ := pRegDeleteValue.Call(key, uintptr(unsafe.Pointer(ptr(name))))
	if err := status(r); err != nil && !errors.Is(err, errorFileNotFound) {
		return err
	}
	return nil
}

// Enabled reports whether the startup entry exists.
func Enabled() bool {
	key, err := open(keyQueryValue)
	if err != nil {
		return false
	}
	defer pRegCloseKey.Call(key)
	var size uint32
	r, _, _ := pRegQueryValueEx.Call(key, uintptr(unsafe.Pointer(ptr(name))), 0, 0, 0, uintptr(unsafe.Pointer(&size)))
	return r == 0
}
