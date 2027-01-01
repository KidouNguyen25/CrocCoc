package transfer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRuntimePolicyValidationAndPowerCaps(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.json")
	store, err := OpenRuntimePolicyStore(path)
	if err != nil {
		t.Fatalf("OpenRuntimePolicyStore: %v", err)
	}
	def := store.Get()
	if def.CollisionPolicy != CollisionRename || def.PowerMode != PowerBalanced || def.AllowMobileData || def.CrashReportingOptIn {
		t.Fatalf("unexpected defaults: %+v", def)
	}
	if err := def.CheckNetworkAllowed(true); !errors.Is(err, ErrMobileDisabled) {
		t.Fatalf("expected mobile data blocked by default, got %v", err)
	}
	def.PowerMode = PowerBatterySaver
	def.MaxConcurrency = 6
	if eff := def.EffectiveConcurrency(false); eff != 1 {
		t.Fatalf("battery saver must cap concurrency to 1, got %d", eff)
	}
	def.PowerMode = PowerBalanced
	if eff := def.EffectiveConcurrency(true); eff != 2 {
		t.Fatalf("thermal throttle should halve balanced concurrency 4 -> 2, got %d", eff)
	}
	def.CollisionPolicy = CollisionReject
	def.AllowMobileData = true
	if _, err := store.Set(def); err != nil {
		t.Fatalf("Set: %v", err)
	}
	reloaded, err := OpenRuntimePolicyStore(path)
	if err != nil || reloaded.Get().CollisionPolicy != CollisionReject || !reloaded.Get().AllowMobileData {
		t.Fatalf("reload mismatch: %+v err=%v", reloaded.Get(), err)
	}
	bad := def
	bad.DefaultReceiveDir = "relative/dir"
	if _, err := store.Set(bad); !errors.Is(err, ErrPolicyInvalid) {
		t.Fatalf("expected invalid relative dir, got %v", err)
	}
}

func TestTokenBucketCancellation(t *testing.T) {
	bucket := NewTokenBucket(64)
	ctx, cancel := context.WithCancel(context.Background())
	if err := bucket.Wait(ctx, 1024); err != nil {
		t.Fatalf("initial burst wait failed: %v", err)
	}
	cancel()
	if err := bucket.Wait(ctx, 128*1024); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context canceled, got %v", err)
	}
}

func TestSendQueuePriorityExpiryAndRecipients(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	qPath := filepath.Join(t.TempDir(), "queue.json")
	q, err := OpenSendQueue(qPath, clock)
	if err != nil {
		t.Fatalf("OpenSendQueue: %v", err)
	}
	low, err := q.Enqueue(QueueKindFile, "low.bin", []string{`C:\a.bin`}, []QueueRecipient{
		{DeviceID: "peer1", Label: "PC-1"},
		{DeviceID: "peer2", Label: "Phone-2"},
	}, PriorityLow, false)
	if err != nil {
		t.Fatalf("Enqueue low: %v", err)
	}
	high, err := q.Enqueue(QueueKindText, "note", []string{"staged-note.txt"}, []QueueRecipient{{DeviceID: "peer1"}}, PriorityHigh, true)
	if err != nil {
		t.Fatalf("Enqueue high: %v", err)
	}
	ready, ok := q.NextReady()
	if !ok || ready.ID != high.ID {
		t.Fatalf("expected high priority first, got %+v ok=%v", ready, ok)
	}
	if _, err := q.UpdateAction(high.ID, "pause", 0); err != nil {
		t.Fatalf("pause: %v", err)
	}
	ready, ok = q.NextReady()
	if !ok || ready.ID != low.ID {
		t.Fatalf("expected low priority after pausing high, got %+v ok=%v", ready, ok)
	}
	if _, err := q.UpdateRecipient(low.ID, "peer1", QueueStateCompleted, ""); err != nil {
		t.Fatalf("UpdateRecipient peer1: %v", err)
	}
	if _, err := q.UpdateRecipient(low.ID, "peer2", QueueStateFailed, "offline"); err != nil {
		t.Fatalf("UpdateRecipient peer2: %v", err)
	}
	if _, err := q.UpdateAction(low.ID, "retry_now", 0); err != nil {
		t.Fatalf("retry_now: %v", err)
	}

	now = now.Add(QueueTTL + time.Minute)
	if removed := q.PruneExpired(); removed != 2 {
		t.Fatalf("expected 2 expired items pruned after 7 days, got %d", removed)
	}
	reloaded, err := OpenSendQueue(qPath, clock)
	if err != nil || len(reloaded.List()) != 0 {
		t.Fatalf("expected empty queue after prune reload, got %+v err=%v", reloaded.List(), err)
	}
}

func TestSendQueueKeepsFinishedRecipientsAndReleasesPausedOnes(t *testing.T) {
	queue, err := OpenSendQueue(filepath.Join(t.TempDir(), "queue.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	item, err := queue.Enqueue(QueueKindText, "a", []string{"a.txt"}, []QueueRecipient{{DeviceID: "one"}, {DeviceID: "two"}}, PriorityLow, false)
	if err != nil {
		t.Fatal(err)
	}
	if !queue.MarkSending(item.ID) {
		t.Fatal("not claimed")
	}
	for _, update := range [][2]string{{"one", QueueStateCompleted}, {"one", QueueStatePending}, {"two", QueueStateSending}} {
		if _, err := queue.UpdateRecipient(item.ID, update[0], update[1], ""); err != nil {
			t.Fatal(err)
		}
	}
	item, err = queue.UpdateAction(item.ID, "pause", 0)
	if err != nil || item.Recipients[0].State != QueueStateCompleted || item.Recipients[1].State != QueueStatePending {
		t.Fatalf("recipients: %+v %v", item.Recipients, err)
	}
}

func TestSendQueueFileSizeBoundary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queue.json")
	const limit = 2 << 20
	prefix := `{"version":1,"items":[]}`
	for _, size := range []int{limit, limit + 1} {
		if err := os.WriteFile(path, []byte(prefix+strings.Repeat(" ", size-len(prefix))), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := OpenSendQueue(path, nil)
		if size == limit && err != nil {
			t.Fatalf("exact limit rejected: %v", err)
		}
		if size > limit && !errors.Is(err, ErrPolicyInvalid) {
			t.Fatalf("oversize queue accepted: %v", err)
		}
	}
}

func TestSafetyDangerousNamesCollisionsAndTextStaging(t *testing.T) {
	if !IsDangerousFileName("invoice.pdf.exe") || !IsDangerousFileName("app.apk") || !IsDangerousFileName("macro.xlsm ") {
		t.Fatalf("expected dangerous extensions detected")
	}
	if IsDangerousFileName("photo.jpg") || IsDangerousFileName("notes.txt") {
		t.Fatalf("safe extensions falsely flagged")
	}

	dir := t.TempDir()
	existing := filepath.Join(dir, "doc.pdf")
	if err := os.WriteFile(existing, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	renamed, err := ResolveReceivePath(dir, "doc.pdf", CollisionRename)
	if err != nil || filepath.Base(renamed) != "doc (1).pdf" {
		t.Fatalf("expected rename doc (1).pdf, got %q err=%v", renamed, err)
	}
	if _, err := ResolveReceivePath(dir, "doc.pdf", CollisionReject); !errors.Is(err, ErrFileCollision) {
		t.Fatalf("expected ErrFileCollision, got %v", err)
	}
	if _, err := ResolveReceivePath(dir, "../escape.txt", CollisionRename); !errors.Is(err, ErrDangerousPath) {
		t.Fatalf("expected traversal blocked, got %v", err)
	}

	staged, err := StageTextPayload(dir, QueueKindURL, "link:home", "https://example.com")
	if err != nil || !strings.HasSuffix(staged, ".txt") {
		t.Fatalf("StageTextPayload failed: %q err=%v", staged, err)
	}
	if _, err := StageTextPayload(dir, QueueKindURL, "bad", "javascript:alert(1)"); !errors.Is(err, ErrPolicyInvalid) {
		t.Fatalf("expected non-http(s) URL rejected, got %v", err)
	}

	// Cleanup stale staging ignores activeIDs and fresh dirs.
	stageRoot := filepath.Join(dir, "staging")
	oldDir := filepath.Join(stageRoot, "old-1")
	activeDir := filepath.Join(stageRoot, "active-1")
	freshDir := filepath.Join(stageRoot, "fresh-1")
	for _, d := range []string{oldDir, activeDir, freshDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	ancient := now.Add(-8 * 24 * time.Hour)
	_ = os.Chtimes(oldDir, ancient, ancient)
	_ = os.Chtimes(activeDir, ancient, ancient)
	removed, err := CleanupStaleStaging(stageRoot, StaleStagingTTL, now, map[string]bool{"active-1": true})
	if err != nil || removed != 1 {
		t.Fatalf("expected 1 stale dir removed, got %d err=%v", removed, err)
	}
	if _, err := os.Stat(activeDir); err != nil {
		t.Fatalf("active dir must not be deleted")
	}
	if _, err := os.Stat(freshDir); err != nil {
		t.Fatalf("fresh dir must not be deleted")
	}
}
