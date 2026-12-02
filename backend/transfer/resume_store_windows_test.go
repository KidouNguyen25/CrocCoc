//go:build windows

package transfer

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func resumeStoreFixture(t *testing.T) (string, ResumeCheckpoint, ResumeSessionData) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "resume")
	source := filepath.Join(t.TempDir(), "source.bin")
	manifest := []ManifestEntry{{Path: "source.bin", SizeBytes: 4096}}
	now := time.Now().UTC()
	checkpoint, err := NewResumeCheckpoint(
		"00112233445566778899aabbccddeeff",
		strings.Repeat("a", 64),
		strings.Repeat("b", 64),
		manifest, now, 4*time.Minute,
	)
	if err != nil {
		t.Fatal(err)
	}
	data := ResumeSessionData{
		Role: ResumeRoleSend, ConnectionCode: "correct-horse-battery-staple",
		RelayAddress: "relay.example.test:9009", RelayPassword: "private-relay-secret",
		SourcePaths: []string{source}, Manifest: manifest,
	}
	return dir, checkpoint, data
}

func TestResumeSessionStoreProtectsAndRoundTripsSecrets(t *testing.T) {
	dir, checkpoint, data := resumeStoreFixture(t)
	if err := saveResumeSessionAt(dir, checkpoint, data); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, checkpoint.TransferID+resumeStoreExtension)
	ciphertext, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{data.ConnectionCode, data.RelayPassword, checkpoint.ReconnectRoom} {
		if bytes.Contains(ciphertext, []byte(secret)) {
			t.Fatalf("checkpoint ciphertext contains plaintext secret %q", secret)
		}
	}

	loadedCheckpoint, loadedData, err := loadResumeSessionAt(dir, checkpoint.TransferID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(loadedCheckpoint, checkpoint) {
		t.Fatalf("checkpoint mismatch: %#v != %#v", loadedCheckpoint, checkpoint)
	}
	if loadedData.ConnectionCode != data.ConnectionCode ||
		loadedData.RelayPassword != data.RelayPassword ||
		loadedData.RelayAddress != data.RelayAddress ||
		loadedData.Role != ResumeRoleSend ||
		len(loadedData.SourcePaths) != 1 || loadedData.SourcePaths[0] != data.SourcePaths[0] {
		t.Fatal("resume secrets did not round-trip")
	}

	// Updating the same session replaces only its encrypted record atomically.
	data.ConnectionCode = "updated-resume-code"
	if err := saveResumeSessionAt(dir, checkpoint, data); err != nil {
		t.Fatal(err)
	}
	_, loadedData, err = loadResumeSessionAt(dir, checkpoint.TransferID)
	if err != nil || loadedData.ConnectionCode != data.ConnectionCode {
		t.Fatalf("updated record not loaded: err=%v", err)
	}
	if err := deleteResumeSessionAt(dir, checkpoint.TransferID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadResumeSessionAt(dir, checkpoint.TransferID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("load after delete error = %v, want not-exist", err)
	}
}

func TestResumeSessionStoreRejectsTamperedCiphertext(t *testing.T) {
	dir, checkpoint, data := resumeStoreFixture(t)
	if err := saveResumeSessionAt(dir, checkpoint, data); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, checkpoint.TransferID+resumeStoreExtension)
	ciphertext, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ciphertext[len(ciphertext)/2] ^= 0x80
	if err := os.WriteFile(path, ciphertext, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadResumeSessionAt(dir, checkpoint.TransferID); !errors.Is(err, ErrResumeCheckpoint) {
		t.Fatalf("tampered record error = %v, want ErrResumeCheckpoint", err)
	}
}

func TestResumeSessionStoreRejectsManifestPeerAndExpiryMismatch(t *testing.T) {
	dir, checkpoint, data := resumeStoreFixture(t)
	changed := append([]ManifestEntry(nil), data.Manifest...)
	changed[0].SizeBytes++
	data.Manifest = changed
	if err := saveResumeSessionAt(dir, checkpoint, data); !errors.Is(err, ErrResumeCheckpoint) {
		t.Fatalf("manifest mismatch error = %v", err)
	}

	_, checkpoint, data = resumeStoreFixture(t)
	expiredAt := time.Now().UTC().Add(-10 * time.Minute)
	checkpoint, err := NewResumeCheckpoint(
		checkpoint.TransferID, checkpoint.PeerHint, checkpoint.ReconnectRoom,
		data.Manifest, expiredAt, time.Minute,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := saveResumeSessionAt(dir, checkpoint, data); !errors.Is(err, ErrResumeCheckpoint) {
		t.Fatalf("expired checkpoint error = %v", err)
	}
}

func TestResumeSessionStoreRejectsInvalidRoleAndSourcePaths(t *testing.T) {
	dir, checkpoint, data := resumeStoreFixture(t)
	data.Role = "unknown"
	if err := saveResumeSessionAt(dir, checkpoint, data); !errors.Is(err, ErrResumeCheckpoint) {
		t.Fatalf("invalid role error = %v", err)
	}
	data.Role = ResumeRoleSend
	data.SourcePaths = []string{"relative/source.bin"}
	if err := saveResumeSessionAt(dir, checkpoint, data); !errors.Is(err, ErrResumeCheckpoint) {
		t.Fatalf("relative source path error = %v", err)
	}
}

func TestResumeSessionStoreRejectsReparsePoint(t *testing.T) {
	dir, checkpoint, _ := resumeStoreFixture(t)
	if err := ensurePrivateStageJournalDirectory(dir); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "outside.dat")
	if err := os.WriteFile(target, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, checkpoint.TransferID+resumeStoreExtension)
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("symlink privilege unavailable: %v", err)
	}
	if _, err := readResumeBlob(dir, path); !errors.Is(err, ErrUnsafeStorage) {
		t.Fatalf("reparse point error = %v, want ErrUnsafeStorage", err)
	}
}

func TestResumeSessionStoreRejectsInvalidTransferID(t *testing.T) {
	if _, _, err := loadResumeSessionAt(t.TempDir(), "..\\outside"); !errors.Is(err, ErrResumeCheckpoint) {
		t.Fatalf("invalid ID error = %v", err)
	}
}
