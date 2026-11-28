package updater

import (
	"os"
	"path/filepath"
	"testing"
)

// Windows TEMP can use an 8.3 alias while LOCALAPPDATA uses the long
// spelling. Resolve only the test-owned fixture directory; production
// PlainDir must continue rejecting redirected or ambiguous paths.
func recoveryTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil { t.Fatal(err) }
	return dir
}

func makeRecoveryInstall(t *testing.T,root,value string) {
	t.Helper()
	if err:=os.MkdirAll(filepath.Join(root,"bin"),0700);err!=nil {t.Fatal(err)}
	for _,name:=range []string{"CrocCoc.exe","bin/croccoc-engine.exe","unins000.exe","unins000.dat"} {
		if err:=os.WriteFile(filepath.Join(root,filepath.FromSlash(name)),[]byte(value),0600);err!=nil {t.Fatal(err)}
	}
}

func TestRecoverInterruptedSwap(t *testing.T) {
	for _,stage:=range []string{"before-move","after-backup","after-activate","after-quarantine","after-restore","complete","invalid-backup","conflict"} {
		t.Run(stage,func(t *testing.T) {
			root:=filepath.Join(recoveryTempDir(t),"CrocCoc")
			txn:=root+".update"
			if err:=os.Mkdir(txn,0700);err!=nil {t.Fatal(err)}
			if err:=os.WriteFile(filepath.Join(txn,"helper.exe"),[]byte("old"),0600);err!=nil {t.Fatal(err)}
			makeRecoveryInstall(t,root,"old")
			candidate,backup,failed:=filepath.Join(txn,"candidate"),filepath.Join(txn,"backup"),filepath.Join(txn,"failed")
			makeRecoveryInstall(t,candidate,"new")
			if err:=WriteTransactionStatus(txn,StatusApplying);err!=nil {t.Fatal(err)}
			if stage!="before-move" {
				if err:=os.Rename(root,backup);err!=nil {t.Fatal(err)}
			}
			if stage=="after-activate"||stage=="after-quarantine"||stage=="after-restore"||stage=="complete"||stage=="conflict" {
				if err:=os.Rename(candidate,root);err!=nil {t.Fatal(err)}
			}
			if stage=="after-quarantine"||stage=="after-restore" {
				if err:=os.Rename(root,failed);err!=nil {t.Fatal(err)}
			}
			if stage=="after-restore" {
				if err:=os.Rename(backup,root);err!=nil {t.Fatal(err)}
			}
			if stage=="complete" {
				if err:=WriteTransactionStatus(txn,StatusComplete);err!=nil {t.Fatal(err)}
			}
			if stage=="invalid-backup" {
				if err:=os.WriteFile(filepath.Join(backup,"CrocCoc.exe"),[]byte("wrong"),0600);err!=nil {t.Fatal(err)}
			}
			if stage=="conflict" {makeRecoveryInstall(t,candidate,"other")}
			err:=RecoverInterruptedSwap(root)
			if stage=="invalid-backup"||stage=="conflict" {
				if err==nil {t.Fatal("ambiguous or untrusted state accepted")}
				if _,err:=os.Stat(backup);err!=nil {t.Fatal("backup destroyed")}
				return
			}
			if err!=nil {t.Fatal(err)}
			want,expectedStatus:="old",StatusRolledBack
			if stage=="complete" {want,expectedStatus="new",StatusComplete}
			if b,err:=os.ReadFile(filepath.Join(root,"CrocCoc.exe"));err!=nil||string(b)!=want {t.Fatalf("active=%q err=%v",b,err)}
			if status,err:=ReadTransactionStatus(txn);err!=nil||status!=expectedStatus {t.Fatalf("status=%q err=%v",status,err)}
			if err:=RecoverInterruptedSwap(root);err!=nil {t.Fatal("recovery not idempotent",err)}
		})
	}
}

func TestReadTransactionStatusRejectsInvalid(t *testing.T) {
	txn:=recoveryTempDir(t)
	if err:=WriteTransactionStatus(txn,"unknown");err==nil {t.Fatal("invalid status accepted")}
	if err:=os.WriteFile(filepath.Join(txn,"status"),make([]byte,33),0600);err!=nil {t.Fatal(err)}
	if _,err:=ReadTransactionStatus(txn);err==nil {t.Fatal("oversized status accepted")}
	if err:=WriteTransactionStatus(txn,StatusApplying);err!=nil {t.Fatal(err)}
	if err:=WriteTransactionStatus(txn,StatusComplete);err!=nil {t.Fatal(err)}
	if s,err:=ReadTransactionStatus(txn);err!=nil||s!=StatusComplete {t.Fatalf("%q %v",s,err)}
}