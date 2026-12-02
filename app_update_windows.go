//go:build windows

package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"croccoc/backend/transfer"
	"croccoc/backend/updater"
	"golang.org/x/sys/windows"
)

var errUpdateInstall = errors.New("UPDATE_INSTALL_FAILED")

func updateRoot() (string, error) {
	local := os.Getenv("LOCALAPPDATA")
	if !filepath.IsAbs(local) {
		return "", updater.ErrUnsupportedInstall
	}
	root := filepath.Join(local, "Programs", "CrocCoc")
	if err := updater.PlainDir(filepath.Dir(root)); err != nil {
		return "", err
	}
	return root, nil
}

func updateKey() ed25519.PublicKey {
	key, _ := hex.DecodeString(strings.TrimSpace(updatePublicKeyHex))
	return ed25519.PublicKey(key)
}

// startUpdateHelper uses a separate same-volume directory. It never receives
// an executable path from the WebView and never executes the downloaded ZIP.
func startUpdateHelper(staged, version string) error {
	root, err := updateRoot()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil || !strings.EqualFold(exe, filepath.Join(root, "CrocCoc.exe")) {
		return updater.ErrUnsupportedInstall
	}
	if err := updater.PlainDir(root); err != nil {
		return err
	}
	txn := root + ".update"
	unlock, err := lockUpdateTransaction(root)
	if err != nil {
		return err
	}
	defer unlock()
	// A completed transaction can be removed only after its helper exited.
	if status, err := updater.ReadTransactionStatus(txn); err == nil &&
		(status == updater.StatusComplete || status == updater.StatusRolledBack) {
		if updater.PlainDir(txn) == nil {
			_ = os.RemoveAll(txn)
		}
	}
	if err := os.Mkdir(txn, 0700); err != nil {
		return errUpdateInstall
	}
	handedOff := false
	defer func() {
		if !handedOff {
			_ = os.RemoveAll(txn)
		}
	}()
	source := filepath.Dir(staged)
	for _, name := range []string{updater.PackageName(version), "update-windows-amd64.json", "update-windows-amd64.sig"} {
		if err := updater.CopyRegular(filepath.Join(source, name), filepath.Join(txn, name)); err != nil {
			return err
		}
	}
	helper := filepath.Join(txn, "helper.exe")
	if err := updater.CopyRegular(exe, helper); err != nil {
		return err
	}
	cmd := exec.Command(helper, "--croccoc-update-helper", strconv.Itoa(os.Getpid()), version)
	cmd.Dir = txn
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if err := cmd.Start(); err != nil {
		return errUpdateInstall
	}
	handedOff = true
	_ = cmd.Process.Release()
	return nil
}

func waitParent(pid uint32) error {
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return nil // process already exited
	}
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	state, err := windows.WaitForSingleObject(handle, 30000)
	if err != nil || state != windows.WAIT_OBJECT_0 {
		return errUpdateInstall
	}
	return nil
}

func startHost(root string, args ...string) (*exec.Cmd, error) {
	cmd := exec.Command(filepath.Join(root, "CrocCoc.exe"), args...)
	cmd.Dir = root
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd, nil
}

func restartOld(root string) {
	if cmd, err := startHost(root); err == nil {
		_ = cmd.Process.Release()
	}
}

func updateHealth(root, txn, version string) error {
	var token [24]byte
	if _, err := rand.Read(token[:]); err != nil {
		return err
	}
	nonce := hex.EncodeToString(token[:])
	if err := os.WriteFile(filepath.Join(txn, "challenge"), []byte(version+":"+nonce), 0600); err != nil {
		return err
	}
	cmd, err := startHost(root, "--croccoc-update-health", nonce)
	if err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timer := time.NewTimer(45 * time.Second)
	defer timer.Stop()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return errUpdateInstall
		case <-timer.C:
			_ = cmd.Process.Kill()
			<-done
			return errUpdateInstall
		case <-ticker.C:
			if b, err := os.ReadFile(filepath.Join(txn, "healthy")); err == nil && string(b) == version+":"+nonce {
				grace := time.NewTimer(2 * time.Second)
				defer grace.Stop()
				select {
				case <-done:
					return errUpdateInstall
				case <-grace.C:
					return nil
				}
			}
		}
	}
}

// handleUpdateHelper is called before Wails startup. Its executable must be
// the copied helper at the fixed transaction path; the signed bundle is
// independently reverified, with a strictly newer version than this host.
func handleUpdateHelper() bool {
	if handleUpdateRecovery() {
		return true
	}
	if len(os.Args) < 2 || os.Args[1] != "--croccoc-update-helper" {
		return false
	}
	if !automaticInstallEnabled || len(os.Args) != 4 {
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
	pid, err := strconv.ParseUint(os.Args[2], 10, 32)
	if err != nil || pid == 0 || !updater.IsNewer(os.Args[3], localUpdateVersion()) {
		return true
	}
	version := os.Args[3]
	candidate := filepath.Join(txn, "candidate")
	backup := filepath.Join(txn, "backup")
	failed := filepath.Join(txn, "failed")
	unlock, err := lockUpdateTransaction(root)
	if err != nil {
		return true
	}
	defer unlock()
	writeStatus := func(status string) error {
		if err := updater.WriteTransactionStatus(txn, status); err != nil {
			return err
		}
		if status == updater.StatusComplete || status == updater.StatusRolledBack {
			clearUpdateRecovery()
		}
		return nil
	}
	if err := writeStatus(updater.StatusApplying); err != nil {
		return true
	}
	// Do not rename any installation until recovery on the next sign-in
	// is registered. A failure keeps the existing installation untouched.
	if err := registerUpdateRecovery(txn); err != nil {
		_ = writeStatus(updater.StatusRolledBack)
		if waitParent(uint32(pid)) == nil {
			restartOld(root)
		}
		return true
	}
	if err := waitParent(uint32(pid)); err != nil {
		writeStatus("rolled-back")
		return true
	}
	if err := updater.VerifyBundle(txn, version, localUpdateVersion(), updateKey(), candidate); err != nil {
		writeStatus("rolled-back")
		restartOld(root)
		return true
	}
	if err := updater.PreserveInstaller(root, candidate); err != nil {
		writeStatus("rolled-back")
		restartOld(root)
		return true
	}
	if err := updater.Swap(root, candidate, backup, failed, func() error {
		return updateHealth(root, txn, version)
	}); err != nil {
		if errors.Is(err, updater.ErrRollback) {
			writeStatus("recovery-required")
			return true
		}
		writeStatus("rolled-back")
		restartOld(root)
		return true
	}
	writeStatus("complete")
	// Keep the previous version on disk until the next update or explicit cleanup.
	return true
}

func acknowledgeUpdateHealth(a *App) {
	if len(os.Args) != 3 || os.Args[1] != "--croccoc-update-health" || !a.GetCrocInfo().Available {
		return
	}
	nonce := os.Args[2]
	if len(nonce) != 48 {
		return
	}
	if _, err := hex.DecodeString(nonce); err != nil {
		return
	}
	root, err := updateRoot()
	if err != nil {
		return
	}
	exe, err := os.Executable()
	txn := root + ".update"
	if err != nil || !strings.EqualFold(exe, filepath.Join(root, "CrocCoc.exe")) || updater.PlainDir(txn) != nil {
		return
	}
	expected := localUpdateVersion() + ":" + nonce
	if data, err := os.ReadFile(filepath.Join(txn, "challenge")); err != nil || string(data) != expected {
		return
	}
	_ = os.WriteFile(filepath.Join(txn, "healthy"), []byte(expected), 0600)
}

// Native admission check includes terminal sessions still holding resources.
func canApplyUpdate(a *App) bool {
	active, ok := a.transfers.(interface {
		ActiveTransferSnapshot() (transfer.SessionSnapshot, bool)
	})
	if !ok {
		return false
	}
	_, found := active.ActiveTransferSnapshot()
	return !found
}

// Reject ordinary launches in the short swap window. Only the new host
// challenged by the helper may start until the transaction settles.
func allowUpdateStartup() bool {
	root, err := updateRoot()
	if err != nil {
		return true
	}
	exe, err := os.Executable()
	if err != nil || !strings.EqualFold(exe, filepath.Join(root, "CrocCoc.exe")) {
		return true
	}
	txn := root + ".update"
	status, err := updater.ReadTransactionStatus(txn)
	if errors.Is(err, os.ErrNotExist) || (err != nil && !automaticInstallEnabled) {
		return true
	}
	if err != nil {
		// No transaction directory is the normal first-launch case.
		if _, statErr := os.Lstat(txn); errors.Is(statErr, os.ErrNotExist) {
			return true
		}
		return false
	}
	if status == updater.StatusComplete || status == updater.StatusRolledBack {
		return true
	}
	if status == updater.StatusApplying && len(os.Args) == 3 && os.Args[1] == "--croccoc-update-health" {
		challenge, err := os.ReadFile(filepath.Join(txn, "challenge"))
		return err == nil && string(challenge) == localUpdateVersion()+":"+os.Args[2]
	}
	// An ordinary launch during an interrupted transaction hands recovery
	// to the separate old helper, then exits to release the running image.
	if automaticInstallEnabled {
		startRecoveryHelper(root)
	}
	return false
}
