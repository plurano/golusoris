// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package nfd

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

// TestLimitedWriter_limitStartsAtRename spends more than the limit in the sync:
// the rename must still get all of it, and must get a limit at all.
func TestLimitedWriter_limitStartsAtRename(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		w := limitedWriter(func(ctx context.Context, oldpath, newpath string) error {
			deadline, ok := ctx.Deadline()
			require.True(t, ok, "the rename has a limit")
			require.Equal(t, defaultTimeout, time.Until(deadline))
			return renameInto(ctx, oldpath, newpath)
		})
		fill := w.fill
		w.fill = func(f *os.File, body []byte) error {
			time.Sleep(defaultTimeout + time.Second)
			return fill(f, body)
		}
		require.NoError(t, w.write(dir, "f", map[string]string{"example.com/a": "new"}, time.Time{}))
	})
	body, err := os.ReadFile(filepath.Join(dir, "f"))
	require.NoError(t, err)
	require.Equal(t, "example.com/a=new\n", string(body))
}

// TestWriteFeatureFile_failedRenameKeepsPreviousFile checks the old content and the cleanup.
func TestWriteFeatureFile_failedRenameKeepsPreviousFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	require.NoError(t, os.WriteFile(path, []byte("old"), 0o600))
	w := fileWriter{fill: fillTemp, rename: func(_, _ string) error { return os.ErrDeadlineExceeded }}
	err := w.write(dir, "f", map[string]string{"example.com/a": "new"}, time.Time{})
	require.ErrorIs(t, err, os.ErrDeadlineExceeded)
	body, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "old", string(body))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1, "the temporary file is removed")
}
