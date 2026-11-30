//go:build windows && !croc_no_tailcat

package transfer

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestPersistResumeMetadataWithStoresOnlyBoundAuthenticatedMetadata(t *testing.T) {
	id := "00112233445566778899aabbccddeeff"
	peerHint := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	room := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	manifest := []ManifestEntry{{Path: "payload.bin", SizeBytes: 3}}
	now := nowUTC()
	checkpoint, err := NewResumeCheckpoint(id, peerHint, room, manifest, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	data := ResumeSessionData{
		Role: ResumeRoleReceive, ConnectionCode: "resume-test-code",
		RelayAddress: "127.0.0.1:9009", RelayPassword: "private-relay-secret",
		DestinationPath: filepath.Join(t.TempDir(), "destination"),
		StageJournalPath: filepath.Join(t.TempDir(), "staging", "stage.json"),
		Manifest: manifest,
	}
	session := &engineSession{id: id}
	service := &engineService{sessions: map[string]*engineSession{id: session}}

	saved := false
	err = service.persistResumeMetadataWith(session, ResumeMetadata{
		ReconnectRoom: room, PeerHint: peerHint,
	}, checkpoint, data, func(got ResumeCheckpoint, gotData ResumeSessionData) error {
		saved = true
		if got.TransferID != id || got.ManifestDigest != checkpoint.ManifestDigest ||
			got.ReconnectRoom != room || got.PeerHint != peerHint {
			t.Fatalf("saved checkpoint is not bound to the authenticated session: %#v", got)
		}
		if gotData.ConnectionCode != data.ConnectionCode ||
			gotData.RelayPassword != data.RelayPassword ||
			gotData.StageJournalPath != data.StageJournalPath {
			t.Fatal("resume secrets or stage ownership were not preserved")
		}
		return nil
	})
	if err != nil || !saved {
		t.Fatalf("persist resume metadata: saved=%v err=%v", saved, err)
	}
	if session.resumeCheckpoint == nil || session.resumeData == nil ||
		session.resumeCheckpoint.TransferID != id {
		t.Fatal("persisted checkpoint was not attached to the live session")
	}
}

func TestPersistResumeMetadataWithRejectsPeerOrSessionMismatch(t *testing.T) {
	id := "00112233445566778899aabbccddeeff"
	peerHint := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	room := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	manifest := []ManifestEntry{{Path: "payload.bin", SizeBytes: 3}}
	checkpoint, err := NewResumeCheckpoint(id, peerHint, room, manifest, nowUTC(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	data := ResumeSessionData{
		Role: ResumeRoleSend, ConnectionCode: "resume-test-code",
		RelayAddress: "127.0.0.1:9009", RelayPassword: "private-relay-secret",
		SourcePaths: []string{filepath.Join(t.TempDir(), "payload.bin")},
		Manifest: manifest,
	}
	session := &engineSession{id: id}
	service := &engineService{sessions: map[string]*engineSession{id: session}}
	called := false
	save := func(ResumeCheckpoint, ResumeSessionData) error {
		called = true
		return nil
	}

	if err := service.persistResumeMetadataWith(session, ResumeMetadata{
		ReconnectRoom: room, PeerHint: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
	}, checkpoint, data, save); !errors.Is(err, ErrResumeCheckpoint) {
		t.Fatalf("peer mismatch error = %v, want ErrResumeCheckpoint", err)
	}
	if err := service.persistResumeMetadataWith(session, ResumeMetadata{
		ReconnectRoom: room, PeerHint: peerHint,
	}, func() ResumeCheckpoint {
		other := checkpoint
		other.TransferID = "ffeeddccbbaa99887766554433221100"
		return other
	}(), data, save); !errors.Is(err, ErrResumeCheckpoint) {
		t.Fatalf("transfer mismatch error = %v, want ErrResumeCheckpoint", err)
	}
	if called {
		t.Fatal("invalid resume metadata reached the persistent store")
	}
}

func TestPersistResumeMetadataRejectsReconnectRoomChange(t *testing.T) {
	id := "00112233445566778899aabbccddeeff"
	peerHint := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	originalRoom := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	changedRoom := "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	manifest := []ManifestEntry{{Path: "payload.bin", SizeBytes: 3}}
	checkpoint, err := NewResumeCheckpoint(id, peerHint, originalRoom, manifest, nowUTC(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	destination := t.TempDir()
	data := ResumeSessionData{
		Role: ResumeRoleReceive, ConnectionCode: "resume-test-code",
		RelayAddress: "127.0.0.1:9009", RelayPassword: "private-relay-secret",
		DestinationPath: destination,
		StageJournalPath: filepath.Join(t.TempDir(), "stage.json"),
		Manifest: manifest,
	}
	session := &engineSession{id: id, resumeCheckpoint: &checkpoint, resumeData: &data}
	service := &engineService{sessions: map[string]*engineSession{id: session}}
	if err := service.persistResumeMetadata(session, ResumeMetadata{
		ReconnectRoom: changedRoom, PeerHint: peerHint,
	}); !errors.Is(err, ErrResumeCheckpoint) {
		t.Fatalf("changed reconnect room error = %v, want ErrResumeCheckpoint", err)
	}
	if session.resumeCheckpoint.ReconnectRoom != originalRoom {
		t.Fatal("rejected peer changed the persisted reconnect room")
	}
}
