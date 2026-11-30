// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package migrate

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/stub"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/golusoris/golusoris/core/log"
)

const newerWarning = "database is newer than this build"

// sourceFS holds an up and a down migration for each version.
func sourceFS(versions ...string) fstest.MapFS {
	files := fstest.MapFS{}
	for _, v := range versions {
		files[v+"_m.up.sql"] = &fstest.MapFile{Data: []byte("SELECT 1;")}
		files[v+"_m.down.sql"] = &fstest.MapFile{Data: []byte("SELECT 1;")}
	}
	return files
}

// readmeOnly is a source directory without migrations.
var readmeOnly = fstest.MapFS{"README.md": {Data: []byte("no migrations")}}

// errUnlock stands for a failed advisory-lock release after Up.
var errUnlock = errors.New("failed to release migration lock")

// unlockFails is a stub driver whose lock release reports errUnlock.
type unlockFails struct{ *stub.Stub }

// Unlock releases the stub lock, then reports errUnlock.
func (u unlockFails) Unlock() error {
	if err := u.Stub.Unlock(); err != nil {
		return fmt.Errorf("stub unlock: %w", err)
	}
	return errUnlock
}

// stubMigrator builds a Migrator over tc.files and a stub database at tc.version.
func stubMigrator(t *testing.T, tc upCase) (*Migrator, *stub.Stub, *bytes.Buffer) {
	t.Helper()
	src, err := iofs.New(tc.files, ".")
	if err != nil {
		t.Fatalf("iofs.New: %v", err)
	}
	latest, hasLatest, err := latestVersion(src)
	if err != nil {
		t.Fatalf("latestVersion: %v", err)
	}
	drv, err := (&stub.Stub{}).Open("stub://")
	if err != nil {
		t.Fatalf("stub open: %v", err)
	}
	st, ok := drv.(*stub.Stub)
	if !ok {
		t.Fatalf("stub driver is %T", drv)
	}
	st.CurrentVersion = tc.version
	st.IsDirty = tc.dirty
	if tc.failUnlock {
		drv = unlockFails{Stub: st}
	}
	mm, err := migrate.NewWithInstance("iofs", src, "stub", drv)
	if err != nil {
		t.Fatalf("NewWithInstance: %v", err)
	}
	t.Cleanup(func() {
		srcErr, dbErr := mm.Close()
		if srcErr != nil {
			t.Error(srcErr)
		}
		if dbErr != nil {
			t.Error(dbErr)
		}
	})
	buf := &bytes.Buffer{}
	m := &Migrator{m: mm, logger: log.New(log.Options{Output: buf}), latest: latest, hasLatest: hasLatest}
	return m, st, buf
}

type upCase struct {
	name        string
	files       fstest.MapFS
	version     int
	dirty       bool
	wantErr     string
	wantVersion int
	wantWarn    bool
	wantDirty   bool
	failUnlock  bool
}

var upCases = []upCase{
	{name: "newer clean is skipped", files: sourceFS("1", "2"), version: 3, wantVersion: 3, wantWarn: true},
	{
		name: "newer dirty fails", files: sourceFS("1", "2"), version: 3, dirty: true,
		wantErr: "Dirty database version 3", wantVersion: 3, wantDirty: true,
	},
	{
		name: "newer clean with unlock failure fails", files: sourceFS("1", "2"), version: 3, failUnlock: true,
		wantErr: errUnlock.Error(), wantVersion: 3,
	},
	{name: "older clean migrates", files: sourceFS("1", "2"), version: 1, wantVersion: 2},
	{name: "equal is no change", files: sourceFS("1", "2"), version: 2, wantVersion: 2},
	{
		name: "gap below newest fails", files: sourceFS("1", "3"), version: 2,
		wantErr: "no migration found for version 2", wantVersion: 2,
	},
	{name: "empty database migrates", files: sourceFS("1", "2"), version: -1, wantVersion: 2},
	{
		name: "newer than an empty source fails", files: readmeOnly, version: 3,
		wantErr: "no migration found for version 3", wantVersion: 3,
	},
}

func TestUpToleratesNewerCleanDatabase(t *testing.T) {
	t.Parallel()
	for _, tc := range upCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, st, buf := stubMigrator(t, tc)
			err := m.Up()
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("Up: %v", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("Up error = %v, want it to contain %q", err, tc.wantErr)
			}
			if st.CurrentVersion != tc.wantVersion || st.IsDirty != tc.wantDirty {
				t.Errorf("stub = (%d, %t), want (%d, %t)", st.CurrentVersion, st.IsDirty, tc.wantVersion, tc.wantDirty)
			}
			if got := strings.Contains(buf.String(), newerWarning); got != tc.wantWarn {
				t.Errorf("warning logged = %t, want %t:\n%s", got, tc.wantWarn, buf.String())
			}
		})
	}
}

func TestLatestVersion(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		files  fstest.MapFS
		want   uint
		wantOK bool
	}{
		{name: "gaps", files: sourceFS("1", "2", "60"), want: 60, wantOK: true},
		{name: "single", files: sourceFS("7"), want: 7, wantOK: true},
		{name: "empty", files: readmeOnly},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src, err := iofs.New(tc.files, ".")
			if err != nil {
				t.Fatalf("iofs.New: %v", err)
			}
			got, ok, err := latestVersion(src)
			if err != nil {
				t.Fatalf("latestVersion: %v", err)
			}
			if got != tc.want || ok != tc.wantOK {
				t.Errorf("latestVersion = (%d, %t), want (%d, %t)", got, ok, tc.want, tc.wantOK)
			}
		})
	}
}
