package transfer

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
)

var ErrBusy = errors.New("BUSY: đang có phiên truyền chưa giải phóng tài nguyên")

// SessionSnapshot is an immutable copy of a native session's position.
// Event publication and the API wire are integrated separately.
type SessionSnapshot struct {
	TransferID     string         `json:"transferID"`
	Revision       uint64         `json:"revision"`
	State          State          `json:"state"`
	Error          *TransferError `json:"error,omitempty"`
	PartialOutput  bool           `json:"partialOutput,omitempty"`
	CleanupPending bool           `json:"cleanupPending,omitempty"`
}

// Coordinator arbitrates transitions and cancellation under one short lock.
// Engine I/O and cleanup must run outside this lock. Terminal sessions remain
// busy until Release confirms the caller has completed resource cleanup.
type Coordinator struct {
	mu             sync.Mutex
	active         *SessionSnapshot
	recent         *SessionSnapshot
	receiving      bool
	offer          *ReceiveOffer
	decided        bool
	manifestDigest [32]byte
}

// Begin allocates one fresh opaque ID. It does not start an engine.
func (c *Coordinator) Begin() (SessionSnapshot, error) {
	return c.begin(false)
}

// BeginReceive starts a receiver session; unlike a sender it must pass
// manifest presentation and explicit consent before any payload processing.
func (c *Coordinator) BeginReceive() (SessionSnapshot, error) {
	return c.begin(true)
}

// BeginResume reuses the opaque ID from a protected checkpoint after process
// restart. The ID is accepted only when it has the exact generated format.
func (c *Coordinator) BeginResume(transferID string, receiving bool) (SessionSnapshot, error) {
	if !validResumeHex(transferID, 16) {
		return SessionSnapshot{}, ErrResumeCheckpoint
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active != nil {
		return SessionSnapshot{}, ErrBusy
	}
	snapshot := SessionSnapshot{
		TransferID: transferID,
		Revision:   1,
		State:      Preparing,
	}
	c.active = &snapshot
	c.recent = nil
	c.receiving = receiving
	c.offer = nil
	c.decided = false
	c.manifestDigest = [32]byte{}
	return snapshot, nil
}

func (c *Coordinator) begin(receiving bool) (SessionSnapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active != nil {
		return SessionSnapshot{}, ErrBusy
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return SessionSnapshot{}, errors.New("không thể tạo mã định danh phiên")
	}
	snapshot := SessionSnapshot{
		TransferID: hex.EncodeToString(raw[:]),
		Revision:   1,
		State:      Preparing,
	}
	c.active = &snapshot
	c.recent = nil
	c.receiving = receiving
	c.offer = nil
	c.decided = false
	c.manifestDigest = [32]byte{}
	return snapshot, nil
}

// Advance commits one valid lifecycle transition; false means it changed
// nothing. In particular, it cannot change a terminal state.
func (c *Coordinator) Advance(id string, next State) (SessionSnapshot, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active == nil || c.active.TransferID != id ||
		!CanTransition(c.active.State, next) ||
		next == AwaitingAcceptance || (c.receiving && next == Transferring) {
		return SessionSnapshot{}, false
	}
	c.active.State = next
	c.active.Revision++
	if next == Failed {
		c.active.Error = cloneTransferError(transferError(ErrTransferFailed))
	} else {
		c.active.Error = nil
	}
	if next != AwaitingAcceptance {
		c.offer = nil
		c.decided = false
		c.manifestDigest = [32]byte{}
	}
	return cloneSessionSnapshot(*c.active), true
}

// Fail transitions a session to FAILED and stores a detached error copy.
// Calling it for an already-failed session updates its error without changing
// the terminal state.
func (c *Coordinator) Fail(id string, cause error) (SessionSnapshot, bool) {
	if cause == nil {
		cause = ErrTransferFailed
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active == nil || c.active.TransferID != id {
		return SessionSnapshot{}, false
	}
	stateChanged := false
	if c.active.State != Failed {
		if !CanTransition(c.active.State, Failed) {
			return SessionSnapshot{}, false
		}
		c.active.State = Failed
		stateChanged = true
		c.offer = nil
		c.decided = false
		c.manifestDigest = [32]byte{}
	}
	failure := transferError(cause)
	errorChanged := c.active.Error == nil ||
		c.active.Error.Code != failure.Code ||
		c.active.Error.Message != failure.Message
	if errorChanged {
		c.active.Error = cloneTransferError(failure)
	}
	if stateChanged || errorChanged {
		c.active.Revision++
	}
	return cloneSessionSnapshot(*c.active), true
}

// SetTerminalFlags records whether published output is partial or owned
// staging still needs recovery. Changing terminal details advances revision.
func (c *Coordinator) SetTerminalFlags(id string, partialOutput, cleanupPending bool) (SessionSnapshot, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active == nil || c.active.TransferID != id || !IsTerminal(c.active.State) {
		return SessionSnapshot{}, false
	}
	if c.active.PartialOutput != partialOutput || c.active.CleanupPending != cleanupPending {
		c.active.PartialOutput = partialOutput
		c.active.CleanupPending = cleanupPending
		c.active.Revision++
	}
	return cloneSessionSnapshot(*c.active), true
}

// Cancel attempts to acquire the cancellation gate before finalization.
// A successful call records CANCELLING immediately; no I/O is awaited here.
func (c *Coordinator) Cancel(id string) (SessionSnapshot, bool) {
	return c.Advance(id, Cancelling)
}

// TouchProgress bumps revision while the active session is transferring so
// emitted progress snapshots stay strictly monotonic per ICD.
func (c *Coordinator) TouchProgress(id string) (SessionSnapshot, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active == nil || c.active.TransferID != id || c.active.State != Transferring {
		return SessionSnapshot{}, false
	}
	c.active.Revision++
	return cloneSessionSnapshot(*c.active), true
}

// ActiveSnapshot returns only the live session. It intentionally excludes
// the recent terminal snapshot retained for compatibility by a single
// Coordinator.
func (c *Coordinator) ActiveSnapshot() (SessionSnapshot, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active == nil {
		return SessionSnapshot{}, false
	}
	return cloneSessionSnapshot(*c.active), true
}

// Snapshot reads the live session or most recently released terminal session.
func (c *Coordinator) Snapshot(id string) (SessionSnapshot, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active != nil && c.active.TransferID == id {
		return cloneSessionSnapshot(*c.active), true
	}
	if c.recent != nil && c.recent.TransferID == id {
		return cloneSessionSnapshot(*c.recent), true
	}
	return SessionSnapshot{}, false
}

// Release may only be called after engine resources and owned staging have
// been conclusively handled. It never guesses cleanup from a terminal state.
func (c *Coordinator) Release(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active == nil || c.active.TransferID != id ||
		!IsTerminal(c.active.State) || c.active.CleanupPending {
		return false
	}
	snapshot := cloneSessionSnapshot(*c.active)
	c.recent = &snapshot
	c.active = nil
	c.manifestDigest = [32]byte{}
	return true
}

func cloneTransferError(value *TransferError) *TransferError {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneSessionSnapshot(value SessionSnapshot) SessionSnapshot {
	value.Error = cloneTransferError(value.Error)
	return value
}
