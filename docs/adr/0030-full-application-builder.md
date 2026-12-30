<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# ADR-0030: Build full applications with `golusoris init`

- **Status**: Proposed
- **Date**: 2026-12-26
- **Deciders**: @lusoris
- **Tags**: `cli`, `mcp`, `scaffold`, `governance`

## Context

`golusoris init` starts an application today, but it does not build one. `initApp` in `cmd/golusoris/internal/scaffold/init.go` writes four files: `go.mod`, `cmd/app/main.go`, `LICENSE` and `REUSE.toml`. It overwrites files that already exist, and the year and the Go version are fixed in the code.

Three more facts shape the design:

- **Two module lists.** `knownModules` in `cmd/golusoris/internal/scaffold/add.go` holds eight modules by hand. `capabilities.yaml` is the tested catalogue of all of them.
- **No shared code.** The scaffold package is internal to `cmd/golusoris`, so `cmd/golusoris-mcp` cannot import it. Its tools only return text that says which command to run.
- **Scattered parts.** Starter files live in `template/`, `tools/Dockerfile.template`, `examples/minimal` and `examples/full`. [`docs/ci-downstream.md`](../ci-downstream.md) explains how to copy some of them by hand. `sveltesentio` ships packages and an integration app, but no application template.

## Decision

`golusoris init` builds a whole application in one command:

- a Go backend with the chosen modules
- a front end with `sveltesentio`
- `goenvoy` clients ([ADR-0010](0010-goenvoy-multimodule-clients.md))
- a dev container and a container image
- release files and documentation files

Each template comes from the repository that owns the part. `praetorctl adopt` supplies the quality gates ([ADR-0019](0019-praetor-governance-and-capability-contract.md)). There is no second builder in `sveltesentio`, `goenvoy` or `praetor`.

The code moves to one package, `internal/scaffold`, which both `cmd/golusoris` and `cmd/golusoris-mcp` import. It runs Copier `9.19.3` as a subprocess with a deadline and an output limit, as `cmd/golusoris/internal/scaffold/bump.go` already does for the Go tool. `internal/scaffold/copier/requirements.in` and `internal/scaffold/copier/requirements.lock` pin Copier and its dependencies for hash-checked installation in CI and the dev container, because a full lock covers every dependency and not only `copier`; the builder accepts only the version in `internal/scaffold/copier/requirements.in`, and Renovate (`renovate.json`) plus `scripts/ci/regenerate.py` update both files together.

Copier renders the templates and later replays template changes on the application. Every template keeps its own answers file, so each part can be updated by itself. These rules set the trust boundary:

- Template addresses come from a fixed list in the Go code, at exact release tags.
- Before each update, the Go code reads `_src_path` and `_commit` from the answers file. It refuses duplicate keys, so that it and Copier cannot read different values from one file. The address must equal the entry in the fixed list, and the version must be a release tag; anything else stops before Copier starts.
- Copier runs without `--trust` and with its own settings file, which holds only `{}`. The builder writes that file and names it in `COPIER_SETTINGS_PATH`. It replaces the settings of the user, so Copier runs no template task. A file without content does not work, because Copier refuses it.
- Installing packages, generating clients, building and testing do run content of the rendered project. `init` runs these steps only with templates from the fixed list. Front-end packages are installed with `--ignore-scripts`, and a package that needs its script is allowed by name. `--ignore-scripts` does not stop everything: `pnpm` still runs the project's `.pnpmfile.cjs`.
- An update runs none of these steps. It prints the commands for the user.

Go code does everything around Copier. During `init`, the steps run in this order:

1. refuse a target below the root of an existing Git repository, or a target that is not empty apart from `.git` at a repository root
2. read the module choice from `capabilities.yaml`
3. render the templates with Copier
4. run `git init` when `.git` is absent
5. add the `origin` remote when it is absent
6. run `go mod tidy`, install the front-end packages and generate the clients
7. run `praetorctl adopt`
8. make one commit as the last step of `init` when it ran `git init`

After an update, Go code looks for conflicts.

The proof is a CI job that generates an application, builds it, runs its tests, starts it, and gets an answer from the backend and from the page. Later one existing repository is rebuilt with the builder.

We revisit this decision if the command has to be a single binary, or if the MCP server has to run from an image without Python. Then a Go renderer with its own three-way merge replaces Copier behind the same package.

### 1. Where the template lives

The template stays in this repository. A new `copier.yml` at the root points to `template/` with `_subdirectory`, and names `.copier-answers.golusoris.yml` as its answers file.

- `template/` keeps its dev container and workflow files. It gains the Go backend, a `Dockerfile` that replaces hand copies of `tools/Dockerfile.template`, release files and documentation files.
- Files that contain variables end in `.jinja`. `go.mod.jinja` is therefore no module for `scripts/ci/go-modules.sh`.
- `shouldSkipDir` in `capabilities_test.go` has to skip `template/`, which it does not do yet.

A separate repository would avoid two limits: Copier takes one template per repository, and it records `core/vX` as the version when `vX` and `core/vX` point to the same commit. An update still worked with that recorded tag when we tested it on 2026-12-26. Keeping the template here means one commit changes the framework and its template together.

### 2. How the example stays equal

`examples/full/main.go` becomes output of the builder. The catalogue is far larger than one example, so a checked-in selection file lists the modules that `examples/full/main.go` wires today. CI renders that selection, compares the result with the checked-in file and fails on any difference. The same job builds and tests the rendered application against the checked-out framework with two `go mod edit -replace` entries, for the root module and for `core`. The root module's own `replace` does not apply to a consumer.

Comparing two hand-written files would not work. The example imports the collective package `golusoris`, while the builder writes direct imports so that an application links only what it chose.

### 3. How a chosen module becomes code

`capabilities.yaml` and `Package` in `core/capabilities/capabilities.go` gain optional fields, checked by `capabilities_test.go`. `knownModules` is deleted. For each module the catalogue then says:

- **Import and option:** the package and its `fx` option for `cmd/app/main.go`
- **Requirements:** the capabilities it needs, which are added to the choice
- **Configuration:** its starter keys and `CompoundKeys` (`core/config/config.go`)
- **Migrations:** the embedded files, as `MigrationsFS` in `outbox/outbox.go`, or a function such as the one in `jobs/migrate.go`
- **Readiness:** the readiness module of a dependency where one exists, such as `pgx.ReadinessModule` in `db/pgx/readiness.go`, which the builder wires for each chosen module

Checking module names needs the catalogue inside the binary. `go:embed` cannot reach a parent directory, and importing the root package links every subsystem. `internal/scaffold` therefore embeds a generated copy of `capabilities.yaml`, and a test fails when the copy and the original differ.

Every application starts from `bootstrap.Core` and `bootstrap.HTTP` in `bootstrap/bootstrap.go`, and mounts the health routes of `k8s/health`. The generated `cmd/app/main.go` requests `*http.Server`, because `bootstrap.HTTP` does not listen before something needs it.

### 4. Delivery in slices

Each slice lands by itself and is proven in CI.

1. **Backend.** Shared package, catalogue fields, Go backend with chosen modules, container image, dev container. The generated application includes at least one database module, builds, passes its tests, starts and answers `/livez` and `/readyz` against a real database. `/readyz?verbose=1` lists the `postgres` check as up, and `/readyz` fails after the CI job stops that database.
2. **Front end.** `sveltesentio` first gets an application template. The builder adds it through `httpx/inertia` ([ADR-0009](0009-gonertia-for-inertia-adapter.md)) and `httpx/vite`. Backend and page both answer.
3. **Clients and project files.** `goenvoy` clients, release files, documentation files, `praetorctl adopt`, and updates with a conflict check.
4. **MCP.** `cmd/golusoris-mcp` calls the shared package.
5. **Proof.** One existing repository is rebuilt. `init` builds into a new directory, and the application's own code is then moved over by hand. The existing repository is changed only through a normal pull request.

The backend comes first because the front end waits for a template in another repository.

### 5. What the MCP server may write

The caller names a target directory. The server writes only below it and refuses `..`, symlinks that lead outside, and any `init` target below the root of an existing Git repository or not empty apart from `.git` at a repository root. Standard output stays reserved for the protocol.

Some variables make Git work in another repository, whatever directory it runs in, `GIT_DIR` for example. The shared package therefore removes every variable that `git rev-parse --local-env-vars` lists from the environment of each program it starts: Git, Copier, `praetorctl` and the build tools. This holds for the command line and the server. The user's identity and SSH settings are not on that list and stay.

Before any command that writes, the server also asks Git where it would work. It runs `git rev-parse --path-format=absolute --git-dir --git-common-dir --show-toplevel` in the target. It continues only if the first two answers are `.git` directly below the real path of the target, the third is that path itself, and `.git` is not a symlink. Any other answer or an error is a refusal. An update always needs this check to pass. `init` skips it only for a target without `.git` when neither the target nor a directory above it has a `.git` entry. An error from Git never counts as "outside a repository".

One rule covers the known redirects: a `.git` file in a linked worktree or a submodule, an empty `.git` directory below another repository, a `commondir` file, and a `core.worktree` setting. In these cases Git keeps its data or its files somewhere other than the named directory, so a write could land outside it. Users of such a layout, or of an application below a repository root, run the command line instead. The check does not look at single files or directories inside `.git`: Git follows a `config` file or an `objects` directory that is itself a symlink. The next paragraph covers why that is accepted.

The caller also controls the answers file and the Git configuration of the directory it names. Every update checks `_src_path` and `_commit` against the fixed list before Copier starts. The server never runs install, generate, build or test steps for an update. The content of the named directory's `.git` counts as trusted because Git reads its configuration and hooks.

The writing tools exist only over stdio, where the client that starts the server already runs as the user. Over HTTP (`--transport http`) they are not registered. The `/mcp` route has no client authentication today, and Git can run a program that the configuration of a named directory sets, for example through `core.fsmonitor`. Offering them over HTTP needs its own decision record that covers client authentication, authorization and who vets the repositories.

The `## Never` section of `cmd/golusoris-mcp/AGENTS.md` forbids side effects today. Afterwards it says: never run a command or fetch a template address that the caller supplies, never fetch an address recorded in the application unless it matches the fixed list, never pass `--trust`, never write outside the named directory.

### 6. Git during init and update

One application is one repository. Copier updates only clean Git repositories that already have a commit. `init` accepts a missing or empty directory outside any Git repository, or the root of a Git repository that holds only `.git`, such as a fresh clone of an empty repository. It refuses a directory below the root of an existing Git repository before rendering, because `praetorctl adopt` needs `.git` in the target directory itself.

- Outside a Git repository, `init` renders the templates, runs `git init`, adds `origin`, runs `go mod tidy`, package install, client generation and `praetorctl adopt`, and makes one commit as its last step, with the user's Git identity and hooks. If that commit fails, the files stay, and the command names the failed step and exits with an error.
- In a repository root that holds only `.git`, `init` does not run `git init` and makes no commit. It tells the user to commit before the first update.
- `praetorctl adopt` takes the owner and the name of the repository from the `origin` remote, and its audit fails without them. When `origin` is absent, `init` adds it before `praetorctl adopt` runs, because a later `praetorctl adopt` run does not fill in the missing owner and name. `init` takes the remote address from the module path when that path names a repository, and never contacts the remote. A module path names a repository only when the host is `github.com`, `gitlab.com` or `codeberg.org` and exactly an owner and a name follow; a `/vN` suffix is ignored. The default path `github.com/example/<name>` counts as naming no repository, so the builder never adds a remote for a repository the user does not own. Every other path needs an option with the remote address.
- One update run updates one template. The Go code first checks that the target is in a Git repository with at least one commit and no uncommitted files. The Go check covers the whole repository, while Copier looks only at the project's own directory. An update never commits. The user reviews and commits, then updates the next template. The command names the templates still to update.

### 7. When something fails

| Case | Behavior |
| --- | --- |
| Python, Git or Copier missing or wrong version | Stops before any directory is created |
| Unknown module | Stops before any file or network access |
| No `origin`, and neither the module path nor an option names a repository | Stops before rendering |
| `origin` exists, but its address names no owner and repository | Stops before rendering |
| Target below the root of an existing Git repository | Stops before rendering |
| Target not empty, apart from `.git` at a repository root | Stops before rendering |
| `.git` exists, but Git would work outside the target or reports an error (MCP server only) | Stops before any command that writes |
| Update target without its own `.git` directory (MCP server only) | Stops before any command that writes |
| Answers file names another address or no release tag | Stops before Copier starts |
| No Git repository, no commit or uncommitted files at an update | Stops before Copier starts and names what to do |
| No network | Stops at the deadline and removes its temporary directory |
| Template tag gone | Stops and does not fall back to a branch |
| `git init`, adding `origin`, `go mod tidy`, package install, client generation or `praetorctl adopt` fails | Keeps the files, makes no commit, names the failed step, prints the commands that are left and exits with an error |
| First commit of `init` fails | Keeps the files, names the step and exits with an error |
| Conflict during an update | Lists the files and exits with an error |

The last case needs its own check, because Copier exits 0 after a conflict. The Go code reads the Git status for unmerged files and searches for conflict markers.

When a step after rendering fails, a second `init` refuses the target directory because it is not empty, so the user runs the printed commands or deletes the directory.

## Alternatives considered

| Option | Evaluation |
| --- | --- |
| Copier `9.19.3` subprocess behind `internal/scaffold` | Chosen: multi-template answers files, update replay, no template tasks when run without `--trust` and with its own settings file; Go wraps post-steps and conflict checks. |
| Own Go renderer plus three-way merge (`kubebuilder alpha update` model) | Rejected for now: single binary, but fetch, answers, deletions, renames, and three-way merge become custom code; kept as revisit path. |
| `hay-kot/scaffold` SDK | Rejected: Go, but the SDK is unreleased and does not update generated files. |
| Gruntwork `boilerplate` | Rejected: Go library, no update replay for generated projects, large dependency tree. |
| Cookiecutter with `cruft` | Rejected: splits generation from update replay across two tools, and `cruft` had one release (`2.17.0`) after a two-year pause. |
| `golang.org/x/tools/cmd/gonew` | Rejected: copies a Go module without template variables, multi-repo layers, or updates. |
| `sv` `1.12.1` | Rejected: front end only, no update replay, and writes caret dependency ranges instead of pins. |
| Backstage scaffolder | Rejected: requires operating a server instead of a local CLI and stdio MCP binary. |

## Consequences

- `golusoris init` needs Python 3.11 or newer, Git 2.31 or newer (the first with `rev-parse --path-format`), Copier `9.19.3`, Go, Node tooling and `praetorctl` on the machine.
- The command line and the MCP server share one tested implementation, and `capabilities.yaml` is the only module list.
- Applications commit their `.copier-answers.*.yml` files, so later template fixes can be replayed.
- The user commits between two template updates, because Copier updates only a clean Git repository.
- A change to a module's setup also changes the template and the example, in the same pull request.

## Open questions

@lusoris answers each of these before the named slice starts.

- **Slice 2:** which variables, answers file name and package manager command does the `sveltesentio` template use?
- **Slice 3:** does `goenvoy` need its own template, or is wiring in `template/` enough?
- **Slice 5:** which existing repository is rebuilt first?

## References

- [Copier 9.19.2 documentation](https://copier.readthedocs.io/en/v9.19.2/) and source files `copier/_subproject.py` and `copier/_main.py` in [`copier-org/copier` at `v9.19.2`](https://github.com/copier-org/copier/tree/v9.19.2).
- [ADR-0009](0009-gonertia-for-inertia-adapter.md), [ADR-0010](0010-goenvoy-multimodule-clients.md) and [ADR-0019](0019-praetor-governance-and-capability-contract.md).
- [npm configuration documentation for `--ignore-scripts`](https://docs.npmjs.com/cli/using-npm/config#ignore-scripts).
