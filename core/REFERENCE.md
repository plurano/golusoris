<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Reference — core/

## Packages

| Package | Capability keys | Purpose |
| --- | --- | --- |
| `config/` | `config.loader`, `config.env`, `config.watch` | koanf v2: env + file + YAML, hot reload |
| `codec/yaml/` | `config.yaml` | strict, bounded YAML codec; atomic `WriteFile` |
| `codec/jcs/` | `json.canonical` | RFC 8785 JSON canonicalisation; iterative, `MaxDepth`-bounded |
| `log/` | `telemetry.logging` | slog factory (tint / JSON) |
| `clock/` | `time.clock` | injectable clock — `time.Now` is banned elsewhere |
| `errors/` | `errors.typed`, `errors.problem_details` | typed errors → RFC 9457 status mapping |
| `crypto/` | `crypto.password`, `crypto.aead`, `crypto.token` | argon2id, AES-GCM, secure tokens |
| `crypto/receipt/` | `crypto.receipt` | Ed25519 Exit-0 receipts |
| `id/` | `id.uuid`, `id.ksuid` | UUIDv7 / KSUID |
| `retry/` | `resilience.retry`, `resilience.backoff` | capped exponential backoff + jitter on injected clock |
| `validate/` | `validate.struct` | go-playground/validator wrapper |
| `version/` | `build.version` | build metadata from ldflags / VCS |
| `clikit/` | `clikit.cli`, `clikit.cobra`, `clikit.ioc`, `clikit.completion`, `clikit.manpage` | cobra + fx CLI builder; shell completions, man pages, drift check (`tui/` stays in the root module) |
| `mcp/` | `mcp.server` | MCP server fx module (stdio / streamable-HTTP) |
| `gitx/`, `gitx/worktree/` | `git.runner`, `git.worktree` | bounded git exec; per-task worktrees |
| `astx/` | `ast.analyzer`, `ast.rewrite` | source walker, import rewriter, func metrics, go.mod reader |
| `capabilities/` | `needs.capabilities` | schema + loader for `capabilities.yaml` |
| `drain/` | `lifecycle.drain` | stop-hook seam between servers and a readiness drain |
| `tlsx/`, `tlsx/tlsxtest/` | `crypto.tls_files`, `crypto.tls_reload`, `test.tls_certs` | file-backed TLS, lazy rotation on handshake or one-shot client config; test CA |

## Developing

```sh
cd core && go build ./... && go test -race ./... && golangci-lint run --config ../.golangci.yml ./...
# or from the repo root:
make build-all ci-all
```
