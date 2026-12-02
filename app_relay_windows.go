//go:build windows

package main

import (
	"encoding/json"
	"errors"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const nativeRelayStorageSupported = true
const relayCredentialTarget = "CrocCoc/relay/v1"
const relayCredentialTypeGeneric = 1
const relayCredentialPersistLocal = 2
const maxRelayCredentialBytes = 2560

var (
	relayCredDLL    = windows.NewLazySystemDLL("advapi32.dll")
	relayCredRead   = relayCredDLL.NewProc("CredReadW")
	relayCredWrite  = relayCredDLL.NewProc("CredWriteW")
	relayCredDelete = relayCredDLL.NewProc("CredDeleteW")
	relayCredFree   = relayCredDLL.NewProc("CredFree")
)

// Windows CREDENTIALW, with pointer fields aligned by the target ABI.
type relayCredential struct {
	Flags          uint32
	Type           uint32
	TargetName     *uint16
	Comment        *uint16
	LastWritten    windows.Filetime
	BlobSize       uint32
	Blob           *byte
	Persist        uint32
	AttributeCount uint32
	Attributes     uintptr
	TargetAlias    *uint16
	UserName       *uint16
}

func readStoredRelay() (relaySecret, bool, error) {
	target, _ := windows.UTF16PtrFromString(relayCredentialTarget)
	var credential *relayCredential
	ok, _, callErr := relayCredRead.Call(uintptr(unsafe.Pointer(target)), relayCredentialTypeGeneric, 0, uintptr(unsafe.Pointer(&credential)))
	runtime.KeepAlive(target)
	if ok == 0 {
		if errors.Is(callErr, windows.ERROR_NOT_FOUND) {
			return relaySecret{}, false, nil
		}
		return relaySecret{}, false, errRelayConfig
	}
	if credential == nil {
		return relaySecret{}, false, errRelayConfig
	}
	defer relayCredFree.Call(uintptr(unsafe.Pointer(credential)))
	if credential.Type != relayCredentialTypeGeneric || credential.BlobSize == 0 || credential.BlobSize > maxRelayCredentialBytes || credential.Blob == nil {
		return relaySecret{}, false, errRelayConfig
	}
	var result relaySecret
	blob := unsafe.Slice(credential.Blob, int(credential.BlobSize))
	if json.Unmarshal(blob, &result) != nil || !validPrivateRelay(result.Address, result.Password) {
		return relaySecret{}, false, errRelayConfig
	}
	return result, true, nil
}

func saveStoredRelay(secret relaySecret) error {
	if !validPrivateRelay(secret.Address, secret.Password) {
		return errRelayConfig
	}
	blob, err := json.Marshal(secret)
	if err != nil || len(blob) == 0 || len(blob) > maxRelayCredentialBytes {
		return errRelayConfig
	}
	defer clear(blob)
	target, _ := windows.UTF16PtrFromString(relayCredentialTarget)
	user, _ := windows.UTF16PtrFromString("CrocCoc")
	data := relayCredential{Type: relayCredentialTypeGeneric, TargetName: target, BlobSize: uint32(len(blob)),
		Blob: &blob[0], Persist: relayCredentialPersistLocal, UserName: user}
	ok, _, _ := relayCredWrite.Call(uintptr(unsafe.Pointer(&data)), 0)
	runtime.KeepAlive(data)
	runtime.KeepAlive(blob)
	if ok == 0 {
		return errRelayConfig
	}
	return nil
}

func clearStoredRelay() error {
	target, _ := windows.UTF16PtrFromString(relayCredentialTarget)
	ok, _, callErr := relayCredDelete.Call(uintptr(unsafe.Pointer(target)), relayCredentialTypeGeneric, 0)
	runtime.KeepAlive(target)
	if ok == 0 && !errors.Is(callErr, windows.ERROR_NOT_FOUND) {
		return errRelayConfig
	}
	return nil
}
