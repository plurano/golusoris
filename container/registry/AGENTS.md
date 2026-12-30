<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — container/registry/

OCI/Docker registry client over [google/go-containerregistry](https://github.com/google/go-containerregistry)'s `pkg/v1/remote`: parse reference, resolve tag to its content digest, fetch manifest, list tags, copy image (or index), push/pull OCI 1.1 artifacts, list referrers, copy image + referrers to and from OCI image-layout dirs. Delete artifact + referrer tree; collect layout garbage. One OCI client for fleet; oras-go deliberately not used.

## Don't

- Don't add persistent `*http.Client` here. Injected `http.RoundTripper` = caller owns. nil transport -> `New` clones `http.DefaultTransport` per `Client` (`ownTransport`, same shape as `httpx/client`; this module cannot import root), so no other code can close its idle pool (#703). Clone keeps 90s `IdleConnTimeout`; package never calls `CloseIdleConnections`.
- Don't reach for `crane` — it's CLI-oriented convenience layer over same `remote` package; wrapping `remote` directly keeps auth/transport/context injection explicit, which is point of this package.

## Rules behind the reference

- Every network method takes `context.Context` and is also bounded by `Options.Timeout` (default 30s, HISS-02).
- Artifacts: nothing time-dependent in manifest, identical input -> identical digest. Digest push target -> `ErrInvalidArtifact`. `Blob.Name` = single local path element.
- Pull: caps + names checked before any write; blob hashed while streamed to temp file, renamed only after digest match, else `ErrDigestMismatch`.
- Layout = untrusted input: every read hashed, digest shape checked before path use, symlinked blob refused. One writer process per layout; lock is per `*Layout`: no other process or `*Layout` writes same dir during `GC`.
- Copy + referrer walks: explicit bounded stack, children before index. Foreign layers skipped. Referrers of referrers not copied.
- `Client.Delete`: digest ref only; tag or bare repo -> `ErrInvalidArtifact` before I/O. Tree over `max_referrers` or forged `subject` -> nothing deleted. Deepest referrer first, subject last. 404 = `Absent`, no error (retry safe). Index children + their referrers stay.
- `Layout.Delete` / `GC`: any read, digest or walk error -> nothing changed. Removal only through `os.Root`.
- Don't swap in ggcr `layout.GarbageCollect` (recursive, unverified) or `RemoveDescriptors` (non-atomic).
- Transfers bounded by `transfer_timeout` (10m). Module stays sigstore-free; signing in `container/registry/sign`.
- Tests: explicit `authn.NewMultiKeychain()` = anonymous; nil keychain reads developer's docker config.

API, fx wiring, credentials and notes: [REFERENCE.md](REFERENCE.md). Read before changing this package.
