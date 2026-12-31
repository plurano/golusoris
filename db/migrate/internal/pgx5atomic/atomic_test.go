// SPDX-FileCopyrightText: 2016 Matthias Kadenbach <https://github.com/mattes/migrate>
// SPDX-FileCopyrightText: 2018 Dale Hui <https://github.com/golang-migrate/migrate>
// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: MIT

package pgx5atomic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	pgtest "github.com/golusoris/golusoris/testutil/pg"
)

// atomicOpt turns the atomic step on in a driver URL.
const atomicOpt = "x-atomic-step=true"

// TestHasAtomicStepMarker checks which migration bodies carry the atomic-step marker.
func TestHasAtomicStepMarker(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		body string
		want bool
	}{
		{"first line", "-- migrate:atomic-step\nCREATE TABLE t (id int);", true},
		{"after license comments", "-- SPDX-License-Identifier: MIT\n\n-- migrate:atomic-step\nSELECT 1;", true},
		{"indented", "   -- migrate:atomic-step   \nSELECT 1;", true},
		{"absent", "-- other\nSELECT 1;", false},
		{"after a statement", "SELECT 1;\n-- migrate:atomic-step\n", false},
		{"suffix text", "-- migrate:atomic-step please\nSELECT 1;", false},
		{"empty", "", false},
		{"after line 255", strings.Repeat("-- l\n", 300) + "-- migrate:atomic-step\nSELECT 1;", true},
		{"carriage returns", "-- hdr\r-- migrate:atomic-step\rSELECT 1;", true},
		{"crlf", "-- hdr\r\n-- migrate:atomic-step\r\nSELECT 1;", true},
		{"end of body", "-- hdr\n-- migrate:atomic-step", true},
		{"after block comment", "/* SPDX-License-Identifier: MIT */\n-- migrate:atomic-step\nSELECT 1;", true},
		{"after multi-line block comment", "/*\n * licence\n */\n\n-- migrate:atomic-step\nSELECT 1;", true},
		{"after nested block comment", "/* a /* b */ c */\n-- migrate:atomic-step\nSELECT 1;", true},
		{"carriage return after block comment", "/* hdr */\r-- migrate:atomic-step\rSELECT 1;", true},
		{"inside block comment", "/*\n-- migrate:atomic-step\n*/\nSELECT 1;", false},
		{"block comment before marker on its line", "/* x */ -- migrate:atomic-step\nSELECT 1;", false},
		{"after block and line comment on one line", "/* x */ -- note\n-- migrate:atomic-step\nSELECT 1;", true},
		{"unterminated block comment", "/* x\n-- migrate:atomic-step\n", false},
		{"after statement on a later line", "-- hdr\nSELECT 1;\n-- migrate:atomic-step\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := hasAtomicStepMarker(tc.body); got != tc.want {
				t.Fatalf("hasAtomicStepMarker = %v, want %v", got, tc.want)
			}
		})
	}
}

type txControlCase struct {
	name    string
	body    string
	want    string
	wantErr bool
}

// TestTopLevelTxControl checks which leading keywords escape SQL quoting and nesting.
func TestTopLevelTxControl(t *testing.T) {
	t.Parallel()
	checkTxControl(t, []txControlCase{
		{"one byte over scan limit", "COMMIT;" + strings.Repeat(" ", maxLexBytes+1-len("COMMIT;")), "", true},
		{"plain ddl", "CREATE TABLE t (id int); ALTER TABLE t ADD COLUMN x int;", "", false},
		{"begin", "BEGIN; CREATE TABLE t (id int); COMMIT;", "BEGIN", false},
		{"commit late", "CREATE TABLE t (id int);\ncommit;", "COMMIT", false},
		{"start transaction", "start transaction; SELECT 1;", "START", false},
		{"end", "SELECT 1; END;", "END", false},
		{"rollback", "SELECT 1; ROLLBACK", "ROLLBACK", false},
		{"abort", "ABORT;", "ABORT", false},
		{"savepoint", "SELECT 1; SAVEPOINT s1;", "SAVEPOINT", false},
		{"release", "RELEASE SAVEPOINT s1;", "RELEASE", false},
		{"vertical tab before commit", "SELECT 1;\vCOMMIT;", "COMMIT", false},
		{"prepare transaction after vertical tab", "PREPARE\vTRANSACTION 'x';", "PREPARE TRANSACTION", false},
		{"line comment ends at carriage return", "SELECT 1; -- c\rCOMMIT;", "COMMIT", false},
		{"prepare transaction after carriage return comment", "PREPARE -- c\rTRANSACTION 'x';", "PREPARE TRANSACTION", false},
		{"keyword inside carriage return comment", "-- COMMIT;\rSELECT 1;", "", false},
		{"vertical tab inside string", "SELECT 'a;\vCOMMIT';", "", false},
		{"do block", "DO $$\nBEGIN\n  PERFORM 1;\nEND\n$$;", "", false},
		{"tagged dollar", "DO $body$ BEGIN COMMIT; END $body$;", "", false},
		{"line comment", "-- BEGIN;\nSELECT 1;", "", false},
		{"block comment nested", "/* a /* BEGIN; */ COMMIT; */ SELECT 1;", "", false},
		{"string", "SELECT 'x; COMMIT; y';", "", false},
		{"string doubled quote", "SELECT 'it''s; COMMIT';", "", false},
		{"escape string", "SELECT E'a\\'; COMMIT;';", "", false},
		{"doubled quote in escape string", `SELECT E'x''\'; COMMIT; --'`, "", false},
		{"quoted identifier", `CREATE TABLE "begin" (id int); SELECT "x;commit";`, "", false},
		{"keyword as column", "SELECT 1 AS commit;", "", false},
		{"parameter dollar", "PREPARE q(int) AS SELECT $1; COMMIT;", "COMMIT", false},
		{"digit starts no dollar tag", "SELECT $1$; COMMIT; $1$", "COMMIT", false},
		{"dollar inside identifiers", "CREATE TABLE a$t$ (id int); COMMIT; CREATE TABLE b$t$ (id int);", "COMMIT", false},
		{"dollar identifier alone", "CREATE TABLE a$t$ (id int);", "", false},
		{"dollar identifier before quote", "SELECT x$e'a\\'; COMMIT; --';", "COMMIT", false},
		{"begin atomic body", "CREATE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC SELECT 1; END;", "", false},
		{"begin atomic then commit", "CREATE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC SELECT 1; END; COMMIT;", "COMMIT", false},
		{"begin atomic lower case", "create procedure p() language sql begin atomic insert into t values (1); insert into t values (2); end;", "", false},
		{"begin atomic empty then end", "CREATE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC END; end;", "END", false},
		{"begin atomic case end", "CREATE FUNCTION f(x int) RETURNS int LANGUAGE sql BEGIN ATOMIC SELECT CASE WHEN x > 0 THEN 1 ELSE 0 END AS c; END; ROLLBACK;", "ROLLBACK", false},
		{"case end outside body", "SELECT CASE WHEN true THEN 1 END AS c; END;", "END", false},
		{"unclosed case ends at semicolon", "SELECT CASE; END;", "END", false},
		{"commit inside atomic body", "CREATE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC SELECT 1; COMMIT; END;", "COMMIT", false},
		{"begin atomic at statement start", "BEGIN ATOMIC; SELECT 1;", "BEGIN", false},
		{"begin atomic as select columns", "CREATE TABLE atomic_probe(id int); SELECT begin atomic FROM (VALUES (1)) AS t(begin); END; SELECT 1/0;", "END", false},
		{"end alias inside atomic body", "CREATE FUNCTION atomic_alias() RETURNS int LANGUAGE SQL BEGIN ATOMIC SELECT 1 AS end; END;", "", false},
		{"end label and qualified end inside body", "CREATE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC SELECT 1 end; SELECT t.end FROM t; END;", "", false},
		{"or replace begin atomic body", "CREATE OR REPLACE PROCEDURE p() LANGUAGE sql BEGIN ATOMIC SELECT 1; END;", "", false},
		{"begin atomic inside parentheses", "CREATE FUNCTION f(begin atomic) RETURNS int LANGUAGE sql RETURN 1; END;", "END", false},
		{"routine head ends at semicolon", "CREATE FUNCTION f() RETURNS int LANGUAGE sql RETURN 1; SELECT begin atomic FROM (VALUES (1)) AS t(begin); END;", "END", false},
		{"unterminated string", "SELECT 'x;", "", true},
		{"unterminated comment", "/* x", "", true},
		{"unterminated dollar", "DO $$ BEGIN", "", true},
		{"empty", "", "", false},
	})
}

// TestTopLevelTxControlPrepare covers PREPARE TRANSACTION 'gid' against a
// prepared statement named transaction (PostgreSQL TransactionStmt, PrepareStmt).
func TestTopLevelTxControlPrepare(t *testing.T) {
	t.Parallel()
	checkTxControl(t, []txControlCase{
		{"prepare transaction", "PREPARE TRANSACTION 'x';", "PREPARE TRANSACTION", false},
		{"prepare statement", "PREPARE q AS SELECT 1; DEALLOCATE q;", "", false},
		{"prepare transaction after block comment", "CREATE TABLE p (id int); PREPARE/* c */TRANSACTION 'p';", "PREPARE TRANSACTION", false},
		{"prepare transaction after nested comment", "PREPARE /* a /* b */ c */ TRANSACTION 'x';", "PREPARE TRANSACTION", false},
		{"prepare transaction after line comment", "PREPARE -- c\nTRANSACTION 'x';", "PREPARE TRANSACTION", false},
		{"prepare statement after comment", "PREPARE /* c */ q AS SELECT 1;", "", false},
		{"prepare unterminated comment", "PREPARE /* x", "", true},
		{"prepare lookahead stops at semicolon", "PREPARE;\nTRANSACTION;", "", false},
		{"dollar statement name", "PREPARE transaction$plan AS SELECT 1;", "", false},
		{"statement named transaction", "PREPARE transaction AS SELECT 1;", "", false},
		{"statement named transaction with types", "PREPARE transaction(int) AS SELECT $1;", "", false},
		{"statement named transaction space before types", "PREPARE transaction (int) AS SELECT $1;", "", false},
		{"statement named transaction after comment", "PREPARE transaction /* c */ AS SELECT 1;", "", false},
		{"statement named transaction then commit", "PREPARE transaction AS SELECT 1; COMMIT;", "COMMIT", false},
		{"prepare transaction dollar gid", "PREPARE TRANSACTION $$x$$;", "PREPARE TRANSACTION", false},
		{"prepare transaction escape gid", "PREPARE TRANSACTION E'x';", "PREPARE TRANSACTION", false},
		{"prepare transaction without gid", "PREPARE TRANSACTION;", "PREPARE TRANSACTION", false},
		{"prepare transaction unterminated comment", "PREPARE TRANSACTION /* gid", "PREPARE TRANSACTION", false},
	})
}

// TestTopLevelTxControlStringContinuation follows PostgreSQL 17 scan.l quotecontinue.
func TestTopLevelTxControlStringContinuation(t *testing.T) {
	t.Parallel()
	checkTxControl(t, []txControlCase{
		{"continued E string hides commit", "SELECT E'x'\n'a\\'text';\nCOMMIT;\nSELECT 'tail'; --'\n", "COMMIT", false},
		{"continued E string keeps escapes", "SELECT E'x'\n'a\\'; COMMIT; --';", "", false},
		{"continued E string across comments", "SELECT E'x' -- note\r\n\t -- c\r 'a\\'; COMMIT; --';", "", false},
		{"continued plain string keeps backslash literal", "SELECT 'x'\n'a\\'; COMMIT; --'", "COMMIT", false},
		{"string without newline does not continue", "SELECT E'x' 'a\\'; COMMIT; --'", "COMMIT", false},
	})
}

// checkTxControl runs each case through topLevelTxControl as a parallel subtest.
func checkTxControl(t *testing.T, cases []txControlCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := topLevelTxControl(tc.body)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Fatalf("keyword = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestCallContextsCarryDeadline checks that step and bookkeeping contexts always carry a deadline.
func TestCallContextsCarryDeadline(t *testing.T) {
	t.Parallel()
	step := (*Postgres).atomicContext
	call := (*Postgres).callContext
	cases := []struct {
		name    string
		timeout time.Duration
		ctxOf   func(*Postgres) (context.Context, context.CancelFunc)
		want    time.Duration
	}{
		{"step unset", 0, step, defaultStepTimeout},
		{"step negative", -time.Second, step, defaultStepTimeout},
		{"step set", 3 * time.Second, step, 3 * time.Second},
		{"call unset", 0, call, migrate.DefaultLockTimeout},
		{"call negative", -time.Second, call, migrate.DefaultLockTimeout},
		{"call set", 3 * time.Second, call, 3 * time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := tc.ctxOf(&Postgres{config: &Config{StatementTimeout: tc.timeout}})
			defer cancel()
			deadline, ok := ctx.Deadline()
			if !ok {
				t.Fatal("context has no deadline")
			}
			if left := time.Until(deadline); left <= tc.want/2 || left > tc.want {
				t.Fatalf("deadline in %v, want (%v, %v]", left, tc.want/2, tc.want)
			}
		})
	}
}

// TestComputeLineFromPosBounds checks that positions outside the text report not ok.
func TestComputeLineFromPosBounds(t *testing.T) {
	t.Parallel()
	for _, pos := range []int{-3, 99} {
		if _, _, ok := computeLineFromPos("ab\ncd", pos); ok {
			t.Fatalf("pos %d: ok = true, want false", pos)
		}
	}
}

// TestOpenParseErrorHidesURL checks that a URL parse error does not show the password.
func TestOpenParseErrorHidesURL(t *testing.T) {
	t.Parallel()
	drv, err := (&Postgres{}).Open("pgx5://u:hunter2@%zz/db")
	if err == nil {
		_ = drv.Close()
		t.Fatal("Open: no error for an unparsable url")
	}
	if !errors.Is(err, errParseURL) || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("Open err = %v, want errParseURL without the password", err)
	}
}

// TestComputeLineFromPos checks the line and column computed for PostgreSQL error positions.
func TestComputeLineFromPos(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		input     string
		pos       int
		line, col uint
	}{
		{"SELECT *\nFROM foo", 15, 2, 6},
		{"SELECT *\n\nFROM foo", 16, 3, 6},
		{"SELECT *\r\nFROMM foo", 10, 2, 1},
		{"SELECT *\nFROM foo", 17, 2, 8},
		{"SELECT 1", 3, 1, 3},
	} {
		line, col, ok := computeLineFromPos(tc.input, tc.pos)
		if !ok || line != tc.line || col != tc.col {
			t.Fatalf("%q pos %d: got (%d, %d, %v), want (%d, %d, true)", tc.input, tc.pos, line, col, ok, tc.line, tc.col)
		}
	}
}

// atomicDSN starts a fresh Postgres container; it skips under -short or without Docker.
func atomicDSN(t *testing.T) string {
	t.Helper()
	return pgtest.DSN(t)
}

const auditDDL = `
DROP TABLE IF EXISTS schema_migrations, version_log, t1, t2 CASCADE;
CREATE TABLE schema_migrations (version bigint NOT NULL PRIMARY KEY, dirty boolean NOT NULL);
CREATE TABLE version_log (seq bigserial PRIMARY KEY, version bigint, dirty boolean);
CREATE FUNCTION log_version() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN INSERT INTO version_log (version, dirty) VALUES (NEW.version, NEW.dirty); RETURN NEW; END $$;
CREATE TRIGGER log_version AFTER INSERT ON schema_migrations FOR EACH ROW EXECUTE FUNCTION log_version();
`

// resetDB opens dsn and recreates the migrations table with a trigger that logs every version row.
func resetDB(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := sql.Open("pgx/v5", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec("DROP FUNCTION IF EXISTS log_version() CASCADE;" + auditDDL); err != nil {
		t.Fatal(err)
	}
	return db
}

// newMigrate builds a migrate instance over files on the atomic driver for dsn and query.
func newMigrate(t *testing.T, dsn, query string, files fstest.MapFS) *migrate.Migrate {
	t.Helper()
	src, err := iofs.New(files, ".")
	if err != nil {
		t.Fatal(err)
	}
	drv, err := (&Postgres{}).Open(driverURL(dsn, query))
	if err != nil {
		t.Fatal(err)
	}
	m, err := migrate.NewWithInstance("iofs", src, "pgx5", drv)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = m.Close() })
	return m
}

// driverURL turns a postgres:// DSN into the pgx5 driver URL with query added.
func driverURL(dsn, query string) string {
	u := "pgx5" + strings.TrimPrefix(dsn, "postgres")
	if query == "" {
		return u
	}
	if strings.Contains(u, "?") {
		return u + "&" + query
	}
	return u + "?" + query
}

// versionRow returns the single row of schema_migrations.
func versionRow(t *testing.T, db *sql.DB) (int, bool) {
	t.Helper()
	var v int
	var dirty bool
	if err := db.QueryRow("SELECT version, dirty FROM schema_migrations").Scan(&v, &dirty); err != nil {
		t.Fatal(err)
	}
	return v, dirty
}

// versionLog returns the logged version rows in insert order.
func versionLog(t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, err := db.Query("SELECT version, dirty FROM version_log ORDER BY seq")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Error(err)
		}
	}()
	var out []string
	for rows.Next() {
		var v int
		var dirty bool
		if err := rows.Scan(&v, &dirty); err != nil {
			t.Fatal(err)
		}
		mark := "f"
		if dirty {
			mark = "t"
		}
		out = append(out, strconv.Itoa(v)+","+mark)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, " ")
}

// tableExists reports whether the named table exists.
func tableExists(t *testing.T, db *sql.DB, name string) bool {
	t.Helper()
	var ok bool
	if err := db.QueryRow("SELECT to_regclass($1) IS NOT NULL", name).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	return ok
}

const marker = "-- SPDX-License-Identifier: MIT\n-- migrate:atomic-step\n"

func baseFiles() fstest.MapFS {
	return fstest.MapFS{
		"1_one.up.sql":   {Data: []byte("CREATE TABLE t1 (id int);")},
		"1_one.down.sql": {Data: []byte("DROP TABLE t1;")},
	}
}

// TestAtomicStepIntegration runs marked and unmarked migrations through Up and checks each case's version rows and errors.
//
//nolint:paralleltest // cases share one container database in turn
func TestAtomicStepIntegration(t *testing.T) {
	dsn := atomicDSN(t)
	cases := []struct {
		name     string
		query    string
		up2      string
		wantErr  string
		wantVer  int
		wantLog  string
		wantT2   bool
		wantLine uint
	}{
		{"marked commits dirty and clean writes together", atomicOpt, marker + "CREATE TABLE t2 (id int);\nDO $$ BEGIN PERFORM 1; END $$;", "", 2, "1,t 1,f 2,t 2,f", true, 0},
		{"unmarked keeps legacy order", atomicOpt, "CREATE TABLE t2 (id int);", "", 2, "1,t 1,f 2,t 2,f", true, 0},
		{"option off ignores marker", "", marker + "CREATE TABLE t2 (id int);", "", 2, "1,t 1,f 2,t 2,f", true, 0},
		{"marked failure leaves previous clean", atomicOpt, marker + "CREATE TABLE t2 (id int);\nSELECT nosuchcol FROM t1;", "nosuchcol", 1, "1,t 1,f", false, 4},
		{"marked tx control refused before run", atomicOpt, marker + "BEGIN;\nCREATE TABLE t2 (id int);\nCOMMIT;", "atomic step refused: BEGIN", 1, "1,t 1,f", false, 0},
		{"marked reset all rolls back whole", atomicOpt, marker + "CREATE TABLE t2 (id int);\nRESET ALL;", atomicGuardText, 1, "1,t 1,f", false, 0},
		{"marked reset setting rolls back whole", atomicOpt, marker + "CREATE TABLE t2 (id int);\nRESET migrate.atomic_step;", atomicGuardText, 1, "1,t 1,f", false, 0},
		{"unmarked failure leaves dirty", atomicOpt, "CREATE TABLE t2 (id int);\nSELECT nosuchcol FROM t1;", "nosuchcol", 2, "1,t 1,f 2,t", false, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := resetDB(t, dsn)
			files := baseFiles()
			files["2_two.up.sql"] = &fstest.MapFile{Data: []byte(tc.up2)}
			files["2_two.down.sql"] = &fstest.MapFile{Data: []byte(marker + "DROP TABLE t2;")}
			m := newMigrate(t, dsn, tc.query, files)
			err := m.Up()
			checkErr(t, err, tc.wantErr, tc.wantLine)
			if v, _ := versionRow(t, db); v != tc.wantVer {
				t.Fatalf("version = %d, want %d", v, tc.wantVer)
			}
			if got := versionLog(t, db); got != tc.wantLog {
				t.Fatalf("version log = %q, want %q", got, tc.wantLog)
			}
			if got := tableExists(t, db, "t2"); got != tc.wantT2 {
				t.Fatalf("t2 exists = %v, want %v", got, tc.wantT2)
			}
		})
	}
}

// must fails the test on a non-nil error.
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// checkErr checks that err matches want (no error when want is empty) and, when wantLine is set, the reported line.
func checkErr(t *testing.T, err error, want string, wantLine uint) {
	t.Helper()
	if want == "" {
		if err != nil {
			t.Fatalf("Up: %v", err)
		}
		return
	}
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Up err = %v, want %q", err, want)
	}
	var dbErr database.Error
	if wantLine != 0 && (!errors.As(err, &dbErr) || dbErr.Line != wantLine) {
		t.Fatalf("Up err line = %d, want %d (%v)", dbErr.Line, wantLine, err)
	}
}

// TestAtomicStepDownAndForce checks Down to the nil version and Force under the atomic step, with the logged version rows.
func TestAtomicStepDownAndForce(t *testing.T) {
	t.Parallel()
	dsn := atomicDSN(t)
	db := resetDB(t, dsn)
	files := baseFiles()
	files["2_two.up.sql"] = &fstest.MapFile{Data: []byte(marker + "CREATE TABLE t2 (id int);")}
	files["2_two.down.sql"] = &fstest.MapFile{Data: []byte(marker + "DROP TABLE t2;")}
	m := newMigrate(t, dsn, atomicOpt, files)
	must(t, m.Up())
	must(t, m.Steps(-1))
	if v, dirty := versionRow(t, db); v != 1 || dirty || tableExists(t, db, "t2") {
		t.Fatalf("after down: (%d, %v), t2 %v", v, dirty, tableExists(t, db, "t2"))
	}
	must(t, m.Steps(-1))
	if tableExists(t, db, "t1") {
		t.Fatal("t1 still exists after down to nil version")
	}
	must(t, m.Force(2))
	if v, dirty := versionRow(t, db); v != 2 || dirty {
		t.Fatalf("after force: (%d, %v)", v, dirty)
	}
	want := "1,t 1,f 2,t 2,f 1,t 1,f -1,t 2,f"
	if got := versionLog(t, db); got != want {
		t.Fatalf("version log = %q, want %q", got, want)
	}
}

// TestAtomicSetVersionStashesNil checks which dirty versions SetVersion defers under the atomic step.
func TestAtomicSetVersionStashesNil(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		version int
		want    bool
	}{
		{"nil version", database.NilVersion, true},
		{"below nil", database.NilVersion - 1, false},
		{"zero", 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &Postgres{config: &Config{AtomicStep: true}}
			if got := p.atomicSetVersion(tc.version, true); got != tc.want || p.atomicHasPending != tc.want {
				t.Fatalf("atomicSetVersion(%d, true) = %v pending %v, want %v", tc.version, got, p.atomicHasPending, tc.want)
			}
		})
	}
}

// TestAtomicSetVersionDifferentTarget keeps the clean write for a different version.
func TestAtomicSetVersionDifferentTarget(t *testing.T) {
	t.Parallel()
	p := &Postgres{atomicDone: true, atomicVersion: 2}
	if p.atomicSetVersion(3, false) {
		t.Fatal("skipped clean write for version 3 after committing version 2")
	}
}

// TestAtomicStepDownToNil covers a marked down file whose target is the nil
// version: a failure keeps version 1 clean, a success leaves no row; the log
// keeps only the batch's leading dirty -1 write, which the batch then removes.
func TestAtomicStepDownToNil(t *testing.T) {
	t.Parallel()
	dsn := atomicDSN(t)
	db := resetDB(t, dsn)
	files := baseFiles()
	files["1_one.down.sql"] = &fstest.MapFile{Data: []byte(marker + "DROP TABLE t1;\nSELECT nosuchcol FROM version_log;")}
	must(t, newMigrate(t, dsn, atomicOpt, files).Up())
	checkErr(t, newMigrate(t, dsn, atomicOpt, files).Steps(-1), "nosuchcol", 4)
	if v, dirty := versionRow(t, db); v != 1 || dirty || !tableExists(t, db, "t1") {
		t.Fatalf("after failed down: (%d, %v), t1 %v", v, dirty, tableExists(t, db, "t1"))
	}
	files["1_one.down.sql"] = &fstest.MapFile{Data: []byte(marker + "DROP TABLE t1;")}
	must(t, newMigrate(t, dsn, atomicOpt, files).Steps(-1))
	var rows int
	if err := db.QueryRow("SELECT count(*) FROM schema_migrations").Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 || tableExists(t, db, "t1") {
		t.Fatalf("after down: %d version rows, t1 %v", rows, tableExists(t, db, "t1"))
	}
	if got, want := versionLog(t, db), "1,t 1,f -1,t"; got != want {
		t.Fatalf("version log = %q, want %q", got, want)
	}
}

// TestWithInstanceClosesConnOnTableError checks that a failed WithInstance releases its connection.
func TestWithInstanceClosesConnOnTableError(t *testing.T) {
	t.Parallel()
	db, err := sql.Open("pgx/v5", atomicDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := WithInstance(db, &Config{MigrationsTable: `"nosuch"."t"`, MigrationsTableQuoted: true}); err == nil {
		t.Fatal("WithInstance accepted a migrations table in a missing schema")
	}
	if inUse := db.Stats().InUse; inUse != 0 {
		t.Fatalf("connections in use after failed WithInstance = %d, want 0", inUse)
	}
}

// stallCap ends a stalled read that no context deadline ended first; it is far
// below defaultStepTimeout, so a step-bounded call fails without a deadline error.
const stallCap = 10 * time.Second

// stallConn drops writes once stalled, so the server never answers the next query.
type stallConn struct {
	net.Conn
	stalled *atomic.Bool
}

// Write passes b through until the connection stalls, then drops it and bounds the next read.
func (c stallConn) Write(b []byte) (int, error) {
	if !c.stalled.Load() {
		return c.Conn.Write(b)
	}
	if err := c.SetReadDeadline(time.Now().Add(stallCap)); err != nil {
		return 0, err
	}
	return len(b), nil
}

// stallDriver opens a driver whose connections stall once the flag is set.
func stallDriver(t *testing.T, dsn string) (*Postgres, *atomic.Bool) {
	t.Helper()
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	stalled := new(atomic.Bool)
	dialer := &net.Dialer{}
	cfg.DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, dialErr := dialer.DialContext(ctx, network, addr)
		if dialErr != nil {
			return nil, dialErr
		}
		return stallConn{Conn: conn, stalled: stalled}, nil
	}
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = db.Close() })
	d, err := WithInstance(db, &Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d.(*Postgres), stalled
}

// TestBookkeepingCallsUseCallTimeout distinguishes call and statement deadlines on stalled connections.
//
//nolint:paralleltest // lowers the package-global migrate.DefaultLockTimeout
func TestBookkeepingCallsUseCallTimeout(t *testing.T) {
	dsn := atomicDSN(t)
	resetDB(t, dsn)
	cases := []struct {
		name      string
		statement bool
		call      func(*Postgres) error
	}{
		{"lock", false, (*Postgres).Lock},
		{"version read", false, func(p *Postgres) error {
			_, _, err := p.Version()
			return err
		}},
		{"version write", false, func(p *Postgres) error { return p.writeVersion(2, false) }},
		{"string mode check", false, (*Postgres).requireConformingStrings},
		{"statement", true, func(p *Postgres) error { return p.runStatement([]byte("SELECT 1")) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, stalled := stallDriver(t, dsn)
			saved := migrate.DefaultLockTimeout
			t.Cleanup(func() { migrate.DefaultLockTimeout = saved })
			const timeout = 300 * time.Millisecond
			migrate.DefaultLockTimeout = timeout
			if tc.statement {
				// Both helpers honor an explicit timeout. Only the step survives an expired call bound.
				migrate.DefaultLockTimeout = 0
				must(t, tc.call(p))
				migrate.DefaultLockTimeout = defaultStepTimeout
				p.config.StatementTimeout = timeout
			}
			stalled.Store(true)
			err := tc.call(p)
			// database.Error (v4.20.1) has no Unwrap; check its OrigErr.
			if dbErr, ok := errors.AsType[*database.Error](err); ok {
				err = dbErr.OrigErr
			} else if dbErr, ok := errors.AsType[database.Error](err); ok {
				err = dbErr.OrigErr
			}
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("err = %v, want context.DeadlineExceeded", err)
			}
		})
	}
}

// openGuardDriver opens an atomic-step driver on a fresh database whose
// version row is (1, false).
func openGuardDriver(t *testing.T) (*Postgres, *sql.DB) {
	t.Helper()
	dsn := atomicDSN(t)
	db := resetDB(t, dsn)
	if _, err := db.Exec("INSERT INTO schema_migrations VALUES (1, false)"); err != nil {
		t.Fatal(err)
	}
	d, err := (&Postgres{}).Open(driverURL(dsn, atomicOpt))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d.(*Postgres), db
}

// TestAtomicStepStringMode rejects a marked migration before it changes the schema or version.
func TestAtomicStepStringMode(t *testing.T) {
	t.Parallel()
	p, db := openGuardDriver(t)
	ctx, cancel := p.callContext()
	defer cancel()
	// PostgreSQL 19 rejects SET standard_conforming_strings = off, so shadow the lookup on the driver connection.
	_, err := p.conn.ExecContext(ctx, `
		CREATE SCHEMA legacy;
		CREATE FUNCTION legacy.current_setting(text) RETURNS text LANGUAGE SQL RETURN 'off';
		SET search_path = public, legacy, pg_catalog;`)
	must(t, err)
	var mode string
	must(t, p.conn.QueryRowContext(ctx, "SELECT current_setting('standard_conforming_strings') FROM schema_migrations").Scan(&mode))
	if mode != "off" {
		t.Fatalf("standard_conforming_strings = %q, want off", mode)
	}
	must(t, p.SetVersion(2, true))
	err = p.Run(strings.NewReader(marker + "CREATE TABLE t2 (id int);"))
	if dbErr, ok := errors.AsType[database.Error](err); !ok || !errors.Is(dbErr.OrigErr, ErrAtomicStepStringMode) {
		t.Fatalf("Run err = %v, want ErrAtomicStepStringMode", err)
	}
	if v, dirty := versionRow(t, db); v != 1 || dirty {
		t.Fatalf("version = (%d, %v), want (1, false)", v, dirty)
	}
	if tableExists(t, db, "t2") {
		t.Fatal("t2 exists after string mode refusal")
	}
}

// TestAtomicBatchRuntimeGuard drives the batch past the static scan: a body
// that commits early fails the guard and keeps the committed dirty row, and a
// body that clears the setting rolls back whole.
func TestAtomicBatchRuntimeGuard(t *testing.T) {
	t.Parallel()
	p, db := openGuardDriver(t)
	body := "CREATE TABLE t2 (id int); COMMIT; SELECT 1"
	batch, off := p.atomicBatch(body, 2)
	if err := p.execStatement([]byte(batch), []byte(body), off); err == nil || !strings.Contains(err.Error(), atomicGuardText) {
		t.Fatalf("batch err = %v, want %q", err, atomicGuardText)
	}
	if v, dirty := versionRow(t, db); v != 2 || !dirty {
		t.Fatalf("version = (%d, %v), want (2, true)", v, dirty)
	}
	// A body the scan accepts that clears the setting must roll back whole.
	guardErr := p.runAtomic([]byte("CREATE TABLE t3 (id int); SELECT set_config('"+atomicStepSetting+"', '', true);"), 3)
	if guardErr == nil || !strings.Contains(guardErr.Error(), atomicGuardText) {
		t.Fatalf("runAtomic err = %v, want %q", guardErr, atomicGuardText)
	}
	if v, dirty := versionRow(t, db); v != 2 || !dirty {
		t.Fatalf("version after guard = (%d, %v), want (2, true)", v, dirty)
	}
	if tableExists(t, db, "t3") {
		t.Fatal("t3 exists: the guard did not roll the body back")
	}
}

// TestAtomicBatchRowGuard drives a body the setting guard passes that drops the
// clean write: the row guard must fail the batch and roll the body back, so no
// rule survives and the version row stays as it was.
func TestAtomicBatchRowGuard(t *testing.T) {
	t.Parallel()
	p, db := openGuardDriver(t)
	rule := "CREATE RULE keep_clean_out AS ON INSERT TO schema_migrations DO INSTEAD NOTHING;"
	if err := p.runAtomic([]byte(rule), 2); err == nil || !strings.Contains(err.Error(), atomicRowGuardText) {
		t.Fatalf("runAtomic err = %v, want %q", err, atomicRowGuardText)
	}
	var rules int
	if err := db.QueryRow("SELECT count(*) FROM pg_rules WHERE rulename = 'keep_clean_out'").Scan(&rules); err != nil {
		t.Fatal(err)
	}
	if rules != 0 {
		t.Fatal("rule keep_clean_out exists: the row guard did not roll the body back")
	}
	if v, dirty := versionRow(t, db); v != 1 || dirty {
		t.Fatalf("version after the row guard = (%d, %v), want (1, false)", v, dirty)
	}
}

// TestAtomicStepReadBack changes the row at commit, after both batch guards pass.
func TestAtomicStepReadBack(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		update  string
		version int
		dirty   bool
	}{
		{"dirty", "dirty = true", 2, true},
		{"wrong clean version", "version = 3", 3, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p, db := openGuardDriver(t)
			body := `CREATE TABLE t2 (id int);
CREATE FUNCTION change_version() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN UPDATE schema_migrations SET ` + tc.update + `; RETURN NULL; END $$;
CREATE CONSTRAINT TRIGGER change_version AFTER INSERT ON schema_migrations DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NOT NEW.dirty) EXECUTE FUNCTION change_version();`
			want := fmt.Sprintf("recorded (version %d, dirty %v)", tc.version, tc.dirty)
			if err := p.runAtomic([]byte(body), 2); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("runAtomic err = %v, want %q", err, want)
			}
			if v, dirty := versionRow(t, db); v != tc.version || dirty != tc.dirty {
				t.Fatalf("version after the deferred trigger = (%d, %v), want (%d, %v)", v, dirty, tc.version, tc.dirty)
			}
			if !tableExists(t, db, "t2") {
				t.Fatal("t2 missing: the batch did not commit, so the read-back was not reached")
			}
		})
	}
}

// TestAtomicBatchFailureAfterEarlyEnd covers the failure path the read-back
// never sees: the batch's leading dirty write is committed by the early end.
func TestAtomicBatchFailureAfterEarlyEnd(t *testing.T) {
	t.Parallel()
	p, db := openGuardDriver(t)
	body := "CREATE TABLE t2 (id int); COMMIT; SELECT 1/0"
	batch, off := p.atomicBatch(body, 2)
	if err := p.execStatement([]byte(batch), []byte(body), off); err == nil {
		t.Fatal("batch err = nil, want division by zero")
	}
	if v, dirty := versionRow(t, db); v != 2 || !dirty {
		t.Fatalf("version after failure past early end = (%d, %v), want (2, true)", v, dirty)
	}
	if !tableExists(t, db, "t2") {
		t.Fatal("t2 missing: the early end did not commit")
	}
}

// TestAtomicStepRefusesMultiStatement needs no server: both refusals come before the ping.
func TestAtomicStepRefusesMultiStatement(t *testing.T) {
	t.Parallel()
	const dsn = "postgres://127.0.0.1:1/none"
	_, err := (&Postgres{}).Open(driverURL(dsn, atomicOpt+"&x-multi-statement=true"))
	if !errors.Is(err, ErrAtomicStepMultiStatement) {
		t.Fatalf("Open err = %v, want ErrAtomicStepMultiStatement", err)
	}
	if _, err := (&Postgres{}).Open(driverURL(dsn, "x-atomic-step=maybe")); err == nil {
		t.Fatal("Open accepted x-atomic-step=maybe")
	}
}

// TestConfigFromURL checks the Config parsed from each supported query option.
func TestConfigFromURL(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		query string
		want  Config
	}{
		{"defaults", "", Config{DatabaseName: "/db", MultiStatementMaxSize: DefaultMultiStatementMaxSize}},
		{
			"all options", "x-migrations-table=%22s%22.%22v%22&x-migrations-table-quoted=true&x-statement-timeout=1500&x-multi-statement-max-size=7&x-multi-statement=true&x-atomic-step=false",
			Config{DatabaseName: "/db", MigrationsTable: `"s"."v"`, MigrationsTableQuoted: true, StatementTimeout: 1500 * time.Millisecond, MultiStatementMaxSize: 7, MultiStatementEnabled: true},
		},
		{"atomic step", atomicOpt, Config{DatabaseName: "/db", MultiStatementMaxSize: DefaultMultiStatementMaxSize, AtomicStep: true}},
		{"max size zero falls back", "x-multi-statement-max-size=0", Config{DatabaseName: "/db", MultiStatementMaxSize: DefaultMultiStatementMaxSize}},
		{"max size one kept", "x-multi-statement-max-size=1", Config{DatabaseName: "/db", MultiStatementMaxSize: 1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := parseConfig(t, tc.query)
			if err != nil {
				t.Fatal(err)
			}
			if *got != tc.want {
				t.Fatalf("config = %+v, want %+v", *got, tc.want)
			}
		})
	}
}

// TestConfigFromURLRefuses checks the errors for invalid query options.
func TestConfigFromURLRefuses(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		query   string
		wantErr string
	}{
		{"unquoted table under quoted", "x-migrations-table=v&x-migrations-table-quoted=true", "must be quoted"},
		{"bad bool", "x-atomic-step=maybe", "x-atomic-step"},
		{"bad timeout", "x-statement-timeout=soon", "x-statement-timeout"},
		{"bad max size", "x-multi-statement-max-size=big", "x-multi-statement-max-size"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := parseConfig(t, tc.query); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

// parseConfig parses query as the options of a pgx5 URL.
func parseConfig(t *testing.T, query string) (*Config, error) {
	t.Helper()
	purl, err := url.Parse("pgx5://u@h/db?" + query)
	if err != nil {
		t.Fatal(err)
	}
	return configFromURL(purl)
}
