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

## Don't

- Don't call `URL` on `LocalBucket` expecting HTTP URL — serve with `httpx/rangeserve` instead.
- Don't store raw user-supplied filenames as keys — sanitize first (no `../`, no null bytes).
- Don't use `ListOptions{Limit: 0}` as exhaustive scan: finite default; oversized or negative limits fail.
- Don't use `LocalBucket` in multi-replica deployments — use shared S3/GCS bucket.

## Contract

- All backends validate keys through `storage.CleanKey` (re-exported by `storage/safety`); empty prefix only for `List`.
- S3 static credentials: both fields or neither; half-configured pair = error.
- S3 `Copy`: every request pins source ETag; concurrent overwrite fails copy, never mixes versions.
- S3 + local `Put` snapshot caller metadata first.
- Paging: short page != end; only empty page = end. Listing never skips objects; out-of-order key -> `ErrListOrder`.
- Local `Put`: per-base lock + transaction journal through same `os.Root` as mutation. Names `.golusoris-*` (`put-*.tmp`, `meta-*.json`, `lock`, `staging`, journal) reserved, omitted from listings.
- Local reads fail closed on body hash mismatch.
- Parent-sync failure of local `Put` or `Delete` = indeterminate commit: change visible, caller receives durability error.
- `gcs.Module` / `azblob.Module` replace `storage.Module`; wire one. MinIO needs `Endpoint` + `PathStyle`.
- New backend -> run `testutil/objstore.RunConformance` against it.

Backend list, bucket interface and S3 backend: [REFERENCE.md](REFERENCE.md). Read before changing this package.
