// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package config

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

var errHook = errors.New("hook failure")

// hookFS is a ReadFile hook over an in-memory map that counts calls per path.
// A path with an entry in errs fails; a path without bytes is fs.ErrNotExist.
type hookFS struct {
	mu    sync.Mutex
	files map[string][]byte
	errs  map[string]error
	calls map[string]int
}

func newHookFS() *hookFS {
	return &hookFS{files: map[string][]byte{}, errs: map[string]error{}, calls: map[string]int{}}
}

// read is the ReadFile hook.
func (h *hookFS) read(path string) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls[path]++
	if err := h.errs[path]; err != nil {
		return nil, err
	}
	b, ok := h.files[path]
	if !ok {
		return nil, &fs.PathError{Op: "open", Path: path, Err: fs.ErrNotExist}
	}
	return b, nil
}

// set stores the bytes served for path and clears any error for it.
func (h *hookFS) set(path, content string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.files[path] = []byte(content)
	delete(h.errs, path)
}

// failWith makes the next reads of path return err.
func (h *hookFS) failWith(path string, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.errs[path] = err
}

// count returns how often the hook ran for path.
func (h *hookFS) count(path string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.calls[path]
}

// writeFile stores content at path or fails the test.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestReadFile_HookBytesWinOverDisk loads the hook bytes, not the different bytes on disk.
func TestReadFile_HookBytesWinOverDisk(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "a.yaml")
	writeFile(t, path, "x: disk\n")
	h := newHookFS()
	h.set(path, "x: hook\n")
	c, err := New(Options{Files: []string{path}, DisableEnv: true, ReadFile: h.read})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got := c.k.String("x"); got != "hook" {
		t.Errorf("x = %q, want hook bytes", got)
	}
	if n := h.count(path); n != 1 {
		t.Errorf("hook called %d times, want exactly once", n)
	}
}

// TestReadFile_CalledOncePerFileAndPathNeedNotExist loads paths absent on disk with one hook call each.
func TestReadFile_CalledOncePerFileAndPathNeedNotExist(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.yaml"), filepath.Join(dir, "b.json")
	h := newHookFS()
	h.set(a, "x: 1\ny: a\n")
	h.set(b, `{"y": "b"}`)
	c, err := New(Options{Files: []string{a, b}, DisableEnv: true, ReadFile: h.read})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got := c.k.Int("x"); got != 1 {
		t.Errorf("x = %d, want 1 from a path absent on disk", got)
	}
	if got := c.k.String("y"); got != "b" {
		t.Errorf("y = %q, want later file b to win", got)
	}
	if h.count(a) != 1 || h.count(b) != 1 {
		t.Errorf("calls a=%d b=%d, want 1 each", h.count(a), h.count(b))
	}
	if _, serr := os.Stat(a); serr == nil {
		t.Error("test setup: a.yaml must not exist on disk")
	}
}

// TestReadFile_ReloadPathsGoThroughHook covers the watch and SIGHUP reload entry points.
func TestReadFile_ReloadPathsGoThroughHook(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.yaml"), filepath.Join(dir, "b.yaml")
	writeFile(t, a, "x: disk\n")
	h := newHookFS()
	h.set(a, "x: 1\n")
	h.set(b, "y: 1\n")
	c, err := New(Options{Files: []string{a, b}, DisableEnv: true, ReadFile: h.read})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// watch reload entry point: one file, one hook call.
	h.set(a, "x: 2\n")
	c.reload(a)
	if got := c.k.Int("x"); got != 2 {
		t.Errorf("after watch reload x = %d, want 2", got)
	}
	if h.count(a) != 2 || h.count(b) != 1 {
		t.Errorf("after watch reload calls a=%d b=%d, want 2 and 1", h.count(a), h.count(b))
	}

	// SIGHUP reload entry point: every file, one hook call each.
	h.set(a, "x: 3\n")
	h.set(b, "y: 3\n")
	c.reloadAll()
	if c.k.Int("x") != 3 || c.k.Int("y") != 3 {
		t.Errorf("after SIGHUP reload x=%d y=%d, want 3 and 3", c.k.Int("x"), c.k.Int("y"))
	}
	if h.count(a) != 3 || h.count(b) != 2 {
		t.Errorf("after SIGHUP reload calls a=%d b=%d, want 3 and 2", h.count(a), h.count(b))
	}
}

// TestReadFile_HookErrorSurfacedByNew keeps the hook error in the chain New returns.
func TestReadFile_HookErrorSurfacedByNew(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "a.yaml")
	h := newHookFS()
	h.failWith(path, errHook)
	_, err := New(Options{Files: []string{path}, DisableEnv: true, ReadFile: h.read})
	if !errors.Is(err, errHook) {
		t.Fatalf("New error = %v, want errors.Is hook failure", err)
	}
	if want := "config: read " + path + ": "; !strings.HasPrefix(err.Error(), want) {
		t.Errorf("error %q lacks wrapper prefix %q", err, want)
	}
}

// TestReadFile_RequiredMissing fails New with fs.ErrNotExist, with and without a hook.
func TestReadFile_RequiredMissing(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "a.yaml")
	tests := []struct {
		name string
		hook func(string) ([]byte, error)
	}{
		{"nil hook, absent on disk", nil},
		{"hook returns ErrNotExist", func(string) ([]byte, error) { return nil, fs.ErrNotExist }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := New(Options{Files: []string{path}, RequiredFiles: []string{path}, DisableEnv: true, ReadFile: tt.hook})
			if !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("New error = %v, want errors.Is fs.ErrNotExist", err)
			}
			if !strings.Contains(err.Error(), path) {
				t.Errorf("error %q does not name %q", err, path)
			}
		})
	}
}

// TestReadFile_RequiredNilHookAnyStatErrorFails treats any stat error on a required file as fatal.
func TestReadFile_RequiredNilHookAnyStatErrorFails(t *testing.T) {
	t.Parallel()
	blocker := filepath.Join(t.TempDir(), "plain")
	writeFile(t, blocker, "not a directory")
	path := filepath.Join(blocker, "a.yaml") // stat fails with ENOTDIR, not ErrNotExist
	if _, err := New(Options{Files: []string{path}, DisableEnv: true}); err != nil {
		t.Fatalf("optional file with a stat error must stay skipped: %v", err)
	}
	_, err := New(Options{Files: []string{path}, RequiredFiles: []string{path}, DisableEnv: true})
	if err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("New error = %v, want a wrapped stat error naming %q", err, path)
	}
}

// TestReadFile_RequiredNotInFilesIsValidationError refuses a RequiredFiles typo.
func TestReadFile_RequiredNotInFilesIsValidationError(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	opts := Options{
		Files:         []string{filepath.Join(dir, "a.yaml")},
		RequiredFiles: []string{filepath.Join(dir, "typo.yaml")},
		DisableEnv:    true,
	}
	if _, err := New(opts); err == nil || !strings.Contains(err.Error(), "typo.yaml") {
		t.Fatalf("New error = %v, want validation error naming typo.yaml", err)
	}
	if err := opts.validate(); err == nil {
		t.Error("validate accepted a RequiredFiles entry outside Files")
	}
}

// TestReadFile_ReloadHookErrorKeepsOldValueAndLogs keeps the old value when the hook fails on reload.
func TestReadFile_ReloadHookErrorKeepsOldValueAndLogs(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "a.yaml")
	h := newHookFS()
	h.set(path, "x: 1\n")
	var buf bytes.Buffer
	c, err := New(Options{
		Files: []string{path}, DisableEnv: true, ReadFile: h.read,
		Logger: slog.New(slog.NewTextHandler(&buf, nil)),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	h.failWith(path, errHook)
	c.reload(path)
	if got := c.k.Int("x"); got != 1 {
		t.Errorf("x = %d after failing reload, want old value 1", got)
	}
	if !strings.Contains(buf.String(), "config: reload failed") || !strings.Contains(buf.String(), "hook failure") {
		t.Errorf("log %q lacks the reload failure and its cause", buf.String())
	}
}

// TestReadFile_ReloadMissingRequiredKeepsOldValueAndLogs keeps the old value when a required file vanishes.
func TestReadFile_ReloadMissingRequiredKeepsOldValueAndLogs(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "a.yaml")
	h := newHookFS()
	h.set(path, "x: 1\n")
	var buf bytes.Buffer
	c, err := New(Options{
		Files: []string{path}, RequiredFiles: []string{path}, DisableEnv: true, ReadFile: h.read,
		Logger: slog.New(slog.NewTextHandler(&buf, nil)),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	h.mu.Lock()
	delete(h.files, path)
	h.mu.Unlock()
	c.reloadAll()
	if got := c.k.Int("x"); got != 1 {
		t.Errorf("x = %d after required file vanished, want old value 1", got)
	}
	if !strings.Contains(buf.String(), "config: reload failed") || !strings.Contains(buf.String(), "required file") {
		t.Errorf("log %q lacks the required-file reload failure", buf.String())
	}
}

// TestReadFile_OptionalMissingAndEmptyBoundaries yields no keys and no error for missing or empty files.
func TestReadFile_OptionalMissingAndEmptyBoundaries(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "a.yaml")
	tests := []struct {
		name string
		opts Options
	}{
		{"hook ErrNotExist on optional file is skipped", Options{ReadFile: func(string) ([]byte, error) { return nil, fs.ErrNotExist }}},
		{"hook empty bytes yields no keys", Options{ReadFile: func(string) ([]byte, error) { return []byte{}, nil }}},
		{"hook nil bytes yields no keys", Options{ReadFile: func(string) ([]byte, error) { return nil, nil }}},
		{"nil hook, no RequiredFiles, missing file skipped", Options{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			opts := tt.opts
			opts.Files, opts.DisableEnv = []string{path}, true
			c, err := New(opts)
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			if keys := c.k.Keys(); len(keys) != 0 {
				t.Errorf("keys = %v, want none", keys)
			}
		})
	}
}

// TestReadFile_RequiredPathCompareAfterClean matches entries that differ only in spelling.
func TestReadFile_RequiredPathCompareAfterClean(t *testing.T) {
	t.Parallel()
	absent := func(string) ([]byte, error) { return nil, fs.ErrNotExist }
	tests := []struct{ name, file, required string }{
		{"dot-slash required, plain file", "a.yaml", "./a.yaml"},
		{"plain required, dot-slash file", "./a.yaml", "a.yaml"},
		{"redundant dir segment", "d/../a.yaml", "a.yaml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := New(Options{
				Files: []string{tt.file}, RequiredFiles: []string{tt.required},
				DisableEnv: true, ReadFile: absent,
			})
			if !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("New error = %v, want required-file error matching fs.ErrNotExist", err)
			}
		})
	}
}

// TestReadFile_StartWatchRequiredMissing refuses to start the watch without a required file.
func TestReadFile_StartWatchRequiredMissing(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "a.yaml")
	c := &Config{opts: Options{Files: []string{path}, RequiredFiles: []string{path}, Watch: true}}
	stop, err := c.startWatch(t.Context())
	if !errors.Is(err, fs.ErrNotExist) || stop != nil {
		t.Fatalf("startWatch = (%p, %v), want nil stop and an fs.ErrNotExist error", stop, err)
	}
	c.opts.RequiredFiles = nil
	stop, err = c.startWatch(t.Context())
	if err != nil {
		t.Fatalf("startWatch with an optional missing file: %v", err)
	}
	stop()
}

// TestReload_VanishedOptionalFile pins the reload log of callers that set
// neither option: a watch event on a vanished file warns, SIGHUP skips it.
func TestReload_VanishedOptionalFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "a.yaml")
	writeFile(t, path, "x: 1\n")
	var buf bytes.Buffer
	c, err := New(Options{Files: []string{path}, DisableEnv: true, Logger: slog.New(slog.NewTextHandler(&buf, nil))})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	c.reloadAll()
	if buf.Len() != 0 {
		t.Errorf("SIGHUP reload logged %q, want nothing", buf.String())
	}
	c.reload(path)
	if !strings.Contains(buf.String(), "config: reload failed") {
		t.Errorf("watch reload logged %q, want a reload-failed record", buf.String())
	}
	if got := c.k.Int("x"); got != 1 {
		t.Errorf("x = %d, want old value 1", got)
	}
}
