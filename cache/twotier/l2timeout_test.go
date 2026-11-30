// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package twotier

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// testL2Timeout keeps bounded L2 reads well inside the 2 s worker wait.
const testL2Timeout = 100 * time.Millisecond

// farL2Deadline gives callers a deadline that no configured L2 bound reaches, so a bound cannot hide behind it.
const farL2Deadline = time.Hour

// enteredL2CallLimit holds the contexts of a pending write and the read that waits behind it.
const enteredL2CallLimit = 2

// stallL2 parks the matching L2 calls until their context ends or the test releases them, and hands each call's context to the test.
func stallL2(stub *stubL2, match func(op, key string) bool, release <-chan struct{}) <-chan context.Context {
	entered := make(chan context.Context, enteredL2CallLimit)
	stub.ctxWait = func(ctx context.Context, op, key string) error {
		if !match(op, key) {
			return nil
		}
		select {
		case entered <- ctx:
		default:
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			return nil
		}
	}
	return entered
}

// farDeadlineContext gives an operation a caller deadline that a shorter L2 bound would replace.
func farDeadlineContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(farL2Deadline))
	t.Cleanup(cancel)
	return ctx
}

// receiveL2Context waits on the test goroutine for the next matching L2 call.
func receiveL2Context(t *testing.T, entered <-chan context.Context) context.Context {
	t.Helper()
	select {
	case ctx := <-entered:
		return ctx
	case <-time.After(l2LockTimeout):
		t.Fatal("cache/twotier: the matching L2 call never reached the stub")
		return nil
	}
}

// requireCallerDeadline checks that an L2 call waits under the caller's deadline, not under l2_timeout.
func requireCallerDeadline(t *testing.T, entered <-chan context.Context, caller context.Context) {
	t.Helper()
	want, callerBounded := caller.Deadline()
	got, bounded := receiveL2Context(t, entered).Deadline()
	require.True(t, callerBounded && bounded, "cache/twotier: L2 call lost the caller deadline")
	require.True(t, got.Equal(want), "cache/twotier: L2 call deadline %s, want caller deadline %s", got, want)
}

// requireL2ReadBound checks that a stalled L2 read carries l2_timeout although the caller allows far longer.
func requireL2ReadBound(t *testing.T, entered <-chan context.Context) {
	t.Helper()
	ctx := receiveL2Context(t, entered)
	observed := time.Now()
	deadline, bounded := ctx.Deadline()
	require.True(t, bounded, "cache/twotier: L2 read has no deadline")
	require.LessOrEqual(t, deadline.Sub(observed), testL2Timeout, "cache/twotier: L2 read deadline exceeds l2_timeout")
}

// TestFillAndRepairWritesWaitUnderCallerContext keeps a timed-out fill or repair write from leaving the fill gate while Redis may still run it.
func TestFillAndRepairWritesWaitUnderCallerContext(t *testing.T) {
	t.Parallel()
	cases := [...]struct {
		name string
		op   string
		seed []byte
	}{
		{name: "fill-write", op: "set"},
		{name: "repair-delete", op: "del", seed: []byte("{")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(subtest *testing.T) {
			subtest.Parallel()
			stub := newStubL2()
			if tc.seed != nil {
				stub.data["n:a"] = tc.seed
			}
			released := make(chan struct{})
			close(released)
			entered := stallL2(stub, func(op, key string) bool { return op == tc.op && key == "n:a" }, released)
			tt := newTestTwoTier(subtest, stub)
			tt.l2Timeout = testL2Timeout
			ctx := farDeadlineContext(subtest)
			require.NoError(subtest, fillL2LockTestKey(ctx, NewTyped[int](tt, "n")))
			requireCallerDeadline(subtest, entered, ctx)
		})
	}
}

// TestStalledFillReadReturnsWithinBound keeps a stalled fill read from holding Get past l2_timeout.
func TestStalledFillReadReturnsWithinBound(t *testing.T) {
	t.Parallel()
	armL2LockWatchdog(t)
	stub := newStubL2()
	release := make(chan struct{})
	releaseStub := sync.OnceFunc(func() { close(release) })
	entered := stallL2(stub, func(op, key string) bool { return op == "get" && key == "n:a" }, release)
	tt := newTestTwoTier(t, stub)
	tt.l2Timeout = testL2Timeout
	ctx := farDeadlineContext(t)
	get := startL2LockOperation(t, releaseStub, func() error { return fillL2LockTestKey(ctx, NewTyped[int](tt, "n")) })
	requireL2ReadBound(t, entered)
	get.requireDone(t, "Get waited on a stalled L2 read")
}

// TestStalledFencedReadReturnsWithinBound keeps a stalled L2 read behind a pending Set from holding Get past l2_timeout.
func TestStalledFencedReadReturnsWithinBound(t *testing.T) {
	t.Parallel()
	armL2LockWatchdog(t)
	stub := newStubL2()
	release := make(chan struct{})
	releaseStub := sync.OnceFunc(func() { close(release) })
	entered := stallL2(stub, func(_, key string) bool { return key == "n:a" }, release)
	tt := newTestTwoTier(t, stub)
	tt.l2Timeout = testL2Timeout
	view := NewTyped[int](tt, "n")
	ctx := farDeadlineContext(t)
	set := startL2LockOperation(t, releaseStub, func() error { return view.Set(ctx, "a", 2) })
	requireCallerDeadline(t, entered, ctx)
	get := startL2LockOperation(t, releaseStub, func() error { return fillL2LockTestKey(ctx, view) })
	requireL2ReadBound(t, entered)
	get.requireDone(t, "fenced Get waited on a stalled L2 read")
	releaseStub()
	set.requireDone(t, "Set did not finish after release")
}
