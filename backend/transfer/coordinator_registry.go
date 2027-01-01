package transfer

import (
	"sort"
	"sync"
	"time"
)

const (
	DefaultMaxConcurrentTransfers = 4
	DefaultTransferHistoryLimit   = 32
)

// CoordinatorRegistry owns independent lifecycle coordinators. Active entries
// remain registered until native cleanup is confirmed; terminal snapshots are
// then moved into a bounded, read-only history.
type CoordinatorRegistry struct {
	mu           sync.Mutex
	coordinators map[string]*Coordinator
	history      map[string]SessionSnapshot
	historyOrder []string
	maxActive    int
	maxHistory   int
}

func NewCoordinatorRegistry(maxActive, maxHistory int) *CoordinatorRegistry {
	if maxActive < 1 {
		maxActive = DefaultMaxConcurrentTransfers
	}
	if maxHistory < 1 {
		maxHistory = DefaultTransferHistoryLimit
	}
	return &CoordinatorRegistry{
		coordinators: make(map[string]*Coordinator),
		history:      make(map[string]SessionSnapshot),
		maxActive:    maxActive, maxHistory: maxHistory,
	}
}

// SetMaxActive changes how many new sessions are admitted. Running sessions stay.
func (r *CoordinatorRegistry) SetMaxActive(limit int) {
	if r == nil || limit < 1 {
		return
	}
	r.mu.Lock()
	r.maxActive = limit
	r.mu.Unlock()
}

func (r *CoordinatorRegistry) Begin() (SessionSnapshot, error) {
	return r.begin(func(c *Coordinator) (SessionSnapshot, error) { return c.Begin() })
}
func (r *CoordinatorRegistry) BeginReceive() (SessionSnapshot, error) {
	return r.begin(func(c *Coordinator) (SessionSnapshot, error) { return c.BeginReceive() })
}
func (r *CoordinatorRegistry) BeginResume(id string, receiving bool) (SessionSnapshot, error) {
	if r == nil {
		return SessionSnapshot{}, ErrWorkerUnavailable
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.coordinators) >= r.maxActive {
		return SessionSnapshot{}, ErrBusy
	}
	if r.coordinators[id] != nil {
		return SessionSnapshot{}, ErrBusy
	}
	c := &Coordinator{}
	snapshot, err := c.BeginResume(id, receiving)
	if err != nil {
		return SessionSnapshot{}, err
	}
	// A protected checkpoint may resume after its previous runtime generation
	// reached a terminal state. Replace that bounded history entry with the new
	// live generation; active sessions still reject duplicate IDs above.
	delete(r.history, id)
	for index, oldID := range r.historyOrder {
		if oldID == id {
			r.historyOrder = append(r.historyOrder[:index], r.historyOrder[index+1:]...)
			break
		}
	}
	r.coordinators[id] = c
	return snapshot, nil
}
func (r *CoordinatorRegistry) begin(start func(*Coordinator) (SessionSnapshot, error)) (SessionSnapshot, error) {
	if r == nil {
		return SessionSnapshot{}, ErrWorkerUnavailable
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.coordinators) >= r.maxActive {
		return SessionSnapshot{}, ErrBusy
	}
	c := &Coordinator{}
	snapshot, err := start(c)
	if err != nil {
		return SessionSnapshot{}, err
	}
	if r.coordinators[snapshot.TransferID] != nil {
		return SessionSnapshot{}, ErrBusy
	}
	if _, exists := r.history[snapshot.TransferID]; exists {
		return SessionSnapshot{}, ErrBusy
	}
	r.coordinators[snapshot.TransferID] = c
	return snapshot, nil
}

// For returns the per-session coordinator for native operations which require
// a stable pointer, such as receive finalization.
func (r *CoordinatorRegistry) For(id string) *Coordinator {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.coordinators[id]
}
func (r *CoordinatorRegistry) Snapshot(id string) (SessionSnapshot, bool) {
	if r == nil {
		return SessionSnapshot{}, false
	}
	r.mu.Lock()
	c := r.coordinators[id]
	if c == nil {
		snapshot, ok := r.history[id]
		r.mu.Unlock()
		if !ok {
			return SessionSnapshot{}, false
		}
		return cloneSessionSnapshot(snapshot), true
	}
	r.mu.Unlock()
	return c.Snapshot(id)
}
func (r *CoordinatorRegistry) GetReceiveOffer(id string) (ReceiveOffer, bool) {
	c := r.For(id)
	if c == nil {
		return ReceiveOffer{}, false
	}
	return c.GetReceiveOffer(id)
}
func (r *CoordinatorRegistry) Advance(id string, next State) (SessionSnapshot, bool) {
	c := r.For(id)
	if c == nil {
		return SessionSnapshot{}, false
	}
	return c.Advance(id, next)
}
func (r *CoordinatorRegistry) Fail(id string, cause error) (SessionSnapshot, bool) {
	c := r.For(id)
	if c == nil {
		return SessionSnapshot{}, false
	}
	return c.Fail(id, cause)
}
func (r *CoordinatorRegistry) SetTerminalFlags(id string, partialOutput, cleanupPending bool) (SessionSnapshot, bool) {
	c := r.For(id)
	if c == nil {
		return SessionSnapshot{}, false
	}
	return c.SetTerminalFlags(id, partialOutput, cleanupPending)
}
func (r *CoordinatorRegistry) Cancel(id string) (SessionSnapshot, bool) {
	c := r.For(id)
	if c == nil {
		return SessionSnapshot{}, false
	}
	return c.Cancel(id)
}
func (r *CoordinatorRegistry) TouchProgress(id string) (SessionSnapshot, bool) {
	c := r.For(id)
	if c == nil {
		return SessionSnapshot{}, false
	}
	return c.TouchProgress(id)
}
func (r *CoordinatorRegistry) DecideReceive(id, offerID string, accept bool, now time.Time) (SessionSnapshot, bool) {
	c := r.For(id)
	if c == nil {
		return SessionSnapshot{}, false
	}
	return c.DecideReceive(id, offerID, accept, now)
}
func (r *CoordinatorRegistry) ExpireReceiveOffer(id string, now time.Time) (SessionSnapshot, bool) {
	c := r.For(id)
	if c == nil {
		return SessionSnapshot{}, false
	}
	return c.ExpireReceiveOffer(id, now)
}

// Release archives only a terminal session whose resource cleanup is complete.
func (r *CoordinatorRegistry) Release(id string) bool {
	c := r.For(id)
	if c == nil || !c.Release(id) {
		return false
	}
	return r.archiveReleased(id, c)
}

// Archive also handles receive finalizers which release the Coordinator
// directly. It is safe to call after Release and is idempotent.
func (r *CoordinatorRegistry) Archive(id string) bool {
	c := r.For(id)
	if c == nil {
		return false
	}
	snapshot, ok := c.Snapshot(id)
	if !ok || !IsTerminal(snapshot.State) || snapshot.CleanupPending {
		return false
	}
	if _, active := c.ActiveSnapshot(); active && !c.Release(id) {
		return false
	}
	return r.archiveReleased(id, c)
}
func (r *CoordinatorRegistry) archiveReleased(id string, c *Coordinator) bool {
	snapshot, ok := c.Snapshot(id)
	if !ok || !IsTerminal(snapshot.State) || snapshot.CleanupPending {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.coordinators[id] != c {
		return false
	}
	delete(r.coordinators, id)
	if _, exists := r.history[id]; !exists {
		r.historyOrder = append(r.historyOrder, id)
	}
	r.history[id] = cloneSessionSnapshot(snapshot)
	for len(r.historyOrder) > r.maxHistory {
		oldest := r.historyOrder[0]
		r.historyOrder = r.historyOrder[1:]
		delete(r.history, oldest)
	}
	return true
}

// Discard removes a coordinator which failed before its session was exposed.
func (r *CoordinatorRegistry) Discard(id string) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.coordinators[id] == nil {
		return false
	}
	delete(r.coordinators, id)
	return true
}
func (r *CoordinatorRegistry) ActiveSnapshots() []SessionSnapshot {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	items := make([]*Coordinator, 0, len(r.coordinators))
	for _, c := range r.coordinators {
		items = append(items, c)
	}
	r.mu.Unlock()
	snapshots := make([]SessionSnapshot, 0, len(items))
	for _, c := range items {
		c.mu.Lock()
		if c.active != nil {
			snapshots = append(snapshots, cloneSessionSnapshot(*c.active))
		}
		c.mu.Unlock()
	}
	sort.Slice(snapshots, func(i, j int) bool { return snapshots[i].TransferID < snapshots[j].TransferID })
	return snapshots
}
func (r *CoordinatorRegistry) ActiveSnapshot() (SessionSnapshot, bool) {
	snapshots := r.ActiveSnapshots()
	if len(snapshots) == 0 {
		return SessionSnapshot{}, false
	}
	return snapshots[0], true
}
func (r *CoordinatorRegistry) ActiveCount() int {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.coordinators)
}
func (r *CoordinatorRegistry) HistoryCount() int {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.history)
}
