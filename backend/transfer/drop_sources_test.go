package transfer

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInspectDroppedSources(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root,"folder")
	if err:=os.Mkdir(dir,0700);err!=nil {t.Fatal(err)}
	file:=filepath.Join(root,"file.txt")
	if err:=os.WriteFile(file,[]byte("abc"),0600);err!=nil {t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(dir,"nested.txt"),[]byte("hello"),0600);err!=nil {t.Fatal(err)}
	got,err:=InspectDroppedSources([]string{file,dir,file})
	if err!=nil||len(got)!=2||got[0].IsDirectory||got[0].Size!=3||!got[1].IsDirectory||got[1].Size!=5 {
		t.Fatalf("got=%+v err=%v",got,err)
	}
	for _, paths:=range [][]string{nil,{"relative.txt"},{filepath.Join(root,"missing")}} {
		if _,err:=InspectDroppedSources(paths);err==nil {t.Fatalf("accepted %v",paths)}
	}
}
