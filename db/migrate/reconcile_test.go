// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package migrate_test

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/golang-migrate/migrate/v4/database"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/golusoris/golusoris/core/log"
	dbmigrate "github.com/golusoris/golusoris/db/migrate"
	dbpgx "github.com/golusoris/golusoris/db/pgx"
	pgtest "github.com/golusoris/golusoris/testutil/pg"
)

// duplicateRows gives the unique concurrent build of 2_index a row pair to fail on.
const duplicateRows = "CREATE TABLE cic_t (id int); INSERT INTO cic_t VALUES (1), (1);"

// concurrentIndexFS holds a table migration and a migration that only builds a unique index CONCURRENTLY.
func concurrentIndexFS(table string) fstest.MapFS {
	return fstest.MapFS{
		"migrations/1_table.up.sql":   {Data: []byte(table)},
		"migrations/1_table.down.sql": {Data: []byte("DROP TABLE cic_t;")},
		"migrations/2_index.up.sql": {Data: []byte(
			"-- built without blocking writes\nCREATE UNIQUE INDEX CONCURRENTLY cic_t_uq ON cic_t (id);\n")},
		"migrations/2_index.down.sql": {Data: []byte("DROP INDEX CONCURRENTLY cic_t_uq;")},
	}
}

// newMigrator opens a migrator over fsys and closes it with the test.
func newMigrator(t *testing.T, dsn string, fsys fstest.MapFS) *dbmigrate.Migrator {
	t.Helper()
	m, err := dbmigrate.New(dbmigrate.Options{FS: fsys}, dbpgx.Options{DSN: dsn}, log.New(log.Options{}))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m
}

// indexValid reports whether cic_t_uq exists and whether it is valid.
func indexValid(t *testing.T, pool *pgxpool.Pool) (exists, valid bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	err := pool.QueryRow(ctx, `SELECT count(*) > 0, coalesce(bool_and(i.indisvalid), false)
		FROM pg_index i WHERE i.indexrelid = to_regclass('cic_t_uq')`).Scan(&exists, &valid)
	if err != nil {
		t.Fatalf("inspect cic_t_uq: %v", err)
	}
	return exists, valid
}

// exec runs one statement on the verification pool.
func exec(t *testing.T, pool *pgxpool.Pool, sql string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	if _, err := pool.Exec(ctx, sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// interruptedBuild leaves version 2 dirty with an invalid cic_t_uq, as an interrupted concurrent build does.
func interruptedBuild(t *testing.T) (*dbmigrate.Migrator, *pgxpool.Pool) {
	t.Helper()
	dsn := pgtest.DSN(t)
	pool := openPool(t, dsn)
	m := newMigrator(t, dsn, concurrentIndexFS(duplicateRows))
	if err := m.Up(); err == nil {
		t.Fatal("Up over duplicate rows succeeded, want the unique build to fail")
	}
	if v, dirty, err := m.Version(); err != nil || v != 2 || !dirty {
		t.Fatalf("after failed build: v=%d dirty=%v err=%v, want 2,true", v, dirty, err)
	}
	if exists, valid := indexValid(t, pool); !exists || valid {
		t.Fatalf("after failed build: exists=%v valid=%v, want an invalid index", exists, valid)
	}
	exec(t, pool, "DELETE FROM cic_t a USING cic_t b WHERE a.ctid > b.ctid")
	return m, pool
}

// TestUpRepairsInterruptedConcurrentIndex: Up drops the invalid index, steps back and finishes the build.
func TestUpRepairsInterruptedConcurrentIndex(t *testing.T) {
	t.Parallel()
	m, pool := interruptedBuild(t)
	if err := m.Up(); err != nil {
		t.Fatalf("Up after interrupted build: %v", err)
	}
	if v, dirty, err := m.Version(); err != nil || v != 2 || dirty {
		t.Fatalf("after repair: v=%d dirty=%v err=%v, want 2,false", v, dirty, err)
	}
	if exists, valid := indexValid(t, pool); !exists || !valid {
		t.Fatalf("after repair: exists=%v valid=%v, want a valid index", exists, valid)
	}
}

// TestUpRepairWaitsForLockHolder: while another session holds the migration lock, Up leaves the dirty state alone.
// A held lock also pins the repair's lock id to the driver's: a different id would let the repair drop the index.
func TestUpRepairWaitsForLockHolder(t *testing.T) {
	t.Parallel()
	m, pool := interruptedBuild(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	defer conn.Release()
	var dbName, schema string
	if err = conn.QueryRow(ctx, "SELECT current_database(), current_schema()").Scan(&dbName, &schema); err != nil {
		t.Fatalf("database and schema: %v", err)
	}
	lockID, err := database.GenerateAdvisoryLockId(dbName, schema, "schema_migrations")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(ctx, "SELECT pg_advisory_lock($1)", lockID); err != nil {
		t.Fatalf("hold migration lock: %v", err)
	}
	if err = m.Up(); err == nil {
		t.Fatal("Up while another session holds the migration lock succeeded")
	}
	if exists, valid := indexValid(t, pool); !exists || valid {
		t.Fatalf("lock held: exists=%v valid=%v, want the invalid index left alone", exists, valid)
	}
	if _, err = conn.Exec(ctx, "SELECT pg_advisory_unlock($1)", lockID); err != nil {
		t.Fatalf("release migration lock: %v", err)
	}
}

// TestUpKeepsDirtyVersionWithValidIndex: a dirty version whose index is already valid stays for the operator.
func TestUpKeepsDirtyVersionWithValidIndex(t *testing.T) {
	t.Parallel()
	dsn := pgtest.DSN(t)
	pool := openPool(t, dsn)
	m := newMigrator(t, dsn, concurrentIndexFS("CREATE TABLE cic_t (id int);"))
	if err := m.Up(); err != nil {
		t.Fatalf("Up: %v", err)
	}
	exec(t, pool, "UPDATE schema_migrations SET dirty = true")
	if err := m.Up(); err == nil || !strings.Contains(err.Error(), "Dirty") {
		t.Fatalf("Up at a dirty version with a valid index = %v, want the dirty error", err)
	}
	if v, dirty, _ := m.Version(); v != 2 || !dirty {
		t.Fatalf("v=%d dirty=%v, want 2,true left alone", v, dirty)
	}
	if exists, valid := indexValid(t, pool); !exists || !valid {
		t.Fatalf("exists=%v valid=%v, want the valid index kept", exists, valid)
	}
}

// TestUpKeepsDirtyVersionOfOtherMigration: a dirty migration that does more than build indexes is not repaired.
func TestUpKeepsDirtyVersionOfOtherMigration(t *testing.T) {
	t.Parallel()
	dsn := pgtest.DSN(t)
	m := newMigrator(t, dsn, fstest.MapFS{
		"migrations/1_table.up.sql":   {Data: []byte("CREATE TABLE other_t (id int);")},
		"migrations/1_table.down.sql": {Data: []byte("DROP TABLE other_t;")},
		"migrations/2_fail.up.sql":    {Data: []byte("CREATE INDEX other_i ON other_t (id); SELECT 1/0;")},
		"migrations/2_fail.down.sql":  {Data: []byte("DROP INDEX other_i;")},
	})
	if err := m.Up(); err == nil {
		t.Fatal("Up of a failing migration succeeded")
	}
	if err := m.Up(); err == nil || !strings.Contains(err.Error(), "Dirty") {
		t.Fatalf("second Up = %v, want the dirty error", err)
	}
}

// lockedTableFS adds a column, which needs the lock a held row lock blocks.
var lockedTableFS = fstest.MapFS{
	"migrations/1_table.up.sql":    {Data: []byte("CREATE TABLE lt (id int); INSERT INTO lt VALUES (1);")},
	"migrations/1_table.down.sql":  {Data: []byte("DROP TABLE lt;")},
	"migrations/2_column.up.sql":   {Data: []byte("ALTER TABLE lt ADD COLUMN x int;")},
	"migrations/2_column.down.sql": {Data: []byte("ALTER TABLE lt DROP COLUMN x;")},
}

// holdRowLock locks the row of lt in an open transaction; the returned func releases it.
func holdRowLock(t *testing.T, pool *pgxpool.Pool) func() {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	release := func() {
		rctx, rcancel := context.WithTimeout(context.Background(), queryTimeout)
		defer rcancel()
		_ = tx.Rollback(rctx)
	}
	t.Cleanup(release)
	if _, err := tx.Exec(ctx, "SELECT id FROM lt FOR UPDATE"); err != nil {
		t.Fatalf("hold row lock: %v", err)
	}
	return release
}

// firstStep applies migration 1 only, through a migrator of its own.
func firstStep(t *testing.T, dsn string) {
	t.Helper()
	if err := newMigrator(t, dsn, lockedTableFS).Steps(1); err != nil {
		t.Fatalf("Steps(1): %v", err)
	}
}

// TestUpDefaultLockTimeout: with no lock_timeout in the DSN, a migration blocked by a held row lock fails with 55P03.
func TestUpDefaultLockTimeout(t *testing.T) {
	t.Parallel()
	dsn := pgtest.DSN(t)
	firstStep(t, dsn)
	release := holdRowLock(t, openPool(t, dsn))
	m := newMigrator(t, dsn, lockedTableFS)
	done := make(chan error, 1)
	go func() { done <- m.Up() }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "SQLSTATE 55P03") {
			t.Fatalf("Up behind a held row lock = %v, want lock timeout 55P03", err)
		}
	case <-time.After(90 * time.Second):
		release() // lets the blocked Up return, so the migrator closes at cleanup
		<-done
		t.Fatal("Up behind a held row lock still waiting after 90 s, want the 1min default lock_timeout")
	}
}

// TestUpDSNLockTimeoutZeroWaits: lock_timeout=0 in the DSN keeps waiting until the row lock is released.
func TestUpDSNLockTimeoutZeroWaits(t *testing.T) {
	t.Parallel()
	dsn := pgtest.DSN(t)
	firstStep(t, dsn)
	pool := openPool(t, dsn)
	release := holdRowLock(t, pool)
	m := newMigrator(t, dsn+"&lock_timeout=0", lockedTableFS)
	done := make(chan error, 1)
	go func() { done <- m.Up() }()
	select {
	case err := <-done:
		t.Fatalf("Up returned %v while the row lock was held, want it to wait", err)
	case <-time.After(3 * time.Second):
	}
	release()
	if err := <-done; err != nil {
		t.Fatalf("Up after the row lock was released: %v", err)
	}
}
