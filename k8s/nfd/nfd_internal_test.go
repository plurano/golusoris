// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package nfd

import (
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

// TestWriteFeatureFile_slowSyncStillPublishes spends more than the rename limit
// before the rename: the limit must not have started by then.
func TestWriteFeatureFile_slowSyncStillPublishes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		err := writeFeatureFile(dir, "f", map[string]string{"example.com/a": "new"}, time.Time{}, func(oldpath, newpath string) error {
			body, readErr := os.ReadFile(oldpath)
			require.NoError(t, readErr)
			require.Equal(t, "example.com/a=new\n", string(body), "the temporary file is complete before the rename")
			time.Sleep(defaultTimeout + time.Second)
			return renameWithin(oldpath, newpath)
		})
		require.NoError(t, err)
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
	err := writeFeatureFile(dir, "f", map[string]string{"example.com/a": "new"}, time.Time{}, func(_, _ string) error {
		return os.ErrDeadlineExceeded
	})
	require.ErrorIs(t, err, os.ErrDeadlineExceeded)
	body, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "old", string(body))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1, "the temporary file is removed")
}
