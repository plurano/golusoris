// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Package robustfs provides file system operations that retry transient sharing
// and access-denied errors on platforms like Windows where concurrent file handles
// prevent rename and deletion.
package robustfs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/golusoris/golusoris/core/clock"
	"github.com/golusoris/golusoris/core/retry"
)

// Retry budget: waits double from 1ms to 32ms, about 1.9s over all
// attempts, close to the 2s cmd/internal/robustio allows for Windows renames.
const (
	attempts = 64
	// runTimeout ends a run whose filesystem calls themselves are slow.
	runTimeout = time.Minute
	firstWait  = time.Millisecond
	maxWait    = 32 * time.Millisecond
)

// retryer retries an operation when transient reports a retryable error.
type retryer struct {
	op        func() error
	transient func(error) bool
	clk       clock.Clock
}

// osRetryer waits on the real clock: the backoff tracks other handles on the
// file, which a fake test clock would never release.
func osRetryer(op func() error) retryer {
	return retryer{
		op:        op,
		transient: isTransient,
		clk:       clockwork.NewRealClock(),
	}
}

// run executes the operation, retrying transient errors up to attempts times
// and starting no attempt after runTimeout or once ctx is done.
func (r retryer) run(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	var last error
	err := retry.Do(ctx, func(context.Context) error {
		last = r.op()
		return last
	}, retry.Policy{
		Initial:     firstWait,
		Max:         maxWait,
		Multiplier:  2,
		MaxAttempts: attempts,
		Retryable:   r.transient,
	}, r.clk)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, retry.ErrPermanent):
		return last
	case errors.Is(err, retry.ErrExhausted):
		return fmt.Errorf("%d attempts: %w", attempts, last)
	default:
		return fmt.Errorf("robustfs: %w", err)
	}
}

// Rename moves oldpath to newpath, retrying transient sharing and access errors.
func Rename(ctx context.Context, oldpath, newpath string) error {
	return osRetryer(func() error { return os.Rename(oldpath, newpath) }).run(ctx)
}

// Remove removes the named file, retrying transient sharing and access errors.
// Non-transient errors (such as os.ErrNotExist) pass through unwrapped so
// callers can inspect them with errors.Is.
func Remove(ctx context.Context, path string) error {
	return osRetryer(func() error { return os.Remove(path) }).run(ctx)
}
