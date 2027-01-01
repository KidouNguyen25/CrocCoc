package transfer

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	QueueTTL      = 7 * 24 * time.Hour
	MaxQueueItems = 256

	// queueDoneTTL keeps finished items visible for a day.
	queueDoneTTL = 24 * time.Hour

	QueueKindFile    = "file"
	QueueKindFolder  = "folder"
	QueueKindText    = "text"
	QueueKindURL     = "url"
	QueueKindContact = "contact"

	QueueStatePending   = "pending"
	QueueStatePaused    = "paused"
	QueueStateSending   = "sending"
	QueueStateCompleted = "completed"
	QueueStateFailed    = "failed"
	QueueStateCancelled = "cancelled"
	QueueStateExpired   = "expired"

	PriorityLow    = 0
	PriorityNormal = 1
	PriorityHigh   = 2
)

// QueueRecipient tracks independent send outcomes per target device.
type QueueRecipient struct {
	DeviceID  string `json:"deviceID"`
	Label     string `json:"label"`
	State     string `json:"state"`
	LastError string `json:"lastError,omitempty"`
}

// QueueItem stores metadata for a pending or offline send. Connection codes,
// relay passwords, and raw secret payloads are never persisted in the queue.
type QueueItem struct {
	ID            string           `json:"id"`
	Kind          string           `json:"kind"`
	Label         string           `json:"label"`
	SourceRefs    []string         `json:"sourceRefs"`
	KeepCopy      bool             `json:"keepCopy"`
	Recipients    []QueueRecipient `json:"recipients"`
	Priority      int              `json:"priority"`
	State         string           `json:"state"`
	Attempts      int              `json:"attempts"`
	LastError     string           `json:"lastError,omitempty"`
	NextAttemptAt time.Time        `json:"nextAttemptAt"`
	CreatedAt     time.Time        `json:"createdAt"`
	ExpiresAt     time.Time        `json:"expiresAt"`
	UpdatedAt     time.Time        `json:"updatedAt"`
}

type queueFile struct {
	Version int         `json:"version"`
	Items   []QueueItem `json:"items"`
}

// SendQueue manages a persistent offline send queue with 7-day expiry,
// priority scheduling, pause/resume/cancel, and exponential retry backoff.
type SendQueue struct {
	mu    sync.Mutex
	path  string
	now   func() time.Time
	items map[string]*QueueItem
}

// OpenSendQueue loads or creates a SendQueue. Empty path stays in memory.
func OpenSendQueue(path string, now func() time.Time) (*SendQueue, error) {
	if now == nil {
		now = time.Now
	}
	q := &SendQueue{
		path:  path,
		now:   now,
		items: make(map[string]*QueueItem),
	}
	if path == "" {
		return q, nil
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return q, nil
	}
	if err != nil {
		return nil, ErrPolicyInvalid
	}
	defer f.Close()
	const maxQueueFileBytes = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(f, maxQueueFileBytes+1))
	if err != nil || len(raw) > maxQueueFileBytes {
		return nil, ErrPolicyInvalid
	}
	var parsed queueFile
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&parsed); err != nil || parsed.Version != 1 {
		return nil, ErrPolicyInvalid
	}
	for _, item := range parsed.Items {
		if item.ID == "" || !validQueueKind(item.Kind) || len(item.SourceRefs) == 0 {
			continue
		}
		cp := item
		// Nothing is sending yet: a crash left this state behind.
		if cp.State == QueueStateSending {
			cp.State = QueueStatePending
		}
		q.items[cp.ID] = &cp
	}
	q.expireLocked(q.now().UTC())
	return q, nil
}

func validQueueKind(kind string) bool {
	switch kind {
	case QueueKindFile, QueueKindFolder, QueueKindText, QueueKindURL, QueueKindContact:
		return true
	default:
		return false
	}
}

func clampPriority(p int) int {
	if p < PriorityLow {
		return PriorityLow
	}
	if p > PriorityHigh {
		return PriorityHigh
	}
	return p
}

func newQueueID() (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "q-" + hex.EncodeToString(raw[:]), nil
}

// Enqueue adds a new offline/multi-recipient send item with a 7-day TTL.
func (q *SendQueue) Enqueue(kind, label string, sourceRefs []string, recipients []QueueRecipient, priority int, keepCopy bool) (QueueItem, error) {
	if !validQueueKind(kind) || len(sourceRefs) == 0 {
		return QueueItem{}, ErrPolicyInvalid
	}
	cleanRefs := make([]string, 0, len(sourceRefs))
	for _, ref := range sourceRefs {
		trimmed := strings.TrimSpace(ref)
		if trimmed == "" || strings.ContainsAny(trimmed, "\x00\r\n") {
			return QueueItem{}, ErrPolicyInvalid
		}
		cleanRefs = append(cleanRefs, trimmed)
	}
	label = strings.TrimSpace(label)
	if label == "" {
		label = kind
	}
	if len(label) > 160 {
		label = label[:160]
	}
	cleanRecipients := make([]QueueRecipient, 0, len(recipients))
	for _, r := range recipients {
		id := strings.TrimSpace(r.DeviceID)
		lbl := strings.TrimSpace(r.Label)
		if id == "" && lbl == "" {
			continue
		}
		cleanRecipients = append(cleanRecipients, QueueRecipient{
			DeviceID: id,
			Label:    lbl,
			State:    QueueStatePending,
		})
	}
	id, err := newQueueID()
	if err != nil {
		return QueueItem{}, err
	}

	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.now().UTC()
	q.expireLocked(now)
	if len(q.items) >= MaxQueueItems {
		for key, item := range q.items {
			if item.State == QueueStateCompleted || item.State == QueueStateCancelled || item.State == QueueStateExpired {
				delete(q.items, key)
			}
		}
	}
	if len(q.items) >= MaxQueueItems {
		return QueueItem{}, ErrResourceLimit
	}
	item := &QueueItem{
		ID:            id,
		Kind:          kind,
		Label:         label,
		SourceRefs:    cleanRefs,
		KeepCopy:      keepCopy,
		Recipients:    cleanRecipients,
		Priority:      clampPriority(priority),
		State:         QueueStatePending,
		NextAttemptAt: now,
		CreatedAt:     now,
		ExpiresAt:     now.Add(QueueTTL),
		UpdatedAt:     now,
	}
	q.items[id] = item
	if err := q.saveLocked(); err != nil {
		delete(q.items, id)
		return QueueItem{}, err
	}
	return cloneQueueItem(*item), nil
}

// List returns all items ordered by priority descending, then creation FIFO.
func (q *SendQueue) List() []QueueItem {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.expireLocked(q.now().UTC())
	out := make([]QueueItem, 0, len(q.items))
	for _, item := range q.items {
		out = append(out, cloneQueueItem(*item))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority > out[j].Priority
		}
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// NextReady returns the highest-priority item eligible to run now. A failed
// item is eligible again after its backoff. An item without recipients waits
// for the user to choose a device.
func (q *SendQueue) NextReady() (QueueItem, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.now().UTC()
	q.expireLocked(now)
	var candidates []*QueueItem
	for _, item := range q.items {
		if (item.State == QueueStatePending || item.State == QueueStateFailed) &&
			len(item.Recipients) > 0 && !item.NextAttemptAt.After(now) {
			candidates = append(candidates, item)
		}
	}
	if len(candidates) == 0 {
		return QueueItem{}, false
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Priority != candidates[j].Priority {
			return candidates[i].Priority > candidates[j].Priority
		}
		return candidates[i].CreatedAt.Before(candidates[j].CreatedAt)
	})
	return cloneQueueItem(*candidates[0]), true
}

// UpdateAction applies pause, resume, cancel, retry_now, or priority changes.
func (q *SendQueue) UpdateAction(id, action string, priority int) (QueueItem, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.now().UTC()
	q.expireLocked(now)
	item := q.items[id]
	if item == nil {
		return QueueItem{}, ErrQueueNotFound
	}
	backup := cloneQueueItem(*item)
	switch action {
	case "pause":
		if item.State == QueueStatePending || item.State == QueueStateSending || item.State == QueueStateFailed {
			item.State = QueueStatePaused
			for i := range item.Recipients {
				if item.Recipients[i].State == QueueStateSending {
					item.Recipients[i].State = QueueStatePending
				}
			}
		}
	case "resume":
		if item.State == QueueStatePaused || item.State == QueueStateFailed {
			item.State = QueueStatePending
			item.NextAttemptAt = now
		}
	case "retry_now":
		if item.State == QueueStatePending || item.State == QueueStateFailed || item.State == QueueStatePaused {
			item.State = QueueStatePending
			item.NextAttemptAt = now
			item.LastError = ""
		}
	case "cancel":
		if item.State != QueueStateCompleted && item.State != QueueStateExpired {
			item.State = QueueStateCancelled
		}
	case "priority":
		item.Priority = clampPriority(priority)
	case "delete":
		delete(q.items, id)
		if err := q.saveLocked(); err != nil {
			q.items[id] = &backup
			return QueueItem{}, err
		}
		return backup, nil
	default:
		return QueueItem{}, ErrPolicyInvalid
	}
	item.UpdatedAt = now
	if err := q.saveLocked(); err != nil {
		q.items[id] = &backup
		return QueueItem{}, err
	}
	return cloneQueueItem(*item), nil
}

// MarkSending claims an item for one attempt. It fails when the user paused,
// cancelled or removed the item in the meantime.
func (q *SendQueue) MarkSending(id string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	item := q.items[id]
	if item == nil || (item.State != QueueStatePending && item.State != QueueStateFailed) {
		return false
	}
	item.State = QueueStateSending
	item.UpdatedAt = q.now().UTC()
	return q.saveLocked() == nil
}

// IsSending reports whether the item still belongs to the attempt that claimed it.
func (q *SendQueue) IsSending(id string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	item := q.items[id]
	return item != nil && item.State == QueueStateSending
}

// ReturnToPending releases an item whose recipients are offline. That is not a
// failed attempt, so the backoff does not grow.
func (q *SendQueue) ReturnToPending(id string, delay time.Duration) {
	q.mu.Lock()
	defer q.mu.Unlock()
	item := q.items[id]
	if item == nil || item.State != QueueStateSending {
		return
	}
	now := q.now().UTC()
	item.State = QueueStatePending
	item.NextAttemptAt = now.Add(delay)
	item.UpdatedAt = now
	_ = q.saveLocked()
}

// WakeRecipient makes items for a device eligible now that it is online.
func (q *SendQueue) WakeRecipient(deviceID string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.now().UTC()
	for _, item := range q.items {
		if item.State != QueueStatePending && item.State != QueueStateFailed {
			continue
		}
		for _, recipient := range item.Recipients {
			if recipient.DeviceID == deviceID && recipient.State != QueueStateCompleted && recipient.State != QueueStateCancelled {
				item.NextAttemptAt = now
			}
		}
	}
}

// RecordAttemptFailed schedules an exponential retry backoff up to 15 minutes.
func (q *SendQueue) RecordAttemptFailed(id, reason string) (QueueItem, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.now().UTC()
	item := q.items[id]
	if item == nil {
		return QueueItem{}, ErrQueueNotFound
	}
	// The user's pause or cancel wins over the attempt that was running.
	if item.State == QueueStatePaused || item.State == QueueStateCancelled {
		return cloneQueueItem(*item), nil
	}
	item.Attempts++
	shift := min(item.Attempts-1, 6)
	delay := min(15*time.Minute, 5*time.Second*time.Duration(1<<shift))
	item.State = QueueStateFailed
	item.LastError = reason
	item.NextAttemptAt = now.Add(delay)
	item.UpdatedAt = now
	if err := q.saveLocked(); err != nil {
		return QueueItem{}, err
	}
	return cloneQueueItem(*item), nil
}

// UpdateRecipient updates one target device's outcome independently. A
// cancelled recipient counts as finished: it is not asked again.
func (q *SendQueue) UpdateRecipient(id, deviceID, state, lastErr string) (QueueItem, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	item := q.items[id]
	if item == nil {
		return QueueItem{}, ErrQueueNotFound
	}
	allDone := len(item.Recipients) > 0
	anyFailed, anyCompleted := false, false
	for i := range item.Recipients {
		// A late error must not send the files again to a device that has them.
		if item.Recipients[i].DeviceID == deviceID && item.Recipients[i].State != QueueStateCompleted {
			item.Recipients[i].State = state
			item.Recipients[i].LastError = lastErr
		}
		switch item.Recipients[i].State {
		case QueueStateCompleted:
			anyCompleted = true
		case QueueStateCancelled:
		case QueueStateFailed:
			anyFailed = true
			allDone = false
		default:
			allDone = false
		}
	}
	if allDone && anyCompleted {
		item.State = QueueStateCompleted
		item.LastError = ""
	} else if allDone {
		item.State = QueueStateCancelled
		item.LastError = lastErr
	} else if anyFailed && item.State == QueueStateSending {
		item.State = QueueStateFailed
	}
	item.UpdatedAt = q.now().UTC()
	if err := q.saveLocked(); err != nil {
		return QueueItem{}, err
	}
	return cloneQueueItem(*item), nil
}

// PruneExpired removes expired, completed, or cancelled items older than retention.
func (q *SendQueue) PruneExpired() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.now().UTC()
	q.expireLocked(now)
	removed := 0
	for id, item := range q.items {
		if item.State == QueueStateExpired || item.State == QueueStateCancelled ||
			(item.State == QueueStateCompleted && now.Sub(item.UpdatedAt) >= queueDoneTTL) {
			delete(q.items, id)
			removed++
		}
	}
	if removed > 0 {
		_ = q.saveLocked()
	}
	return removed
}

func (q *SendQueue) expireLocked(now time.Time) {
	changed := false
	for _, item := range q.items {
		if item.State != QueueStateCompleted && item.State != QueueStateCancelled && item.State != QueueStateExpired && !item.ExpiresAt.After(now) {
			item.State = QueueStateExpired
			item.UpdatedAt = now
			changed = true
		}
	}
	if changed {
		_ = q.saveLocked()
	}
}

func (q *SendQueue) saveLocked() error {
	if q.path == "" {
		return nil
	}
	items := make([]QueueItem, 0, len(q.items))
	for _, item := range q.items {
		items = append(items, cloneQueueItem(*item))
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	data, err := json.MarshalIndent(queueFile{Version: 1, Items: items}, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomicFile(q.path, data, 0o600)
}

func cloneQueueItem(in QueueItem) QueueItem {
	cp := in
	if in.SourceRefs != nil {
		cp.SourceRefs = append([]string(nil), in.SourceRefs...)
	}
	if in.Recipients != nil {
		cp.Recipients = append([]QueueRecipient(nil), in.Recipients...)
	}
	return cp
}
