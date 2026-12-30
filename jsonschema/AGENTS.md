<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — jsonschema/

JSON-Schema validation (draft 2020-12 by default) over
`santhosh-tekuri/jsonschema/v6`, plus schema **generation** from Go types via
`invopop/jsonschema`. Stateless utility — **no fx wiring** (like `hash/`,
`markdown/`). Apps import it directly.

## API

```go
sch, err := jsonschema.Compile("user.json", schemaBytes) // compile once
err = sch.Validate(payloadBytes)                          // validate many (raw JSON)
err = sch.ValidateValue(decodedAny)                       // validate a json.Unmarshal'd value

doc, err := jsonschema.Generate(User{})   // reflect a Go type into a schema document
err = jsonschema.RoundTrip(User{Name: "ada"}) // Generate + Compile + Validate in one call

var unsupported *jsonschema.ErrUnsupportedType
if errors.As(err, &unsupported) { ... } // Generate/RoundTrip on a chan/func/complex/unsafe.Pointer type
```

`*Schema` is immutable + safe for concurrent use. Compile at startup, reuse handle per request.

## Config schema (Helm `values.schema.json`)

```go
type values struct {
    DB dbpgx.Options `koanf:"db"`
}
doc, err := jsonschema.GenerateConfig(values{DB: dbpgx.DefaultOptions()},
    jsonschema.ConfigOptions{EnvPrefix: "APP_", Title: "myapp"})
```

- Names from `koanf` tags; `koanf:"-"` / `jsonschema:"-"` skipped (code-only fields, func/interface types); untagged embedded struct hoisted.
- Defaults from passed value: scalars, non-empty strings, scalar slices; durations as `"5s"`. Nil pointer struct -> no defaults, env names kept.
- `time.Duration` -> `type: string` + `DurationPattern` (`TestDurationPatternMatchesParseDuration` keeps it equal to `time.ParseDuration`).
- Leaf description: `Env: APP_DB_POOL_MAX.`; underscore key -> names `CompoundKeys` entry; slice -> comma-separated; map -> `APP_X_*`.
- Nothing required; `additionalProperties: false` everywhere -> typos fail `helm lint`.
- `DoNotReference` reflector -> per-path schemas (no `$defs`); recursive type -> `*ErrUnsupportedType` via iterative cycle check (HISS-01), never reflector stack overflow.
- Golden: `__snapshots__/config_test.snap`; refresh `UPDATE_SNAPS=true go test ./jsonschema/`.

## Why santhosh-tekuri/jsonschema/v6 (validation)

- Most complete draft support (2020-12 / 2019-09 / draft-7/6/4) of Go libs;
 passes official JSON-Schema-Test-Suite.
- Zero non-stdlib deps; no CGO. Alternatives considered: `xeipuuv/gojsonschema`
 (unmaintained, draft-4 only), `qri-io/jsonschema` (draft-7, lighter coverage).

## Why invopop/jsonschema (generation)

- Verified on pkg.go.dev (2026-09): `invopop/jsonschema` latest is v0.14.0
 (April 2026, active — Go ≥1.24 requirement tracks current toolchain).
 `mcuadros/go-jsonschema-generator` — alternative named in
 `docs/FLEET_GO_DEMAND.md` — has no tagged release and its last commit is
 from March 2020 (pseudo-version only): unmaintained.
- Reflects nested structs, slices/maps, `omitempty`/`omitzero` → optional,
 and `jsonschema:"enum=a,enum=b"` struct tag → `enum`; matches shapes
 `Compile`/`Validate` already expect (draft 2020-12).
- **Why `santhosh-tekuri/jsonschema/v6` (existing validation dependency)
 cannot do this**: verified by grepping its exported top-level API (v6.0.3,
 version pinned in `go.mod`) — its only exported functions are
 `UnmarshalJSON` (parse JSON into decoder's `any` shape), `NewCompiler`
 (start `Compiler`), and `LocalizableError` (format validation error).
 Nothing reflects Go type into schema; package only ever *consumes*
 already-authored schema (`Compile` + `Validate`). Generating schema
 needs `reflect`-based walk over Go struct tags — different capability
 entirely, not omission in how we call existing dependency.

## Notes

- `$schema` in document selects draft; absent that, compiler default
 (2020-12) applies.
- Errors are wrapped `jsonschema: ...`; `Validate` reports first failure.
- For struct-field validation (not external schemas) use `core/validate/` (go-playground)
 instead — this package is for validating against *authored JSON Schemas*.
- `Generate` always produces self-contained document. Reflected type and every
 referenced type live under `"$defs"`, including recursive references.
 Document root is `{"$ref": "#/$defs/<TypeName>", "$defs": {...}}`, never
 reflector `ExpandedStruct` output. Inlining deletes root type's `$defs` entry
 after copying it to top level. Any `$ref` back to that type then dangles,
 including self-recursive fields and mutually recursive pairs. `Compile`
 refuses that document. See
 `TestGenerate_SelfReferential` / `TestGenerate_MutuallyRecursive` in
 `generate_test.go`.
- `Generate` recovers from reflector's panic on kinds it cannot represent
 (`chan`, `func`, `complex64/128`, `unsafe.Pointer`.) and reports it as
 `ErrUnsupportedType` (carrying `v`'s Go type name) instead — never let
 that panic, or raw recovered value, escape to caller.
- `RoundTrip(v)` is convenience for tests/smoke-checks: it generates schema
 from `v`'s type, then validates `v` itself (marshaled to JSON) against it —
 useful to catch `jsonschema:"minimum=..."`/`pattern=...` struct-tag
 constraint that sample value itself violates.

Why invopop/jsonschema, dependency diligence: [REFERENCE.md](REFERENCE.md). Read before changing this package.
