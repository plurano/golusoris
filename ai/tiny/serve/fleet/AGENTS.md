<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# ai/tiny/serve/fleet — AGENTS.md

Distributed-inference **recipe** for `ai/tiny`: serve `tiny.Predictor`
across replica set using framework's own `jobs/` (river) queues +
`leader/` election instead of bespoke controller. capability is river queue name; node fan-out is river's fetch model. Apps get
distributed inference by composing existing modules — no hand-rolled
scheduler.

## Failure semantics

- controller streams JSON sizing to a discard writer; null counts as 4 bytes;
 oversized/non-JSON input → synchronous rejection before insert.
- worker capability mismatch / oversized legacy payload → `river.JobCancel`.
- **Model resolve / Load / Predict / Sink** errors → plain error → river
 retries per its backoff.
- controller unknown/unresolved model fails synchronously. Queued latest refs
 never drift after newer model publication.

## Don't

- Don't put `.` (or uppercase) in capability — river queue names are
 `[a-z0-9_-]`. `Submit` / `NewWorker` normalize case + reject rest.
- Don't copy vmafx's SQLite controller. queue + leader modules
 already provide durable scheduling, retries, and graceful drain.
- Don't assume `SingletonFactory`'s predictor is Closed per job — it is
 process-wide and runs one Load+Predict lease at a time. Use plain
 `PredictorFactory` for parallel per-job predictors.
- Don't run training here — this is inference half. Trainers live in
 `ai/tiny/gemma` + `ai/tiny/litert`.

## Rules behind the reference

- `Submit`: input size checked before insert (1 MiB default), `Version=0` resolved once, concrete positive version queued. Worker resolves exact model; `ResultSink` gets exact executed ref.
- Capability match = queue subscription only. No node-side filter loop, no central dispatcher.

Topology, surface and wiring: [REFERENCE.md](REFERENCE.md). Read before changing this package.
