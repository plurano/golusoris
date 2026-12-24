<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — outbox/

Transactional outbox: write events in same pg tx as domain changes;
drainer atomically enqueues River jobs + marks rows dispatched.

## Conventions

- Apps call `outbox.Add(ctx, tx, kind, payload)` inside their existing
 transaction (alongside `sqlc.WithTx` or any pgx tx). If tx
 rolls back, event rolls back too.
- `kind` discriminates events. Apps usually mirror River `JobArgs.Kind()`.
- `payload` is JSON-marshalable. `json.RawMessage` and `[]byte` pass
 through verbatim.
- Multiple replicas may run `outbox.Module`. `FOR UPDATE SKIP LOCKED`
 partitions batches; River insert + dispatch marker share one pg transaction.
- Each drain has a 30-second default deadline. Rollback uses its own
 five-second cleanup deadline after drain or shutdown cancellation.
- Dispatchers must honor their context and return before its deadline.
- Pending defaults to 100 rows, caps at 1000, rejects negative limits.
- Failed rows gain an attempt and one-second default backoff. Due time plus ID
 ordering lets retries re-enter ahead of later fresh traffic without hot loops.
- Dispatch markers require exactly one row. Failed markers require non-nil cause.
- River inserts use savepoints. SQL rejection rolls back before failure
 metadata is recorded in outer transaction.
- Handoff creates one River job per outbox row. River job execution remains
 at-least-once; workers must be idempotent.

## Don't

- Don't call `outbox.Add` outside transaction. whole point is
 atomic write — non-tx insert is unreliable river
 insert with extra steps.
- Don't enqueue outside drainer transaction. Separate insert + marker commits
 reopen crash window and duplicate jobs.
- Don't store huge blobs in payload. JSONB has its limits + you'll
 blow up river job too. Reference external store.
- Don't return `(nil, nil, nil)` from dispatcher unless event is meant to drop: marked dispatched, nothing enqueued. Contract in [REFERENCE.md](REFERENCE.md).

## Rules behind the reference

- Apply `outbox/migrations/` before deploying code that calls `Add` / `Pending`.
- Migration `20261007000003_outbox_cloudevents` rewrites existing rows under exclusive lock: plan window on large tables.
- `event_id` assigned once at insert; same id on every retry/replay. Invalid envelope -> `ErrInvalidEnvelope` before insert; duplicate `EventID` -> unique violation.

CloudEvents envelope, migration and dispatcher contract: [REFERENCE.md](REFERENCE.md). Read before changing this package.
