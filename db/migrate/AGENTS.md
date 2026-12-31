<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — db/migrate

Wraps golang-migrate v4. Provides `*Migrator` via fx: `Module` / `New` for
PostgreSQL (pgx/v5 driver), `db/migrate/sqlite` for SQLite, `Open` for any
other golang-migrate database URL whose driver program registers.

## Conventions

- Migrations are off-by-default at fx start. Set `db.migrate.auto=true` to run on Start, or call `Migrator.Up()` from CLI command (preferred for production: run as init container or CI step).
- Source is `file://` by default at `migrations/`. For embedded migrations, override `Options` via `fx.Replace(migrate.Options{Auto: true}.WithFS(myEmbedFS))`.
- Filesystem source URL escapes reserved path bytes; `?` and `#` remain filename bytes.
- `migrate.go` blank-imports golang-migrate `source/file`: missing import -> `Options.Path`
  fails "unknown driver 'file'" (before #643 fix: never registered).
- `pgxToMigrateURL` rewrites `postgres://` → `pgx5://` so users keep their normal pgx DSN.
  Adds `lock_timeout=1min` when DSN sets none (`0` included wins): blocked statement fails 55P03, no endless wait.
- Default `lock_timeout` covers `postgres://`, `postgresql://`, `pgx5://`.
- `New` applies `db.ssl.*` + `db.password_file` via `dbpgx.Options.ConnString` only to inherited `db.dsn`.
  Explicit `db.migrate.dsn` = own role: used as given, scheme rewritten only. #810.
  (pool precedence; files read once at construction, no rotation).
  Keyword/value DSN refused; `db.ssl.*` file path with space refused (driver re-encodes space as `+`). #771.
- `Module` / `ProvideMigrator(build)` build `*Migrator` lazily; `auto=true` forces build at fx start (Up runs with no consumer, #1330), one instance, one `Bind`.
- `Module` waits via `dbpgx.Retry` with `db.retry` and `db.connect_timeout` before golang-migrate open; explicit `db.migrate.dsn` included; `New` / `Open` fail fast.
- Driver-specific modules reuse `LoadOptions` (config `db.migrate`) and `Bind`
  (Up on start when `auto`, best-effort Close on stop); never copy them.
- SQLite lives in `db/migrate/sqlite`, own package, so PostgreSQL-only
  programs do not link SQLite driver. Opens own connection with `db/sqlite`
  pragmas (`URL`); refuses `:memory:` and read-only databases.
- Clean db past newest source version -> `Up` skips + warns (rolling upgrade/rollback); dirty db, version gap below newest, or joined unlock failure -> error. `Open` walks source once (bounded, `maxSourceVersions`).
- `Options.AtomicStep` (code only, `koanf:"-"`): `Open` uses vendored `internal/pgx5atomic` with `x-atomic-step=true`. File whose leading comments carry `-- migrate:atomic-step` + clean version write = one transaction. Statements forbidden in transactions (`CREATE INDEX CONCURRENTLY`, `VACUUM`) fail in marked files. Failure before commit -> previous version stays clean. Error after commit -> step may be applied, version clean or dirty. Call `Migrator.Version` before retrying. pgx5:// only; other scheme refused, error never echoes URL. Drop copy once upstream ships option (#1619); copy rules: `internal/pgx5atomic/AGENTS.md`.

## Don't

- Don't import `database/sql/driver/postgres` — we use pgx5 only.
- Don't auto-rollback in production — `Down()` is manual escape hatch.
- Before editing `reconcile.go` or `sqlscan.go`: dirty repair of `Up` rests on allow-list `nextDownBlocks`; contract in [REFERENCE.md](REFERENCE.md).

## Rules behind the reference

- Dirty repair never drops a valid index. Foreign comment on migrations table (operator's, other version) -> no repair, comment kept; unparsed next down blocks repair.
- Windows drive path -> `file://C:/dir`, not `file:///C:/dir`; UNC -> `file:////server/share`. `fileSourceURLFor(path, windows)` pure: test Windows rows on every OS.
- `lock_timeout` key in any case, or `options` naming it, counts as set. Default also bounds advisory lock + CONCURRENTLY waits.
- Repair, resume included, only when up migration only builds indexes CONCURRENTLY. First repair also needs at least one named index invalid; resume by marker does not. Lock = driver's own advisory lock via `pg_try_advisory_lock`, id from URL path (`DatabaseName`, not `current_database()`), `current_schema()`, migrations table; held lock, valid index, no invalid index or other statement -> dirty error kept.
- Next version down that may invalidate one of indexes, unparsed or oversized -> dirty error kept. Statement scan: dollar quote, backslash in literal, unterminated quote/comment -> no repair.
- Marker `golusoris-repair <N>` set before drops, cleared in step-back transaction; exact dirty N -> later `Up` resumes without invalid-index evidence. Names clipped to 63 bytes on UTF-8 boundary before compare.

Conventions and pinned upstream: [REFERENCE.md](REFERENCE.md). Read before changing this package.
