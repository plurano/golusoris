<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# `.config/hiss/` — the HISS-20 enforcement coverage catalogue and its corpus

Every claim in [`coverage.yaml`](coverage.yaml) is replayed against `testdata/` by
`praetorctl hiss coverage --verify` (`make hiss-coverage`, the lefthook pre-commit job
`hiss-coverage`, and `make verify-all`). A claim is only as good as the fixture that
demonstrates it.

## Layout

```text
.config/hiss/testdata/HISS-NN/<language>/
  positive/   code that violates the invariant and that the claimed mechanism reports
  negative/   legitimate code the mechanism must NOT report
  gap/        real violations that go undetected — what the claim does not cover
```

`<language>` matches the claim: source-language cells use `go`, `python` or `c`; the
HISS-10 and HISS-16 document cells use `markdown`, the HISS-10 and HISS-11 workflow cells
`workflow-yaml`. Only languages this repository actually
contains are declared.

## What the verifier checks

Each fixture is copied alone into a temporary directory and scanned in isolation, so a
finding can never be attributed to a neighbouring file.

- A claim whose `runner` is omitted is decided by the HISS scanner (`praetorctl audit`), and
  the verifier replays it: every `positive/` fixture must be reported for that rule id, every
  `negative/` and `gap/` fixture must not.
- A claim naming any other `runner` — including `golangci-lint`, `ruff`, `clang`,
  `python-unittest`, `gitleaks`, `baseline`, `dedupe`, `ci`, `compile-context`,
  `hiss-coverage`, or `state` — is **delegated**. The verifier does not run
  that tool, so it checks the *attribution* instead: the HISS scanner must report none of the
  fixtures. A rule credited to semgrep while the scanner is quietly deciding it names the
  wrong mechanism, and that is what this direction catches.

For a delegated claim the enforcement evidence is the measurement quoted in its `rationale`,
taken from running the named tool against the named fixture. Read it before trusting the
state.

## Conventions

- Fixtures are ordinary source files with no build tag. The Go toolchain never compiles them:
  `go build`, `go vet` and `golangci-lint` all skip any directory named `testdata`, and the
  `go_files()` helper in `scripts/hooks/lib.sh` filters `testdata/` out of the gofumpt, gci,
  govet and golangci-lint pre-commit hooks. `praetorctl audit` and `praetorctl dedupe scan`
  skip it too, which is why a deliberately duplicated pair under `HISS-19/go/positive/` does
  not count as repository debt.
- Every fixture carries the repository's SPDX header (`LICENSING.md`).
- Go fixtures use `package p` so any two of them can share a directory.
- One fixture demonstrates one shape. Splitting a file is cheaper than debugging why a
  two-shape fixture reported only once.
- Shell and workflow-YAML fixtures stay outside the production selectors. Their
  policy tests invoke the pinned tools directly.
- Custom Semgrep fixtures live separately under
  `.config/hiss/semgrep/testdata/`; `scripts/hiss/semgrep-fixtures.sh` replays
  them from a temporary copy using the declared Semgrep image digest.
- Name a fixture after its shape (`plugin-open.go`, `semaphore-channel.go`). Its doc comment
  says why it is or is not a violation and, for a `gap/` fixture, what would have to change
  for the rule to decide it.
- The fixture tree holds fixtures only: the verifier fails on any file that belongs to no
  declared rule and language, a README included.

## Custom Semgrep coverage

| Rule | Invariant | semgrep rule id |
| --- | --- | --- |
| HISS-02 | Bounded I/O | `no-default-http-client-in-tests` |
| HISS-06 | Bounded Concurrency | `no-unbounded-goroutine-in-loop` |
| HISS-08 | Static Determinism | `no-dynamic-code-loading`, `no-dynamic-exec-command` |
| HISS-09 | Reference Safety | `unsafe-requires-safety-proof` |

Each rule's comment block in `.semgrep.yml` names the shapes it decides **and
the shapes it does not** — an absent claim is honest, an unbacked one is the
defect this mechanism exists to prevent. The `gap/` fixtures are what hold the
second half of that comment to account.

## Delegated HISS-10 coverage

| Language | Runner | Replay |
| --- | --- | --- |
| Python | Ruff | `scripts/ci/python-lint-policy_test.sh` |
| C | Clang + clang-tidy | `scripts/ci/c-quality-policy_test.sh` |
| Markdown | Praetor documentation gate (`tools/markdownlint/verify.mjs`) | Praetor's locked `node tools/markdownlint/verify.mjs --self-test` |
| MkDocs Markdown | MkDocs strict build | `scripts/ci/mkdocs-build-policy_test.sh` |
| Shell | ShellCheck | `scripts/ci/shellcheck-policy_test.sh` |
| Workflow YAML | actionlint | `scripts/ci/actionlint-policy_test.sh` |
| HCL | Terraform | `scripts/ci/terraform-policy_test.sh` |
| Kubernetes YAML | kubeconform | `scripts/ci/kubeconform-policy_test.sh` |

`.config/hiss/coverage.yaml` declares scanner and delegated states.
`praetorctl hiss coverage --verify` verifies scanner claims and attribution;
each delegated policy test proves its tool's positive, negative, and gap
fixtures.

HISS-15 Python execution is replayed by
`scripts/ci/python-tests-policy_test.sh`; its passing positive-only gap records
that unittest execution cannot decide 3D test shape.

HISS-21 Go portability is replayed by `scripts/ci/portability_test.py` and the
three-OS workflow. Its gap records that a successful `go test -short` can still
contain only a stated platform skip; the driver prevents zero modules, packages,
or phases, but does not reinterpret Go test events.

## Adding or moving a fixture

When a rule gains coverage, move the fixture from `gap/` to `positive/` and update the claim
in the same PR as the mechanism. In full:

1. Move or add the matching fixture under
   `.config/hiss/testdata/HISS-NN/<language>/{positive,negative,gap}/`. Keep the negatives.
2. Update the claim's `state` in `coverage.yaml` and name the exact decider in `mechanism`.
3. Base `rationale` on measured tool output, never on an inference from configuration alone.
4. When a tool other than the HISS scanner decides the claim, set `runner`; an omitted
   `runner` means `praetorctl audit`.
5. Run `make hiss-coverage`. Never weaken a fixture to make a stale claim pass.
