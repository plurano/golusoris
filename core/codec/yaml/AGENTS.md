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
 Exception: hook taking `*yaml.Node`, hand-built `Node` -> import v4 for that type.
- Don't default to lenient decoding for manifests; typos in governance files
 must fail loudly.
- Don't drop `WithV3Defaults` or `WithLineWidth(-1)` in `Encode`: v4 defaults wrap
 at 80 columns, change bytes of committed files.
- Don't pass types with `UnmarshalYAML(*yaml.Node)` from yaml v3: decode fails.
 Use v4 `Node`, or `UnmarshalYAML(func(any) error)`.
- Don't assume decode stops at first hook error: v4 runs later hooks, fills later
 fields, returns all errors in one.
- Don't expect v3 bytes for every string. v4 block style differs: leading newline,
 space before newline, whitespace-only text. Value read back stays equal.
- Don't decode lossy numbers: `1.5` or `-.inf` into integer fails. `1.0` into int passes.
- Don't decode mapping or sequence into `encoding.TextUnmarshaler` type: fails. Scalar only.
- Don't leave value `<<` unquoted: v4 drops that value, no error, unless target is
 plain `string`, `TextUnmarshaler`, or hook decoding into string. `Marshal` quotes it.
- Don't merge one big anchor many times: v4 counts merge work higher than v3, fails with
 `excessive aliasing` (150 keys merged 100 times). Plain `*alias` keeps old limit.
- Don't put custom tag (`!foo a`) on value for named string type, `bool` or `time.Duration`:
 fails. Plain `string` keeps text.
- Don't write comment without space before `#` after quote, bracket or block header: fails.
- Don't leave text after quoted or bracketed root value (`"v" x`): fails. v3 ignored it.
- Don't write lone `-` in flow list, `\'` in double quotes, or `,[]{}` in tag: fails.
- Don't write `[a:]` or `[?a]` unquoted: `[a:]` = map with key `a`, `[?a]` = text `?a`.
- Don't write `0b+1` or `0o+1` for number: v4 reads text.
- Don't share one v4 `Node` across goroutines while encoding: `Marshal` rewrites its `Tag`.
- Don't rely on `Tag` alone in hand-built `Node`: `!!float` + `1` writes `1`. Set `TaggedStyle`.
- Don't bypass `WriteFile` for manifests — partial writes corrupt lockfiles.
