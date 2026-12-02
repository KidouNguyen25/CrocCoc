package transfer

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"
)

// Retry relay setup using the existing connection code and session. Never
// retry once an offer has been presented or payload activity has occurred.
func retryRelaySetup(ctx context.Context, canRetry func() bool, attempt func() error, delays []time.Duration) error {
	for i := 0; ; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := attempt()
		if !errors.Is(err, ErrRelayUnavailable) || i >= len(delays) || !canRetry() {
			return err
		}
		timer := time.NewTimer(delays[i])
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		if !canRetry() {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
	}
}

func relayRetryDelays() []time.Duration {
	return []time.Duration{jitterRelayDelay(time.Second), jitterRelayDelay(2 * time.Second)}
}

// jitterRelayDelay adds up to 25% jitter to prevent synchronized relay retries.
func jitterRelayDelay(base time.Duration) time.Duration {
	if base <= 0 {
		return base
	}
	return base + time.Duration(rand.Int64N(int64(base/4)+1))
}
