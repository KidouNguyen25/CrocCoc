package transfer

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRetryRelaySetupPreservesAttemptBudget(t *testing.T) {
	delays := []time.Duration{0, 0}
	calls := 0
	err := retryRelaySetup(context.Background(), func() bool { return true }, func() error {
		calls++
		if calls < 3 {
			return ErrRelayUnavailable
		}
		return nil
	}, delays)
	if err != nil || calls != 3 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
	calls = 0
	err = retryRelaySetup(context.Background(), func() bool { return true }, func() error {
		calls++
		return ErrRelayUnavailable
	}, delays)
	if !errors.Is(err, ErrRelayUnavailable) || calls != 3 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}

func TestRetryRelaySetupDoesNotRetryAfterOfferOrCleanupFailure(t *testing.T) {
	for _, tc := range []struct {
		cause   error
		allowed bool
	}{
		{ErrRelayUnavailable, false},
		{ErrWorkerCleanupPending, true},
		{ErrWorkerProtocol, true},
	} {
		calls := 0
		err := retryRelaySetup(context.Background(), func() bool { return tc.allowed }, func() error {
			calls++
			return tc.cause
		}, []time.Duration{0})
		if calls != 1 || !errors.Is(err, tc.cause) {
			t.Fatalf("calls=%d err=%v", calls, err)
		}
	}
}

func TestRetryRelaySetupCancellationStopsRetry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	err := retryRelaySetup(ctx, func() bool { return true }, func() error {
		calls++
		cancel()
		return ErrRelayUnavailable
	}, []time.Duration{time.Hour})
	if calls != 1 || !errors.Is(err, context.Canceled) {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}

func TestRelayRetryJitterBounds(t *testing.T) {
	for i := 0; i < 100; i++ {
		delays := relayRetryDelays()
		if len(delays) != 2 || delays[0] < time.Second || delays[0] > 1250*time.Millisecond || delays[1] < 2*time.Second || delays[1] > 2500*time.Millisecond {
			t.Fatalf("invalid backoff %v", delays)
		}
	}
}
