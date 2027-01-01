//go:build windows

package identity

import (
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const cryptProtectUIForbidden = 0x1

var (
	crypt32          = windows.NewLazySystemDLL("crypt32.dll")
	cryptProtectData = crypt32.NewProc("CryptProtectData")
	cryptUnprotect   = crypt32.NewProc("CryptUnprotectData")
	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	localFree        = kernel32.NewProc("LocalFree")
	identityEntropy  = []byte("CrocCoc.DeviceIdentity.v1")
)

type dataBlob struct {
	Size uint32
	Data *byte
}

func bytesToBlob(b []byte) dataBlob {
	if len(b) == 0 {
		return dataBlob{}
	}
	return dataBlob{Size: uint32(len(b)), Data: &b[0]}
}

type dpapiSealer struct{}

func defaultSealer() KeySealer {
	return dpapiSealer{}
}

func (dpapiSealer) Seal(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, ErrStorageFailed
	}
	in := bytesToBlob(plain)
	entropy := bytesToBlob(identityEntropy)
	var out dataBlob
	ok, _, _ := cryptProtectData.Call(
		uintptr(unsafe.Pointer(&in)),
		0,
		uintptr(unsafe.Pointer(&entropy)),
		0,
		0,
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&out)),
	)
	runtime.KeepAlive(plain)
	runtime.KeepAlive(identityEntropy)
	if ok == 0 || out.Data == nil {
		return nil, ErrStorageFailed
	}
	defer localFree.Call(uintptr(unsafe.Pointer(out.Data)))
	copied := make([]byte, out.Size)
	copy(copied, unsafe.Slice(out.Data, out.Size))
	return copied, nil
}

func (dpapiSealer) Open(sealed []byte) ([]byte, error) {
	if len(sealed) == 0 {
		return nil, ErrStorageFailed
	}
	in := bytesToBlob(sealed)
	entropy := bytesToBlob(identityEntropy)
	var out dataBlob
	ok, _, _ := cryptUnprotect.Call(
		uintptr(unsafe.Pointer(&in)),
		0,
		uintptr(unsafe.Pointer(&entropy)),
		0,
		0,
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&out)),
	)
	runtime.KeepAlive(sealed)
	runtime.KeepAlive(identityEntropy)
	if ok == 0 || out.Data == nil {
		return nil, ErrStorageFailed
	}
	defer localFree.Call(uintptr(unsafe.Pointer(out.Data)))
	copied := make([]byte, out.Size)
	copy(copied, unsafe.Slice(out.Data, out.Size))
	return copied, nil
}
