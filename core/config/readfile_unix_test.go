// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

//go:build unix

package config

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestReadFile_NamedPipeDoesNotBlock proves the package never opens a Files
// entry when a hook is set: opening a FIFO without a writer blocks forever.
func TestReadFile_NamedPipeDoesNotBlock(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "pipe.yaml")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skipf("mkfifo unsupported: %v", err)
	}
	h := newHookFS()
	h.set(path, "x: 1\n")
	type result struct {
		c   *Config
		err error
	}
	done := make(chan result, 1)
	go func() {
		c, err := New(Options{Files: []string{path}, DisableEnv: true, ReadFile: h.read})
		done <- result{c, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatalf("New: %v", r.err)
		}
		if got := r.c.k.Int("x"); got != 1 {
			t.Errorf("x = %d, want 1 from the hook", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("New blocked on a named pipe despite the hook")
	}
}
