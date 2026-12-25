// Package retry implements Acidify's bounded exponential retry policy.
package retry

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"
)

type Policy struct {
	MaxAttempts  int
	InitialDelay time.Duration
	MaxDelay     time.Duration
	Multiplier   float64
	JitterRatio  float64
}

func DefaultPolicy() Policy {
	return Policy{MaxAttempts: 3, InitialDelay: 200 * time.Millisecond, MaxDelay: 5 * time.Second, Multiplier: 2, JitterRatio: 0.2}
}

func (p Policy) validate() error {
	switch {
	case p.MaxAttempts < 1:
		return errors.New("retry: maxAttempts must be >= 1")
	case p.InitialDelay < 0:
		return errors.New("retry: initialDelay must be >= 0")
	case p.MaxDelay < p.InitialDelay:
		return errors.New("retry: maxDelay must be >= initialDelay")
	case p.Multiplier < 1:
		return errors.New("retry: multiplier must be >= 1")
	case p.JitterRatio < 0 || p.JitterRatio > 1:
		return errors.New("retry: jitterRatio must be in [0,1]")
	default:
		return nil
	}
}

func ApplyJitter(baseDelay time.Duration, jitterRatio, random float64) time.Duration {
	if baseDelay == 0 || jitterRatio == 0 {
		return baseDelay
	}
	factor := 1 - jitterRatio + random*jitterRatio*2
	if factor <= 0 {
		return 0
	}
	return time.Duration(float64(baseDelay) * factor)
}

func Do[T any](ctx context.Context, policy Policy, shouldRetry func(error) bool, onRetry func(attempt int, cause error, nextDelay time.Duration), block func(attempt int) (T, error)) (T, error) {
	var zero T
	if err := policy.validate(); err != nil {
		return zero, err
	}
	if shouldRetry == nil {
		shouldRetry = func(error) bool { return true }
	}
	if onRetry == nil {
		onRetry = func(int, error, time.Duration) {}
	}
	attempt := 1
	nextDelay := policy.InitialDelay
	for {
		value, err := block(attempt)
		if err == nil {
			return value, nil
		}
		if ctx.Err() != nil {
			return zero, ctx.Err()
		}
		if attempt >= policy.MaxAttempts || !shouldRetry(err) {
			return zero, err
		}
		delay := ApplyJitter(nextDelay, policy.JitterRatio, rand.Float64())
		onRetry(attempt, err, delay)
		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return zero, ctx.Err()
		}
		attempt++
		nextDelay = time.Duration(float64(nextDelay) * policy.Multiplier)
		if nextDelay > policy.MaxDelay {
			nextDelay = policy.MaxDelay
		}
	}
}
