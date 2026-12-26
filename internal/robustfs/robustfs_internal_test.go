// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package robustfs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jonboulle/clockwork"
	"github.com/stretchr/testify/require"
)

var (
	errTransient = errors.New("transient")
	errPermanent = errors.New("permanent")
)

type fakeOp struct {
	failures int
	err      error
	calls    int
	sleeps   []time.Duration
}

// recordingClock records each requested wait and fires its timer at once.
type recordingClock struct {
	clockwork.Clock
	waits *[]time.Duration
}

func (c recordingClock) NewTimer(d time.Duration) clockwork.Timer {
	*c.waits = append(*c.waits, d)
	return c.Clock.NewTimer(0)
}

// retryer wires the fake operation to a clock that records waits.
func (f *fakeOp) retryer() retryer {
	return retryer{
		op: func() error {
			f.calls++
			if f.calls <= f.failures {
				return f.err
			}
			return nil
		},
		transient: func(err error) bool { return errors.Is(err, errTransient) },
		clk:       recordingClock{Clock: clockwork.NewRealClock(), waits: &f.sleeps},
	}
}

func TestRetryer_retriesTransientUntilSuccess(t *testing.T) {
	t.Parallel()
	f := &fakeOp{failures: 3, err: errTransient}
	require.NoError(t, f.retryer().run(t.Context()))
	require.Equal(t, 4, f.calls)
	require.Equal(t, []time.Duration{time.Millisecond, 2 * time.Millisecond, 4 * time.Millisecond}, f.sleeps)
}

func TestRetryer_nonTransientFailsAtOnce(t *testing.T) {
	t.Parallel()
	f := &fakeOp{failures: attempts, err: errPermanent}
	err := f.retryer().run(t.Context())
	require.ErrorIs(t, err, errPermanent)
	require.EqualError(t, err, "permanent")
	require.Same(t, errPermanent, err)
	require.NotContains(t, err.Error(), "retry:")
	require.Equal(t, 1, f.calls)
	require.Empty(t, f.sleeps)
}

func TestRetryer_succeedsOnLastAttempt(t *testing.T) {
	t.Parallel()
	f := &fakeOp{failures: attempts - 1, err: errTransient}
	require.NoError(t, f.retryer().run(t.Context()))
	require.Equal(t, attempts, f.calls)
}

// Negative: a failure that never clears stops at the attempt bound, within about two seconds of waiting.
func TestRetryer_givesUpAfterBound(t *testing.T) {
	t.Parallel()
	f := &fakeOp{failures: attempts, err: errTransient}
	err := f.retryer().run(t.Context())
	require.ErrorIs(t, err, errTransient)
	require.EqualError(t, err, "64 attempts: transient")
	require.Equal(t, attempts, f.calls)
	require.Len(t, f.sleeps, attempts-1)

	var total time.Duration
	for _, d := range f.sleeps {
		require.LessOrEqual(t, d, maxWait)
		total += d
	}
	require.Equal(t, maxWait, f.sleeps[len(f.sleeps)-1])
	require.Equal(t, 1887*time.Millisecond, total, "budget should stay near robustio's 2s")
}

func TestRename_renamesFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "old")
	newPath := filepath.Join(dir, "new")
	require.NoError(t, os.WriteFile(oldPath, []byte("data"), 0o600))
	require.NoError(t, Rename(t.Context(), oldPath, newPath))
	got, err := os.ReadFile(newPath)
	require.NoError(t, err)
	require.Equal(t, "data", string(got))
	_, err = os.Stat(oldPath)
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestRename_notExistFails(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	err := Rename(t.Context(), filepath.Join(dir, "nonexistent"), filepath.Join(dir, "dst"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestRemove_removesFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	require.NoError(t, os.WriteFile(path, []byte("content"), 0o600))
	require.NoError(t, Remove(t.Context(), path))
	_, err := os.Stat(path)
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestRemove_notExistReturnsErrNotExist(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	err := Remove(t.Context(), filepath.Join(dir, "nonexistent"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

// TestRetryer_slowCallsEndAtTimeout stops retrying once slow calls use up the
// run timeout and keeps the last filesystem error in the result.
func TestRetryer_slowCallsEndAtTimeout(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := &fakeOp{}
		r := f.retryer()
		calls := 0
		r.op = func() error {
			calls++
			time.Sleep(2 * runTimeout / 3)
			return errTransient
		}
		r.clk = clockwork.NewRealClock()
		err := r.run(t.Context())
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.ErrorIs(t, err, errTransient)
		require.Equal(t, 2, calls)
	})
}

// TestRetryer_doneContextStopsRetries runs no call on a done context and none
// after the context ends between two calls.
func TestRetryer_doneContextStopsRetries(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	f := &fakeOp{failures: attempts, err: errTransient}
	r := f.retryer()
	op := r.op
	r.op = func() error {
		cancel()
		return op()
	}
	err := r.run(ctx)
	require.ErrorIs(t, err, context.Canceled)
	require.ErrorIs(t, err, errTransient)
	require.Equal(t, 1, f.calls)

	require.ErrorIs(t, r.run(ctx), context.Canceled)
	require.Equal(t, 1, f.calls)
}

// TestRenameRemove_doneContextLeavesFile checks that both functions pass their context on.
func TestRenameRemove_doneContextLeavesFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "f")
	require.NoError(t, os.WriteFile(path, []byte("x"), 0o600))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, Rename(ctx, path, path+".new"), context.Canceled)
	require.ErrorIs(t, Remove(ctx, path), context.Canceled)
	require.FileExists(t, path)
	require.NoFileExists(t, path+".new")
}

// TestRunTimeout_value pins the limit that the other tests only use relatively.
func TestRunTimeout_value(t *testing.T) {
	t.Parallel()
	require.Equal(t, time.Minute, runTimeout)
}
