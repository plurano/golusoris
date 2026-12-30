// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package sqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"

	"github.com/plurano/golusoris/core/config"
	"github.com/plurano/golusoris/db/sqlite"
)

func discard() *slog.Logger { return slog.New(slog.DiscardHandler) }

// Windows CI runners outlast the 5s default on a cold open (#778); applications keep the default.
const testBusyTimeout = 30 * time.Second

func TestOpenFileWALRoundTrip(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "app.db")
	db, err := sqlite.Open(t.Context(), sqlite.Options{Path: path, BusyTimeout: testBusyTimeout}, discard())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	assertSQLitePragmas(t, t.Context(), db)
	assertSQLiteTableRoundTrip(t, t.Context(), db, path)
}

func assertSQLitePragmas(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	var mode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(mode, "wal") {
		t.Fatalf("journal_mode = %q, want wal", mode)
	}
	var fk int
	if err := db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil {
		t.Fatal(err)
	}
	if fk != 1 {
		t.Fatalf("foreign_keys = %d, want 1", fk)
	}
}

func assertSQLiteTableRoundTrip(t *testing.T, ctx context.Context, db *sql.DB, path string) {
	t.Helper()
	if _, err := db.ExecContext(ctx, "CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO t (name) VALUES (?), (?)", "a", "b"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM t").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("count = %d, want 2", n)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("database file not created: %v", err)
	}
}

func TestOpenPathWithURIDelimiters(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, file     string
		windowsInvalid bool
	}{
		{name: "fragment and escape", file: "app#tenant%3F1.db"},
		{name: "query", file: "app?tenant#1.db", windowsInvalid: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if tt.windowsInvalid && runtime.GOOS == "windows" {
				t.Skip("Windows reserves '?' in file names; TestDSNEscapesURIDelimiters covers its encoding")
			}
			path := filepath.Join(t.TempDir(), tt.file)
			db, err := sqlite.Open(t.Context(), sqlite.Options{Path: path, BusyTimeout: testBusyTimeout}, discard())
			if err != nil {
				t.Fatalf("Open: %v", err)
			}
			t.Cleanup(func() { _ = db.Close() })
			if _, err := db.ExecContext(t.Context(), "CREATE TABLE marker (id INTEGER)"); err != nil {
				t.Fatalf("create marker: %v", err)
			}
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("database path was not preserved: %v", err)
			}
		})
	}
}

func TestDSNEscapesURIDelimiters(t *testing.T) {
	t.Parallel()
	dsn := sqlite.Options{Path: "/data/app?tenant#1%3F.db"}.DSN()
	if want := "file:/data/app%3Ftenant%231%253F.db?"; !strings.HasPrefix(dsn, want) {
		t.Fatalf("DSN %q; want prefix %q", dsn, want)
	}
}

func TestOpenMemoryAndReadOnly(t *testing.T) {
	t.Parallel()
	mem, err := sqlite.Open(t.Context(), sqlite.Options{Path: sqlite.MemoryPath}, discard())
	if err != nil {
		t.Fatalf("Open memory: %v", err)
	}
	t.Cleanup(func() { _ = mem.Close() })
	if _, execErr := mem.ExecContext(t.Context(), "CREATE TABLE m (x INT)"); execErr != nil {
		t.Fatal(execErr)
	}
	// A second statement must see the table: the pool is pinned to one conn.
	if _, execErr := mem.ExecContext(t.Context(), "INSERT INTO m VALUES (1)"); execErr != nil {
		t.Fatalf("second statement lost the in-memory database: %v", execErr)
	}

	path := filepath.Join(t.TempDir(), "ro.db")
	rw, err := sqlite.Open(t.Context(), sqlite.Options{Path: path, DisableWAL: true, BusyTimeout: testBusyTimeout}, discard())
	if err != nil {
		t.Fatal(err)
	}
	if _, execErr := rw.ExecContext(t.Context(), "CREATE TABLE r (x INT)"); execErr != nil {
		t.Fatal(execErr)
	}
	if closeErr := rw.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	ro, err := sqlite.Open(t.Context(), sqlite.Options{Path: path, ReadOnly: true, DisableWAL: true, BusyTimeout: testBusyTimeout}, discard())
	if err != nil {
		t.Fatalf("Open read-only: %v", err)
	}
	t.Cleanup(func() { _ = ro.Close() })
	if _, err := ro.ExecContext(t.Context(), "INSERT INTO r VALUES (1)"); err == nil {
		t.Fatal("write on a read-only database must fail")
	}
}

func TestOpenErrors(t *testing.T) {
	t.Parallel()
	if _, err := sqlite.Open(t.Context(), sqlite.Options{}, discard()); !errors.Is(err, sqlite.ErrMissingPath) {
		t.Fatalf("empty path: got %v", err)
	}
	if _, err := sqlite.Open(t.Context(), sqlite.Options{Path: sqlite.MemoryPath}, nil); err == nil || !strings.Contains(err.Error(), "nil logger") {
		t.Fatalf("nil logger: got %v", err)
	}
	for name, opts := range map[string]sqlite.Options{
		"negative busy timeout": {Path: sqlite.MemoryPath, BusyTimeout: -time.Second},
		"negative pool size":    {Path: sqlite.MemoryPath, MaxOpenConns: -1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if db, err := sqlite.Open(t.Context(), opts, discard()); err == nil || db != nil {
				t.Fatalf("Open() = (%v, %v), want validation error", db, err)
			}
		})
	}
	missingDir := filepath.Join(t.TempDir(), "nope", "x.db")
	_, err := sqlite.Open(t.Context(), sqlite.Options{Path: missingDir}, discard())
	if err == nil {
		t.Fatal("expected error when the parent directory does not exist")
	}
	// sql.Open is lazy, so the failure surfaces when the first connection opens the file.
	if !strings.Contains(err.Error(), "db/sqlite: connect "+missingDir) ||
		!strings.Contains(err.Error(), "(database file absent, wal file absent)") {
		t.Fatalf("expected a connect error naming the disk state, got %v", err)
	}
}

// TestOpenTimeoutNamesStepAndDiskState pins #778: an open that runs out of
// time says which step it was in and how far the files on disk got.
func TestOpenTimeoutNamesStepAndDiskState(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "late.db")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := sqlite.Open(ctx, sqlite.Options{Path: path}, discard())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Open with a cancelled context = %v, want context.Canceled", err)
	}
	if !strings.Contains(err.Error(), "db/sqlite: connect "+path) ||
		!strings.Contains(err.Error(), "(database file absent, wal file absent)") {
		t.Fatalf("error does not name the step and disk state: %v", err)
	}
}

func TestDSN(t *testing.T) {
	t.Parallel()
	dsn := sqlite.Options{Path: "/tmp/x.db", Pragmas: []string{"synchronous(NORMAL)"}}.DSN()
	for _, want := range []string{"file:/tmp/x.db?", "busy_timeout%285000%29", "journal_mode%28WAL%29", "foreign_keys%281%29", "synchronous%28NORMAL%29"} {
		if !strings.Contains(dsn, want) {
			t.Errorf("DSN %q missing %q", dsn, want)
		}
	}
	if strings.Contains(sqlite.Options{Path: sqlite.MemoryPath}.DSN(), "journal_mode") {
		t.Error("WAL must not be requested for :memory:")
	}
	readOnly := sqlite.Options{Path: "/tmp/readonly.db", ReadOnly: true}.DSN()
	if !strings.Contains(readOnly, "mode=ro") || strings.Contains(readOnly, "journal_mode") {
		t.Error("read-only DSN must not try to change journal mode")
	}
	off := sqlite.Options{Path: "/tmp/y.db", DisableWAL: true, DisableForeignKeys: true}.DSN()
	if strings.Contains(off, "journal_mode") || strings.Contains(off, "foreign_keys") {
		t.Errorf("disabled pragmas leaked into DSN %q", off)
	}
}

func TestModule(t *testing.T) {
	t.Parallel()
	cfgPath := filepath.Join(t.TempDir(), "app.yaml")
	dbPath := filepath.ToSlash(filepath.Join(t.TempDir(), "mod.db"))
	cfgContent := "db:\n  sqlite:\n    path: " + dbPath + "\n    busy_timeout: " + testBusyTimeout.String() + "\n"
	if err := os.WriteFile(cfgPath, []byte(cfgContent), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.New(config.Options{Files: []string{cfgPath}})
	if err != nil {
		t.Fatal(err)
	}
	var db *sql.DB
	app := fxtest.New(t, fx.Supply(cfg, discard()), sqlite.Module, fx.Populate(&db))
	app.RequireStart()
	if pingErr := db.PingContext(t.Context()); pingErr != nil {
		t.Fatalf("ping via module: %v", pingErr)
	}
	var busyTimeout int
	if queryErr := db.QueryRowContext(t.Context(), "PRAGMA busy_timeout").Scan(&busyTimeout); queryErr != nil {
		t.Fatalf("query busy_timeout: %v", queryErr)
	}
	if busyTimeout != int(testBusyTimeout.Milliseconds()) {
		t.Fatalf("busy_timeout = %d, want %d", busyTimeout, int(testBusyTimeout.Milliseconds()))
	}
	app.RequireStop()
	if pingErr := db.PingContext(t.Context()); pingErr == nil {
		t.Fatal("database must be closed after fx stop")
	}

	emptyCfg, err := config.New(config.Options{Files: nil})
	if err != nil {
		t.Fatal(err)
	}
	bad := fx.New(fx.Supply(emptyCfg, discard()), sqlite.Module, fx.Populate(&db), fx.NopLogger)
	if !errors.Is(bad.Err(), sqlite.ErrMissingPath) {
		t.Fatalf("expected ErrMissingPath from fx construction, got %v", bad.Err())
	}
}
