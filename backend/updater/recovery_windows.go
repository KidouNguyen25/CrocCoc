//go:build windows

package updater

import "golang.org/x/sys/windows"

// Replace the journal in a single same-volume operation with write-through.
func replaceStatus(from, to string) error {
	src,err:=windows.UTF16PtrFromString(from)
	if err!=nil {return err}
	dst,err:=windows.UTF16PtrFromString(to)
	if err!=nil {return err}
	return windows.MoveFileEx(src,dst,windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}
