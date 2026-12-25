package retry

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDoAttemptsAndBackoff(t *testing.T) {
	policy := Policy{MaxAttempts: 3, InitialDelay: 0, MaxDelay: 0, Multiplier: 2, JitterRatio: 0}
	attempts := 0
	var retries []int
	value, err := Do(context.Background(), policy, nil, func(attempt int, _ error, _ time.Duration) {
		retries = append(retries, attempt)
	}, func(attempt int) (string, error) {
		attempts++
		if attempt < 3 {
			return "", errors.New("temporary")
		}
		return "ok", nil
	})
	if err != nil || value != "ok" || attempts != 3 || len(retries) != 2 || retries[0] != 1 || retries[1] != 2 {
		t.Fatalf("value=%q attempts=%d retries=%v err=%v", value, attempts, retries, err)
	}
}

func TestDoStopsForPredicateAndCancellation(t *testing.T) {
	permanent := errors.New("permanent")
	calls := 0
	_, err := Do(context.Background(), DefaultPolicy(), func(error) bool { return false }, nil, func(int) (struct{}, error) {
		calls++
		return struct{}{}, permanent
	})
	if !errors.Is(err, permanent) || calls != 1 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Do(ctx, DefaultPolicy(), nil, nil, func(int) (struct{}, error) {
		return struct{}{}, errors.New("should not retry")
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation = %v", err)
	}
}

func TestApplyJitterAndValidation(t *testing.T) {
	if got := ApplyJitter(time.Second, 0.2, 0); got != 800*time.Millisecond {
		t.Fatalf("minimum jitter = %v", got)
	}
	if got := ApplyJitter(time.Second, 0.2, 1); got != 1200*time.Millisecond {
		t.Fatalf("maximum jitter = %v", got)
	}
	if got := ApplyJitter(0, 1, 1); got != 0 {
		t.Fatalf("zero jitter = %v", got)
	}
	invalid := DefaultPolicy()
	invalid.MaxAttempts = 0
	if _, err := Do(context.Background(), invalid, nil, nil, func(int) (struct{}, error) { return struct{}{}, nil }); err == nil {
		t.Fatal("accepted invalid policy")
	}
}
