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
framework: github.com/plurano/golusoris        # root module
builder_kits: [golusoris/golusoris, golusoris/goenvoy]  # <owner>/<name>, <= 8; [0] gets demand requests
modules: [github.com/plurano/golusoris/core]   # every published Go module
packages:
  - import: github.com/plurano/golusoris/core/config
    module: github.com/plurano/golusoris/core  # omit for the root module
    domain: config
    capabilities: [config.loader, config.env, config.watch]
    description: koanf v2 — env + file + YAML, hot reload
    status: stable                               # stable | beta | experimental
    replaces: [github.com/spf13/viper]           # third-party modules superseded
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
| `ErrSchemaVersion` · `ErrInvalid` | validation failures |

## Don't

- Don't add package to tree without adding it here — root drift test fails.
- Don't invent new key domains casually; reuse existing taxonomy so
 fleet-wide demand aggregation stays comparable.
