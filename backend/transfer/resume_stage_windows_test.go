//go:build windows

package transfer

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReceiveStageResumeReconcilesOnlyVerifiedBlocks(t *testing.T) {
	destination := t.TempDir()
	journalDir := filepath.Join(t.TempDir(), "staging")
	resumeDir := filepath.Join(t.TempDir(), "resume")
	transferID := "00112233445566778899aabbccddeeff"
	entries := []ManifestEntry{
		{Path: "folder", Directory: true},
		{Path: "folder/payload.bin", SizeBytes: ResumeBlockSize + 17},
	}
	lease, err := PreflightReceiveDestination(destination, entries)
	if errors.Is(err, ErrUnsupportedDestination) {
		t.Skip("requires fixed local NTFS")
	}
	if err != nil {
		t.Fatal(err)
	}
	stage, err := prepareReceiveStageAtForTransfer(lease, entries, journalDir, transferID)
	if err != nil {
		_ = lease.Close()
		t.Fatal(err)
	}
	if err := stage.prepareStageDirectories(entries); err != nil {
		_ = stage.Close()
		_ = lease.Close()
		t.Fatal(err)
	}
	payload := make([]byte, entries[1].SizeBytes)
	for i := range payload {
		payload[i] = byte((i*29 + 13) % 251)
	}
	if err := stage.writeStageFile(context.Background(), entries[1], bytes.NewReader(payload)); err != nil {
		_ = stage.Close()
		_ = lease.Close()
		t.Fatal(err)
	}
	filePath := filepath.Join(stage.PayloadPath(), "folder", "payload.bin")
	file, err := os.Open(filePath)
	if err != nil {
		_ = stage.Close()
		_ = lease.Close()
		t.Fatal(err)
	}
	now := time.Now().UTC()
	checkpoint, err := NewResumeCheckpoint(
		transferID, strings.Repeat("a", 64), strings.Repeat("b", 64),
		entries, now, 4*time.Minute,
	)
	if err == nil {
		err = MarkResumeBlock(&checkpoint, "folder/payload.bin", 0, file)
	}
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		_ = stage.Close()
		_ = lease.Close()
		t.Fatalf("create block checkpoint: %v (close %v)", err, closeErr)
	}
	data := ResumeSessionData{
		Role: ResumeRoleReceive, ConnectionCode: "resume-test-code",
		RelayAddress: "relay.example.test:9009", RelayPassword: "relay-secret",
		DestinationPath: destination, StageJournalPath: stage.JournalPath(),
		Manifest: entries,
	}
	if err := saveResumeSessionAt(resumeDir, checkpoint, data); err != nil {
		_ = stage.Close()
		_ = lease.Close()
		t.Fatal(err)
	}
	if err := stage.Close(); err != nil {
		_ = lease.Close()
		t.Fatal(err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}

	loadedCheckpoint, loadedData, err := loadResumeSessionAt(resumeDir, transferID)
	if err != nil {
		t.Fatal(err)
	}
	resumeLease, resumedStage, err := openReceiveStageForResumeAt(loadedCheckpoint, loadedData, journalDir)
	if err != nil {
		t.Fatal(err)
	}
	defer resumeLease.Close()
	defer resumedStage.Close()
	if !resumedStage.resume || resumedStage.prepared {
		t.Fatal("reopened stage was writable before explicit resume consent")
	}
	if err := resumedStage.writeStageFile(context.Background(), entries[1], bytes.NewReader(payload)); err == nil {
		t.Fatal("unconsented resumed stage accepted payload writes")
	}
	if err := resumedStage.prepareResumedStageDirectories(entries); err != nil {
		t.Fatal(err)
	}
	verified, err := resumedStage.ReconcileResumeStage(loadedCheckpoint, loadedCheckpoint.PeerHint)
	if err != nil {
		t.Fatal(err)
	}
	if verified != ResumeBlockSize {
		t.Fatalf("verified bytes = %d, want %d", verified, ResumeBlockSize)
	}
	got, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got[:ResumeBlockSize], payload[:ResumeBlockSize]) {
		t.Fatal("verified block was modified")
	}
	if !allZeroBytes(got[ResumeBlockSize:]) {
		t.Fatal("unverified final block was not cleared")
	}
	if err := resumedStage.AdoptEnginePayload(); err != nil {
		t.Fatalf("reconciled stage was not adoptable: %v", err)
	}
}

func TestReceiveStageResumeRejectsPayloadDirectoryReplacement(t *testing.T) {
	destination := t.TempDir()
	journalDir := filepath.Join(t.TempDir(), "staging")
	transferID := "ffeeddccbbaa99887766554433221100"
	entries := []ManifestEntry{{Path: "payload.bin", SizeBytes: 4}}
	lease, err := PreflightReceiveDestination(destination, entries)
	if errors.Is(err, ErrUnsupportedDestination) {
		t.Skip("requires fixed local NTFS")
	}
	if err != nil {
		t.Fatal(err)
	}
	stage, err := prepareReceiveStageAtForTransfer(lease, entries, journalDir, transferID)
	if err != nil {
		_ = lease.Close()
		t.Fatal(err)
	}
	if err := stage.prepareStageDirectories(entries); err != nil {
		_ = stage.Close()
		_ = lease.Close()
		t.Fatal(err)
	}
	journalPath := stage.JournalPath()
	stagePath := filepath.Join(destination, stage.StageName)
	if err := stage.Close(); err != nil {
		_ = lease.Close()
		t.Fatal(err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	payloadPath := filepath.Join(stagePath, "payload")
	backupPath := filepath.Join(stagePath, "payload-original")
	if err := os.Rename(payloadPath, backupPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(payloadPath, 0700); err != nil {
		t.Fatal(err)
	}
	checkpoint, err := NewResumeCheckpoint(
		transferID, strings.Repeat("a", 64), strings.Repeat("b", 64),
		entries, time.Now().UTC(), time.Minute,
	)
	if err != nil {
		t.Fatal(err)
	}
	data := ResumeSessionData{
		Role: ResumeRoleReceive, ConnectionCode: "resume-test-code",
		RelayAddress: "relay.example.test:9009", RelayPassword: "relay-secret",
		DestinationPath: destination, StageJournalPath: journalPath,
		Manifest: entries,
	}
	if _, _, err := openReceiveStageForResumeAt(checkpoint, data, journalDir); !errors.Is(err, ErrUnsafeStorage) {
		t.Fatalf("replaced payload directory error = %v, want ErrUnsafeStorage", err)
	}
	if err := recoverOwnedReceiveStagesAt(journalDir); err != nil {
		t.Fatalf("cleanup replaced stage: %v", err)
	}
}
