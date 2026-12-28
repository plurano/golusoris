// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package migrate_test

import (
	"go.uber.org/fx"

	"github.com/golusoris/golusoris"
	dbmigrate "github.com/golusoris/golusoris/db/migrate"
	dbpgx "github.com/golusoris/golusoris/db/pgx"
)

// Example wires migrate alongside pgx. By default migrations are not
// run automatically; set db.migrate.auto=true to run Up() during fx Start.
func Example() {
	app := fx.New(
		fx.NopLogger,
		golusoris.Core,
		dbpgx.Module,
		dbmigrate.Module,
	)
	_ = app
	// Output:
}
