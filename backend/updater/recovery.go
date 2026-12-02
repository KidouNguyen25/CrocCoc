package updater

import (
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// Recovery is conservative: only the known same-volume transaction layout is
// allowed. The caller must hold the exclusive transaction lock and have
// stopped all processes using the installation before calling this function.
const (
	StatusApplying = "applying"
	StatusComplete = "complete"
	StatusRolledBack = "rolled-back"
	StatusRecoveryRequired = "recovery-required"
)

func WriteTransactionStatus(txn, status string) error {
	switch status {
	case StatusApplying, StatusComplete, StatusRolledBack, StatusRecoveryRequired:
	default:
		return ErrRollback
	}
	if PlainDir(txn) != nil { return ErrRollback }
	tmp,err:=os.CreateTemp(txn,"status-")
	if err!=nil {return err}
	defer os.Remove(tmp.Name())
	_,writeErr:=io.WriteString(tmp,status)
	syncErr:=tmp.Sync()
	closeErr:=tmp.Close()
	if err:=errors.Join(writeErr,syncErr,closeErr);err!=nil {return err}
	return replaceStatus(tmp.Name(),filepath.Join(txn,"status"))
}

func ReadTransactionStatus(txn string) (string,error) {
	if PlainDir(txn)!=nil {return "",ErrRollback}
	path:=filepath.Join(txn,"status")
	info,err:=os.Lstat(path)
	if err!=nil {return "",err}
	if !info.Mode().IsRegular() || info.Size()>32 {return "",ErrRollback}
	f,err:=os.Open(path)
	if err!=nil {return "",err}
	defer f.Close()
	b,err:=io.ReadAll(io.LimitReader(f,33))
	if err!=nil {return "",err}
	status:=string(b)
	switch status {
	case StatusApplying, StatusComplete, StatusRolledBack, StatusRecoveryRequired:
		return status,nil
	}
	return "",ErrRollback
}

func dirExists(path string) (bool,error) {
	_,err:=os.Lstat(path)
	if errors.Is(err,os.ErrNotExist) {return false,nil}
	if err!=nil || PlainDir(path)!=nil {return false,ErrRollback}
	return true,nil
}

func recoveryDigest(path string) ([32]byte,error) {
	var result [32]byte
	info,err:=os.Lstat(path)
	if err!=nil || !info.Mode().IsRegular() || info.Size()<=0 || info.Size()>maxInstaller {return result,ErrRollback}
	f,err:=os.Open(path)
	if err!=nil {return result,err}
	defer f.Close()
	h:=sha256.New()
	n,err:=io.Copy(h,io.LimitReader(f,maxInstaller+1))
	if err!=nil || n!=info.Size() {return result,ErrRollback}
	copy(result[:],h.Sum(nil))
	return result,nil
}

// RecoverInterruptedSwap restores the old installation after an interrupted
// applying transaction. The retained old host must match the copied helper.
// Never remove directories or overwrite existing files during recovery.
// A completed transaction is never rolled back by this routine.
func RecoverInterruptedSwap(root string) error {
	txn:=root+".update"
	if !filepath.IsAbs(root) || PlainDir(filepath.Dir(root))!=nil || PlainDir(txn)!=nil {
		return ErrRollback
	}
	status,err:=ReadTransactionStatus(txn)
	if err!=nil {return err}
	if status==StatusComplete || status==StatusRolledBack {return nil}
	backup:=filepath.Join(txn,"backup")
	candidate:=filepath.Join(txn,"candidate")
	failed:=filepath.Join(txn,"failed")
	rootExists,err:=dirExists(root)
	if err!=nil {return err}
	backupExists,err:=dirExists(backup)
	if err!=nil {return err}
	candidateExists,err:=dirExists(candidate)
	if err!=nil {return err}
	failedExists,err:=dirExists(failed)
	if err!=nil {return err}
	helperDigest,err:=recoveryDigest(filepath.Join(txn,"helper.exe"))
	if err!=nil {return err}
	oldRoot:=root
	if backupExists {oldRoot=backup}
	if !backupExists && !rootExists {return ErrRollback}
	digest,err:=recoveryDigest(filepath.Join(oldRoot,"CrocCoc.exe"))
	if err!=nil || digest!=helperDigest {return ErrRollback}
	if PlainDir(filepath.Join(oldRoot,"bin"))!=nil {return ErrRollback}
	for _,name:=range []string{"bin/croccoc-engine.exe","unins000.exe","unins000.dat"} {
		info,err:=os.Lstat(filepath.Join(oldRoot,filepath.FromSlash(name)))
		if err!=nil || !info.Mode().IsRegular() {return ErrRollback}
	}
	if backupExists {
		if rootExists {
			// If both candidate and root exist, or a previous failed
			// directory already exists, we cannot infer a safe swap.
			if candidateExists || failedExists {return ErrRollback}
			if err:=os.Rename(root,failed);err!=nil {return ErrRollback}
		}
		if err:=os.Rename(backup,root);err!=nil {return ErrRollback}
	}
	return WriteTransactionStatus(txn,StatusRolledBack)
}
