<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — examples/hello/

Runnable first-contact example: `bootstrap.Core` + `bootstrap.HTTP`, serves `GET /` -> `hello from golusoris`. Zero external services, zero required env vars. `package main`, no exports. Smaller counterpart to `examples/minimal/` and `examples/full/`.

## What wires

```go
fx.New(
    bootstrap.Core,
    bootstrap.HTTP,
    fx.Invoke(func(r chi.Router) { r.Get("/", hello) }),
    fx.Invoke(func(*http.Server) {}), // make fx build server so listen hook registers
).Run()
```

Run:

```sh
go run ./examples/hello
APP_HTTP_ADDR=:9090 go run ./examples/hello
```

## Notes

- Keep composition in `options()` shared by `main` and `main_test.go`; keep in sync with `README.md` (`Try it`) and `docs/index.md`.
- Second `fx.Invoke` forces `*http.Server` construction so `OnStart` listen hook registers.
- Default listen address `:8080`; `APP_HTTP_ADDR` overrides.
