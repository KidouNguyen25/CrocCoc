//go:build windows && !croc_no_tailcat

package transfer

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestRelayOverrideIsValidatedAndNotResumable(t *testing.T) {
	service := &engineService{cfg: EngineServiceConfig{RelayAddress: "relay.example:9009", RelayPassword: "default"}}
	for _, options := range []SessionOptions{
		{RelayAddress: "192.168.1.4:47921"},
		{RelayPassword: "secret"},
		{RelayAddress: "no-port", RelayPassword: "secret"},
	} {
		if _, err := service.StartSendWith([]string{"x"}, options); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("%+v: %v", options, err)
		}
		if _, err := service.StartReceiveWith("code", t.TempDir(), options); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("%+v: %v", options, err)
		}
	}
	for _, address := range []string{"127.0.0.1:47921", "192.168.1.4:47921", "169.254.3.3:47921"} {
		if !ValidRelayEndpoint(address) {
			t.Fatalf("%s rejected", address)
		}
	}
	session := &engineSession{id: "x"}
	service.applyRelay(session, SessionOptions{})
	if session.relayAddress != "relay.example:9009" || session.notResumable {
		t.Fatalf("default relay: %+v", session)
	}
	service.applyRelay(session, SessionOptions{RelayAddress: "192.168.1.4:47921", RelayPassword: "secret"})
	if session.relayAddress != "192.168.1.4:47921" || session.relayPassword != "secret" || !session.notResumable {
		t.Fatalf("override ignored: %+v", session)
	}
	hint := strings.Repeat("a", 64)
	if err := service.persistResumeMetadata(session, ResumeMetadata{ReconnectRoom: hint, PeerHint: hint}); err != nil {
		t.Fatalf("a local transfer must not need a checkpoint: %v", err)
	}
	if err := service.persistResumeBlock(session, "a.bin", 0); err != nil {
		t.Fatal(err)
	}
}

func TestTransferWithoutResumeMetadataKeepsNoCheckpoint(t *testing.T) {
	session := &engineSession{id: "x", resumeData: &ResumeSessionData{}, stage: &ReceiveStage{}}
	service := &engineService{sessions: map[string]*engineSession{"x": session}}
	if err := service.persistResumeBlock(session, "a.bin", 0); err != nil {
		t.Fatalf("a phone sends no machine id, so the transfer must go on without a checkpoint: %v", err)
	}
	session.stage = nil
	if err := service.persistResumeBlock(session, "a.bin", 0); !errors.Is(err, ErrResumeCheckpoint) {
		t.Fatalf("block without a stage: %v", err)
	}
}

func TestConcurrencyFollowsThePolicy(t *testing.T) {
	policy := DefaultRuntimePolicy()
	service := &engineService{
		cfg:       EngineServiceConfig{RelayAddress: "r:1", RelayPassword: "p", Policy: func() RuntimePolicy { return policy }},
		worker:    NewWorkerClient("worker"),
		workerPin: &SendSourceLease{},
	}
	policy.MaxConcurrency = 1
	_, cancel, err := service.beginPreflight()
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	if _, _, err := service.beginPreflight(); !errors.Is(err, ErrBusy) {
		t.Fatalf("second preparation admitted: %v", err)
	}
	policy.MaxConcurrency, policy.PowerMode = 6, PowerMaximum
	for range 5 {
		_, cancel, err := service.beginPreflight()
		if err != nil {
			t.Fatal(err)
		}
		defer cancel()
	}
	if _, _, err := service.beginPreflight(); !errors.Is(err, ErrBusy) {
		t.Fatalf("seventh preparation admitted: %v", err)
	}
}

func TestUploadLimitIsSetOnTheJob(t *testing.T) {
	if size := unsafe.Sizeof(jobNetRateControl{}); size != 16 {
		t.Fatalf("structure size %d", size)
	}
	handle, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	job := &workerJob{handle: handle}
	defer job.Close()
	if err := job.limitUpload(512 * 1024); err != nil {
		t.Fatal(err)
	}
	var got jobNetRateControl
	if err := windows.QueryInformationJobObject(handle, jobObjectNetRateControlInformation,
		uintptr(unsafe.Pointer(&got)), uint32(unsafe.Sizeof(got)), nil); err != nil {
		t.Fatal(err)
	}
	if got.maxBandwidth != 512*1024 || got.controlFlags != 3 {
		t.Fatalf("limit not stored: %+v", got)
	}
}

// Names taken before the offer and names taken while the payload arrives both
// get a number. The existing items stay as they were.
func TestPublishRenamesTakenRoots(t *testing.T) {
	destination := t.TempDir()
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(destination, "report.final.txt"), "old")
	write(filepath.Join(destination, "Photos", "keep.jpg"), "old")
	entries, err := freezeNativeManifest([]ManifestEntry{
		{Path: "report.final.txt", SizeBytes: 3},
		{Path: ".env", SizeBytes: 3},
		{Path: "photos", Directory: true},
		{Path: "photos/a.jpg", SizeBytes: 3},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := PreflightReceiveDestination(destination, entries); !errors.Is(err, ErrDestinationConflict) {
		t.Fatalf("reject policy accepted a conflict: %v", err)
	}
	lease, err := preflightReceiveDestination(destination, entries, true)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	stage, err := prepareReceiveStageAt(lease, entries, filepath.Join(t.TempDir(), "journal"))
	if err != nil {
		t.Fatal(err)
	}
	defer stage.Close()
	if err := stage.prepareStageDirectories(entries); err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.Directory {
			write(filepath.Join(stage.PayloadPath(), filepath.FromSlash(entry.Path)), "new")
		}
	}
	if err := stage.AdoptEnginePayload(); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(destination, "report.final (1).txt"), "old")
	write(filepath.Join(destination, ".env"), "old")
	result, err := publishAuditedRoots(lease, stage, entries)
	if err != nil || result.Partial {
		t.Fatalf("publish: %+v %v", result, err)
	}
	for path, want := range map[string]string{
		"report.final.txt":     "old",
		"report.final (1).txt": "old",
		"report.final (2).txt": "new",
		".env":                 "old",
		".env (1)":             "new",
		"Photos/keep.jpg":      "old",
		"photos (1)/a.jpg":     "new",
	} {
		got, err := os.ReadFile(filepath.Join(destination, filepath.FromSlash(path)))
		if err != nil || string(got) != want {
			t.Fatalf("%s: %q %v", path, got, err)
		}
	}
}

func TestReceivesShareAFolderOnlyWhenNamesAreMadeUnique(t *testing.T) {
	policy := DefaultRuntimePolicy()
	service := &engineService{cfg: EngineServiceConfig{Policy: func() RuntimePolicy { return policy }}}
	folder := t.TempDir()
	lock := func(id, path string) error { return service.acquireResourceLocksLocked(id, []string{path}) }
	if err := lock("a", service.receiveLockPath("a", folder)); err != nil {
		t.Fatal(err)
	}
	if err := lock("b", service.receiveLockPath("b", folder)); err != nil {
		t.Fatalf("second receive refused: %v", err)
	}
	if err := lock("c", folder); !errors.Is(err, ErrBusy) {
		t.Fatalf("sending the receive folder: %v", err)
	}
	policy.CollisionPolicy = CollisionReject
	if service.receiveLockPath("d", folder) != folder {
		t.Fatal("reject policy must lock the whole folder")
	}
}

func TestQuietHoursAndOldPolicyFiles(t *testing.T) {
	policy := DefaultRuntimePolicy()
	at := func(hour, minute int) time.Time { return time.Date(2026, 12, 23, hour, minute, 0, 0, time.Local) }
	if policy.InQuietHours(at(23, 0)) {
		t.Fatal("quiet hours are off by default")
	}
	policy.QuietHours.Enabled = true
	for when, want := range map[time.Time]bool{at(21, 59): false, at(22, 0): true, at(3, 0): true, at(6, 59): true, at(7, 0): false} {
		if policy.InQuietHours(when) != want {
			t.Fatalf("%s: want %v", when.Format("15:04"), want)
		}
	}
	policy.QuietHours.From, policy.QuietHours.To = "12:00", "13:30"
	if !policy.InQuietHours(at(13, 29)) || policy.InQuietHours(at(23, 0)) {
		t.Fatal("daytime window")
	}

	path := filepath.Join(t.TempDir(), "policy.json")
	old := `{"version":1,"defaultReceiveDir":"","collisionPolicy":"reject","powerMode":"balanced","routeMode":"auto",` +
		`"maxConcurrency":2,"uploadLimitKBps":0,"downloadLimitKBps":0,"allowMobileData":false,"autoDiscovery":true,` +
		`"historyRetentionDays":30,"historyMaxItems":100,"crashReportingOptIn":false,` +
		`"notifications":{"enabled":true,"incoming":true,"completed":true,"failed":true,"cancelled":true}}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenRuntimePolicyStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Get(); got.CollisionPolicy != CollisionReject || got.MaxConcurrency != 2 || !got.KeepAwake || !got.LanDirect || got.OrganizeMode != OrganizeNone {
		t.Fatalf("old file: %+v", got)
	}
	for _, change := range []func(*RuntimePolicy){
		func(p *RuntimePolicy) { p.QuietHours.From = "25:00" },
		func(p *RuntimePolicy) { p.OrganizeMode = "size" },
		func(p *RuntimePolicy) { p.FinishAction = "format" },
		func(p *RuntimePolicy) { p.WatchDir = "relative" },
		func(p *RuntimePolicy) { p.WatchPeerID = "not-hex" },
	} {
		next := store.Get()
		change(&next)
		if _, err := store.Set(next); !errors.Is(err, ErrPolicyInvalid) {
			t.Fatalf("accepted %+v", next)
		}
	}
}

func TestQueueRetriesAndSurvivesARestart(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	path := filepath.Join(t.TempDir(), "queue.json")
	queue, err := OpenSendQueue(path, clock)
	if err != nil {
		t.Fatal(err)
	}
	item, err := queue.Enqueue(QueueKindFile, "a", []string{`C:\a.bin`}, []QueueRecipient{{DeviceID: "phone"}, {DeviceID: "pc"}}, PriorityNormal, false)
	if err != nil {
		t.Fatal(err)
	}
	ready := func() bool { _, ok := queue.NextReady(); return ok }
	if !queue.MarkSending(item.ID) || queue.MarkSending(item.ID) || ready() {
		t.Fatal("an item must be claimed once")
	}
	queue.ReturnToPending(item.ID, time.Minute)
	if ready() {
		t.Fatal("offline item retried at once")
	}
	queue.WakeRecipient("phone")
	if !ready() {
		t.Fatal("item not woken by its device")
	}
	queue.MarkSending(item.ID)
	failed, _ := queue.RecordAttemptFailed(item.ID, "x")
	if ready() || failed.Attempts != 1 {
		t.Fatalf("backoff ignored: %+v", failed)
	}
	now = now.Add(6 * time.Second)
	if !ready() {
		t.Fatal("failed item never retried")
	}
	queue.MarkSending(item.ID)
	reopened, err := OpenSendQueue(path, clock)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reopened.NextReady(); !ok {
		t.Fatal("item stuck in sending after a restart")
	}
	if _, err := queue.UpdateAction(item.ID, "cancel", 0); err != nil {
		t.Fatal(err)
	}
	if after, _ := queue.RecordAttemptFailed(item.ID, "late"); after.State != QueueStateCancelled {
		t.Fatalf("cancelled item revived: %+v", after)
	}

	done, _ := queue.Enqueue(QueueKindFile, "b", []string{`C:\b.bin`}, []QueueRecipient{{DeviceID: "pc"}}, PriorityNormal, false)
	queue.MarkSending(done.ID)
	if after, _ := queue.UpdateRecipient(done.ID, "pc", QueueStateCompleted, ""); after.State != QueueStateCompleted {
		t.Fatalf("not completed: %+v", after)
	}
	if queue.PruneExpired(); len(queue.List()) != 1 {
		t.Fatal("finished item removed too early")
	}
	now = now.Add(queueDoneTTL)
	if queue.PruneExpired(); len(queue.List()) != 0 {
		t.Fatal("finished item kept for ever")
	}
}
