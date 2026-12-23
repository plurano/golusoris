<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# ai/tiny

Framework for training and serving small task-specific models.
Shipped trainers: Gemma text generation; LiteRT image classification.
`ModalityAudio` remains model metadata; no audio trainer implementation.

## Design notes

- **Version allocation:** Registries MUST assign `Model.Version`
 monotonically per `(TenantID, Name)` so apps can pin working
 version while training replacements. `MemoryRegistry` does this
 in-process; `PGRegistry` reads `max(version)+1` and lets unique
 index `(tenant_id, name, version)` reject racing writers, which retry
 with fresh max (bounded loop). `tenant_id` is stored as `''` (never
 NULL) for single-tenant case so index + `Latest` stay simple.
- **Modality + TaskKind are required** so Trainer knows which
 Python toolchain / base model to load and so Registry can filter
 models at retrieval time without opening artifact bytes.
- **Zero-Model semantics:** on `Trainer.Train` failure returned
 Model must be zero-valued; callers MUST NOT persist it.
- **Container secret boundary:** Docker argv carries only a private env-file
 path; values never enter Docker CLI argv or environment. Environment names and
 values obey Docker's bounded env-file grammar. Trainer output stays
 regular-file confined and byte-capped.
- **Image release boundary:** no default image until issue #563 publishes and
 records immutable digests. Production `Options.Image`: exact `@sha256:` only.
- `tiny.Runner` / `tiny.RunSpec` — container execution seam. Images require
 exact `@sha256:` digests unless caller sets `AllowUnpinnedImage` for local
 trust. Zero timeout becomes finite `tiny.DefaultRunTimeout` (2h).
 `NetworkDisabled` overrides runner network configuration;
 `MaxOutputFileBytes` becomes container `RLIMIT_FSIZE`.
- Dataset URI: local `file:` under required `Options.DatasetRoot`. No Go-native training.
- `Train` needs non-empty safe single-segment `Job.ID` + `Job.Name`; `SaveJob` first when ID is needed.
- `Dataset.SchemaHint` + `Hyperparams`: canonical JSON values only; Go-only values fail at `SaveJob`; 1 MiB cap.

Surface, layout, design notes and migrations: [REFERENCE.md](REFERENCE.md). Read before changing this package.
