<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — core/ (module `github.com/golusoris/golusoris/core`)

**lean sub-module** every consumer can afford (ADR-0017): configuration,
logging, clock, errors, crypto, ids, validation, build info, CLI kit, MCP
server, YAML codec, JSON canonicaliser, execution receipts, git runner,
Go-source analysis, capability-contract schema, and file-backed TLS. ~20
direct dependencies; no database, HTTP, cloud, or CGO code lives here — those
stay in root module and import core.

## Rules specific to core

- **Dependency budget.** Adding third-party module to `core/go.mod` is  reviewed decision; point of module is small trust surface. Heavy
 or CGO code belongs in root module or its own sub-module.
- **No imports from root module.** Core must never import
 `github.com/golusoris/golusoris/<root-pkg>` — that is cycle. Tests use
 `go.uber.org/fx/fxtest` directly, not `testutil/`.
- **Every package is listed in `capabilities.yaml`** with
 `module: github.com/golusoris/golusoris/core`; root drift test enforces it.
- **Own release line.** `core/vX.Y.Z` and `vX.Y.Z` version apart; core-only commit never bumps root (`exclude-paths` in `release-please-config.json`). Root `go.mod` requires released `core` version (in-repo `replace` for dev).

## Rules behind the reference

- Separate module: build, `go test -race`, lint inside `core/` (root `./...` skips it), or `make build-all ci-all` from root.
- `tui/` stays in root module. `retry/` runs on injected clock.

Package table and developing: [REFERENCE.md](REFERENCE.md). Read before changing this package.
