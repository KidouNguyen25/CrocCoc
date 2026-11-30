package transfer

import (
	"errors"
	"testing"
)

func TestCoordinatorBeginResumeReusesOnlyValidOpaqueID(t *testing.T) {
	const id = "00112233445566778899aabbccddeeff"
	var coordinator Coordinator

	started, err := coordinator.BeginResume(id, true)
	if err != nil {
		t.Fatal(err)
	}
	if started.TransferID != id || started.State != Preparing || started.Revision != 1 {
		t.Fatalf("unexpected resumed snapshot: %#v", started)
	}
	if _, err := coordinator.BeginResume("not-an-id", true); !errors.Is(err, ErrResumeCheckpoint) {
		t.Fatalf("invalid ID error = %v, want ErrResumeCheckpoint", err)
	}
	if _, err := coordinator.BeginResume(id, false); !errors.Is(err, ErrBusy) {
		t.Fatalf("concurrent resume error = %v, want ErrBusy", err)
	}
	if _, ok := coordinator.Advance(id, WaitingForPeer); !ok {
		t.Fatal("resumed session could not enter WAITING_FOR_PEER")
	}
	if snapshot, ok := coordinator.Snapshot(id); !ok || snapshot.State != WaitingForPeer {
		t.Fatalf("resumed session snapshot = %#v, %v", snapshot, ok)
	}
}
