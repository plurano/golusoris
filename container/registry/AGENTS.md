<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — container/registry/

OCI/Docker registry client over
[google/go-containerregistry](https://github.com/google/go-containerregistry)'s
`pkg/v1/remote`: parse reference, resolve tag to its content digest, fetch
manifest, list tags, copy image (or index), push/pull OCI 1.1 artifacts,
list referrers, copy image + referrers to and from OCI image-layout dirs.
Delete artifact + referrer tree; collect layout garbage.
One OCI client for fleet; oras-go deliberately not used.

## Don't

- Don't add persistent `*http.Client` here. Injected `http.RoundTripper` = caller
 owns. nil transport -> `New` clones `http.DefaultTransport` per `Client`
 (`ownTransport`, same shape as `httpx/client`; this module cannot import root),
 so no other code can close its idle pool (#703). Clone keeps 90s
 `IdleConnTimeout`; package never calls `CloseIdleConnections`.
- Don't reach for `crane` — it's CLI-oriented convenience layer over same
 `remote` package; wrapping `remote` directly keeps auth/transport/context
 injection explicit, which is point of this package.

## Rules behind the reference

- Every network method takes `context.Context` and is also bounded by `Options.Timeout` (default 30s, HISS-02).

API, fx wiring, credentials and notes: [REFERENCE.md](REFERENCE.md). Read before changing this package.
