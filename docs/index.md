<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# golusoris

golusoris is a Go framework for production backends: pick the modules you need for config, logging, database, HTTP, jobs and auth.

Most services need the same groundwork before they do anything useful: configuration, logging, a database pool, an HTTP server and health checks. golusoris provides these as [Uber Fx](https://github.com/uber-go/fx) modules, so you list what your service needs and spend your time on the rest. [SnatchArr](https://github.com/lusoris/SnatchArr)'s backend is built on it.

## Try it

You need Git and Go 1.27.5 or newer. Clone the repository and start [`examples/hello`](https://github.com/plurano/golusoris/blob/main/examples/hello/main.go):

```sh
git clone https://github.com/plurano/golusoris
cd golusoris
go run ./examples/hello
```

The line `[Fx] RUNNING` means the server is ready; press Ctrl+C to stop it. In a second terminal, run `curl http://localhost:8080/` to print `hello from golusoris`.

To use another port, set `APP_HTTP_ADDR` before starting the server:

```sh
APP_HTTP_ADDR=:9090 go run ./examples/hello
```

In PowerShell:

```powershell
$env:APP_HTTP_ADDR=":9090"
go run ./examples/hello
```

[`examples/minimal`](https://github.com/plurano/golusoris/blob/main/examples/minimal/main.go) adds a database, telemetry and Kubernetes, and needs Postgres and a kubeconfig (the file with the address and login of a Kubernetes cluster).

Before version 1.0, a minor release can change an API; the [migration guides](migrations/v0.23.0.md) say what to change.

## Quick start

When your service outgrows `examples/hello`, add more modules to `fx.New` for the capabilities you need:

```go
import (
    "github.com/golusoris/golusoris"
    "github.com/golusoris/golusoris/otel"
)

fx.New(
    golusoris.Core,       // config · log · clock · id · validate · crypto
    golusoris.DB,         // pgx pool · migrate
    otel.Module,          // tracer · meter · logs · OTLP exporter
    golusoris.HTTP,       // chi router · HTTP server
    golusoris.K8s,        // pod metadata · Kubernetes client
    golusoris.Jobs,       // river client · worker registry
    golusoris.CacheRedis, // rueidis distributed cache
    // ... add what you need
).Run()
```

By default, `core/config.Module` reads `APP_` environment variables, and you can also load YAML or JSON files. Packages without configuration expose constructors or options directly.

## Documentation map

- **[Contributing](https://github.com/plurano/golusoris/blob/main/CONTRIBUTING.md)**: explains how to set up a checkout, run local checks, sign off commits and open pull requests.
- **[Principles](principles.md)**: defines the coding, security, testing and release standards that every package follows.
- **[Architecture Decisions](adr/README.md)**: records why major design and dependency choices were made.
- **[Architecture](architecture/README.md)**: shows how applications and framework modules fit together.
- **[Migration Guides](migrations/v0.23.0.md)**: explains what to change when upgrading across minor versions, with older guides in the navigation menu.
- **[Capability contract](https://github.com/plurano/golusoris/blob/main/capabilities.yaml)**: maps each package to the capabilities it provides and the external libraries it replaces.
- **[Licensing](https://github.com/plurano/golusoris/blob/main/LICENSING.md)**: covers the licences for code and documentation along with contributor sign-off terms.
- **[Governance](https://github.com/plurano/golusoris/blob/main/GOVERNANCE.md)**: describes project scope and how maintainer decisions are made.
- **[Security](https://github.com/plurano/golusoris/blob/main/SECURITY.md)**: lists supported versions and explains how to report a vulnerability privately.
- **[Upstream Snapshots](upstream/README.md)**: holds API references for the exact dependency versions pinned in this repository.
- **[CI / Downstream Consumption](ci-downstream.md)**: shows how your service can reuse `tools/Makefile.shared` and the shared GitHub Actions workflows.

## The name

golusoris is Go, the programming language, plus lusoris, the name of the maintainer; it is said "go-lusoris".

The source lives on [GitHub](https://github.com/plurano/golusoris).
