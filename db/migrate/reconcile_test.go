// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package migrate_test

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/golang-migrate/migrate/v4/database/pgx/v5"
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

// indexValid reports whether the named index exists and whether it is valid.
func indexValid(t *testing.T, pool *pgxpool.Pool, index string) (exists, valid bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	err := pool.QueryRow(ctx, `SELECT count(*) > 0, coalesce(bool_and(i.indisvalid), false)
		FROM pg_index i WHERE i.indexrelid = to_regclass($1)`, index).Scan(&exists, &valid)
	if err != nil {
		t.Fatalf("inspect %s: %v", index, err)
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
func interruptedBuild(t *testing.T) (*dbmigrate.Migrator, *pgxpool.Pool, string) {
	t.Helper()
	return interruptedBuildAt(t, pgtest.DSN(t))
}

// interruptedBuildAt is interruptedBuild against a given DSN.
func interruptedBuildAt(t *testing.T, dsn string) (*dbmigrate.Migrator, *pgxpool.Pool, string) {
	t.Helper()
	pool := openPool(t, dsn)
	fsys := concurrentIndexFS(duplicateRows)
	// A next version whose down does not name the index keeps the repair possible.
	fsys["migrations/3_other.up.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE cic_other (id int);")}
	fsys["migrations/3_other.down.sql"] = &fstest.MapFile{Data: []byte("DROP TABLE cic_other;")}
	m := newMigrator(t, dsn, fsys)
	if err := m.Up(); err == nil {
		t.Fatal("Up over duplicate rows succeeded, want the unique build to fail")
	}
	if v, dirty, err := m.Version(); err != nil || v != 2 || !dirty {
		t.Fatalf("after failed build: v=%d dirty=%v err=%v, want 2,true", v, dirty, err)
	}
	if exists, valid := indexValid(t, pool, "cic_t_uq"); !exists || valid {
		t.Fatalf("after failed build: exists=%v valid=%v, want an invalid index", exists, valid)
	}
	exec(t, pool, "DELETE FROM cic_t a USING cic_t b WHERE a.ctid > b.ctid")
	return m, pool, dsn
}

// TestUpRepairsInterruptedConcurrentIndex: Up drops the invalid index, steps back and finishes the build.
func TestUpRepairsInterruptedConcurrentIndex(t *testing.T) {
	t.Parallel()
	m, pool, _ := interruptedBuild(t)
	if err := m.Up(); err != nil {
		t.Fatalf("Up after interrupted build: %v", err)
	}
	if v, dirty, err := m.Version(); err != nil || v != 3 || dirty {
		t.Fatalf("after repair: v=%d dirty=%v err=%v, want 3,false", v, dirty, err)
	}
	if exists, valid := indexValid(t, pool, "cic_t_uq"); !exists || !valid {
		t.Fatalf("after repair: exists=%v valid=%v, want a valid index", exists, valid)
	}
}

// TestUpResumesRepairAfterFailedStepBack: the drop commits, the step back fails once; the progress marker lets the
// next Up finish the repair although no invalid index is left as evidence.
func TestUpResumesRepairAfterFailedStepBack(t *testing.T) {
	t.Parallel()
	m, pool, _ := interruptedBuild(t)
	failStepBackOnce(t, m, pool)
	if err := m.Up(); err != nil {
		t.Fatalf("Up after the step back works again: %v", err)
	}
	if v, dirty, err := m.Version(); err != nil || v != 3 || dirty {
		t.Fatalf("after resumed repair: v=%d dirty=%v err=%v, want 3,false", v, dirty, err)
	}
	if exists, valid := indexValid(t, pool, "cic_t_uq"); !exists || !valid {
		t.Fatalf("after resumed repair: exists=%v valid=%v, want a valid index", exists, valid)
	}
	if marker := tableComment(t, pool); marker != nil {
		t.Fatalf("progress marker after repair = %q, want none", *marker)
	}
}

// TestUpClearsStaleMarkerAfterForce: a failed repair leaves its marker; after the operator forces a clean
// version, the next Up clears it, so it can never vouch for a later dirty state.
func TestUpClearsStaleMarkerAfterForce(t *testing.T) {
	t.Parallel()
	m, pool, _ := interruptedBuild(t)
	failStepBackOnce(t, m, pool)
	if marker := tableComment(t, pool); marker == nil || *marker != "golusoris-repair 2" {
		t.Fatalf("after failed step back: marker %v, want golusoris-repair 2", marker)
	}
	if err := m.Force(1); err != nil {
		t.Fatalf("Force(1): %v", err)
	}
	if err := m.Up(); err != nil {
		t.Fatalf("Up after Force: %v", err)
	}
	if marker := tableComment(t, pool); marker != nil {
		t.Fatalf("marker after Force and Up = %q, want none", *marker)
	}
}

// TestUpKeepsOperatorTableComment: a comment of the operator's on the migrations table is never overwritten;
// the repair stands down and the dirty error stays.
func TestUpKeepsOperatorTableComment(t *testing.T) {
	t.Parallel()
	m, pool, _ := interruptedBuild(t)
	exec(t, pool, "COMMENT ON TABLE schema_migrations IS 'owned by ops'")
	if err := m.Up(); err == nil || !strings.Contains(err.Error(), "Dirty") {
		t.Fatalf("Up with an operator comment = %v, want the dirty error", err)
	}
	if comment := tableComment(t, pool); comment == nil || *comment != "owned by ops" {
		t.Fatalf("table comment = %v, want the operator's kept", comment)
	}
	if exists, valid := indexValid(t, pool, "cic_t_uq"); !exists || valid {
		t.Fatalf("exists=%v valid=%v, want the invalid index left alone", exists, valid)
	}
}

// failStepBackOnce runs Up while a trigger refuses the step back's insert: the drop commits, the step back fails.
func failStepBackOnce(t *testing.T, m *dbmigrate.Migrator, pool *pgxpool.Pool) {
	t.Helper()
	exec(t, pool, `CREATE FUNCTION cic_refuse() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN RAISE EXCEPTION 'step back refused'; END $$`)
	exec(t, pool, "CREATE TRIGGER cic_refuse BEFORE INSERT ON schema_migrations FOR EACH ROW EXECUTE FUNCTION cic_refuse()")
	if err := m.Up(); err == nil || !strings.Contains(err.Error(), "step back refused") {
		t.Fatalf("Up with a refused step back = %v, want the step back error", err)
	}
	if exists, _ := indexValid(t, pool, "cic_t_uq"); exists {
		t.Fatal("refused step back: cic_t_uq still there, want it dropped before the step back")
	}
	exec(t, pool, "DROP TRIGGER cic_refuse ON schema_migrations")
}

// tableComment returns the comment on schema_migrations, nil when there is none.
func tableComment(t *testing.T, pool *pgxpool.Pool) *string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	var comment *string
	if err := pool.QueryRow(ctx, "SELECT obj_description('schema_migrations'::regclass, 'pg_class')").Scan(&comment); err != nil {
		t.Fatalf("read schema_migrations comment: %v", err)
	}
	return comment
}

// TestUpRepairWaitsForLockHolder: while golang-migrate's own driver holds the migration lock, Up leaves the dirty
// state alone. Holding the lock through the driver pins the repair's lock id to the driver's, also for a DSN without
// a database path, where the driver falls back to current_database().
func TestUpRepairWaitsForLockHolder(t *testing.T) {
	t.Parallel()
	for name, pathless := range map[string]bool{"database path": false, "no database path": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			u, err := url.Parse(pgtest.DSN(t))
			if err != nil {
				t.Fatal(err)
			}
			if pathless {
				u.Path = "" // pgtest's database is named after its user, so the DSN still reaches it
			}
			m, pool, _ := interruptedBuildAt(t, u.String())
			holdDriverLock(t, *u)
			if err = m.Up(); err == nil {
				t.Fatal("Up while the driver holds the migration lock succeeded")
			}
			if exists, valid := indexValid(t, pool, "cic_t_uq"); !exists || valid {
				t.Fatalf("lock held: exists=%v valid=%v, want the invalid index left alone", exists, valid)
			}
		})
	}
}

// holdDriverLock takes the migration lock through golang-migrate's pgx/v5 driver until the test ends.
func holdDriverLock(t *testing.T, u url.URL) {
	t.Helper()
	u.Scheme = "pgx5"
	holder, err := (&pgx.Postgres{}).Open(u.String())
	if err != nil {
		t.Fatalf("open driver: %v", err)
	}
	t.Cleanup(func() { _ = holder.Unlock(); _ = holder.Close() })
	if err = holder.Lock(); err != nil {
		t.Fatalf("hold migration lock: %v", err)
	}
}

// TestUpKeepsDirtyVersionAfterFailedDown: a failed down of version 3 leaves version 2 dirty without an invalid index;
// that is no interrupted build of 2, so Up keeps the dirty error instead of replaying 2 and 3.
func TestUpKeepsDirtyVersionAfterFailedDown(t *testing.T) {
	t.Parallel()
	dsn := pgtest.DSN(t)
	pool := openPool(t, dsn)
	fsys := concurrentIndexFS("CREATE TABLE cic_t (id int);")
	fsys["migrations/3_audit.up.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE cic_audit (n int); INSERT INTO cic_audit VALUES (1);")}
	fsys["migrations/3_audit.down.sql"] = &fstest.MapFile{Data: []byte("DROP INDEX cic_t_uq; SELECT 1/0;")}
	m := newMigrator(t, dsn+"&x-multi-statement=true", fsys)
	if err := m.Up(); err != nil {
		t.Fatalf("Up: %v", err)
	}
	if err := m.Steps(-1); err == nil {
		t.Fatal("failing down succeeded")
	}
	if v, dirty, _ := m.Version(); v != 2 || !dirty {
		t.Fatalf("after failed down: v=%d dirty=%v, want 2,true", v, dirty)
	}
	if exists, _ := indexValid(t, pool, "cic_t_uq"); exists {
		t.Fatal("failed down kept cic_t_uq, want it dropped by its first statement")
	}
	if err := m.Up(); err == nil || !strings.Contains(err.Error(), "Dirty") {
		t.Fatalf("Up after failed down = %v, want the dirty error", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM cic_audit").Scan(&n); err != nil || n != 1 {
		t.Fatalf("cic_audit rows = %d, %v; want 1 (migration 3 not replayed)", n, err)
	}
}

// TestUpKeepsDirtyVersionAfterInterruptedConcurrentDrop: version 3's down drops the index CONCURRENTLY and times
// out after PostgreSQL committed the index invalid; version 2 is dirty with an invalid index, but the next down names
// it, so Up keeps the dirty error instead of replaying 2 and 3.
func TestUpKeepsDirtyVersionAfterInterruptedConcurrentDrop(t *testing.T) {
	t.Parallel()
	for name, down := range map[string]string{
		"plain":                    "DROP INDEX CONCURRENTLY cic_t_uq;",
		"comment ended by bare CR": "-- revert version 3\rDROP INDEX CONCURRENTLY cic_t_uq;",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			keepsDirtyAfterInterruptedDrop(t, down)
		})
	}
}

// keepsDirtyAfterInterruptedDrop runs the interrupted-drop scenario with the given version 3 down body.
func keepsDirtyAfterInterruptedDrop(t *testing.T, down string) {
	t.Helper()
	m, pool := interruptedDrop(t, down)
	if v, dirty, _ := m.Version(); v != 2 || !dirty {
		t.Fatalf("after interrupted drop: v=%d dirty=%v, want 2,true", v, dirty)
	}
	if exists, valid := indexValid(t, pool, "cic_t_uq"); !exists || valid {
		t.Fatalf("after interrupted drop: exists=%v valid=%v, want an invalid index", exists, valid)
	}
	if err := m.Up(); err == nil || !strings.Contains(err.Error(), "Dirty") {
		t.Fatalf("Up after interrupted drop = %v, want the dirty error", err)
	}
	if exists, _ := indexValid(t, pool, "cic_t_uq"); !exists {
		t.Fatal("Up dropped cic_t_uq, want it left for the operator")
	}
}

// interruptedDrop applies 1-3, then times out version 3's concurrent drop behind an open reader of cic_t.
func interruptedDrop(t *testing.T, down string) (*dbmigrate.Migrator, *pgxpool.Pool) {
	t.Helper()
	dsn := pgtest.DSN(t)
	pool := openPool(t, dsn)
	fsys := concurrentIndexFS("CREATE TABLE cic_t (id int); INSERT INTO cic_t VALUES (1);")
	fsys["migrations/3_audit.up.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE cic_audit (n int); INSERT INTO cic_audit VALUES (1);")}
	fsys["migrations/3_audit.down.sql"] = &fstest.MapFile{Data: []byte(down)}
	m := newMigrator(t, dsn+"&lock_timeout=1s", fsys)
	if err := m.Up(); err != nil {
		t.Fatalf("Up: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	if _, err = tx.Exec(ctx, "SELECT id FROM cic_t"); err != nil {
		t.Fatalf("hold table reader: %v", err)
	}
	if err = m.Steps(-1); err == nil {
		t.Fatal("down behind an open reader succeeded, want the concurrent drop to time out")
	}
	if err = tx.Rollback(ctx); err != nil {
		t.Fatalf("release reader: %v", err)
	}
	return m, pool
}

// TestUpRepairsIndexInTableSchema: the invalid index lives in the indexed table's schema, the migrations table has
// a mixed-case name; the repair finds both.
func TestUpRepairsIndexInTableSchema(t *testing.T) {
	t.Parallel()
	dsn := pgtest.DSN(t)
	pool := openPool(t, dsn)
	fsys := fstest.MapFS{
		"migrations/1_table.up.sql": {Data: []byte(
			"CREATE SCHEMA cic_s; CREATE TABLE cic_s.cic_t (id int); INSERT INTO cic_s.cic_t VALUES (1), (1);")},
		"migrations/1_table.down.sql": {Data: []byte("DROP SCHEMA cic_s CASCADE;")},
		"migrations/2_index.up.sql":   {Data: []byte(`CREATE UNIQUE INDEX CONCURRENTLY "Cic_Uq" ON cic_s.cic_t (id);`)},
		"migrations/2_index.down.sql": {Data: []byte(`DROP INDEX CONCURRENTLY cic_s."Cic_Uq";`)},
	}
	m := newMigrator(t, dsn+"&x-migrations-table=CicMigrations", fsys)
	if err := m.Up(); err == nil {
		t.Fatal("Up over duplicate rows succeeded, want the unique build to fail")
	}
	exec(t, pool, "DELETE FROM cic_s.cic_t a USING cic_s.cic_t b WHERE a.ctid > b.ctid")
	if err := m.Up(); err != nil {
		t.Fatalf("Up after interrupted build: %v", err)
	}
	if v, dirty, err := m.Version(); err != nil || v != 2 || dirty {
		t.Fatalf("after repair: v=%d dirty=%v err=%v, want 2,false", v, dirty, err)
	}
	if exists, valid := indexValid(t, pool, `cic_s."Cic_Uq"`); !exists || !valid {
		t.Fatalf("after repair: exists=%v valid=%v, want a valid index", exists, valid)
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
	if exists, valid := indexValid(t, pool, "cic_t_uq"); !exists || !valid {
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
