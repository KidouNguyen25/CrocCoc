package transfer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	CollisionRename = "rename"
	CollisionReject = "reject"

	PowerMaximum      = "maximum"
	PowerBalanced     = "balanced"
	PowerBatterySaver = "battery_saver"

	RouteAuto    = "auto"
	RouteP2POnly = "p2p_only"

	OrganizeNone   = "none"
	OrganizeDate   = "date"
	OrganizeDevice = "device"

	FinishNone     = "none"
	FinishSleep    = "sleep"
	FinishShutdown = "shutdown"

	MaxConfiguredConcurrency = 8
	MaxHistoryRetentionDays  = 365
	MaxHistoryRetentionItems = 500
	DefaultRetentionDays     = 30
	DefaultRetentionItems    = 100
)

var (
	ErrPolicyInvalid  = errors.New("INVALID_INPUT: cấu hình chính sách truyền nhận không hợp lệ")
	ErrFileCollision  = errors.New("DESTINATION_EXISTS: tệp đích đã tồn tại theo chính sách từ chối ghi đè")
	ErrQueueNotFound  = errors.New("QUEUE_NOT_FOUND: không tìm thấy mục trong hàng đợi")
	ErrDangerousPath  = errors.New("UNSAFE_PATH: đường dẫn không an toàn")
	ErrMobileDisabled = errors.New("MOBILE_DATA_DISABLED: đang chặn truyền trên dữ liệu di động")
)

// NotificationPrefs controls notification delivery per event type.
type NotificationPrefs struct {
	Enabled   bool `json:"enabled"`
	Incoming  bool `json:"incoming"`
	Completed bool `json:"completed"`
	Failed    bool `json:"failed"`
	Cancelled bool `json:"cancelled"`
}

// QuietHours is a daily local-time window without sounds or automatic receives.
type QuietHours struct {
	Enabled bool   `json:"enabled"`
	From    string `json:"from"`
	To      string `json:"to"`
}

// RuntimePolicy defines cross-platform transfer, storage, power, and privacy settings.
type RuntimePolicy struct {
	Version              int               `json:"version"`
	DefaultReceiveDir    string            `json:"defaultReceiveDir"`
	CollisionPolicy      string            `json:"collisionPolicy"`
	PowerMode            string            `json:"powerMode"`
	RouteMode            string            `json:"routeMode"`
	MaxConcurrency       int               `json:"maxConcurrency"`
	UploadLimitKBps      int               `json:"uploadLimitKBps"`
	DownloadLimitKBps    int               `json:"downloadLimitKBps"`
	AllowMobileData      bool              `json:"allowMobileData"`
	AutoDiscovery        bool              `json:"autoDiscovery"`
	HistoryRetentionDays int               `json:"historyRetentionDays"`
	HistoryMaxItems      int               `json:"historyMaxItems"`
	CrashReportingOptIn  bool              `json:"crashReportingOptIn"`
	Notifications        NotificationPrefs `json:"notifications"`
	QuietHours           QuietHours        `json:"quietHours"`
	OrganizeMode         string            `json:"organizeMode"`
	KeepAwake            bool              `json:"keepAwake"`
	FinishAction         string            `json:"finishAction"`
	SmartZip             bool              `json:"smartZip"`
	WatchDir             string            `json:"watchDir"`
	WatchPeerID          string            `json:"watchPeerID"`
	LanDirect            bool              `json:"lanDirect"`
}

// DefaultRuntimePolicy returns the safe cross-platform baseline defaults.
func DefaultRuntimePolicy() RuntimePolicy {
	return RuntimePolicy{
		Version:              1,
		CollisionPolicy:      CollisionRename,
		PowerMode:            PowerBalanced,
		RouteMode:            RouteAuto,
		MaxConcurrency:       DefaultMaxConcurrentTransfers,
		UploadLimitKBps:      0,
		DownloadLimitKBps:    0,
		AllowMobileData:      false,
		AutoDiscovery:        true,
		HistoryRetentionDays: DefaultRetentionDays,
		HistoryMaxItems:      DefaultRetentionItems,
		CrashReportingOptIn:  false,
		Notifications: NotificationPrefs{
			Enabled:   true,
			Incoming:  true,
			Completed: true,
			Failed:    true,
			Cancelled: true,
		},
		QuietHours:   QuietHours{From: "22:00", To: "07:00"},
		OrganizeMode: OrganizeNone,
		KeepAwake:    true,
		FinishAction: FinishNone,
		LanDirect:    true,
	}
}

// ValidateRuntimePolicy checks bounds and normalizes string enums.
func ValidateRuntimePolicy(p RuntimePolicy) (RuntimePolicy, error) {
	if p.Version == 0 {
		p.Version = 1
	}
	if p.Version != 1 {
		return RuntimePolicy{}, ErrPolicyInvalid
	}
	for _, dir := range []*string{&p.DefaultReceiveDir, &p.WatchDir} {
		*dir = strings.TrimSpace(*dir)
		if *dir == "" {
			continue
		}
		if !filepath.IsAbs(*dir) || strings.ContainsAny(*dir, "\x00\r\n") {
			return RuntimePolicy{}, ErrPolicyInvalid
		}
		*dir = filepath.Clean(*dir)
	}
	if p.WatchPeerID != "" && !validResumeHex(p.WatchPeerID, 8) {
		return RuntimePolicy{}, ErrPolicyInvalid
	}
	if p.OrganizeMode != OrganizeNone && p.OrganizeMode != OrganizeDate && p.OrganizeMode != OrganizeDevice {
		return RuntimePolicy{}, ErrPolicyInvalid
	}
	if p.FinishAction != FinishNone && p.FinishAction != FinishSleep && p.FinishAction != FinishShutdown {
		return RuntimePolicy{}, ErrPolicyInvalid
	}
	if _, ok := clockMinutes(p.QuietHours.From); !ok {
		return RuntimePolicy{}, ErrPolicyInvalid
	}
	if _, ok := clockMinutes(p.QuietHours.To); !ok {
		return RuntimePolicy{}, ErrPolicyInvalid
	}
	if p.CollisionPolicy != CollisionRename && p.CollisionPolicy != CollisionReject {
		return RuntimePolicy{}, ErrPolicyInvalid
	}
	if p.PowerMode != PowerMaximum && p.PowerMode != PowerBalanced && p.PowerMode != PowerBatterySaver {
		return RuntimePolicy{}, ErrPolicyInvalid
	}
	if p.RouteMode == "" {
		p.RouteMode = RouteAuto
	}
	if p.RouteMode != RouteAuto && p.RouteMode != RouteP2POnly {
		return RuntimePolicy{}, ErrPolicyInvalid
	}
	if p.MaxConcurrency < 1 || p.MaxConcurrency > MaxConfiguredConcurrency {
		return RuntimePolicy{}, ErrPolicyInvalid
	}
	if p.UploadLimitKBps < 0 || p.DownloadLimitKBps < 0 || p.UploadLimitKBps > 10_000_000 || p.DownloadLimitKBps > 10_000_000 {
		return RuntimePolicy{}, ErrPolicyInvalid
	}
	if p.HistoryRetentionDays < 1 || p.HistoryRetentionDays > MaxHistoryRetentionDays {
		return RuntimePolicy{}, ErrPolicyInvalid
	}
	if p.HistoryMaxItems < 1 || p.HistoryMaxItems > MaxHistoryRetentionItems {
		return RuntimePolicy{}, ErrPolicyInvalid
	}
	return p, nil
}

func clockMinutes(value string) (int, bool) {
	t, err := time.Parse("15:04", value)
	return t.Hour()*60 + t.Minute(), err == nil
}

// InQuietHours reports whether now falls in the quiet window. The window may
// cross midnight; equal ends mean the whole day.
func (p RuntimePolicy) InQuietHours(now time.Time) bool {
	from, fromOK := clockMinutes(p.QuietHours.From)
	to, toOK := clockMinutes(p.QuietHours.To)
	if !p.QuietHours.Enabled || !fromOK || !toOK {
		return false
	}
	minute := now.Hour()*60 + now.Minute()
	if from < to {
		return minute >= from && minute < to
	}
	return minute >= from || minute < to
}

// EffectiveConcurrency applies power-mode caps on top of MaxConcurrency.
func (p RuntimePolicy) EffectiveConcurrency(thermalThrottled bool) int {
	limit := p.MaxConcurrency
	if limit < 1 {
		limit = 1
	}
	switch p.PowerMode {
	case PowerBatterySaver:
		if limit > 1 {
			limit = 1
		}
	case PowerBalanced:
		if limit > 4 {
			limit = 4
		}
	}
	if thermalThrottled && limit > 1 {
		limit = max(1, limit/2)
	}
	return limit
}

// CheckNetworkAllowed enforces Wi-Fi-only default unless mobile data is opted in.
func (p RuntimePolicy) CheckNetworkAllowed(isMeteredCellular bool) error {
	if isMeteredCellular && !p.AllowMobileData {
		return ErrMobileDisabled
	}
	return nil
}

// AllowsNotification reports whether a given event kind should notify the user.
func (p NotificationPrefs) Allows(kind string) bool {
	if !p.Enabled {
		return false
	}
	switch kind {
	case "incoming":
		return p.Incoming
	case "completed":
		return p.Completed
	case "failed":
		return p.Failed
	case "cancelled":
		return p.Cancelled
	default:
		return false
	}
}

// RuntimePolicyStore persists non-secret runtime settings atomically.
type RuntimePolicyStore struct {
	mu     sync.Mutex
	path   string
	policy RuntimePolicy
}

// OpenRuntimePolicyStore loads or initializes transfer runtime policy.
func OpenRuntimePolicyStore(path string) (*RuntimePolicyStore, error) {
	store := &RuntimePolicyStore{
		path:   path,
		policy: DefaultRuntimePolicy(),
	}
	if path == "" {
		return store, nil
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil || len(raw) > 64<<10 {
		return nil, ErrPolicyInvalid
	}
	// Settings added after the file was written keep their defaults.
	parsed := DefaultRuntimePolicy()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&parsed); err != nil {
		return nil, ErrPolicyInvalid
	}
	valid, err := ValidateRuntimePolicy(parsed)
	if err != nil {
		return nil, err
	}
	store.policy = valid
	return store, nil
}

// Get returns a copy of the active policy.
func (s *RuntimePolicyStore) Get() RuntimePolicy {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.policy
}

// Set validates and atomically persists a new runtime policy.
func (s *RuntimePolicyStore) Set(next RuntimePolicy) (RuntimePolicy, error) {
	valid, err := ValidateRuntimePolicy(next)
	if err != nil {
		return RuntimePolicy{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path != "" {
		data, err := json.MarshalIndent(valid, "", "  ")
		if err != nil {
			return RuntimePolicy{}, err
		}
		if err := writeAtomicFile(s.path, data, 0o600); err != nil {
			return RuntimePolicy{}, err
		}
	}
	s.policy = valid
	return valid, nil
}

// TokenBucket throttles streaming transfers when upload/download limits are set.
type TokenBucket struct {
	mu         sync.Mutex
	bytesPerS  float64
	burst      float64
	tokens     float64
	lastRefill time.Time
}

// NewTokenBucket creates a rate limiter. kbps <= 0 disables throttling.
func NewTokenBucket(kbps int) *TokenBucket {
	if kbps <= 0 {
		return nil
	}
	rate := float64(kbps) * 1024
	burst := max(rate, 64*1024)
	return &TokenBucket{
		bytesPerS:  rate,
		burst:      burst,
		tokens:     burst,
		lastRefill: time.Now(),
	}
}

// Wait blocks until n bytes are permitted or ctx is cancelled.
func (b *TokenBucket) Wait(ctx context.Context, n int) error {
	if b == nil || n <= 0 {
		return nil
	}
	remaining := float64(n)
	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		b.mu.Lock()
		now := time.Now()
		elapsed := now.Sub(b.lastRefill).Seconds()
		if elapsed > 0 {
			b.tokens = min(b.burst, b.tokens+elapsed*b.bytesPerS)
			b.lastRefill = now
		}
		take := min(remaining, b.burst)
		if b.tokens >= take {
			b.tokens -= take
			remaining -= take
			b.mu.Unlock()
			continue
		}
		deficit := take - b.tokens
		wait := time.Duration(deficit / b.bytesPerS * float64(time.Second))
		if wait < time.Millisecond {
			wait = time.Millisecond
		}
		b.mu.Unlock()

		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return nil
}

func writeAtomicFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".croccoc-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}
