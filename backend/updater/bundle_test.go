package updater

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestBundleExtractionRejectsUnexpectedPaths(t *testing.T) {
	for _, extra := range []string{"", "../escape.exe", "bin/extra.exe", "CrocCoc.exe", "CROCCOC.EXE"} {
		var buffer bytes.Buffer
		w := zip.NewWriter(&buffer)
		for _, name := range managedFiles {
			f, err := w.Create(name)
			if err != nil { t.Fatal(err) }
			if _, err := f.Write([]byte(name)); err != nil { t.Fatal(err) }
		}
		if extra != "" {
			f, err := w.Create(extra)
			if err != nil { t.Fatal(err) }
			_, _ = f.Write([]byte("unexpected"))
		}
		if err := w.Close(); err != nil { t.Fatal(err) }
		reader, err := zip.NewReader(bytes.NewReader(buffer.Bytes()), int64(buffer.Len()))
		if err != nil { t.Fatal(err) }
		dest := filepath.Join(t.TempDir(), "candidate")
		err = extractBundle(reader, dest)
		if (err == nil) != (extra == "") {
			t.Fatalf("extra %q: %v", extra, err)
		}
	}
}

func TestSwapRollbackAndHealthyCommit(t *testing.T) {
	for _, healthy := range []bool{true, false} {
		t.Run(map[bool]string{true:"healthy",false:"failed"}[healthy],func(t *testing.T) {
			parent := t.TempDir()
			root := filepath.Join(parent,"CrocCoc")
			candidate := filepath.Join(parent,"candidate")
			backup := filepath.Join(parent,"backup")
			failed := filepath.Join(parent,"failed")
			for _, item := range []struct{path, value string}{{root,"old"},{candidate,"new"}} {
				if err := os.Mkdir(item.path,0700); err != nil {t.Fatal(err)}
				if err := os.WriteFile(filepath.Join(item.path,"CrocCoc.exe"),[]byte(item.value),0600); err != nil {t.Fatal(err)}
			}
			errHealth := errors.New("startup failed")
			err := Swap(root,candidate,backup,failed,func() error {
				if b,err:=os.ReadFile(filepath.Join(root,"CrocCoc.exe"));err!=nil||string(b)!="new" {t.Fatal("candidate not active")}
				if healthy { return nil }
				return errHealth
			})
			want := "new"
			if !healthy { want = "old" }
			if (healthy && err != nil) || (!healthy && !errors.Is(err,errHealth)) { t.Fatalf("swap: %v",err) }
			b,err := os.ReadFile(filepath.Join(root,"CrocCoc.exe"))
			if err != nil || string(b)!=want {t.Fatalf("active=%q err=%v",b,err)}
			if healthy {
				b,err = os.ReadFile(filepath.Join(backup,"CrocCoc.exe"))
				if err != nil || string(b)!="old" {t.Fatal("backup missing")}
			} else {
				b,err = os.ReadFile(filepath.Join(failed,"CrocCoc.exe"))
				if err != nil || string(b)!="new" {t.Fatal("failed candidate missing")}
			}
		})
	}
}

func TestSwapRestoresWhenCandidateRenameFails(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent,"root")
	if err := os.Mkdir(root,0700); err != nil { t.Fatal(err) }
	if err := Swap(root,filepath.Join(parent,"missing"),filepath.Join(parent,"backup"),filepath.Join(parent,"failed"),func() error {t.Fatal("health called");return nil});err==nil {
		t.Fatal("unexpected successful swap")
	}
	if _,err := os.Stat(root);err!=nil {t.Fatal("old directory not restored")}
}
