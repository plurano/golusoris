// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package tus

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

// lateCancel is a cancelled context that hides it from the first checks, so a
// call passes its own preflight and only the file operation sees the end.
type lateCancel struct {
	context.Context
	hidden atomic.Int64
}

// Err returns nil for the hidden checks, then the real error.
func (c *lateCancel) Err() error {
	if c.hidden.Add(-1) >= 0 {
		return nil
	}
	return c.Context.Err()
}

// newLateCancel hides the end of the context from the given number of checks.
func newLateCancel(t *testing.T, checks int64) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	late := &lateCancel{Context: ctx}
	late.hidden.Store(checks)
	return late
}

// TestScratchFileOperationsGetTheContext checks that each file operation stops
// on the caller's context and leaves the file.
func TestScratchFileOperationsGetTheContext(t *testing.T) {
	t.Parallel()
	const id = "0123456789abcdef0123456789abcdef"
	for name, tc := range map[string]struct {
		checks int64
		call   func(ctx context.Context, s *localScratch, path string) error
	}{
		"upload removal": {1, func(ctx context.Context, _ *localScratch, path string) error {
			return removeScratchUploadFiles(ctx, path)
		}},
		"completion removal": {2, func(ctx context.Context, s *localScratch, _ string) error {
			return s.DeleteCompletion(ctx, id)
		}},
		"state file rename": {1, func(ctx context.Context, _ *localScratch, path string) error {
			return writeStateFile(ctx, path, []byte("new"))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, err := newLocalScratch(t.TempDir())
			require.NoError(t, err)
			path, err := s.completionPath(id)
			require.NoError(t, err)
			require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
			require.NoError(t, os.WriteFile(path, []byte("old"), 0o600))
			err = tc.call(newLateCancel(t, tc.checks), s, path)
			require.ErrorIs(t, err, context.Canceled)
			require.ErrorContains(t, err, "robustfs:", "the file operation itself must see the end")
			body, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, "old", string(body))
		})
	}
}
