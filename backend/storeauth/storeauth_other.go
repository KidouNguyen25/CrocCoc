//go:build !windows

package storeauth

func IsCrocCocStorePackage() bool { return false }

func Verify() Result {
	return Result{Channel: "unsupported", State: "not_supported"}
}
