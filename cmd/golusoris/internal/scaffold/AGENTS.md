<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — cmd/golusoris/internal/scaffold/

Implements `golusoris` CLI subcommands (cobra, built via `clikit`).
Internal package — not importable by apps; consumed only by
`cmd/golusoris/main.go`, which assembles root command.

## Commands

```go
scaffold.InitCmd()  // golusoris init <name> [--module path]  — scaffold a new app
scaffold.AddCmd()   // golusoris add [module]                 — print fx wiring snippet
scaffold.BumpCmd()  // golusoris bump [version]               — go get + go mod tidy
```

- **init** writes `go.mod` + `cmd/app/main.go` from `text/template` into `./<name>`;
 validates name (rejects path/shell metacharacters), defaults module
 path to `github.com/example/<name>`.
- **add** looks up short name (`db`, `http`, `otel`, `cache`, `jobs`,
 `auth-oidc`, `authz`, `k8s`) in `knownModules` and prints import + fx var;
 bare `add` lists them.
- **bump** runs `go get github.com/golusoris/golusoris@<version>` then
 `go mod tidy` via `internal/scaffold.Runner` (5m timeout, 64 KiB diagnostic
 cap, 1s post-cancel wait, Git repo-local env stripped) and points at
 `docs/migrations/` for breaking-change notes.
 `bump_moved.go` (`github.com/golusoris/golusoris` ->
 `github.com/plurano/golusoris`): dormant until framework path moves to
 `github.com/plurano/golusoris` or below; moves only
 `github.com/golusoris/golusoris` and modules below framework path; other
 old-owner modules stay on own path until separate releases ship; regular
 `go.mod` and optional `go.sum` only (symlinks followed, dangling `go.sum`
 symlink refused before edits); moved requirements
 accept only known harmless effective `GOFLAGS` flags before backup or edits; rejects moved
 `replace` directives and `.go` symlinks outside root module before file edits;
 rewrites `.go` + `*_test.go` imports only for moved `require` modules while
 preserving main module imports and `tool` lines (longest module path owns a
 path, so a moved module required below main module moves; skips nested modules with own
 `go.mod`); drops old `require` lines, moves external moved `tool` lines, runs
 one `go get` (`framework@<version>` + direct moved modules `@latest`) then
 `go mod tidy`, prints untouched surfaces (`go:generate`, linker flags,
 `vendor`, `testdata`, nested modules); backs up originals before replacement
 and restores them byte-for-byte on failure. Failed restore, or any failure once
 first editing go command is reached: retain and name recovery directory.
 Possible surviving Go process: compare `go.mod` and `go.sum` before continuing.

## Notes

- Each command is built with `clikit.Command(use, short, clikit.WithRunE(...))`,
 not raw `&cobra.Command{}` — keep that for consistent help/error formatting.
- Keep `knownModules` in sync with exported `golusoris.*` fx vars when
 modules are added or renamed.
- `exec` / `os.Create` `//nolint:gosec` sites are justified (operator-supplied
 CLI args, not user input) — preserve justification if touched.

## Tests

- `bump_upgrade_internal_test.go` runs bump against file-based module proxy.
- `bump_moved_internal_test.go` covers moved-framework-path migration,
 non-framework old-owner module preservation, main-module import/tool
 preservation, symlink refusal, nested modules, moved `replace` rejection,
 `go mod edit -json` stderr tolerance, and failure rollback against file-based
 proxy.
