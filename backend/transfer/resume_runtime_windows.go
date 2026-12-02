//go:build windows && !croc_no_tailcat

package transfer

import (
	"context"
	"errors"
	"time"
)

// beginResumePreflight admits a protected checkpoint restore without depending
// on the current relay settings: a resume must use the exact saved relay.
func (s *engineService) beginResumePreflight() (context.Context, context.CancelFunc, error) {
	if s == nil {
		return nil, nil, ErrWorkerUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recoveryErr != nil {
		return nil, nil, s.recoveryErr
	}
	if s.shuttingDown || s.worker == nil || s.workerPin == nil {
		return nil, nil, ErrWorkerUnavailable
	}
	if s.preflightCount >= DefaultMaxConcurrentTransfers ||
		len(s.sessions)+s.preflightCount >= DefaultMaxConcurrentTransfers {
		return nil, nil, ErrBusy
	}
	if s.preflightCount == 0 {
		s.preflightDone = make(chan struct{})
	}
	if s.preflightContext == nil {
		s.preflightContext, s.cancelPreflights = context.WithCancel(context.Background())
	}
	s.preflightCount++
	ctx, cancel := context.WithTimeout(s.preflightContext, PreparationTimeout)
	return ctx, cancel, nil
}

type resumeStageOpenResult struct {
	lease *DestinationLease
	stage *ReceiveStage
	err   error
}

func openResumeReceiveStageWithin(ctx context.Context, checkpoint ResumeCheckpoint, data ResumeSessionData) (*DestinationLease, *ReceiveStage, error) {
	done := make(chan resumeStageOpenResult, 1)
	go func() {
		lease, stage, err := openReceiveStageForResume(checkpoint, data)
		done <- resumeStageOpenResult{lease: lease, stage: stage, err: err}
	}()
	select {
	case result := <-done:
		if ctx.Err() != nil {
			if result.stage != nil {
				_ = result.stage.Close()
			}
			if result.lease != nil {
				_ = result.lease.Close()
			}
			return nil, nil, ctx.Err()
		}
		return result.lease, result.stage, result.err
	case <-ctx.Done():
		// The native open may be inside a synchronous filesystem call. Drain
		// its eventual result and close both handles rather than leaking them.
		go func() {
			result := <-done
			if result.stage != nil {
				_ = result.stage.Close()
			}
			if result.lease != nil {
				_ = result.lease.Close()
			}
		}()
		return nil, nil, ctx.Err()
	}
}

// ResumeTransfer restores only an unexpired DPAPI-protected session. It never
// exposes the saved connection code, relay secret or absolute paths to the UI.
func (s *engineService) ResumeTransfer(transferID string) (string, error) {
	preparationCtx, preparationCancel, err := s.beginResumePreflight()
	if err != nil {
		return "", err
	}
	defer preparationCancel()
	defer s.endPreflight()

	checkpoint, data, err := LoadResumeSession(transferID)
	if err != nil {
		return "", err
	}
	if checkpoint.TransferID != transferID ||
		validateResumeSessionData(checkpoint, data, nowUTC()) != nil {
		return "", ErrResumeCheckpoint
	}

	var sources *SendSourceLease
	var stage *ReceiveStage
	var lease *DestinationLease
	var pending *nativeReceiveOffer
	var manifestDigest string

	switch data.Role {
	case ResumeRoleSend:
		var manifest []ManifestEntry
		sources, manifest, err = AcquireSendSourceLeaseContext(preparationCtx, data.SourcePaths)
		if err != nil {
			return "", err
		}
		if err := ValidateResumeCheckpoint(checkpoint, manifest, checkpoint.PeerHint, nowUTC()); err != nil {
			_ = sources.Close()
			return "", err
		}
		manifestDigest, err = SendManifestDigest(manifest)
		if err != nil {
			_ = sources.Close()
			return "", err
		}
	case ResumeRoleReceive:
		eligibilityDone, probeErr := s.startDestinationProbe(data.DestinationPath, CheckReceiveDestinationEligibility)
		if probeErr != nil {
			return "", probeErr
		}
		select {
		case eligibilityErr := <-eligibilityDone:
			if eligibilityErr != nil {
				return "", eligibilityErr
			}
		case <-preparationCtx.Done():
			return "", ErrPreparationTimeout
		}
		lease, stage, err = openResumeReceiveStageWithin(preparationCtx, checkpoint, data)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return "", ErrWorkerUnavailable
			}
			if errors.Is(err, context.DeadlineExceeded) {
				return "", ErrPreparationTimeout
			}
			return "", err
		}
		entries, freezeErr := freezeNativeManifest(data.Manifest)
		if freezeErr != nil {
			_ = stage.Close()
			_ = lease.Close()
			return "", ErrResumeCheckpoint
		}
		data.Manifest = entries
		pending = &nativeReceiveOffer{
			coordinator: nil,
			transferID:  transferID,
			lease:       lease,
			entries:     entries,
			digest:      fingerprintManifest(entries),
		}
	default:
		return "", ErrResumeCheckpoint
	}

	if err := preparationCtx.Err(); err != nil {
		if sources != nil {
			_ = sources.Close()
		}
		if stage != nil {
			_ = stage.Close()
		}
		if lease != nil {
			_ = lease.Close()
		}
		if errors.Is(err, context.Canceled) {
			return "", ErrWorkerUnavailable
		}
		return "", ErrPreparationTimeout
	}

	s.mu.Lock()
	if s.shuttingDown {
		s.mu.Unlock()
		if sources != nil {
			_ = sources.Close()
		}
		if stage != nil {
			_ = stage.Close()
		}
		if lease != nil {
			_ = lease.Close()
		}
		return "", ErrWorkerUnavailable
	}
	// A prior runtime generation can have archived its coordinator just before
	// dropping the engine session and resource locks. Do not replace that ID.
	if s.sessions[transferID] != nil {
		s.mu.Unlock()
		if sources != nil {
			_ = sources.Close()
		}
		if stage != nil {
			_ = stage.Close()
		}
		if lease != nil {
			_ = lease.Close()
		}
		return "", ErrBusy
	}
	started, err := s.coordinator.BeginResume(transferID, data.Role == ResumeRoleReceive)
	if err != nil {
		s.mu.Unlock()
		if sources != nil {
			_ = sources.Close()
		}
		if stage != nil {
			_ = stage.Close()
		}
		if lease != nil {
			_ = lease.Close()
		}
		return "", err
	}
	resourcePaths := data.SourcePaths
	if data.Role == ResumeRoleReceive {
		resourcePaths = []string{data.DestinationPath}
	}
	if err := s.acquireResourceLocksLocked(transferID, resourcePaths); err != nil {
		s.coordinator.Discard(transferID)
		s.mu.Unlock()
		if sources != nil {
			_ = sources.Close()
		}
		if stage != nil {
			_ = stage.Close()
		}
		if lease != nil {
			_ = lease.Close()
		}
		return "", err
	}
	if pending != nil {
		pending.coordinator = s.coordinator.For(transferID)
	}
	waiting, ok := s.coordinator.Advance(started.TransferID, WaitingForPeer)
	if !ok {
		_, _ = s.coordinator.Fail(started.TransferID, ErrWorkerProtocol)
		_ = s.coordinator.Release(started.TransferID)
		if s.resourceLocks != nil {
			s.resourceLocks.Release(started.TransferID)
		}
		s.mu.Unlock()
		if sources != nil {
			_ = sources.Close()
		}
		if stage != nil {
			_ = stage.Close()
		}
		if lease != nil {
			_ = lease.Close()
		}
		return "", ErrWorkerProtocol
	}
	sessionCtx, sessionCancel := context.WithCancel(context.Background())
	session := &engineSession{
		id:           waiting.TransferID,
		relayAddress: data.RelayAddress, relayPassword: data.RelayPassword,
		cancel: sessionCancel, done: make(chan struct{}),
		decision: make(chan receiveDecision, 1),
		sources:  sources, stage: stage, pending: pending,
		bytesTotal:       manifestTotalBytes(data.Manifest),
		resumeCheckpoint: &checkpoint, resumeData: &data,
	}
	s.sessions[session.id] = session
	if data.Role == ResumeRoleSend {
		s.sendCode[session.id] = data.ConnectionCode
	}
	s.mu.Unlock()

	code := ""
	if data.Role == ResumeRoleSend {
		code = data.ConnectionCode
	}
	s.emit(waiting, "", code)
	if data.Role == ResumeRoleSend {
		go s.runSend(sessionCtx, session, data.ConnectionCode, data.SourcePaths, manifestDigest, checkpoint.ReconnectRoom)
	} else {
		go s.runResumeReceive(sessionCtx, session)
	}
	return session.id, nil
}

func (s *engineService) runResumeReceive(ctx context.Context, session *engineSession) {
	defer close(session.done)
	s.mu.Lock()
	stage := session.stage
	pending := session.pending
	s.mu.Unlock()
	if stage == nil || pending == nil {
		s.finishReceiveSession(session.id, ErrResumeCheckpoint, false, true)
		return
	}

	session.resumeMu.Lock()
	checkpoint := cloneResumeCheckpoint(*session.resumeCheckpoint)
	data := cloneResumeSessionData(*session.resumeData)
	session.resumeMu.Unlock()

	offerSeen := false
	accepted := false
	selectivePeer := false
	decide := func(offer ReceiveOffer) (bool, string, error) {
		offerSeen = true
		entries, err := freezeNativeManifest(offerToManifest(offer))
		if err != nil {
			return false, "", err
		}
		if err := ValidateResumeCheckpoint(checkpoint, data.Manifest, checkpoint.PeerHint, nowUTC()); err != nil {
			return false, "", err
		}
		if offer.Selective {
			if _, err := EncodeReceiveSelection(entries, data.Manifest); err != nil {
				return false, "", ErrResumeCheckpoint
			}
		} else if err := ValidateResumeCheckpoint(checkpoint, entries, checkpoint.PeerHint, nowUTC()); err != nil {
			return false, "", err
		}

		snapshot, presentedOffer, err := s.coordinator.For(session.id).PresentReceiveOfferWithID(
			session.id, data.Manifest, offer.OfferID, time.Now(), false,
		)
		if err != nil {
			return false, "", err
		}
		pending.mu.Lock()
		pending.offerID = presentedOffer.OfferID
		pending.entries = append([]ManifestEntry(nil), data.Manifest...)
		pending.digest = fingerprintManifest(data.Manifest)
		pending.selective = false
		pending.mu.Unlock()
		selectivePeer = offer.Selective
		s.mu.Lock()
		session.bytesTotal = manifestTotalBytes(data.Manifest)
		s.mu.Unlock()
		s.emitOffer(snapshot, presentedOffer)

		waitDuration := OfferDecisionTimeout
		if !presentedOffer.ExpiresAt.IsZero() {
			if until := time.Until(presentedOffer.ExpiresAt); until > 0 {
				waitDuration = until
			}
		}
		timer := time.NewTimer(waitDuration)
		defer timer.Stop()
		select {
		case decision := <-session.decision:
			if !decision.accept {
				return false, "", nil
			}
			accepted = true
			return true, stage.PayloadPath(), nil
		case <-timer.C:
			expireNow := time.Now().UTC()
			if !presentedOffer.ExpiresAt.IsZero() && expireNow.Before(presentedOffer.ExpiresAt) {
				expireNow = presentedOffer.ExpiresAt
			}
			if cancelling, expired := s.coordinator.ExpireReceiveOffer(session.id, expireNow); expired {
				s.emit(cancelling, "", "")
			}
			return false, "", ErrOfferTimeout
		case <-ctx.Done():
			return false, "", ctx.Err()
		}
	}

	err := retryRelaySetup(ctx, func() bool {
		current, ok := s.coordinator.Snapshot(session.id)
		return ok && current.State == WaitingForPeer && !offerSeen
	}, func() error {
		return s.worker.ReceiveAndContinueResumable(
			ctx, data.ConnectionCode, session.relayAddress, session.relayPassword,
			checkpoint.ReconnectRoom, decide,
			func(delta int64) { s.recordProgress(session.id, delta) },
			func(metadata ResumeMetadata) error {
				if metadata.PeerHint != checkpoint.PeerHint ||
					metadata.ReconnectRoom != checkpoint.ReconnectRoom {
					return ErrResumeCheckpoint
				}
				if err := ValidateResumeCheckpoint(checkpoint, data.Manifest, metadata.PeerHint, nowUTC()); err != nil {
					return err
				}
				if err := pending.lease.VerifyCurrentPath(); err != nil {
					return err
				}
				if err := stage.prepareResumedStageDirectories(data.Manifest); err != nil {
					return err
				}
				if _, err := stage.ReconcileResumeStage(checkpoint, metadata.PeerHint); err != nil {
					return err
				}
				return s.persistResumeMetadata(session, metadata)
			},
			func(path string, blockIndex int) error {
				return s.persistResumeBlock(session, path, blockIndex)
			},
			func() []ManifestEntry {
				if selectivePeer {
					return append([]ManifestEntry(nil), data.Manifest...)
				}
				return nil
			},
		)
	}, relayRetryDelays())

	if err == nil && accepted {
		if adoptErr := stage.AdoptEnginePayload(); adoptErr != nil {
			s.finishResumeReceiveFailure(session, stage, pending, adoptErr)
			return
		}
		final, result, finalErr := FinalizeNativeReceive(
			s.coordinator.For(session.id), session.id, pending.lease, stage, pending.entries,
			func(finalizing SessionSnapshot) { s.emit(finalizing, "", "") },
		)
		if finalErr != nil {
			s.finishReceiveSession(session.id, finalErr, result.Partial || len(result.Published) > 0,
				!recoverClosedStage(stage, pending))
		} else {
			s.emit(final, "", "")
			_ = s.deleteResumeCheckpoint(session)
			s.forgetSession(session.id, true)
		}
		return
	}

	if err == nil {
		if snapshot, ok := s.coordinator.Snapshot(session.id); ok && snapshot.State == Cancelling {
			s.finishResumeReceiveFailure(session, stage, pending, nil)
			return
		}
		err = ErrWorkerProtocol
	}
	s.finishResumeReceiveFailure(session, stage, pending, err)
}

func (s *engineService) finishResumeReceiveFailure(
	session *engineSession,
	stage *ReceiveStage,
	pending *nativeReceiveOffer,
	cause error,
) {
	workerCleanupPending := errors.Is(cause, ErrWorkerCleanupPending)
	cleanupPending := workerCleanupPending
	if stage != nil && !workerCleanupPending && stage.Close() == nil && pending != nil && pending.Close() == nil {
		if recoverOwnedReceiveStage(stage.JournalPath()) == nil {
			cleanupPending = false
			pending = nil
		}
	} else if stage != nil {
		cleanupPending = true
	}
	if pending != nil && pending.Close() != nil {
		cleanupPending = true
	}
	s.finishReceiveSession(session.id, cause, false, cleanupPending)
}
