//go:build windows && !croc_no_tailcat

package transfer

import (
	"errors"
	"testing"
)

func TestConfigureRelayPublishesOnlyAfterPersist(t *testing.T) {
	s := &engineService{cfg:EngineServiceConfig{RelayAddress:"old:9009",RelayPassword:"old",RelayLabel:"old label"},sessions:make(map[string]*engineSession)}
	failure:=errors.New("store failed")
	if err:=s.ConfigureRelay("new:9009","new","new label",func()error{return failure}); !errors.Is(err,failure) {t.Fatalf("err=%v",err)}
	if s.cfg.RelayAddress!="old:9009"||s.cfg.RelayPassword!="old" {t.Fatal("changed configuration despite storage failure")}
	calls:=0
	persist:=func()error {calls++;return nil}
	s.preflightCount=1
	if err:=s.ConfigureRelay("new:9009","new","new label",persist);!errors.Is(err,ErrBusy) {t.Fatalf("preflight err=%v",err)}
	s.preflightCount=0
	s.sessions["active"]=&engineSession{}
	if err:=s.ConfigureRelay("new:9009","new","new label",persist);!errors.Is(err,ErrBusy) {t.Fatalf("active err=%v",err)}
	delete(s.sessions,"active")
	if calls!=0 {t.Fatal("busy configuration persisted")}
	if err:=s.ConfigureRelay("new:9009","new","new label",persist);err!=nil {t.Fatal(err)}
	address,label,ok:=s.RelayConfiguration()
	if calls!=1||address!="new:9009"||label!="new label"||!ok||s.cfg.RelayPassword!="new" {t.Fatal("configuration not published")}
}
