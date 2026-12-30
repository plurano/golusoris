<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Reference — httpx/inertia/

## Why gonertia/v3

- **Zero third-party deps** — pure `net/http`, adds nothing to supply-chain
 surface (clean govulncheck/SLSA story). MIT-licensed.
- **Full Inertia.js v2 protocol** — tracks `inertiajs/inertia-laravel`:
 Optional/Defer/Merge/Always/Scroll props, encrypted history, partial reloads,
 version-mismatch 409 handshake, SSR. Ships first-class test assertion
 helpers (`AssertFromBytes` -> `AssertComponent/AssertProps/AssertVersion`).
- **Router-agnostic** — `Middleware` is `func(http.Handler) http.Handler`, drops
 straight onto chi. Constructors accept `fs.FS` (`NewFromFileFS`,
 `WithVersionFromFileFS`), fitting embed--shell deployment model.

Alternatives considered (see ADR): `petaki/inertia-go` (older Inertia v1 shape —
no deferred/merge/always helpers, no assertion helpers); `elipZis/inertia-echo`
(archived, Echo-coupled); hand-rolling protocol (partial reloads + version
dance are exactly where DIY silently diverges from JS client).
