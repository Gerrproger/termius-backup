//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	advapi32          = syscall.NewLazyDLL("advapi32.dll")
	procCredReadW     = advapi32.NewProc("CredReadW")
	procCredWriteW    = advapi32.NewProc("CredWriteW")
	procCredDeleteW   = advapi32.NewProc("CredDeleteW")
	procCredFree      = advapi32.NewProc("CredFree")
)

const (
	credTypeGeneric  = 1
	credPersistLocal = 2
)

type credential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        syscall.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

func getTermiusDataDir() string {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			fatalf("cannot determine home directory: %v", err)
		}
		appData = filepath.Join(home, "AppData", "Roaming")
	}
	return filepath.Join(appData, "Termius")
}

func getKeychainKey() (string, error) {
	targetName, _ := syscall.UTF16PtrFromString("Termius/localKey")
	var cred *credential

	ret, _, err := procCredReadW.Call(
		uintptr(unsafe.Pointer(targetName)),
		uintptr(credTypeGeneric),
		0,
		uintptr(unsafe.Pointer(&cred)),
	)
	if ret == 0 {
		return "", fmt.Errorf("cannot read Termius key from Windows Credential Manager: %v\nMake sure Termius has been used on this machine", err)
	}
	defer procCredFree.Call(uintptr(unsafe.Pointer(cred)))

	blob := unsafe.Slice(cred.CredentialBlob, cred.CredentialBlobSize)
	return string(blob), nil
}

func setKeychainKey(key string) error {
	targetName, _ := syscall.UTF16PtrFromString("Termius/localKey")
	userName, _ := syscall.UTF16PtrFromString("localKey")

	// Delete existing entry (ignore errors)
	procCredDeleteW.Call(
		uintptr(unsafe.Pointer(targetName)),
		uintptr(credTypeGeneric),
		0,
	)

	blob := []byte(key)
	cred := credential{
		Type:               credTypeGeneric,
		TargetName:         targetName,
		CredentialBlobSize: uint32(len(blob)),
		CredentialBlob:     &blob[0],
		Persist:            credPersistLocal,
		UserName:           userName,
	}

	ret, _, err := procCredWriteW.Call(
		uintptr(unsafe.Pointer(&cred)),
		0,
	)
	if ret == 0 {
		return fmt.Errorf("cannot write Termius key to Windows Credential Manager: %v", err)
	}
	return nil
}

func isTermiusRunning() bool {
	cmd := exec.Command("tasklist", "/FI", "IMAGENAME eq Termius.exe", "/NH")
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), "Termius.exe")
}

func closeTermiusHint() string {
	return "On Windows: close Termius from the system tray, or run `taskkill /IM Termius.exe`"
}
