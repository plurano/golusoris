<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Reference — db/migrate/

## Conventions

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

## Pinned upstream

- `golang-migrate/migrate/v4` v4.20.1 (`go.mod`)
- pgx/v5 driver: `github.com/golang-migrate/migrate/v4/database/pgx/v5`
- SQLite driver (`db/migrate/sqlite`): `github.com/golang-migrate/migrate/v4/database/sqlite` (modernc.org/sqlite)
