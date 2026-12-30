<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — core/capabilities

Schema + loader for framework's **capability contract**, repo-root
[`capabilities.yaml`](../../capabilities.yaml). Downstream governance
(praetor `needs scan|report|migrate`) resolves `.needs.yaml` demands against
this file; root test `capabilities_test.go` keeps it in sync with tree.

## Schema (version 1)

```yaml
version: 1
framework: github.com/golusoris/golusoris        # root module
builder_kits: [golusoris/golusoris, golusoris/goenvoy]  # <owner>/<name>, <= 8; [0] gets demand requests
modules: [github.com/golusoris/golusoris/core]   # every published Go module
packages:
  - import: github.com/golusoris/golusoris/core/config
    module: github.com/golusoris/golusoris/core  # omit for the root module
    domain: config
    capabilities: [config.loader, config.env, config.watch]
    description: koanf v2 — env + file + YAML, hot reload
    status: stable                               # stable | beta | experimental
    replaces: [github.com/spf13/viper]           # third-party modules superseded
    wraps: [github.com/knadh/koanf/v2]           # third-party modules built on and retained
    builder:                                     # optional: application builder wiring
      name: db                                   # [a-z][a-z0-9-]*; shared name selects all matching packages
      option: Module                             # required exported fx option in package
      requires: [db.postgres]                    # acyclic; pulls in every builder package providing key
      supply: [Options]                          # exported types app supplies itself
      config:
        keys: [db.dsn]                           # starter keys (dotted lowercase paths)
        compound: [db.connect_timeout]           # config.Options.CompoundKeys entries (dotted lowercase paths)
      migrations: {fs: MigrationsFS}             # or {func: Migrate}; exactly one exported identifier
      readiness: ReadinessModule                 # optional exported fx option
```

Capability keys: `domain.name[.sub]`, lowercase — praetor taxonomy
(`db.postgres`, `cache.redis`, `http.router`, `telemetry.otel`, …).

## Key API

| Symbol | Purpose |
| --- | --- |
| `Parse(data)` · `Load(path)` | strict decode + `Validate()` |
| `(*Index).Covers(key)` · `ByCapability()` · `Keys()` | demand resolution |
| `(*Index).Lookup(import)` · `Replacements()` | import → package; legacy third-party module → last declared replacement |
| `(*Index).ReplacementCandidates()` | third-party module → every sorted replacement import |
| `(*Index).BuilderNames()` · `(*Index).Select(names)` | sorted builder names; requirements-first package selection |
| `ErrSchemaVersion` · `ErrInvalid` · `ErrUnknownBuilder` | validation and selection failures |

## Don't

- Don't add package to tree without adding it here — root drift test fails.
- Don't invent new key domains casually; reuse existing taxonomy so
 fleet-wide demand aggregation stays comparable.
