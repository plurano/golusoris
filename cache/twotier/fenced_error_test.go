// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package twotier

import (
	"context"
	"errors"
	"sync"
	"testing"
)

// TestFencedGetL2ErrorUsesCommittedL1 returns the value a covering Set committed while the fenced L2 read was failing.
func TestFencedGetL2ErrorUsesCommittedL1(t *testing.T) {
	t.Parallel()
	armL2LockWatchdog(t)
	ctx := t.Context()
	stub := newStubL2()
	view := NewTyped[int](newTestTwoTier(t, stub), "n")
	requireL2LockSetupSet(t, func() error { return view.Set(ctx, "a", 1) })

	getEntered := make(chan struct{})
	signalGet := sync.OnceFunc(func() { close(getEntered) })
	getBlocked := make(chan struct{})
	releaseGet := sync.OnceFunc(func() { close(getBlocked) })
	t.Cleanup(releaseGet)
	stub.beforeGet = func(key string) error {
		if key != "n:a" {
			return nil
		}
		signalGet()
		<-getBlocked
		return errStub
	}
	setEntered, releaseSet, hook := blockL2Write(t, "set", "2")
	stub.beforeWrite = hook

	set := startL2LockOperation(t, releaseSet, func() error { return view.Set(ctx, "a", 2) })
	waitL2LockSignal(t, setEntered, "Set(2) did not reach L2")
	read := startL2LockOperation(t, releaseGet, func() error {
		value, err := view.Get(ctx, "a", func(context.Context) (int, error) {
			return 0, errors.New("cache/twotier: loader ran with a committed L1 entry")
		})
		return checkL2LockTestValue(value, err, 2)
	})
	waitL2LockSignal(t, getEntered, "fenced Get did not reach L2")

	releaseSet()
	set.requireDone(t, "Set(2) did not commit")
	releaseGet()
	read.requireDone(t, "fenced Get did not return after its L2 error")
}
