package main

import (
	"strings"
	"testing"

	"croccoc/backend/transfer"
)

func TestNotificationsClaimTerminalOnceWithoutSensitiveFields(t *testing.T) {
	n := &notificationState{enabled: true}
	u := transfer.Update{TransferID: "private-id", State: transfer.Transferring}
	if n.claim(u) != "" {
		t.Fatal("nonterminal notification")
	}
	u.State = transfer.Completed
	if msg := n.claim(u); msg == "" || strings.Contains(msg, u.TransferID) {
		t.Fatal("missing or sensitive message")
	}
	if n.claim(u) != "" {
		t.Fatal("duplicate notification")
	}
	u.TransferID = "second"
	u.State = transfer.Failed
	if msg := n.claim(u); msg == "" || strings.Contains(msg, u.TransferID) {
		t.Fatal("missing or sensitive error message")
	}
	u.TransferID = "third"
	u.State = transfer.Cancelled
	n.enabled = false
	if n.claim(u) != "" {
		t.Fatal("disabled notification")
	}
	n.enabled = true
	if n.claim(u) != "" {
		t.Fatal("replayed disabled notification")
	}
	n.closed = true
	u.TransferID = "fourth"
	if n.claim(u) != "" {
		t.Fatal("closed notification")
	}
}
