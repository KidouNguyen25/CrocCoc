package transfer

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func resumeTestManifest() []ManifestEntry {
	return []ManifestEntry{
		{Path: "folder", Directory: true},
		{Path: "folder\\payload.bin", SizeBytes: ResumeBlockSize + 17},
		{Path: "empty.dat", SizeBytes: 0},
	}
}

func newTestResumeCheckpoint(t *testing.T, entries []ManifestEntry) ResumeCheckpoint {
	t.Helper()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	checkpoint, err := NewResumeCheckpoint(
		"00112233445566778899aabbccddeeff",
		strings.Repeat("a", 64),
		"ffeeddccbbaa99887766554433221100ffeeddccbbaa99887766554433221100",
		entries, now, 2*time.Minute,
	)
	if err != nil {
		t.Fatal(err)
	}
	return checkpoint
}

func TestNewResumeCheckpointBindsManifestAndNormalizesPaths(t *testing.T) {
	entries := resumeTestManifest()
	checkpoint := newTestResumeCheckpoint(t, entries)
	if checkpoint.Version != ResumeCheckpointVersion {
		t.Fatalf("version = %d", checkpoint.Version)
	}
	if checkpoint.ManifestDigest == "" || checkpoint.PeerHint != strings.Repeat("a", 64) {
		t.Fatal("manifest or peer binding missing")
	}
	if checkpoint.ExpiresAt.Sub(checkpoint.CreatedAt) != 2*time.Minute {
		t.Fatalf("retention = %s", checkpoint.ExpiresAt.Sub(checkpoint.CreatedAt))
	}
	if len(checkpoint.Files) != 2 {
		t.Fatalf("files = %d, want 2", len(checkpoint.Files))
	}
	if checkpoint.Files[0].Path != "empty.dat" || checkpoint.Files[1].Path != "folder/payload.bin" {
		t.Fatalf("paths are not normalized and sorted: %#v", checkpoint.Files)
	}
	if len(checkpoint.Files[0].BlockHashes) != 0 || len(checkpoint.Files[1].BlockHashes) != 2 {
		t.Fatalf("unexpected block counts: %#v", checkpoint.Files)
	}
}

func TestNewResumeCheckpointRejectsInvalidCredentialsAndRetention(t *testing.T) {
	now := time.Now().UTC()
	entries := []ManifestEntry{{Path: "file.bin", SizeBytes: 1}}
	tests := []struct {
		name, transferID, peerHint, reconnectRoom string
		retention                                 time.Duration
	}{
		{"bad transfer ID", "not-an-id", strings.Repeat("a", 64), strings.Repeat("b", 64), time.Minute},
		{"bad peer hint", strings.Repeat("1", 32), "peer", strings.Repeat("b", 64), time.Minute},
		{"bad reconnect room", strings.Repeat("1", 32), strings.Repeat("a", 64), "short", time.Minute},
		{"retention too long", strings.Repeat("1", 32), strings.Repeat("a", 64), strings.Repeat("b", 64), MaxResumeRetention + time.Second},
		{"retention zero", strings.Repeat("1", 32), strings.Repeat("a", 64), strings.Repeat("b", 64), 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewResumeCheckpoint(test.transferID, test.peerHint, test.reconnectRoom, entries, now, test.retention)
			if !errors.Is(err, ErrResumeCheckpoint) {
				t.Fatalf("error = %v, want ErrResumeCheckpoint", err)
			}
		})
	}
}

func TestValidateResumeCheckpointRejectsChangedManifestPeerAndExpiry(t *testing.T) {
	entries := resumeTestManifest()
	checkpoint := newTestResumeCheckpoint(t, entries)
	now := checkpoint.CreatedAt.Add(time.Minute)
	if err := ValidateResumeCheckpoint(checkpoint, entries, checkpoint.PeerHint, now); err != nil {
		t.Fatalf("valid checkpoint rejected: %v", err)
	}

	changedSize := append([]ManifestEntry(nil), entries...)
	changedSize[1].SizeBytes++
	changedName := append([]ManifestEntry(nil), entries...)
	changedName[1].Path = "folder/other.bin"
	tests := []struct {
		name       string
		checkpoint ResumeCheckpoint
		entries    []ManifestEntry
		peer       string
		now        time.Time
	}{
		{"changed size", checkpoint, changedSize, checkpoint.PeerHint, now},
		{"changed path", checkpoint, changedName, checkpoint.PeerHint, now},
		{"different peer", checkpoint, entries, strings.Repeat("c", 64), now},
		{"expired", checkpoint, entries, checkpoint.PeerHint, checkpoint.ExpiresAt},
		{"future creation", func() ResumeCheckpoint { c := checkpoint; c.CreatedAt = now.Add(time.Hour); return c }(), entries, checkpoint.PeerHint, now},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := ValidateResumeCheckpoint(test.checkpoint, test.entries, test.peer, test.now); !errors.Is(err, ErrResumeCheckpoint) {
				t.Fatalf("error = %v, want ErrResumeCheckpoint", err)
			}
		})
	}
}

func TestMarkResumeBlockHashesCurrentStageBytes(t *testing.T) {
	entries := []ManifestEntry{{Path: "data.bin", SizeBytes: ResumeBlockSize + 7}}
	checkpoint := newTestResumeCheckpoint(t, entries)
	payload := make([]byte, entries[0].SizeBytes)
	for i := range payload {
		payload[i] = byte(i*31 + 7)
	}
	reader := strings.NewReader(string(payload))
	if err := MarkResumeBlock(&checkpoint, "data.bin", 0, reader); err != nil {
		t.Fatal(err)
	}
	if err := MarkResumeBlock(&checkpoint, "data.bin", 1, reader); err != nil {
		t.Fatal(err)
	}
	for i := range checkpoint.Files[0].BlockHashes {
		start := int64(i) * ResumeBlockSize
		end := min(start+ResumeBlockSize, int64(len(payload)))
		sum := sha256.Sum256(payload[start:end])
		if got, want := checkpoint.Files[0].BlockHashes[i], hex.EncodeToString(sum[:]); got != want {
			t.Fatalf("block %d hash = %s, want %s", i, got, want)
		}
	}
	if err := MarkResumeBlock(&checkpoint, "missing.bin", 0, reader); !errors.Is(err, ErrResumeCheckpoint) {
		t.Fatalf("missing path error = %v", err)
	}
	if err := MarkResumeBlock(&checkpoint, "data.bin", 2, reader); !errors.Is(err, ErrResumeCheckpoint) {
		t.Fatalf("out-of-range block error = %v", err)
	}
}

func TestReconcileResumeFilePreservesOnlyVerifiedBlocks(t *testing.T) {
	size := 2*ResumeBlockSize + 19
	payload := make([]byte, size)
	for i := range payload {
		payload[i] = byte((i*17 + 11) % 251)
	}
	filePath := filepath.Join(t.TempDir(), "partial.bin")
	file, err := os.OpenFile(filePath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.Write(payload); err != nil {
		t.Fatal(err)
	}

	firstHash := sha256.Sum256(payload[:ResumeBlockSize])
	wrongHash := sha256.Sum256([]byte("not the second block"))
	checkpoint := ResumeFileCheckpoint{
		Path: "partial.bin", SizeBytes: size,
		BlockHashes: []string{
			hex.EncodeToString(firstHash[:]),
			hex.EncodeToString(wrongHash[:]),
			"",
		},
	}
	verified, err := ReconcileResumeFile(file, file, checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	if verified != ResumeBlockSize {
		t.Fatalf("verified bytes = %d, want %d", verified, ResumeBlockSize)
	}
	got := make([]byte, size)
	if _, err := file.ReadAt(got, 0); err != nil && !errors.Is(err, os.ErrClosed) {
		t.Fatal(err)
	}
	if string(got[:ResumeBlockSize]) != string(payload[:ResumeBlockSize]) {
		t.Fatal("verified block was modified")
	}
	if !allZeroBytes(got[ResumeBlockSize:]) {
		t.Fatal("unverified blocks were not cleared for retransmission")
	}
}

func TestReconcileResumeFileRejectsInvalidBlockLayout(t *testing.T) {
	_, err := ReconcileResumeFile(
		strings.NewReader("x"), discardWriterAt{}, ResumeFileCheckpoint{
			Path: "file.bin", SizeBytes: ResumeBlockSize + 1, BlockHashes: []string{""},
		},
	)
	if !errors.Is(err, ErrResumeCheckpoint) {
		t.Fatalf("error = %v, want ErrResumeCheckpoint", err)
	}
}

type discardWriterAt struct{}

func (discardWriterAt) WriteAt(p []byte, off int64) (int, error) {
	return len(p), nil
}

func allZeroBytes(value []byte) bool {
	for _, b := range value {
		if b != 0 {
			return false
		}
	}
	return true
}
