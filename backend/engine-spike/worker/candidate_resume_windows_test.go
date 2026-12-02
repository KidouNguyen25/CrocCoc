//go:build windows && croc_no_tailcat

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"croccoc/backend/transfer"
	"github.com/schollz/croc/v11/src/tcp"
)

// Exercise two fresh worker processes per attempt. The first receiver stops
// after a flushed block, the host verifies that block and clears all other
// bytes, and the second attempt must authenticate and send only missing bytes.
func TestWorkerCandidateInterruptedResumeIPC(t *testing.T) {
	exe := os.Getenv("CROCCOC_TEST_CANDIDATE")
	if exe == "" {
		t.Skip("candidate binary not provided")
	}
	if !filepath.IsAbs(exe) {
		t.Fatal("candidate path must be absolute")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
	defer cancel()
	listen := func() net.Listener {
		t.Helper()
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = l.Close() })
		return l
	}
	control, data := listen(), listen()
	_, dataPort, err := net.SplitHostPort(data.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	const password = "candidate-resume-loopback-relay-secret"
	const code = "point-frost-candidate-resume-fixture"
	go tcp.RunWithListener(data, password, tcp.WithCtx(ctx), tcp.WithLogLevel("error"))
	go tcp.RunWithListener(control, password, tcp.WithCtx(ctx), tcp.WithLogLevel("error"), tcp.WithBanner(dataPort))

	// Four blocks are enough to prove that one durable block survives and
	// three missing blocks are transferred by fresh workers. Keep the fixture
	// bounded so slow hosted Windows runners do not spend the entire test
	// deadline moving bytes unrelated to the reconnect assertion.
	// Random bytes ensure cleared blocks cannot accidentally match the source.
	payload := make([]byte, 4*transfer.ResumeBlockSize)
	if _, err := rand.Read(payload); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "resume.bin")
	if err := os.WriteFile(source, payload, 0600); err != nil {
		t.Fatal(err)
	}
	manifest, err := transfer.InspectSendSources([]string{source})
	if err != nil {
		t.Fatal(err)
	}
	digest, err := transfer.SendManifestDigest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	dest, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dest, "resume.bin")
	const transferID = "00112233445566778899aabbccddeeff"
	injected := errors.New("fixture: interrupt after durable block")
	var checkpoint transfer.ResumeCheckpoint
	var sendMetadata transfer.ResumeMetadata

	attempt := func(room string, onSender func(transfer.ResumeMetadata) error,
		onReceiver func(transfer.ResumeMetadata) error, onBlock func(string, int) error,
		onProgress func(int64)) (error, error) {
		attemptCtx, stop := context.WithCancel(ctx)
		defer stop()
		sent := make(chan error, 1)
		go func() {
			sent <- transfer.NewWorkerClient(exe).SendResumable(attemptCtx, code,
				control.Addr().String(), password, []string{source}, digest, room,
				onSender, nil, nil)
		}()
		received := transfer.NewWorkerClient(exe).ReceiveAndContinueResumable(
			attemptCtx, code, control.Addr().String(), password, room,
			func(offer transfer.ReceiveOffer) (bool, string, error) {
				if len(offer.Items) != 1 || offer.Items[0].Path != "resume.bin" {
					return false, "", errors.New("unexpected manifest")
				}
				return true, dest, nil
			}, onProgress, onReceiver, onBlock, nil)
		if received != nil {
			stop()
		}
		select {
		case sendErr := <-sent:
			return received, sendErr
		case <-ctx.Done():
			return received, ctx.Err()
		}
	}
	firstAttemptStarted := time.Now()
	firstErr, _ := attempt("", func(metadata transfer.ResumeMetadata) error {
		sendMetadata = metadata
		return nil
	}, func(metadata transfer.ResumeMetadata) error {
		var err error
		checkpoint, err = transfer.NewResumeCheckpoint(transferID, metadata.PeerHint,
			metadata.ReconnectRoom, manifest, time.Now(), transfer.MaxResumeRetention)
		return err
	}, func(path string, index int) error {
		f, err := os.Open(target)
		if err != nil {
			return err
		}
		defer f.Close()
		if err := transfer.MarkResumeBlock(&checkpoint, path, index, f); err != nil {
			return err
		}
		return injected
	}, nil)
	firstAttemptDuration := time.Since(firstAttemptStarted)
	if !errors.Is(firstErr, injected) {
		t.Fatalf("first attempt did not stop at the checkpoint after %s: %v", firstAttemptDuration, firstErr)
	}
	if sendMetadata.ReconnectRoom == "" || sendMetadata.ReconnectRoom != checkpoint.ReconnectRoom ||
		sendMetadata.PeerHint == "" {
		t.Fatal("peers did not agree on an authenticated reconnect room")
	}
	f, err := os.OpenFile(target, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	verified, reconcileErr := transfer.ReconcileResumeFile(f, f, checkpoint.Files[0])
	syncErr := f.Sync()
	closeErr := f.Close()
	if reconcileErr != nil || syncErr != nil || closeErr != nil ||
		verified <= 0 || verified >= int64(len(payload)) {
		t.Fatalf("checkpoint did not retain a proper subset: bytes=%d reconcile=%v sync=%v close=%v",
			verified, reconcileErr, syncErr, closeErr)
	}

	var progressBytes int64
	var resumedBlocks = make(map[int]bool)
	var resumeSenderSeen, resumeReceiverSeen bool
	resumeAttemptStarted := time.Now()
	receiveErr, sendErr := attempt(checkpoint.ReconnectRoom, func(metadata transfer.ResumeMetadata) error {
		resumeSenderSeen = true
		if metadata != sendMetadata {
			return transfer.ErrResumeCheckpoint
		}
		return nil
	}, func(metadata transfer.ResumeMetadata) error {
		resumeReceiverSeen = true
		if metadata.ReconnectRoom != checkpoint.ReconnectRoom {
			return transfer.ErrResumeCheckpoint
		}
		return transfer.ValidateResumeCheckpoint(checkpoint, manifest, metadata.PeerHint, time.Now())
	}, func(path string, blockIndex int) error {
		if path != "resume.bin" || blockIndex < 1 || blockIndex >= 4 || resumedBlocks[blockIndex] {
			return transfer.ErrResumeCheckpoint
		}
		resumedBlocks[blockIndex] = true
		return nil
	}, func(delta int64) { progressBytes += delta })
	resumeAttemptDuration := time.Since(resumeAttemptStarted)
	if receiveErr != nil || sendErr != nil {
		t.Fatalf("fresh-worker resume failed: receive=%v send=%v sender_authenticated=%t receiver_authenticated=%t resumed_blocks=%v progress_bytes=%d first_attempt=%s resume_attempt=%s",
			receiveErr, sendErr, resumeSenderSeen, resumeReceiverSeen, resumedBlocks, progressBytes, firstAttemptDuration, resumeAttemptDuration)
	}
	if len(resumedBlocks) != 3 || resumedBlocks[0] {
		t.Fatalf("resume retransmitted a retained block or missed a missing block: blocks=%v retained_bytes=%d",
			resumedBlocks, verified)
	}
	for blockIndex := 1; blockIndex < 4; blockIndex++ {
		if !resumedBlocks[blockIndex] {
			t.Fatalf("resume did not restore block %d: blocks=%v", blockIndex, resumedBlocks)
		}
	}
	if progressBytes != int64(len(payload)) {
		t.Fatalf("resume progress did not account for retained plus received bytes: progress=%d total=%d",
			progressBytes, len(payload))
	}
	t.Logf("fresh-worker resume passed: first_attempt=%s resume_attempt=%s retained=%d progress=%d resumed_blocks=%d",
		firstAttemptDuration, resumeAttemptDuration, verified, progressBytes, len(resumedBlocks))
	got, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatal("resumed bytes differ from source", err)
	}
}
