// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package migrate

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/golang-migrate/migrate/v4/source"
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

// maxSourceVersions bounds the walk that finds the newest source version.
const maxSourceVersions = 1 << 20

// openSource opens fsys at path when it is set, else the file:// source at path.
func openSource(fsys fs.FS, path string) (source.Driver, error) {
	if fsys != nil {
		src, err := iofs.New(fsys, path)
		if err != nil {
			return nil, fmt.Errorf("db/migrate: iofs source: %w", err)
		}
		return src, nil
	}
	src, err := source.Open(fileSourceURL(path))
	if err != nil {
		return nil, fmt.Errorf("db/migrate: file source: %w", err)
	}
	return src, nil
}

// latestVersion returns the newest version in src; false for an empty source.
func latestVersion(src source.Driver) (uint, bool, error) {
	v, err := src.First()
	if errors.Is(err, os.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("db/migrate: first source version: %w", err)
	}
	for range maxSourceVersions {
		next, nerr := src.Next(v)
		if errors.Is(nerr, os.ErrNotExist) {
			return v, true, nil
		}
		if nerr != nil {
			return 0, false, fmt.Errorf("db/migrate: source version after %d: %w", v, nerr)
		}
		v = next
	}
	return 0, false, fmt.Errorf("db/migrate: source holds more than %d versions", maxSourceVersions)
}

// joinsErrors reports whether err joins several errors, as golang-migrate
// does when releasing the lock after Up fails too.
func joinsErrors(err error) bool {
	var multi interface{ Unwrap() []error }
	return errors.As(err, &multi) && len(multi.Unwrap()) > 1
}

// toleratesNewer reports whether upErr only means that a clean database is
// past the newest source version, and logs that Up left it as it is. An
// error that also carries an unlock failure is never tolerated.
func (m *Migrator) toleratesNewer(upErr error) bool {
	if !m.hasLatest || !errors.Is(upErr, os.ErrNotExist) || joinsErrors(upErr) {
		return false
	}
	v, dirty, err := m.m.Version()
	if err != nil || dirty || v <= m.latest {
		return false
	}
	m.logger.Warn("db/migrate: database is newer than this build; up skipped",
		"database_version", v, "newest_source_version", m.latest)
	return true
}
