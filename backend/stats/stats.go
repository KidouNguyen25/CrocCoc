// Package stats records daily transfer totals and peak speed with atomic JSON persistence.
package stats

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const (
	dateLayout   = "2006-01-02"
	keepDays     = 90
	snapshotDays = 14
)

// Event describes a single completed or failed transfer.
type Event struct {
	Sent           bool
	OK             bool
	Bytes          int64
	BytesPerSecond int64
	At             time.Time
}

// Day holds aggregated transfer counters for one local calendar day or a total summary.
type Day struct {
	Date          string `json:"date"`
	SentBytes     int64  `json:"sentBytes"`
	ReceivedBytes int64  `json:"receivedBytes"`
	SentCount     int    `json:"sentCount"`
	ReceivedCount int    `json:"receivedCount"`
	FailedCount   int    `json:"failedCount"`
}

// Snapshot is a point-in-time view of recent daily activity and overall totals.
type Snapshot struct {
	Days            []Day `json:"days"`
	Today           Day   `json:"today"`
	Total           Day   `json:"total"`
	BestBytesPerSec int64 `json:"bestBytesPerSec"`
}

type persistedState struct {
	Days            []Day `json:"days"`
	BestBytesPerSec int64 `json:"bestBytesPerSec"`
}

// Store holds transfer statistics in memory and optionally persists them to a JSON file.
type Store struct {
	mu              sync.RWMutex
	path            string
	days            map[string]Day
	bestBytesPerSec int64
}

// Open loads statistics from path, starting empty if the file is missing or corrupt.
// An empty path creates an in-memory store.
func Open(path string) *Store {
	s := &Store{
		path: path,
		days: make(map[string]Day),
	}
	if path == "" {
		return s
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return s
	}

	var ps persistedState
	if err := json.Unmarshal(data, &ps); err != nil {
		return s
	}
	for _, d := range ps.Days {
		if _, err := time.ParseInLocation(dateLayout, d.Date, time.Local); err != nil {
			continue
		}
		s.days[d.Date] = d
	}
	if ps.BestBytesPerSec > 0 {
		s.bestBytesPerSec = ps.BestBytesPerSec
	}
	return s
}

// Record adds e to its local calendar day, drops days older than 90 days, and persists the store.
func (s *Store) Record(e Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	at := e.At
	if at.IsZero() {
		at = time.Now()
	}
	at = at.In(time.Local)
	dateStr := at.Format(dateLayout)

	d := s.days[dateStr]
	d.Date = dateStr
	if !e.OK {
		d.FailedCount++
	} else {
		if e.Sent {
			d.SentCount++
			if e.Bytes > 0 {
				d.SentBytes += e.Bytes
			}
		} else {
			d.ReceivedCount++
			if e.Bytes > 0 {
				d.ReceivedBytes += e.Bytes
			}
		}
		if e.BytesPerSecond > s.bestBytesPerSec {
			s.bestBytesPerSec = e.BytesPerSecond
		}
	}
	s.days[dateStr] = d

	s.pruneLocked(localMidnight(at))
	return s.saveLocked()
}

// Reset clears all stored days and peak speed and persists the empty state.
func (s *Store) Reset() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.days = make(map[string]Day)
	s.bestBytesPerSec = 0
	return s.saveLocked()
}

// Snapshot returns the last 14 local days ending with now, today's totals, and the 90-day sum.
func (s *Store) Snapshot(now time.Time) Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if now.IsZero() {
		now = time.Now()
	}
	today := localMidnight(now.In(time.Local))

	days := make([]Day, snapshotDays)
	for i := 0; i < snapshotDays; i++ {
		dateStr := today.AddDate(0, 0, i-(snapshotDays-1)).Format(dateLayout)
		if d, ok := s.days[dateStr]; ok {
			days[i] = d
		} else {
			days[i] = Day{Date: dateStr}
		}
	}

	var total Day
	for _, d := range s.days {
		total.SentBytes += d.SentBytes
		total.ReceivedBytes += d.ReceivedBytes
		total.SentCount += d.SentCount
		total.ReceivedCount += d.ReceivedCount
		total.FailedCount += d.FailedCount
	}

	return Snapshot{
		Days:            days,
		Today:           days[snapshotDays-1],
		Total:           total,
		BestBytesPerSec: s.bestBytesPerSec,
	}
}

func (s *Store) pruneLocked(refDay time.Time) {
	// Anchor retention to the newest day seen so out-of-order past events do not erase newer days.
	newest := refDay
	for dateStr := range s.days {
		if t, err := time.ParseInLocation(dateLayout, dateStr, time.Local); err == nil && t.After(newest) {
			newest = t
		}
	}
	cutoff := newest.AddDate(0, 0, -(keepDays - 1))
	for dateStr := range s.days {
		t, err := time.ParseInLocation(dateLayout, dateStr, time.Local)
		if err != nil || t.Before(cutoff) {
			delete(s.days, dateStr)
		}
	}
}

func (s *Store) saveLocked() error {
	if s.path == "" {
		return nil
	}

	days := make([]Day, 0, len(s.days))
	for _, d := range s.days {
		days = append(days, d)
	}
	sort.Slice(days, func(i, j int) bool {
		return days[i].Date < days[j].Date
	})

	data, err := json.Marshal(persistedState{
		Days:            days,
		BestBytesPerSec: s.bestBytesPerSec,
	})
	if err != nil {
		return err
	}

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".stats-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		return err
	}
	committed = true
	return nil
}

func localMidnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}
