package transfer

import (
	"errors"
	"testing"
)

func TestCoordinatorRegistryKeepsConcurrentSessionsIndependent(t *testing.T) {
	r := NewCoordinatorRegistry(2, 4)
	a, err := r.Begin()
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.BeginReceive()
	if err != nil {
		t.Fatal(err)
	}
	if a.TransferID == b.TransferID {
		t.Fatal("session IDs collided")
	}
	if r.ActiveCount() != 2 {
		t.Fatalf("active=%d want 2", r.ActiveCount())
	}
	if _, err := r.Begin(); !errors.Is(err, ErrBusy) {
		t.Fatalf("limit not enforced: %v", err)
	}
	if got, ok := r.Advance(a.TransferID, WaitingForPeer); !ok || got.Revision != 2 {
		t.Fatalf("first transition: %+v %t", got, ok)
	}
	if got, ok := r.Advance(b.TransferID, WaitingForPeer); !ok || got.Revision != 2 {
		t.Fatalf("second transition: %+v %t", got, ok)
	}
	if _, ok := r.Advance(b.TransferID, Transferring); ok {
		t.Fatal("receiver bypassed consent")
	}
	if _, ok := r.Cancel(a.TransferID); !ok {
		t.Fatal("first cancellation rejected")
	}
	if got, ok := r.Snapshot(b.TransferID); !ok || got.State != WaitingForPeer || got.Revision != 2 {
		t.Fatalf("session isolation failed: %+v %t", got, ok)
	}
	if _, ok := r.Advance(a.TransferID, Cancelled); !ok {
		t.Fatal("terminal transition rejected")
	}
	if !r.Release(a.TransferID) {
		t.Fatal("first session did not release")
	}
	if got, ok := r.Snapshot(a.TransferID); !ok || got.State != Cancelled {
		t.Fatalf("history missing: %+v %t", got, ok)
	}
	if r.ActiveCount() != 1 {
		t.Fatalf("active=%d want 1", r.ActiveCount())
	}
}

func TestCoordinatorRegistryBoundsHistoryAndRetainsCleanupPending(t *testing.T) {
	r := NewCoordinatorRegistry(1, 1)
	a, err := r.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Fail(a.TransferID, ErrTransferFailed); !ok {
		t.Fatal("fail rejected")
	}
	if _, ok := r.SetTerminalFlags(a.TransferID, false, true); !ok {
		t.Fatal("cleanup flag rejected")
	}
	if r.Release(a.TransferID) {
		t.Fatal("released while cleanup pending")
	}
	if _, err := r.Begin(); !errors.Is(err, ErrBusy) {
		t.Fatalf("admitted during cleanup: %v", err)
	}
	if _, ok := r.SetTerminalFlags(a.TransferID, false, false); !ok {
		t.Fatal("cleanup clear rejected")
	}
	if !r.Release(a.TransferID) {
		t.Fatal("cleaned session did not release")
	}
	b, err := r.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Fail(b.TransferID, ErrTransferFailed); !ok {
		t.Fatal("second fail rejected")
	}
	if !r.Release(b.TransferID) {
		t.Fatal("second release rejected")
	}
	if r.HistoryCount() != 1 {
		t.Fatalf("history=%d want 1", r.HistoryCount())
	}
	if _, ok := r.Snapshot(a.TransferID); ok {
		t.Fatal("old history was not evicted")
	}
	if _, ok := r.Snapshot(b.TransferID); !ok {
		t.Fatal("new history missing")
	}
}

func TestCoordinatorRegistryArchivesDirectFinalizerRelease(t *testing.T) {
	r := NewCoordinatorRegistry(2, 2)
	a, err := r.Begin()
	if err != nil {
		t.Fatal(err)
	}
	c := r.For(a.TransferID)
	if c == nil {
		t.Fatal("coordinator pointer missing")
	}
	if _, ok := c.Fail(a.TransferID, ErrTransferFailed); !ok {
		t.Fatal("fail rejected")
	}
	if !c.Release(a.TransferID) {
		t.Fatal("direct release rejected")
	}
	if !r.Archive(a.TransferID) {
		t.Fatal("direct release not archived")
	}
	if got, ok := r.Snapshot(a.TransferID); !ok || got.State != Failed {
		t.Fatalf("archived snapshot missing: %+v %t", got, ok)
	}
	if r.ActiveCount() != 0 {
		t.Fatalf("active=%d want 0", r.ActiveCount())
	}
}

func TestCoordinatorRegistryResumeReusesHistoricalIDAfterPriorGeneration(t *testing.T) {
	r := NewCoordinatorRegistry(1, 2)
	id := "0123456789abcdef0123456789abcdef"
	if _, err := r.BeginResume(id, false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.BeginResume(id, false); !errors.Is(err, ErrBusy) {
		t.Fatalf("duplicate active resume: %v", err)
	}
	if _, err := r.Begin(); !errors.Is(err, ErrBusy) {
		t.Fatalf("capacity not enforced: %v", err)
	}
	if _, ok := r.Fail(id, ErrTransferFailed); !ok {
		t.Fatal("fail rejected")
	}
	if !r.Release(id) {
		t.Fatal("release rejected")
	}
	resumed, err := r.BeginResume(id, false)
	if err != nil || resumed.TransferID != id || resumed.Revision != 1 {
		t.Fatalf("historical checkpoint could not start a new generation: %+v %v", resumed, err)
	}
	if _, ok := r.Snapshot(id); !ok {
		t.Fatal("resumed session snapshot missing")
	}
}

func TestCoordinatorRegistryConcurrentAdmissionNeverExceedsLimit(t *testing.T) {
	r := NewCoordinatorRegistry(3, 8)
	const callers = 24
	results := make(chan error, callers)
	for i := 0; i < callers; i++ {
		go func() { _, err := r.Begin(); results <- err }()
	}
	success, busy := 0, 0
	for i := 0; i < callers; i++ {
		err := <-results
		if err == nil {
			success++
		} else if errors.Is(err, ErrBusy) {
			busy++
		} else {
			t.Errorf("unexpected admission error: %v", err)
		}
	}
	if success != 3 || busy != callers-3 {
		t.Fatalf("success=%d busy=%d", success, busy)
	}
}

func TestCoordinatorRegistryActiveSnapshotsAreIndependent(t *testing.T) {
	r := NewCoordinatorRegistry(3, 3)
	a, _ := r.Begin()
	b, _ := r.Begin()
	if _, ok := r.Advance(a.TransferID, WaitingForPeer); !ok {
		t.Fatal("advance a")
	}
	if _, ok := r.Advance(b.TransferID, WaitingForPeer); !ok {
		t.Fatal("advance b")
	}
	snapshots := r.ActiveSnapshots()
	if len(snapshots) != 2 {
		t.Fatalf("active snapshots=%d", len(snapshots))
	}
	if snapshots[0].TransferID > snapshots[1].TransferID {
		t.Fatal("snapshots are not deterministic")
	}
}
