<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — core/codec/yaml

Fleet-wide YAML codec over `go.yaml.in/yaml/v4` (maintained successor of
`gopkg.in/yaml.v3`). Exists so downstream tools (praetor manifests, `.needs.yaml`,
lockfiles) stop requiring their own YAML parser — one pinned version, one
place to patch. Capability key: `config.yaml`.

## Key API

| Symbol | Purpose |
| --- | --- |
| `Marshal(v)` / `Options.Marshal` | encode with 2-space indent (`Options.Indent` 2 to 9 overrides; other values use default) |
| `Unmarshal(data, v)` | **strict** decode — unknown fields fail decode |
| `UnmarshalLenient(data, v)` | forgiving decode |
| `Options.Encode(w, v)` / `Options.Decode(r, v)` | stream variants; `Decode` is bounded by `MaxSize` (default `MaxDocumentSize` = 8 MiB) |
| `ReadFile(path, v)` | strict decode of file |
| `WriteFile(path, v, perm)` | atomic write (temp + rename in same dir) |
| `ErrTooLarge` | input exceeded bound — fail closed |

## Don't

- Don't import `gopkg.in/yaml.v3` or `go.yaml.in/yaml/v3` / `v4` directly in fleet
 code — go through this package so pin is shared.
- Don't default to lenient decoding for manifests; typos in governance files
 must fail loudly.
- Don't drop `WithV3Defaults` or `WithLineWidth(-1)` in `Encode`: v4 defaults wrap
 at 80 columns, change bytes of committed files.
- Don't pass types with `UnmarshalYAML(*yaml.Node)` from yaml v3: decode fails.
 Use v4 `Node`, or `UnmarshalYAML(func(any) error)`.
- Don't bypass `WriteFile` for manifests — partial writes corrupt lockfiles.
