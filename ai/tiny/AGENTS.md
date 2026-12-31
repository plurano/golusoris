<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# ai/tiny

Framework for training and serving small task-specific models. Shipped trainers: Gemma text generation; LiteRT image classification. `ModalityAudio` remains model metadata; no audio trainer implementation.

## Design notes

- **Version allocation:** Registries MUST assign `Model.Version` monotonically per `(TenantID, Name)`.
- **Modality + TaskKind are required** so Trainer knows which Python toolchain / base model to load and so Registry can filter models at retrieval time without opening artifact bytes.
- **Zero-Model semantics:** on `Trainer.Train` failure returned Model must be zero-valued; callers MUST NOT persist it.
- **Container secret boundary:** Docker argv carries only a private env-file path; values never enter Docker CLI argv or environment. Environment names and values obey Docker's bounded env-file grammar. Trainer output stays regular-file confined and byte-capped.
- **Image release boundary:** no default image until issue #563 publishes and records immutable digests. Production `Options.Image`: exact `@sha256:` only.
- `tiny.Runner` / `tiny.RunSpec` — container execution seam. Images require exact `@sha256:` digests unless caller sets `AllowUnpinnedImage` for local trust. Zero timeout becomes finite `tiny.DefaultRunTimeout` (2h). `NetworkDisabled` overrides runner network configuration; `MaxOutputFileBytes` becomes container `RLIMIT_FSIZE`.
- Dataset URI: local `file:` under required `Options.DatasetRoot`. No Go-native training.
- `Train` needs non-empty safe single-segment `Job.ID` + `Job.Name`; `SaveJob` first when ID is needed.
- `Dataset.SchemaHint` + `Hyperparams`: canonical JSON values only (`nil`, `bool`, `float64`, `string`, `[]any`, `map[string]any`). Integers + other Go-only values fail at `SaveJob`. Schema hints, hyperparameters and tags share one 1 MiB cap.

## Rules behind the reference

- Non-empty `TenantID`: safe single segment, same rule as `Job.ID` + `Job.Name`.
- `Options.DatasetRoot`: canonical absolute directory. Dataset: regular file beneath `<DatasetRoot>/<TenantID|_default>`. Remote acquisition before `Trainer.Train`; HTTPS + S3 dataset URIs fail before runner call.
- Apply `ai/tiny/migrations` (`tiny.MigrationsFS`) before `PGRegistry`. `tenant_id` stored as `''`, never NULL. Racing version writers: unique index rejects, bounded retry with fresh max.
- `SaveJob(ctx, &job)` fills `job.ID` + `job.CreatedAt` in caller's job. Classifier labels: at least two, unique, non-empty.
- LiteRT training: `litert.BaseImageMobileNetV2` only; deprecated text + MediaPipe constants fail validation.

Surface, layout, design notes and migrations: [REFERENCE.md](REFERENCE.md). Read before changing this package.
