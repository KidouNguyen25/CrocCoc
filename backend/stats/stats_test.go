package stats

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func TestOpenMissingCorruptAndMemory(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.Local)

	corruptPath := filepath.Join(dir, "corrupt.json")
	if err := os.WriteFile(corruptPath, []byte("{not-valid-json"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	tests := []struct {
		name string
		path string
	}{
		{name: "empty path memory only", path: ""},
		{name: "missing file", path: filepath.Join(dir, "missing.json")},
		{name: "corrupt file", path: corruptPath},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := Open(tc.path)
			snap := s.Snapshot(now)
			if len(snap.Days) != 14 {
				t.Fatalf("len(Days) = %d, want 14", len(snap.Days))
			}
			if snap.Total != (Day{}) || snap.BestBytesPerSec != 0 {
				t.Fatalf("expected empty snapshot, got %+v", snap)
			}
			if err := s.Record(Event{Sent: true, OK: true, Bytes: 42, BytesPerSecond: 100, At: now}); err != nil {
				t.Fatalf("Record: %v", err)
			}
			if tc.path != "" {
				info, err := os.Stat(tc.path)
				if err != nil {
					t.Fatalf("Stat(%q): %v", tc.path, err)
				}
				if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
					t.Fatalf("mode = %v, want 0600", info.Mode().Perm())
				}
			}
		})
	}
}

func TestRecordSnapshotAndJSONTags(t *testing.T) {
	now := time.Date(2026, 6, 15, 14, 0, 0, 0, time.Local)
	yesterday := now.AddDate(0, 0, -1)

	tests := []struct {
		name       string
		events     []Event
		wantToday  Day
		wantTotal  Day
		wantBest   int64
		wantOldest string
	}{
		{
			name: "sent received failed and best speed",
			events: []Event{
				{Sent: true, OK: true, Bytes: 1000, BytesPerSecond: 500, At: yesterday},
				{Sent: true, OK: true, Bytes: 2000, BytesPerSecond: 1200, At: now},
				{Sent: false, OK: true, Bytes: 300, BytesPerSecond: 800, At: now},
				{Sent: true, OK: false, Bytes: 99999, BytesPerSecond: 99999, At: now},
				{Sent: false, OK: false, Bytes: 88888, BytesPerSecond: 88888, At: now},
			},
			wantToday: Day{
				Date:          "2026-06-15",
				SentBytes:     2000,
				ReceivedBytes: 300,
				SentCount:     1,
				ReceivedCount: 1,
				FailedCount:   2,
			},
			wantTotal: Day{
				Date:          "",
				SentBytes:     3000,
				ReceivedBytes: 300,
				SentCount:     2,
				ReceivedCount: 1,
				FailedCount:   2,
			},
			wantBest:   1200,
			wantOldest: "2026-06-02",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "stats.json")
			s := Open(path)
			for _, ev := range tc.events {
				if err := s.Record(ev); err != nil {
					t.Fatalf("Record: %v", err)
				}
			}

			reopened := Open(path)
			snap := reopened.Snapshot(now)
			if len(snap.Days) != 14 {
				t.Fatalf("len(Days) = %d, want 14", len(snap.Days))
			}
			if snap.Days[0].Date != tc.wantOldest {
				t.Fatalf("oldest day = %q, want %q", snap.Days[0].Date, tc.wantOldest)
			}
			if snap.Days[13] != snap.Today {
				t.Fatalf("Days[13] = %+v != Today %+v", snap.Days[13], snap.Today)
			}
			if snap.Today != tc.wantToday {
				t.Fatalf("Today = %+v, want %+v", snap.Today, tc.wantToday)
			}
			if snap.Total != tc.wantTotal {
				t.Fatalf("Total = %+v, want %+v", snap.Total, tc.wantTotal)
			}
			if snap.BestBytesPerSec != tc.wantBest {
				t.Fatalf("BestBytesPerSec = %d, want %d", snap.BestBytesPerSec, tc.wantBest)
			}

			raw, err := json.Marshal(snap)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			var decoded map[string]any
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatalf("Unmarshal: %v", err)
			}
			for _, key := range []string{"days", "today", "total", "bestBytesPerSec"} {
				if _, ok := decoded[key]; !ok {
					t.Errorf("missing JSON key %q", key)
				}
			}
			todayObj, ok := decoded["today"].(map[string]any)
			if !ok {
				t.Fatalf("today is not JSON object")
			}
			for _, key := range []string{"date", "sentBytes", "receivedBytes", "sentCount", "receivedCount", "failedCount"} {
				if _, ok := todayObj[key]; !ok {
					t.Errorf("missing Day JSON key %q", key)
				}
			}
		})
	}
}

func TestRetention90DaysAndReset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stats.json")
	s := Open(path)

	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local)
	for i := 0; i < 100; i++ {
		if err := s.Record(Event{
			Sent:           true,
			OK:             true,
			Bytes:          100,
			BytesPerSecond: int64(i + 1),
			At:             start.AddDate(0, 0, i),
		}); err != nil {
			t.Fatalf("Record day %d: %v", i, err)
		}
	}

	latest := start.AddDate(0, 0, 99)
	snap := s.Snapshot(latest)
	if snap.Total.SentCount != 90 || snap.Total.SentBytes != 9000 {
		t.Fatalf("Total = %+v, want 90 days (9000 bytes)", snap.Total)
	}
	if snap.Total.Date != "" {
		t.Fatalf("Total.Date = %q, want empty", snap.Total.Date)
	}

	if err := s.Reset(); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	afterReset := Open(path).Snapshot(latest)
	if afterReset.Total != (Day{}) || afterReset.BestBytesPerSec != 0 || afterReset.Today.SentCount != 0 {
		t.Fatalf("expected zeroed state after Reset, got %+v", afterReset)
	}
}

func TestConcurrentRecordAndSnapshot(t *testing.T) {
	s := Open(filepath.Join(t.TempDir(), "concurrent.json"))
	now := time.Now()
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				_ = s.Record(Event{
					Sent:           id%2 == 0,
					OK:             true,
					Bytes:          50,
					BytesPerSecond: 1000,
					At:             now,
				})
				_ = s.Snapshot(now)
			}
		}(g)
	}
	wg.Wait()

	snap := s.Snapshot(now)
	if snap.Total.SentCount+snap.Total.ReceivedCount != 40 {
		t.Fatalf("total count = %d, want 40", snap.Total.SentCount+snap.Total.ReceivedCount)
	}
}
