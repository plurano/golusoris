<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — db/migrate/internal/pgx5atomic

Vendored golang-migrate v4.20.1 `database/pgx/v5` driver plus opt-in atomic step. Drop once upstream ships atomic step (#1619).

## Contract

- `x-atomic-step=true`: `SetVersion(v, true)` defers dirty write, `NilVersion` included; `Run` reads body first.
- Body with `AtomicStepMarker` line before first statement: body + clean version write run as one implicit transaction. Failure before commit -> previous version stays clean, including down to `NilVersion`. Successful down to `NilVersion` -> no row (as `writeVersion`). Error after commit -> step may be applied, version clean or dirty. Call `Version` before retrying.
- Unmarked body under atomic step: dirty write, then body; upstream behavior.
- Marked body refused before run: top-level `BEGIN`/`COMMIT`/`ROLLBACK`/`END`/`SAVEPOINT`/... (`ErrAtomicStepTransactionControl`), `standard_conforming_strings` off (`ErrAtomicStepStringMode`).
- Scan: `$` after first character continues unquoted identifier (PostgreSQL rule); no `$tag$` starts inside one, no `E'...'` after one.
- Scan: string continued after whitespace with newline (`--` comments allowed) keeps escape mode (PostgreSQL 17 `scan.l` quotecontinue); `E'x'` newline `'a\'b'` = one E string.
- Scan: `BEGIN ATOMIC` opens body only after `CREATE [OR REPLACE] FUNCTION|PROCEDURE` head, outside parentheses (psql rule). Body `END` closes only at statement start; not top level. Semicolon resets head + paren depth.
- Scan: `PREPARE TRANSACTION` = tx control unless `AS` or `(` follows `TRANSACTION` (then statement name, PostgreSQL `PrepareStmt`).
- Runtime guards: batch sets transaction-local `migrate.atomic_step` first, writes `(v, true)` next. Before clean write, setting must still hold `v`. After write, clean row for `v` must exist (no row for `NilVersion`). Either guard failure rolls back open transaction. Early commit leaves committed dirty row + error. After commit, `runAtomic` reads back, refuses dirty or wrong version.
- `x-atomic-step` + `x-multi-statement` refused (`ErrAtomicStepMultiStatement`).
- Every driver call carries deadline: `x-statement-timeout` when set, else `migrate.DefaultLockTimeout` for lock, version read/write, table and `standard_conforming_strings` calls, `defaultStepTimeout` (1 h) for body or atomic batch. Upstream waits unbounded.
- `WithInstance` closes dedicated conn when version-table setup fails; upstream leaks conn.
- No `database.Register`, no `init()`: upstream registers `pgx5` name. Callers use `Open` + `migrate.NewWithInstance`.
- `Open` parse failure -> `errParseURL`, never raw `url.Parse` error (text echoes URL + password). Upstream returns raw error.
- Upstream drift for repo gates: `errors.AsType`, `slices.Backward` (pre-push `go fix` check). Apply `go fix` rewrites by hand; go1.27.4 `slicesbackward` emits non-compiling `for i, i := range`.

## Licence

- Files keep upstream MIT header (Kadenbach 2016, Hui 2018); `REUSE.toml` annotation = licence of record.
- `goheader` covered by generated category-D exceptions (`praetorctl linters exceptions generate`, #1619); never hand-edit.

## Tests

- Integration via `testutil/pg` container; skipped under `-short` or without Docker.
- Changing scan, batch, read-back, call bounds or URL errors: keep mutants killed.
- Scan + batch mutants: marker ignored, tx control unchecked, read-back dropped, semicolon no restart, multi-statement conflict, max-size fallback.
- Bound + error mutants: deadline fallback dropped, call fallback widened, parse error wrapped, line index from value, line index searched forward.
- Review-round mutants: nil stash refused, nil clean row written, `$` ends identifier, `E` after `$` identifier, conn kept on table error, version write or string check on step bound.
- Guard-round mutants: guard statement dropped, guard compares wrong value, `AS` after `TRANSACTION` ignored, `(` after `TRANSACTION` ignored, gap error after `TRANSACTION` read as statement name.
- Continuation mutants: continuation off, newline not required, comment not skipped, continuation forces escape, CR not newline, space not skipped. Double-quoted identifier continuing = equivalent (same bytes, same state).
- Nesting mutants: atomic depth ignored, routine head check dropped, paren check dropped, body `END` start check dropped, head kept across semicolon, `OR REPLACE` path dropped, leading dirty write dropped.
- Scan mutants: `maxLexBytes` dropped, doubled quote ends E string, digit starts dollar tag.
- Version mutants: string mode check dropped, wrong clean version accepted on read-back, clean write skipped for different target.
- Deadline mutants: `Lock` or `Version` on step bound, `execStatement` on call bound or ignoring `x-statement-timeout`.
