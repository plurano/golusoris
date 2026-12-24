<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Reference — k8s/nri/

## Key surface

| Symbol | Purpose |
| --- | --- |
| `Hooks` | `CreateContainer` / `StartContainer` / `StopContainer` / `RemovePodSandbox` callbacks — all four mandatory |
| `Options` | `name`, `index`, `hook_timeout` (koanf, prefix `nri`) |
| `ProvideHooks(hooks)` | `fx.Option` supplying `Hooks` to `Module` |
| `New(opts, hooks)` | non-fx constructor — builds a `Registration` without connecting |
| `Registration.Stub` | the underlying `nristub.Stub` — `Start`/`Run`/`Stop`/`Wait` |

## Testing

`nri_test.go` covers construction (`newRegistration` — hook validation,
timeout validation, name/index → stub-option wiring) against hand-rolled
`fakeStub` implementing `nristub.Stub`, and `*plugin` adapter's hook
dispatch (round-trip, error propagation, timeout) directly — no real
containerd socket is ever opened. `New` itself is also safe to unit-test
without cluster: `nristub.New` only validates and assigns identity: real connection happens on `Stub.Start`/`Stub.Run`.
