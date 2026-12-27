// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package retry_test

import (
	"context"
	"errors"
	"math"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/golusoris/golusoris/core/clock"
	"github.com/golusoris/golusoris/core/retry"
)

var errFlaky = errors.New("flaky")

func exactPolicy(attempts int) retry.Policy {
	return retry.Policy{Initial: 100 * time.Millisecond, Max: 250 * time.Millisecond, Multiplier: 2, MaxAttempts: attempts}
}

// runAsync starts Do on a fake clock and returns its result channel.
func runAsync(ctx context.Context, fn func(context.Context) error, p retry.Policy, fc clock.Clock) <-chan error {
	done := make(chan error, 1)
	go func() { done <- retry.Do(ctx, fn, p, fc) }()
	return done
}

// advanceExactly proves the wait is d: one nanosecond short keeps the
// timer pending, the remainder fires it.
func advanceExactly(ctx context.Context, t *testing.T, fc interface {
	BlockUntilContext(context.Context, int) error
	Advance(time.Duration)
}, calls *atomic.Int32, before int32, d time.Duration,
) {
	t.Helper()
	if err := fc.BlockUntilContext(ctx, 1); err != nil {
		t.Fatalf("waiting for backoff timer: %v", err)
	}
	fc.Advance(d - time.Nanosecond)
	if got := calls.Load(); got != before {
		t.Fatalf("attempt %d ran before the %v backoff elapsed", got, d)
	}
	fc.Advance(time.Nanosecond)
}

func TestDoBacksOffExponentiallyAndCaps(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	fc := clock.NewFake()
	var calls atomic.Int32
	done := runAsync(ctx, func(context.Context) error {
		if calls.Add(1) < 4 {
			return errFlaky
		}
		return nil
	}, exactPolicy(4), fc)

	for i, d := range []time.Duration{100 * time.Millisecond, 200 * time.Millisecond, 250 * time.Millisecond} {
		advanceExactly(ctx, t, fc, &calls, int32(i+1), d)
	}
	if err := <-done; err != nil {
		t.Fatalf("Do = %v, want success on attempt 4", err)
	}
	if calls.Load() != 4 {
		t.Fatalf("calls = %d, want 4", calls.Load())
	}
}

func TestDoExhaustsAttempts(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	fc := clock.NewFake()
	var calls atomic.Int32
	done := runAsync(ctx, func(context.Context) error { calls.Add(1); return errFlaky }, exactPolicy(2), fc)
	advanceExactly(ctx, t, fc, &calls, 1, 100*time.Millisecond)
	err := <-done
	if !errors.Is(err, retry.ErrExhausted) || !errors.Is(err, errFlaky) || calls.Load() != 2 {
		t.Fatalf("Do = %v after %d calls, want ErrExhausted wrapping flaky after 2", err, calls.Load())
	}
}

func TestDoSingleAttemptNeverWaits(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := retry.Do(ctx, func(context.Context) error { return errFlaky }, exactPolicy(1), clock.NewFake())
	if !errors.Is(err, retry.ErrExhausted) {
		t.Fatalf("Do = %v, want ErrExhausted without any wait", err)
	}
}

func TestDoStopsOnPermanentError(t *testing.T) {
	t.Parallel()
	errFatal := errors.New("fatal")
	p := exactPolicy(5)
	p.Retryable = func(err error) bool { return !errors.Is(err, errFatal) }
	// A bounded ctx turns a wrongly scheduled retry into a failure, not a hang.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var calls int
	err := retry.Do(ctx, func(context.Context) error { calls++; return errFatal }, p, clock.NewFake())
	if !errors.Is(err, retry.ErrPermanent) || !errors.Is(err, errFatal) || calls != 1 {
		t.Fatalf("Do = %v after %d calls, want ErrPermanent after 1", err, calls)
	}
}

func TestDoHonorsContextDuringWait(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	fc := clock.NewFake()
	done := runAsync(ctx, func(context.Context) error { return errFlaky }, exactPolicy(3), fc)
	waitCtx, waitCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer waitCancel()
	if err := fc.BlockUntilContext(waitCtx, 1); err != nil {
		t.Fatal(err)
	}
	cancel()
	err := <-done
	if !errors.Is(err, context.Canceled) || !errors.Is(err, errFlaky) {
		t.Fatalf("Do = %v, want context.Canceled with the last error", err)
	}
}

func TestDoDoneContextSkipsOperation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	err := retry.Do(ctx, func(context.Context) error { called = true; return nil }, retry.DefaultPolicy(), clock.NewFake())
	if !errors.Is(err, context.Canceled) || called {
		t.Fatalf("Do = %v, called = %v; want context.Canceled before any call", err, called)
	}
}

func TestDoJitterStaysWithinBounds(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	fc := clock.NewFake()
	p := exactPolicy(2)
	p.Jitter = 1
	var calls atomic.Int32
	done := runAsync(ctx, func(context.Context) error {
		if calls.Add(1) == 1 {
			return errFlaky
		}
		return nil
	}, p, fc)
	if err := fc.BlockUntilContext(ctx, 1); err != nil {
		t.Fatal(err)
	}
	fc.Advance(p.Initial) // full jitter draws from [0, Initial]
	if err := <-done; err != nil || calls.Load() != 2 {
		t.Fatalf("Do = %v after %d calls; jittered delay exceeded Initial", err, calls.Load())
	}
}

func TestPolicyValidate(t *testing.T) {
	t.Parallel()
	if err := retry.DefaultPolicy().Validate(); err != nil {
		t.Fatalf("DefaultPolicy invalid: %v", err)
	}
	boundary := retry.Policy{Initial: time.Nanosecond, Max: time.Nanosecond, Multiplier: 1, Jitter: 1, MaxAttempts: 1}
	if err := boundary.Validate(); err != nil {
		t.Fatalf("boundary policy rejected: %v", err)
	}
	mutate := map[string]func(*retry.Policy){
		"zero attempts":    func(p *retry.Policy) { p.MaxAttempts = 0 },
		"zero initial":     func(p *retry.Policy) { p.Initial = 0 },
		"max below init":   func(p *retry.Policy) { p.Max = p.Initial - 1 },
		"multiplier < 1":   func(p *retry.Policy) { p.Multiplier = 0.99 },
		"multiplier NaN":   func(p *retry.Policy) { p.Multiplier = math.NaN() },
		"negative jitter":  func(p *retry.Policy) { p.Jitter = -0.01 },
		"jitter above one": func(p *retry.Policy) { p.Jitter = 1.01 },
	}
	for name, change := range mutate {
		p := retry.DefaultPolicy()
		change(&p)
		called := false
		err := retry.Do(t.Context(), func(context.Context) error { called = true; return nil }, p, clock.NewFake())
		if !errors.Is(err, retry.ErrInvalidPolicy) || called {
			t.Errorf("%s: Do = %v, called = %v", name, err, called)
		}
	}
	if err := retry.Do(t.Context(), nil, retry.DefaultPolicy(), clock.NewFake()); !errors.Is(err, retry.ErrInvalidPolicy) {
		t.Errorf("nil operation: %v", err)
	}
	if err := retry.Do(t.Context(), func(context.Context) error { return nil }, retry.DefaultPolicy(), nil); !errors.Is(err, retry.ErrInvalidPolicy) {
		t.Errorf("nil clock: %v", err)
	}
}

// timerRecorder keeps the wait of every timer Do starts; read it after Do returns.
type timerRecorder struct {
	clock.Clock
	waits []time.Duration
}

func (c *timerRecorder) NewTimer(d time.Duration) clockwork.Timer {
	c.waits = append(c.waits, d)
	return c.Clock.NewTimer(d)
}

// TestDoDelayReplacesBackoff pins the exact waits and the failure count passed to Delay.
func TestDoDelayReplacesBackoff(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	fc := clock.NewFake()
	waits := []time.Duration{3 * time.Second, time.Millisecond, time.Minute}
	failed := make(chan int, len(waits))
	p := retry.Policy{MaxAttempts: 4, Delay: func(n int) time.Duration {
		failed <- n
		return waits[n-1]
	}}
	var calls atomic.Int32
	done := runAsync(ctx, func(context.Context) error { calls.Add(1); return errFlaky }, p, fc)
	for i, d := range waits {
		advanceExactly(ctx, t, fc, &calls, int32(i+1), d)
	}
	if err := <-done; !errors.Is(err, retry.ErrExhausted) || calls.Load() != 4 {
		t.Fatalf("Do = %v after %d calls, want ErrExhausted after 4", err, calls.Load())
	}
	for want := 1; want <= len(waits); want++ {
		if got := <-failed; got != want {
			t.Fatalf("Delay got failed = %d, want %d", got, want)
		}
	}
}

// TestDoNonPositiveDelayNeverWaits retries at once, without a timer, for a zero or negative Delay.
func TestDoNonPositiveDelayNeverWaits(t *testing.T) {
	t.Parallel()
	for _, d := range []time.Duration{0, -1} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		clk := &timerRecorder{Clock: clock.NewFake()}
		var reported []time.Duration
		p := retry.Policy{
			MaxAttempts: 3,
			Delay:       func(int) time.Duration { return d },
			OnRetry:     func(_ int, _ error, w time.Duration) { reported = append(reported, w) },
		}
		var calls int
		err := retry.Do(ctx, func(context.Context) error { calls++; return errFlaky }, p, clk)
		if !errors.Is(err, retry.ErrExhausted) || calls != 3 || len(clk.waits) != 0 {
			t.Errorf("delay %v: Do = %v, calls = %d, timers = %v", d, err, calls, clk.waits)
		}
		if !slices.Equal(reported, []time.Duration{0, 0}) {
			t.Errorf("delay %v: OnRetry waits = %v, want two zero waits", d, reported)
		}
	}
}

// TestDoDoneContextStopsWithoutWait ends on a done context even when no wait checks it.
func TestDoDoneContextStopsWithoutWait(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := retry.Policy{MaxAttempts: 3, Delay: func(int) time.Duration { return 0 }}
	var calls int
	err := retry.Do(ctx, func(context.Context) error { calls++; cancel(); return errFlaky }, p, clock.NewFake())
	if !errors.Is(err, context.Canceled) || !errors.Is(err, errFlaky) || calls != 1 {
		t.Fatalf("Do = %v after %d calls, want context.Canceled after 1", err, calls)
	}
}

// TestDoOnRetryReportsEachRetry calls OnRetry only for failures that lead to another attempt.
func TestDoOnRetryReportsEachRetry(t *testing.T) {
	t.Parallel()
	errFatal := errors.New("fatal")
	for name, tt := range map[string]struct {
		result error
		want   []int
	}{
		"exhausted": {errFlaky, []int{1, 2}},
		"success":   {nil, nil},
		"permanent": {errFatal, nil},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var attempts []int
		p := retry.Policy{
			MaxAttempts: 3,
			Delay:       func(int) time.Duration { return 0 },
			Retryable:   func(err error) bool { return !errors.Is(err, errFatal) },
			OnRetry: func(n int, err error, _ time.Duration) {
				if !errors.Is(err, tt.result) {
					t.Errorf("%s: OnRetry error = %v", name, err)
				}
				attempts = append(attempts, n)
			},
		}
		err := retry.Do(ctx, func(context.Context) error { return tt.result }, p, clock.NewFake())
		if !errors.Is(err, tt.result) || !slices.Equal(attempts, tt.want) {
			t.Errorf("%s: Do = %v, OnRetry attempts = %v, want %v", name, err, attempts, tt.want)
		}
	}
}

// TestDoOnRetryGetsJitteredWait passes OnRetry the wait actually used, jitter included.
func TestDoOnRetryGetsJitteredWait(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	fc := clock.NewFake()
	clk := &timerRecorder{Clock: fc}
	waits := make(chan time.Duration, 2)
	reported := make([]time.Duration, 0, 2)
	p := exactPolicy(3)
	p.Jitter = 0.5
	p.OnRetry = func(_ int, _ error, d time.Duration) { waits <- d }
	var calls atomic.Int32
	done := runAsync(ctx, func(context.Context) error { calls.Add(1); return errFlaky }, p, clk)
	for i, base := range []time.Duration{100 * time.Millisecond, 200 * time.Millisecond} {
		var d time.Duration
		select {
		case d = <-waits:
		case <-ctx.Done():
			t.Fatal("OnRetry not called before the wait")
		}
		if d < base/2 || d > base {
			t.Fatalf("OnRetry delay = %v, want within [%v, %v]", d, base/2, base)
		}
		reported = append(reported, d)
		advanceExactly(ctx, t, fc, &calls, int32(i+1), d)
	}
	if err := <-done; !errors.Is(err, retry.ErrExhausted) || len(waits) != 0 {
		t.Fatalf("Do = %v with %d extra OnRetry calls", err, len(waits))
	}
	if !slices.Equal(reported, clk.waits) {
		t.Fatalf("OnRetry waits = %v, timers started = %v", reported, clk.waits)
	}
}

// TestDoDelayStillRequiresAttempts rejects a policy that sets Delay but no MaxAttempts.
func TestDoDelayStillRequiresAttempts(t *testing.T) {
	t.Parallel()
	p := retry.Policy{Delay: func(int) time.Duration { return 0 }}
	called := false
	err := retry.Do(t.Context(), func(context.Context) error { called = true; return nil }, p, clock.NewFake())
	if !errors.Is(err, retry.ErrInvalidPolicy) || called {
		t.Fatalf("Do = %v, called = %v; want ErrInvalidPolicy without a call", err, called)
	}
}

// instantClock fires every timer as soon as Do starts it.
type instantClock struct {
	*clockwork.FakeClock
}

// NewTimer starts a timer for d and immediately advances past it.
func (c *instantClock) NewTimer(d time.Duration) clockwork.Timer {
	t := c.FakeClock.NewTimer(d)
	c.Advance(d)
	return t
}

// TestDoJitterShortensWait verifies full jitter draws below the unjittered backoff.
func TestDoJitterShortensWait(t *testing.T) {
	t.Parallel()
	const (
		capWait  = time.Hour
		attempts = 21
	)
	waits := make([]time.Duration, 0, attempts-1)
	p := retry.Policy{
		Initial:     capWait,
		Max:         capWait,
		Multiplier:  1,
		Jitter:      1,
		MaxAttempts: attempts,
		OnRetry:     func(_ int, _ error, d time.Duration) { waits = append(waits, d) },
	}
	var calls int
	err := retry.Do(t.Context(), func(context.Context) error {
		calls++
		return errFlaky
	}, p, &instantClock{FakeClock: clock.NewFake()})
	if !errors.Is(err, retry.ErrExhausted) || calls != attempts || len(waits) != attempts-1 {
		t.Fatalf("Do = %v after %d calls and %d waits, want ErrExhausted after %d and %d", err, calls, len(waits), attempts, attempts-1)
	}
	for i, w := range waits {
		if w < 0 || w > capWait {
			t.Fatalf("wait[%d] = %v, want within [0, %v]", i, w, capWait)
		}
	}
	// P(wait == 1h) = P(r < 1ns/1h) = 2502/2^53 (~2.78e-13); 20 waits: (2502/2^53)^20 ~ 7.5e-252 << 1e-9.
	if !slices.ContainsFunc(waits, func(w time.Duration) bool { return w < capWait }) {
		t.Fatalf("all %d waits equaled %v; jitter did not shorten any wait", len(waits), capWait)
	}
}

// TestDoOnRetryRunsWhenOperationCancelsContext pins that OnRetry runs once before Do exits on a context canceled in fn.
func TestDoOnRetryRunsWhenOperationCancelsContext(t *testing.T) {
	t.Parallel()
	t.Run("positive wait", func(t *testing.T) {
		t.Parallel()
		assertOnRetryBeforeCancelExit(t, exactPolicy(3), 100*time.Millisecond)
	})
	t.Run("zero delay", func(t *testing.T) {
		t.Parallel()
		assertOnRetryBeforeCancelExit(t, retry.Policy{
			MaxAttempts: 3,
			Delay:       func(int) time.Duration { return 0 },
		}, 0)
	})
}

// assertOnRetryBeforeCancelExit runs Do with an operation that cancels ctx and checks OnRetry.
func assertOnRetryBeforeCancelExit(t *testing.T, p retry.Policy, wantWait time.Duration) {
	t.Helper()
	type retryCall struct {
		attempt int
		err     error
		wait    time.Duration
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	retries := make([]retryCall, 0, 1)
	p.OnRetry = func(attempt int, err error, d time.Duration) {
		retries = append(retries, retryCall{attempt: attempt, err: err, wait: d})
	}
	var calls int
	err := retry.Do(ctx, func(context.Context) error {
		calls++
		cancel()
		return errFlaky
	}, p, clock.NewFake())
	if !errors.Is(err, context.Canceled) || !errors.Is(err, errFlaky) {
		t.Fatalf("Do = %v, want context.Canceled wrapping %v", err, errFlaky)
	}
	if calls != 1 || len(retries) != 1 {
		t.Fatalf("calls = %d, OnRetry calls = %d; want 1, 1", calls, len(retries))
	}
	got := retries[0]
	if got.attempt != 1 || !errors.Is(got.err, errFlaky) || got.wait != wantWait {
		t.Fatalf("OnRetry = (%d, %v, %v), want (1, %v, %v)", got.attempt, got.err, got.wait, errFlaky, wantWait)
	}
}
