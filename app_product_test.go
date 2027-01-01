package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"croccoc/backend/identity"
	"croccoc/backend/transfer"
)

type captureSendService struct {
	transfer.Service
	lastPaths []string
}

func (s *captureSendService) GetCrocInfo() transfer.CrocInfo {
	return transfer.CrocInfo{Available: true, Version: "11.6.4"}
}
func (s *captureSendService) StartSend(paths []string) (string, error) {
	s.lastPaths = append([]string(nil), paths...)
	return "tx-text-1", nil
}

func TestAppProductBindingsEndToEnd(t *testing.T) {
	svc := &captureSendService{}
	app := newApp(svc)
	app.productDir = t.TempDir()

	id, err := app.GetDeviceIdentity()
	if err != nil || id.DeviceID == "" {
		t.Fatalf("GetDeviceIdentity: %+v err=%v", id, err)
	}
	updated, err := app.SetDeviceName("Laptop Lab")
	if err != nil || updated.DisplayName != "Laptop Lab" {
		t.Fatalf("SetDeviceName: %+v err=%v", updated, err)
	}
	hidden, err := app.SetVisibilityMode(identity.VisibilityHidden)
	if err != nil || hidden.Visibility != identity.VisibilityHidden {
		t.Fatalf("SetVisibilityMode: %+v err=%v", hidden, err)
	}
	if app.GetLANDiscovery().Visibility != identity.VisibilityHidden {
		t.Fatalf("discovery visibility not synced")
	}

	// Simulate pairing from another device.
	other, err := identity.OpenManager(identity.Options{DefaultDisplayName: "Phone Peer"})
	if err != nil {
		t.Fatal(err)
	}
	ch, _ := other.CreatePairingChallenge(identity.DefaultPairingTTL)
	chJSON, _ := json.Marshal(ch)
	peer, err := app.VerifyAndPairPeer(string(chJSON))
	if err != nil || peer.DisplayName != "Phone Peer" {
		t.Fatalf("VerifyAndPairPeer: %+v err=%v", peer, err)
	}
	exported, err := app.ExportSettingsBundle()
	if err != nil || strings.Contains(strings.ToLower(exported), "private") {
		t.Fatalf("ExportSettingsBundle leaked or failed: %v", err)
	}

	// Policy & notifications.
	pol, err := app.GetRuntimePolicy()
	if err != nil || pol.PowerMode != transfer.PowerBalanced {
		t.Fatalf("GetRuntimePolicy: %+v err=%v", pol, err)
	}
	pol.CollisionPolicy = transfer.CollisionReject
	pol.Notifications.Failed = false
	if _, err := app.SetRuntimePolicy(pol); err != nil {
		t.Fatalf("SetRuntimePolicy: %v", err)
	}
	if app.notifications.allowsState(transfer.Failed) {
		t.Fatalf("expected failed notification suppressed by policy")
	}

	// Queue & text send.
	item, err := app.EnqueueTextPayload(transfer.QueueKindURL, "docs", "https://example.org", []transfer.QueueRecipient{{DeviceID: peer.DeviceID, Label: peer.Label}}, transfer.PriorityHigh)
	if err != nil || item.Priority != transfer.PriorityHigh {
		t.Fatalf("EnqueueTextPayload: %+v err=%v", item, err)
	}
	if _, err := app.UpdateQueueItem(item.ID, "pause", 0); err != nil {
		t.Fatalf("UpdateQueueItem pause: %v", err)
	}
	txID, err := app.SendTextPayload(transfer.QueueKindText, "note", "xin chao croccoc")
	if err != nil || txID != "tx-text-1" || len(svc.lastPaths) != 1 {
		t.Fatalf("SendTextPayload: tx=%q paths=%v err=%v", txID, svc.lastPaths, err)
	}
	raw, err := os.ReadFile(svc.lastPaths[0])
	if err != nil || string(raw) != "xin chao croccoc" {
		t.Fatalf("staged text mismatch: %q err=%v", string(raw), err)
	}

	// Dangerous file & manual peer helpers.
	if !app.CheckDangerousFile("patch.bat").Dangerous {
		t.Fatalf("expected patch.bat flagged dangerous")
	}
	if res, err := app.ValidateManualPeer("192.168.0.10:9009"); err != nil || res.Port != 9009 {
		t.Fatalf("ValidateManualPeer: %+v err=%v", res, err)
	}
}
