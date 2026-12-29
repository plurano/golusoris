// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package out

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"
	"github.com/stretchr/testify/require"
)

// fakeDeliverStore is a minimal Store fake for exercising deliver's
// extracted helpers directly, without going through Dispatch/Replay.
type fakeDeliverStore struct {
	saved     []Delivery
	err       error
	honourCtx bool // refuse a save on a done context, as a database does
}

func (s *fakeDeliverStore) SaveEndpoint(context.Context, Endpoint) error { return nil }

func (s *fakeDeliverStore) FindEndpoint(context.Context, string) (Endpoint, error) {
	return Endpoint{}, errors.New("not implemented")
}

func (s *fakeDeliverStore) ListEndpoints(context.Context, string) ([]Endpoint, error) {
	return nil, nil
}

func (s *fakeDeliverStore) DeleteEndpoint(context.Context, string) error { return nil }

// SaveDelivery records d and returns the configured error, or the context error when honourCtx is set.
func (s *fakeDeliverStore) SaveDelivery(ctx context.Context, d Delivery) error {
	if s.err != nil {
		return s.err
	}
	if s.honourCtx && ctx.Err() != nil {
		return ctx.Err()
	}
	s.saved = append(s.saved, d)
	return nil
}

func (s *fakeDeliverStore) FindDelivery(context.Context, string) (Delivery, error) {
	return Delivery{}, errors.New("not implemented")
}

func (s *fakeDeliverStore) ListDeadLetters(context.Context) ([]Delivery, error) { return nil, nil }

func newDeliverTestDispatcher(store Store, clk clockwork.Clock, backoff func(int) time.Duration) *Dispatcher {
	opts := Options{Backoff: backoff}
	opts.defaults()
	return &Dispatcher{
		store:  store,
		opts:   opts,
		clk:    clk,
		logger: slog.New(slog.DiscardHandler),
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// newRetryTestDispatcher answers every request with HTTP 500 and counts it, so no network is used.
func newRetryTestDispatcher(
	store Store, clk clockwork.Clock, maxAttempts int, backoff func(int) time.Duration, requests *atomic.Int32,
) *Dispatcher {
	d := newDeliverTestDispatcher(store, clk, backoff)
	d.opts.MaxAttempts = maxAttempts
	d.client = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		requests.Add(1)
		return &http.Response{StatusCode: http.StatusInternalServerError, Body: http.NoBody}, nil
	})}
	return d
}

// startDeliver runs deliver in a goroutine so the test can drive the fake clock.
func startDeliver(ctx context.Context, d *Dispatcher) <-chan error {
	result := make(chan error, 1)
	go func() {
		result <- d.deliver(ctx, Endpoint{URL: "https://hooks.example.test/in", Secret: "s"},
			&Delivery{ID: "d1", Event: "e", Payload: []byte("{}")})
	}()
	return result
}

// Positive: Backoff sees the 0-based index of each failure, in order, and
// every wait runs on the injected clock.
func TestDeliverBackoffGetsFailureIndexInOrder(t *testing.T) {
	t.Parallel()
	clk := clockwork.NewFakeClock()
	var requests atomic.Int32
	var got []int
	d := newRetryTestDispatcher(&fakeDeliverStore{}, clk, 4, func(n int) time.Duration {
		got = append(got, n)
		return time.Second
	}, &requests)

	result := startDeliver(t.Context(), d)
	for range 3 {
		if err := clk.BlockUntilContext(t.Context(), 1); err != nil {
			t.Fatalf("waiting for backoff timer: %v", err)
		}
		clk.Advance(time.Second)
	}
	err := <-result

	if err == nil || !strings.Contains(err.Error(), "dead-lettered after 4 attempts") {
		t.Fatalf("deliver error = %v, want dead letter after 4 attempts", err)
	}
	if !slices.Equal(got, []int{0, 1, 2}) || requests.Load() != 4 {
		t.Fatalf("backoff args = %v, requests = %d; want [0 1 2], 4", got, requests.Load())
	}
}

// Boundary: a zero backoff never waits, so the run ends without any clock advance.
func TestDeliverZeroBackoffNeedsNoClockAdvance(t *testing.T) {
	t.Parallel()
	var requests atomic.Int32
	d := newRetryTestDispatcher(&fakeDeliverStore{}, clockwork.NewFakeClock(), 3, func(int) time.Duration { return 0 }, &requests)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second) // guard only: a wait would end here
	defer cancel()

	err := <-startDeliver(ctx, d)

	if err == nil || !strings.Contains(err.Error(), "dead-lettered after 3 attempts") || requests.Load() != 3 {
		t.Fatalf("deliver = %v after %d requests, want dead letter after 3", err, requests.Load())
	}
}

// Cancellation before the first post must leave the pending record untouched.
func TestDeliverCanceledBeforeStart(t *testing.T) {
	t.Parallel()
	store := &fakeDeliverStore{}
	var requests atomic.Int32
	d := newRetryTestDispatcher(store, clockwork.NewFakeClock(), 3, func(int) time.Duration { return 0 }, &requests)
	del := &Delivery{ID: "d1", Status: StatusPending}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := d.deliver(ctx, Endpoint{URL: "https://hooks.example.test/in"}, del)

	require.Zero(t, requests.Load())
	require.ErrorIs(t, err, context.Canceled)
	require.Zero(t, del.Attempts)
	require.Equal(t, StatusPending, del.Status)
	require.Empty(t, store.saved)
}

// Without a backoff wait, cancellation still has to reach the transport and prevent another post.
func TestDeliverCancelDuringRequestWithZeroBackoff(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	store := &fakeDeliverStore{}
	d := newDeliverTestDispatcher(store, clockwork.NewFakeClock(), func(int) time.Duration { return 0 })
	requests := 0
	d.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests++
		require.NoError(t, r.Context().Err())
		cancel()
		require.ErrorIs(t, r.Context().Err(), context.Canceled)
		return nil, context.Canceled
	})}
	del := &Delivery{ID: "d1", Status: StatusPending}

	err := d.deliver(ctx, Endpoint{URL: "https://hooks.example.test/in"}, del)

	require.Equal(t, 1, requests)
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 1, del.Attempts)
	require.Equal(t, StatusPending, del.Status)
	require.Len(t, store.saved, 1)
	require.Equal(t, StatusPending, store.saved[0].Status)
}

// Boundary: with a store that ignores the context, a cancel during the final
// allowed attempt still dead-letters the delivery.
func TestDeliverCancelOnLastAttemptDeadLettersWithoutCanceledError(t *testing.T) {
	t.Parallel()
	store := &fakeDeliverStore{}
	d := newDeliverTestDispatcher(store, clockwork.NewFakeClock(), func(int) time.Duration { return 0 })
	d.opts.MaxAttempts = 1
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var requests atomic.Int32
	d.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests.Add(1)
		require.NoError(t, r.Context().Err())
		cancel()
		return nil, r.Context().Err()
	})}
	del := &Delivery{ID: "d1", Status: StatusPending}

	err := d.deliver(ctx, Endpoint{URL: "https://hooks.example.test/in"}, del)

	require.Equal(t, int32(1), requests.Load())
	require.EqualError(t, err, "webhooks/out: delivery d1 dead-lettered after 1 attempts: send request: request canceled")
	require.NotErrorIs(t, err, context.Canceled)
	require.Equal(t, 1, del.Attempts)
	require.Equal(t, StatusFailed, del.Status)
	require.Len(t, store.saved, 2)
	require.Equal(t, StatusPending, store.saved[0].Status)
	require.Equal(t, StatusFailed, store.saved[1].Status)
}

// Boundary: a store that honours the context refuses the save after the same
// cancel, so the save error comes back and nothing is stored as failed.
func TestDeliverCancelOnLastAttemptReturnsSaveErrorFromContextAwareStore(t *testing.T) {
	t.Parallel()
	store := &fakeDeliverStore{honourCtx: true}
	d := newDeliverTestDispatcher(store, clockwork.NewFakeClock(), func(int) time.Duration { return 0 })
	d.opts.MaxAttempts = 1
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	d.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		cancel()
		return nil, r.Context().Err()
	})}
	del := &Delivery{ID: "d1", Status: StatusPending}

	err := d.deliver(ctx, Endpoint{URL: "https://hooks.example.test/in"}, del)

	require.EqualError(t, err, "webhooks/out: save delivery d1: context canceled")
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 1, del.Attempts)
	require.Equal(t, StatusPending, del.Status)
	require.Empty(t, store.saved)
}

// Negative: cancel during the wait returns context.Canceled, sends no
// further request and saves no failed state.
func TestDeliverCancelDuringWaitStopsWithoutDeadLetter(t *testing.T) {
	t.Parallel()
	clk := clockwork.NewFakeClock()
	store := &fakeDeliverStore{}
	var requests atomic.Int32
	d := newRetryTestDispatcher(store, clk, 3, func(int) time.Duration { return time.Minute }, &requests)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	result := startDeliver(ctx, d)
	if err := clk.BlockUntilContext(t.Context(), 1); err != nil {
		t.Fatalf("waiting for backoff timer: %v", err)
	}
	cancel()
	err := <-result

	if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "dead-lettered") {
		t.Fatalf("deliver error = %v, want context.Canceled without dead letter", err)
	}
	if requests.Load() != 1 {
		t.Fatalf("requests = %d, want 1", requests.Load())
	}
	for _, saved := range store.saved {
		if saved.Status == StatusFailed {
			t.Fatalf("saved failed state %+v after cancel", saved)
		}
	}
}

// Negative: a store failure on attempt 1 ends the run at once and comes back unprefixed.
func TestDeliverStoreFailureEndsRunAfterOneRequest(t *testing.T) {
	t.Parallel()
	storeErr := errors.New("store unavailable")
	var requests atomic.Int32
	d := newRetryTestDispatcher(&fakeDeliverStore{err: storeErr}, clockwork.NewFakeClock(), 3,
		func(int) time.Duration {
			t.Error("backoff consulted after a store failure")
			return time.Minute
		}, &requests)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second) // guard only: a wait would end here
	defer cancel()

	err := <-startDeliver(ctx, d)

	if !errors.Is(err, storeErr) || err.Error() != "webhooks/out: save delivery d1: store unavailable" {
		t.Fatalf("deliver error = %v, want the bare store error", err)
	}
	if requests.Load() != 1 {
		t.Fatalf("requests = %d, want 1", requests.Load())
	}
}

// Positive: a successful attempt (nil error, 2xx) marks the delivery
// delivered, clears any prior error, persists it, and reports success.
func TestRecordAttempt_Success(t *testing.T) {
	t.Parallel()
	store := &fakeDeliverStore{}
	d := newDeliverTestDispatcher(store, clockwork.NewFakeClock(), nil)
	del := &Delivery{ID: "d1", Error: "prior failure"}

	ok, err := d.recordAttempt(context.Background(), del, 200, nil)
	if err != nil {
		t.Fatalf("recordAttempt(200, nil) error = %v", err)
	}
	if !ok {
		t.Fatal("recordAttempt(200, nil) = false, want true")
	}
	if del.Status != StatusDelivered || del.Error != "" || del.Attempts != 1 {
		t.Fatalf("del = %+v, want Status=delivered Error=\"\" Attempts=1", del)
	}
	if len(store.saved) != 1 {
		t.Fatalf("expected 1 saved delivery, got %d", len(store.saved))
	}
}

// Negative: a transport error records the error text and reports failure.
func TestRecordAttempt_TransportError(t *testing.T) {
	t.Parallel()
	store := &fakeDeliverStore{}
	d := newDeliverTestDispatcher(store, clockwork.NewFakeClock(), nil)
	del := &Delivery{ID: "d1"}

	ok, err := d.recordAttempt(context.Background(), del, 0, errors.New("dial boom"))
	if err != nil {
		t.Fatalf("recordAttempt transport error persistence = %v", err)
	}
	if ok {
		t.Fatal("recordAttempt with transport error = true, want false")
	}
	if del.Error != "dial boom" || del.Attempts != 1 {
		t.Fatalf("del = %+v, want Error=\"dial boom\" Attempts=1", del)
	}
}

// Boundary: a non-2xx status with a nil error records "HTTP <code>" rather
// than an empty error string.
func TestRecordAttempt_BadStatus(t *testing.T) {
	t.Parallel()
	store := &fakeDeliverStore{}
	d := newDeliverTestDispatcher(store, clockwork.NewFakeClock(), nil)
	del := &Delivery{ID: "d1"}

	ok, err := d.recordAttempt(context.Background(), del, 500, nil)
	if err != nil {
		t.Fatalf("recordAttempt(500, nil) error = %v", err)
	}
	if ok {
		t.Fatal("recordAttempt(500, nil) = true, want false")
	}
	if del.Error != "HTTP 500" {
		t.Fatalf("del.Error = %q, want %q", del.Error, "HTTP 500")
	}
}

func TestRecordAttempt_PersistenceFailureIsReturned(t *testing.T) {
	t.Parallel()
	store := &fakeDeliverStore{err: errors.New("store unavailable")}
	d := newDeliverTestDispatcher(store, clockwork.NewFakeClock(), nil)
	del := &Delivery{ID: "d1"}

	ok, err := d.recordAttempt(context.Background(), del, http.StatusNoContent, nil)

	if ok || err == nil || !strings.Contains(err.Error(), "store unavailable") {
		t.Fatalf("recordAttempt persistence result = (%t, %v), want false/error", ok, err)
	}
}

func TestOptionsDefaultsNormalizeUnsafeNegativeBounds(t *testing.T) {
	t.Parallel()
	opts := Options{MaxAttempts: -1, Timeout: -time.Second}
	opts.defaults()
	if opts.MaxAttempts != 5 || opts.Timeout != 10*time.Second {
		t.Fatalf("negative defaults = attempts %d timeout %v", opts.MaxAttempts, opts.Timeout)
	}
}
