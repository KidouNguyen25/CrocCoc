//go:build windows

package storeauth

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"
)

const (
	errorInsufficientBuffer = 122
	appModelErrorNoPackage  = 15700
)

var (
	kernel32                    = syscall.NewLazyDLL("kernel32.dll")
	getCurrentPackageFamilyName = kernel32.NewProc("GetCurrentPackageFamilyName")
)

// IsCrocCocStorePackage reports whether Windows assigned the exact package
// family registered in Partner Center. It does not query licensing.
func IsCrocCocStorePackage() bool {
	family, packaged, err := currentPackageFamilyName()
	return packaged && err == nil && family == ExpectedPackageFamilyName
}

// Verify checks the immutable Windows package family identity first. Only a
// package with CrocCoc's Partner Center PFN is allowed to query Store licensing.
// The direct-download EXE remains on its separate Ed25519 Web Trust path.
func Verify() Result {
	family, packaged, err := currentPackageFamilyName()
	if !packaged {
		return Result{Channel: "direct", State: "not_store_package"}
	}
	if err != nil {
		return Result{Channel: "microsoft-store", State: "identity_unavailable"}
	}
	if family != ExpectedPackageFamilyName {
		return Result{Channel: "other-package", State: "identity_mismatch", PackageFamilyName: family}
	}

	executable, err := os.Executable()
	if err != nil {
		return Result{Channel: "microsoft-store", State: "license_unavailable", PackageFamilyName: family}
	}
	probePath := filepath.Join(filepath.Dir(executable), "CrocCoc.StoreLicenseProbe.exe")
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, probePath)
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	output, err := command.Output()
	if err != nil {
		return Result{Channel: "microsoft-store", State: "license_unavailable", PackageFamilyName: family}
	}
	probe, err := parseLicenseProbe(output)
	if err != nil {
		return Result{Channel: "microsoft-store", State: "license_unavailable", PackageFamilyName: family}
	}
	return resultFromLicense(family, probe)
}

func currentPackageFamilyName() (string, bool, error) {
	var length uint32
	result, _, _ := getCurrentPackageFamilyName.Call(
		uintptr(unsafe.Pointer(&length)),
		0,
	)
	code := uint32(result)
	if code == appModelErrorNoPackage {
		return "", false, nil
	}
	if code != errorInsufficientBuffer || length == 0 || length > 512 {
		return "", true, syscall.Errno(code)
	}

	buffer := make([]uint16, length)
	result, _, _ = getCurrentPackageFamilyName.Call(
		uintptr(unsafe.Pointer(&length)),
		uintptr(unsafe.Pointer(&buffer[0])),
	)
	if result != 0 {
		return "", true, syscall.Errno(uint32(result))
	}
	return syscall.UTF16ToString(buffer), true, nil
}
