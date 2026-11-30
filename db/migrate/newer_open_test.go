// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package migrate_test

import (
	"bytes"
	"strings"
	"testing"
	"testing/fstest"

	_ "github.com/golang-migrate/migrate/v4/database/stub" // registers the stub:// database

	"github.com/golusoris/golusoris/core/log"
	dbmigrate "github.com/golusoris/golusoris/db/migrate"
)

// TestOpenToleratesNewerCleanDatabase runs the previous build against a
// database a newer build already migrated, as in a rolling upgrade or rollback.
func TestOpenToleratesNewerCleanDatabase(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{
		"migrations/1_m.up.sql":   {Data: []byte("SELECT 1;")},
		"migrations/1_m.down.sql": {Data: []byte("SELECT 1;")},
		"migrations/2_m.up.sql":   {Data: []byte("SELECT 1;")},
		"migrations/2_m.down.sql": {Data: []byte("SELECT 1;")},
	}
	var buf bytes.Buffer
	m, err := dbmigrate.Open(dbmigrate.Options{}.WithFS(fsys), "stub://", log.New(log.Options{Output: &buf}))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if cerr := m.Close(); cerr != nil {
			t.Error(cerr)
		}
	})
	if err = m.Force(3); err != nil {
		t.Fatalf("Force: %v", err)
	}
	if err = m.Up(); err != nil {
		t.Fatalf("Up on a clean database past the newest source version: %v", err)
	}
	v, dirty, err := m.Version()
	if err != nil {
		t.Fatalf("Version: %v", err)
	}
	if v != 3 || dirty {
		t.Errorf("Version = (%d, %t), want (3, false)", v, dirty)
	}
	if !strings.Contains(buf.String(), "database is newer than this build") {
		t.Errorf("no newer-database warning logged:\n%s", buf.String())
	}
}
