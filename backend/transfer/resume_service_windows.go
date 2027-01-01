//go:build windows && !croc_no_tailcat

package transfer

func cloneResumeCheckpoint(source ResumeCheckpoint) ResumeCheckpoint {
	copy := source
	copy.Files = make([]ResumeFileCheckpoint, len(source.Files))
	for i, file := range source.Files {
		copy.Files[i] = file
		copy.Files[i].BlockHashes = append([]string(nil), file.BlockHashes...)
	}
	return copy
}

func cloneResumeSessionData(source ResumeSessionData) ResumeSessionData {
	copy := source
	copy.SourcePaths = append([]string(nil), source.SourcePaths...)
	copy.Manifest = append([]ManifestEntry(nil), source.Manifest...)
	return copy
}

// persistResumeMetadata stores a newly negotiated room only after Croc has
// authenticated the peer. The checkpoint and its encrypted secret payload are
// atomically replaced before the worker is allowed to transfer more bytes.
func (s *engineService) persistResumeMetadata(session *engineSession, metadata ResumeMetadata) error {
	if s == nil || session == nil ||
		!validResumeHex(metadata.ReconnectRoom, 32) ||
		!validResumeHex(metadata.PeerHint, 32) {
		return ErrResumeCheckpoint
	}
	if session.notResumable {
		return nil
	}
	session.resumeMu.Lock()
	defer session.resumeMu.Unlock()

	s.mu.Lock()
	if s.sessions[session.id] != session || session.resumeData == nil {
		s.mu.Unlock()
		return ErrWorkerProtocol
	}
	data := cloneResumeSessionData(*session.resumeData)
	var checkpoint ResumeCheckpoint
	var err error
	now := nowUTC()
	if session.resumeCheckpoint == nil {
		checkpoint, err = NewResumeCheckpoint(
			session.id, metadata.PeerHint, metadata.ReconnectRoom,
			data.Manifest, now, MaxResumeRetention,
		)
	} else {
		checkpoint = cloneResumeCheckpoint(*session.resumeCheckpoint)
		if checkpoint.PeerHint != metadata.PeerHint ||
			checkpoint.ReconnectRoom != metadata.ReconnectRoom {
			s.mu.Unlock()
			return ErrResumeCheckpoint
		}
		checkpoint.ReconnectRoom = metadata.ReconnectRoom
		checkpoint.CreatedAt = now
		checkpoint.ExpiresAt = now.Add(MaxResumeRetention)
		err = validateResumeCheckpointShape(checkpoint)
	}
	if err != nil {
		s.mu.Unlock()
		return err
	}
	s.mu.Unlock()
	return s.persistResumeMetadataWith(session, metadata, checkpoint, data, SaveResumeSession)
}

func (s *engineService) persistResumeMetadataWith(
	session *engineSession,
	metadata ResumeMetadata,
	checkpoint ResumeCheckpoint,
	data ResumeSessionData,
	save func(ResumeCheckpoint, ResumeSessionData) error,
) error {
	if s == nil || session == nil || save == nil ||
		!validResumeHex(metadata.ReconnectRoom, 32) ||
		!validResumeHex(metadata.PeerHint, 32) ||
		checkpoint.TransferID != session.id ||
		checkpoint.ReconnectRoom != metadata.ReconnectRoom ||
		checkpoint.PeerHint != metadata.PeerHint ||
		validateResumeSessionData(checkpoint, data, nowUTC()) != nil {
		return ErrResumeCheckpoint
	}
	if err := save(checkpoint, data); err != nil {
		return err
	}
	s.mu.Lock()
	if s.sessions[session.id] == session {
		session.resumeCheckpoint = &checkpoint
		session.resumeData = &data
	}
	s.mu.Unlock()
	return nil
}

// persistResumeBlock recomputes the block hash from the native receive stage;
// it never accepts a hash supplied by the worker process.
func (s *engineService) persistResumeBlock(session *engineSession, path string, blockIndex int) error {
	if s == nil || session == nil || blockIndex < 0 {
		return ErrResumeCheckpoint
	}
	if session.notResumable {
		return nil
	}
	session.resumeMu.Lock()
	defer session.resumeMu.Unlock()

	s.mu.Lock()
	if s.sessions[session.id] != session || session.resumeData == nil || session.stage == nil {
		s.mu.Unlock()
		return ErrResumeCheckpoint
	}
	// A phone has no machine id, so the worker reports no resume metadata and
	// this session has no checkpoint. It transfers normally but cannot resume.
	if session.resumeCheckpoint == nil {
		s.mu.Unlock()
		return nil
	}
	checkpoint := cloneResumeCheckpoint(*session.resumeCheckpoint)
	data := cloneResumeSessionData(*session.resumeData)
	stage := session.stage
	s.mu.Unlock()

	if err := stage.MarkResumeBlock(&checkpoint, path, blockIndex); err != nil {
		return err
	}
	if err := SaveResumeSession(checkpoint, data); err != nil {
		return err
	}
	s.mu.Lock()
	if s.sessions[session.id] == session {
		session.resumeCheckpoint = &checkpoint
		session.resumeData = &data
	}
	s.mu.Unlock()
	return nil
}

func (s *engineService) deleteResumeCheckpoint(session *engineSession) error {
	if s == nil || session == nil {
		return nil
	}
	session.resumeMu.Lock()
	defer session.resumeMu.Unlock()
	s.mu.Lock()
	var transferID string
	if session.resumeCheckpoint != nil {
		transferID = session.resumeCheckpoint.TransferID
	}
	session.resumeCheckpoint = nil
	session.resumeData = nil
	s.mu.Unlock()
	if transferID == "" {
		return nil
	}
	if err := DeleteResumeSession(transferID); err != nil {
		return ErrUnsafeStorage
	}
	return nil
}
