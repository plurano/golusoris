// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package twotier

import (
	"context"
	"sync"
	"testing"
	"time"
)

// testL2Timeout keeps bounded L2 calls well inside the 2 s worker wait.
const testL2Timeout = 100 * time.Millisecond

// stallL2 parks the matching L2 calls until their context ends or the test releases them.
func stallL2(stub *stubL2, match func(op, key string) bool, signal func(), release <-chan struct{}) {
	stub.ctxWait = func(ctx context.Context, op, key string) error {
		if !match(op, key) {
			return nil
		}
		signal()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			return nil
		}
	}
}

// TestStalledFillWriteReleasesFillGate keeps a stalled fill write from blocking local writes and peer notices.
func TestStalledFillWriteReleasesFillGate(t *testing.T) {
	t.Parallel()
	armL2LockWatchdog(t)
	stub := newStubL2()
	stalled := make(chan struct{})
	release := make(chan struct{})
	releaseStub := sync.OnceFunc(func() { close(release) })
	stallL2(stub, func(op, key string) bool { return op == "set" && key == "n:a" },
		sync.OnceFunc(func() { close(stalled) }), release)
	tt := newTestTwoTier(t, stub)
	tt.l2Timeout = testL2Timeout
	view := NewTyped[int](tt, "n")
	ctx := t.Context()
	fill := startL2LockOperation(t, releaseStub, func() error { return fillL2LockTestKey(ctx, view) })
	waitL2LockSignal(t, stalled, "fill write did not reach L2")
	set := startL2LockOperation(t, releaseStub, func() error { return view.Set(ctx, "b", 2) })
	notice := startL2LockOperation(t, releaseStub, func() error {
		tt.applyInvalidation(Invalidation{Origin: "peer", Kind: InvalidationKey, Key: "n:c"})
		return nil
	})
	set.requireDone(t, "local Set waited on a stalled fill")
	notice.requireDone(t, "peer notice waited on a stalled fill")
	fill.requireDone(t, "stalled fill did not return its loaded value")
}

// TestStalledL2CallInGetReturnsWithinBound keeps a stalled fill read or repair delete from holding Get.
func TestStalledL2CallInGetReturnsWithinBound(t *testing.T) {
	t.Parallel()
	armL2LockWatchdog(t)
	cases := [...]struct {
		name string
		op   string
		seed []byte
	}{
		{name: "fill-read", op: "get"},
		{name: "repair-delete", op: "del", seed: []byte("{")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(subtest *testing.T) {
			subtest.Parallel()
			stub := newStubL2()
			if tc.seed != nil {
				stub.data["n:a"] = tc.seed
			}
			reached := make(chan struct{})
			release := make(chan struct{})
			releaseStub := sync.OnceFunc(func() { close(release) })
			stallL2(stub, func(op, key string) bool { return op == tc.op && key == "n:a" },
				sync.OnceFunc(func() { close(reached) }), release)
			tt := newTestTwoTier(subtest, stub)
			tt.l2Timeout = testL2Timeout
			view := NewTyped[int](tt, "n")
			get := startL2LockOperation(subtest, releaseStub, func() error { return fillL2LockTestKey(subtest.Context(), view) })
			get.requireDone(subtest, "Get waited on a stalled L2 "+tc.op)
			waitL2LockSignal(subtest, reached, "Get never reached the stalled L2 "+tc.op)
		})
	}
}

// TestStalledFencedReadReturnsWithinBound keeps a stalled L2 read behind a pending Set from holding Get.
func TestStalledFencedReadReturnsWithinBound(t *testing.T) {
	t.Parallel()
	armL2LockWatchdog(t)
	stub := newStubL2()
	setStalled := make(chan struct{})
	signalSet := sync.OnceFunc(func() { close(setStalled) })
	readStalled := make(chan struct{})
	signalRead := sync.OnceFunc(func() { close(readStalled) })
	release := make(chan struct{})
	releaseStub := sync.OnceFunc(func() { close(release) })
	stallL2(stub, func(op, key string) bool {
		switch {
		case key != "n:a":
			return false
		case op == "set":
			signalSet()
		case op == "get":
			signalRead()
		}
		return true
	}, func() {}, release)
	tt := newTestTwoTier(t, stub)
	tt.l2Timeout = testL2Timeout
	view := NewTyped[int](tt, "n")
	ctx := t.Context()
	set := startL2LockOperation(t, releaseStub, func() error { return view.Set(ctx, "a", 2) })
	waitL2LockSignal(t, setStalled, "Set did not reach L2")
	get := startL2LockOperation(t, releaseStub, func() error { return fillL2LockTestKey(ctx, view) })
	get.requireDone(t, "fenced Get waited on a stalled L2 read")
	waitL2LockSignal(t, readStalled, "fenced Get never reached the stalled L2 read")
	releaseStub()
	set.requireDone(t, "Set did not finish after release")
}
