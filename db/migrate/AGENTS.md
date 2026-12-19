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
- golang-migrate file parser joins URL host + path. Windows drive path ->
  `file://C:/dir`, not RFC 8089 `file:///C:/dir`; UNC -> `file:////server/share`.
  `fileSourceURLFor(path, windows)` pure; tests run Windows rows on every OS.
- `pgxToMigrateURL` rewrites `postgres://` → `pgx5://` so users keep their normal pgx DSN.
  Adds `lock_timeout=1min` when DSN sets none (`0` included wins): blocked statement fails 55P03, no endless wait.
  Bounds every lock wait: statement locks, advisory lock (below 15 s it cuts golang-migrate `LockTimeout` first,
  55P03 instead of `ErrLockTimeout`), CREATE/DROP INDEX CONCURRENTLY waits on open transactions (fail after 1min).
  Key in any case or `options` naming lock_timeout counts as set.
- Default `lock_timeout` covers `postgres://`, `postgresql://`, `pgx5://`.
- `Up` (PostgreSQL) repairs dirty version first when its up migration only builds indexes CONCURRENTLY
  and at least one named index exists invalid (evidence of interrupted up; failed down of next version
  also marks this version dirty, builds no invalid index): drops invalid indexes (looked up on their table,
  table schema), steps back one version, Up reruns build. Takes driver advisory lock via `pg_try_advisory_lock`;
  lock id inputs = URL path (driver `DatabaseName`, not `current_database()`), `current_schema()`, migrations table.
  Next version down may invalidate one of indexes -> dirty error kept (interrupted DROP INDEX CONCURRENTLY
  also commits index invalid; measured postgres 18.7: indisvalid f, indisready t). Allow-list `nextDownBlocks`:
  only CONCURRENTLY statements commit part before failing; each must parse as CREATE/DROP INDEX CONCURRENTLY
  on plainly spelled other index; unparsed (U& escape, REINDEX, dollar quote) or oversized down -> blocks.
  Names clipped to 63 bytes on UTF-8 boundary (server NAMEDATALEN-1 default) before compare and catalog lookup.
  Progress marker: comment `golusoris-repair <N>` on migrations table, set before drops, cleared in step-back
  transaction; marker for exact dirty N -> later Up resumes without invalid-index evidence. Clean version -> stale
  marker cleared; other comment on table (operator's, other version) -> no repair, comment kept. Line comments end at CR or LF.
  Held lock, valid named index, no invalid index, other statement -> dirty error kept. `reconcile.go`.
- `sqlscan.go` splits statements: comments dropped, quoted text kept; dollar quote, backslash in literal,
  unterminated quote/comment -> no repair.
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
- `Options.AtomicStep` (code only, `koanf:"-"`): `Open` uses vendored `internal/pgx5atomic` with `x-atomic-step=true`. File whose leading comments carry `-- migrate:atomic-step` + clean version write = one transaction; failure leaves previous version clean. pgx5:// only; other scheme refused, error never echoes URL. Drop copy once upstream ships option (#1619).

## Pinned upstream

- `golang-migrate/migrate/v4` v4.20.1 (`go.mod`)
- pgx/v5 driver: `github.com/golang-migrate/migrate/v4/database/pgx/v5`
- Atomic-step driver: `internal/pgx5atomic`, vendored v4.20.1 `database/pgx/v5` (MIT via `REUSE.toml`); rules: `internal/pgx5atomic/AGENTS.md`.
- SQLite driver (`db/migrate/sqlite`): `github.com/golang-migrate/migrate/v4/database/sqlite` (modernc.org/sqlite)

## Don't

- Don't import `database/sql/driver/postgres` — we use pgx5 only.
- Don't auto-rollback in production — `Down()` is manual escape hatch.
