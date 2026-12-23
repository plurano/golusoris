<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — storage/

Bucket interface + local-filesystem and S3 backends. Optional
`Copier` (server-side copy) + `PutPresigner` (presigned upload) interfaces;
type-assert before use.

Presign contract: `ValidatePresignPut` = one validator for every backend.
TTL `MinPresignTTL` (1s) .. `MaxPresignTTL` (7d), else `ErrPresignTTL`.
`PresignPutOptions`: zero field = unconstrained. `ContentType`,
`ContentLength` (exact), `Metadata`, `Checksum{Algorithm, Value}` (raw
digest; `sha256`/`crc32c`/`md5`). Unsupported algorithm ->
`ErrUnsupportedChecksum`; unenforceable constraint (Azure length) ->
`ErrUnsupportedConstraint`. Never silently dropped. `PresignedRequest.Header` = headers client sends
verbatim; `Expires` = server-enforced deadline.

## Backends

| Backend | Notes |
| --- | --- |
| `NewLocalBucket(dir)` | Files on disk; `os.Root` confinement blocks traversal + symlink escape. Keys: canonical, <= 1024 bytes. Every new object gets a bounded sidecar bound to body size + SHA-256. `URL` returns `file://` |
| `NewS3Bucket(ctx, S3Options)` | S3/MinIO via aws-sdk-go-v2. `URL` returns presigned GET. Implements `Copier` + `PutPresigner`. MinIO: set `Endpoint` + `PathStyle`. |
| `gcs.New(ctx, gcs.Options, clock)` | Own module `storage/gcs`; `gcs.Module` replaces `storage.Module`. See `storage/gcs/AGENTS.md`. |
| `azblob.New(azblob.Options, clock)` | Own module `storage/azblob`; `azblob.Module` replaces `storage.Module`. See `storage/azblob/AGENTS.md`. |

## Don't

- Don't call `URL` on `LocalBucket` expecting HTTP URL — serve with `httpx/rangeserve` instead.
- Don't store raw user-supplied filenames as keys — sanitize first (no `../`, no null bytes).
- Don't use `ListOptions{Limit: 0}` as exhaustive scan; zero now means
 finite default, and oversized or negative limits fail validation.
- Don't use `LocalBucket` in multi-replica deployments — use shared S3/GCS bucket.
- All backends validate keys through `storage.CleanKey`; `storage/safety`
  re-exports same contract. Empty prefixes are valid only for `List`.

Full API, config and notes: [REFERENCE.md](REFERENCE.md). Read it before changing this package.
