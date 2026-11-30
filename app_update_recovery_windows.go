//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"croccoc/backend/updater"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const recoveryRunOnceKey = `Software\Microsoft\Windows\CurrentVersion\RunOnce`
const recoveryRunOnceValue = "!CrocCocUpdateRecovery"

// A fixed file outside the transaction directory serializes stage, swap and
// recovery across processes and desktop sessions. Windows releases the handle
// on process termination. No lock is acquired through an arbitrary UI path.
func lockUpdateTransaction(root string) (func(), error) {
	if updater.PlainDir(filepath.Dir(root)) != nil {
		return nil, updater.ErrRollback
	}
	path, err := windows.UTF16PtrFromString(root + ".update.lock")
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		handle, err := windows.CreateFile(path, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil,
			windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
		if err == nil {
			var info windows.ByHandleFileInformation
			if windows.GetFileInformationByHandle(handle, &info) != nil ||
				info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 ||
				info.NumberOfLinks != 1 {
				windows.CloseHandle(handle)
				return nil, updater.ErrRollback
			}
			return func() { _ = windows.CloseHandle(handle) }, nil
		}
		if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) || time.Now().After(deadline) {
			return nil, err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Register recovery before either directory rename. RunOnce uses the old host
// copied into the fixed transaction directory; it never executes downloaded
// code. The registration is removed after the journal reaches a settled state.
func registerUpdateRecovery(txn string) error {
	if updater.PlainDir(txn) != nil {
		return updater.ErrRollback
	}
	helper := filepath.Join(txn, "helper.exe")
	if strings.ContainsAny(helper, "\"\r\n") {
		return updater.ErrRollback
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, recoveryRunOnceKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	return key.SetStringValue(recoveryRunOnceValue, "\""+helper+"\" --croccoc-update-recover")
}

func clearUpdateRecovery() {
	key, err := registry.OpenKey(registry.CURRENT_USER, recoveryRunOnceKey, registry.SET_VALUE)
	if err == nil {
		_ = key.DeleteValue(recoveryRunOnceValue)
		_ = key.Close()
	}
}

func startRecoveryHelper(root string) {
	txn := root + ".update"
	if updater.PlainDir(txn) != nil {
		return
	}
	helper := filepath.Join(txn, "helper.exe")
	info, err := os.Lstat(helper)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	cmd := exec.Command(helper, "--croccoc-update-recover", strconv.Itoa(os.Getpid()))
	cmd.Dir = txn
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if cmd.Start() == nil {
		_ = cmd.Process.Release()
	}
}

func handleUpdateRecovery() bool {
	if len(os.Args) < 2 || os.Args[1] != "--croccoc-update-recover" {
		return false
	}
	if !automaticInstallEnabled || len(os.Args) > 3 {
		return true
	}
	root, err := updateRoot()
	if err != nil {
		return true
	}
	txn := root + ".update"
	exe, err := os.Executable()
	if err != nil || !strings.EqualFold(exe, filepath.Join(txn, "helper.exe")) || updater.PlainDir(txn) != nil {
		return true
	}
	if len(os.Args) == 3 {
		pid, err := strconv.ParseUint(os.Args[2], 10, 32)
		if err != nil || pid == 0 || waitParent(uint32(pid)) != nil {
			return true
		}
	}
	unlock, err := lockUpdateTransaction(root)
	if err != nil {
		return true
	}
	defer unlock()
	status, err := updater.ReadTransactionStatus(txn)
	if err != nil {
		return true
	}
	if status == updater.StatusComplete || status == updater.StatusRolledBack {
		clearUpdateRecovery()
		return true
	}
	if err := updater.RecoverInterruptedSwap(root); err != nil {
		_ = updater.WriteTransactionStatus(txn, updater.StatusRecoveryRequired)
		return true
	}
	clearUpdateRecovery()
	restartOld(root)
	return true
}
