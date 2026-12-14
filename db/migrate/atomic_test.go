// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package migrate_test

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/golusoris/golusoris/core/log"
	dbmigrate "github.com/golusoris/golusoris/db/migrate"
	pgtest "github.com/golusoris/golusoris/testutil/pg"
)

const atomicMarker = "-- migrate:atomic-step\n"

// TestOpenAtomicStepRefusesOtherURLs checks that Open with AtomicStep refuses other drivers and an unparsable pgx5 URL.
func TestOpenAtomicStepRefusesOtherURLs(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{"migrations/1_m.up.sql": {Data: []byte("SELECT 1;")}}
	for _, u := range []string{"stub://", "sqlite://x.db", "postgres://u:hunter2@h/db", "pgx5://u:hunter2@%zz/db"} {
		m, err := dbmigrate.Open(dbmigrate.Options{AtomicStep: true}.WithFS(fsys), u, log.New(log.Options{}))
		if err == nil {
			_ = m.Close()
			t.Fatalf("Open(%q) with AtomicStep: no error", u)
		}
		if !strings.Contains(err.Error(), "atomic step needs a pgx5://") || strings.Contains(err.Error(), "hunter2") {
			t.Fatalf("Open(%q) err = %v, want pgx5 refusal without password", u, err)
		}
	}
}

type atomicCase struct {
	name      string
	atomic    bool
	body      string
	wantErr   bool
	wantVer   uint
	wantDirty bool
	wantTable bool
}

// TestAtomicStepThroughOpen runs migration 2 through Open on one PostgreSQL
// container, one migrations table per case. Skips without Docker.
func TestAtomicStepThroughOpen(t *testing.T) {
	t.Parallel()
	dsn := pgtest.DSN(t)
	pool := openPool(t, dsn)
	fail := "CREATE TABLE %s (id int);\nSELECT 1/0;"
	ok := "CREATE TABLE %s (id int);"
	cases := []atomicCase{
		{"marked failure rolls back clean", true, atomicMarker + fail, true, 1, false, false},
		{"marked success", true, atomicMarker + ok, false, 2, false, true},
		{"unmarked failure stays dirty", true, fail, true, 2, true, false},
		{"marked failure without option stays dirty", false, atomicMarker + fail, true, 2, true, false},
	}
	for i, tc := range cases {
		table := "atomic_probe_" + string(rune('a'+i))
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			checkAtomicCase(t, dsn, pool, table, tc)
		})
	}
}

// checkAtomicCase runs migration 2 of one atomicCase against table and checks the outcome the case expects.
func checkAtomicCase(t *testing.T, dsn string, pool *pgxpool.Pool, table string, tc atomicCase) {
	t.Helper()
	fsys := fstest.MapFS{
		"migrations/1_m.up.sql": {Data: []byte("SELECT 1;")},
		"migrations/2_m.up.sql": {Data: []byte(strings.ReplaceAll(tc.body, "%s", table))},
	}
	u := strings.Replace(dsn, "postgres://", "pgx5://", 1) + "&x-migrations-table=" + table + "_versions"
	m, err := dbmigrate.Open(dbmigrate.Options{AtomicStep: tc.atomic}.WithFS(fsys), u, log.New(log.Options{}))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if cerr := m.Close(); cerr != nil {
			t.Error(cerr)
		}
	})
	if err = m.Up(); (err != nil) != tc.wantErr {
		t.Fatalf("Up err = %v, want error %t", err, tc.wantErr)
	}
	assertVersion(t, m, tc.wantVer, tc.wantDirty)
	assertTable(t, pool, table, tc.wantTable)
}
