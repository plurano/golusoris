// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package migrate

import (
	"errors"
	"fmt"
	"net/url"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database"
	"github.com/golang-migrate/migrate/v4/source"

	"github.com/golusoris/golusoris/db/migrate/internal/pgx5atomic"
)

// errAtomicStepURL refuses Options.AtomicStep for a database url other than pgx5://.
var errAtomicStepURL = errors.New("db/migrate: atomic step needs a pgx5:// database url")

// newMigrate opens the driver registered for databaseURL's scheme, or the
// vendored pgx5 driver with x-atomic-step when atomic is set.
func newMigrate(name string, src source.Driver, databaseURL string, atomic bool) (*migrate.Migrate, error) {
	if !atomic {
		m, err := migrate.NewWithSourceInstance(name, src, databaseURL)
		if err != nil {
			return nil, fmt.Errorf("db/migrate: open: %w", err)
		}
		return m, nil
	}
	drv, err := openAtomic(databaseURL)
	if err != nil {
		return nil, err
	}
	m, err := migrate.NewWithInstance(name, src, "pgx5", drv)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("db/migrate: open: %w", err), drv.Close())
	}
	return m, nil
}

// openAtomic opens the vendored pgx5 driver with x-atomic-step=true.
func openAtomic(databaseURL string) (database.Driver, error) {
	u, err := url.Parse(databaseURL)
	if err != nil || u.Scheme != "pgx5" {
		// Parse error text echoes the url, password included.
		return nil, errAtomicStepURL
	}
	q := u.Query()
	q.Set("x-atomic-step", "true")
	u.RawQuery = q.Encode()
	drv, err := (&pgx5atomic.Postgres{}).Open(u.String())
	if err != nil {
		return nil, fmt.Errorf("db/migrate: open atomic-step driver: %w", err)
	}
	return drv, nil
}
