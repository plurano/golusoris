<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — scripts/ci/

CI verification drivers, scripts, policy tests.

## Tools

| Script | Purpose |
| --- | --- |
| `ci_scope.py` | Diff-aware CI scope calculator (`modules`, `files`, `any`) |
| `comment_proof_policy.py` | Go comment naming direct requirement with version -> same comment names `Test` func of own package that shows behaviour; else red. Test content: reviewer judges |
| `cmd/workflow_actor_parser/` | Bounded YAML scalar and actionlint expression parser; actor-policy second barrier |
| `workflow_aliases.py` | Writes workflow YAML anchors/aliases out for line-based readers; unknown alias, reused anchor name or unread form -> exit 1; actor-policy YAML parser compares text before/after: other content or alias left -> exit 1; tagged anchor -> exit 1; aliases writing over 1 MiB -> exit 1; `steps: *name` kept for own reader |
| `policy-tests-expanded.sh` | Runs `make ci-policy-test` again on tree copy with every workflow alias written out: script reading workflows raw sees text behind aliases; `steps: *name` stays; `WORKFLOWS_EXPANDED=1` skips planted cases that edit aliases plus all identity-policy ones except wiring check `identity-policy-wired`; no alias in any workflow -> no second run |
| `workflow_identity_policy.py` | Reads `ci-go.yml` via actor-policy YAML parser: helper checkout without called-workflow identity check in front, with looser condition or other revision -> exit 1; default shell, unlisted workflow/job variable or job container -> exit 1; both identity steps pinned whole, each directly after job's own checkout; run by `verify-system-packages_test.sh` |

Scope: stdlib rule below covers Python tools in this table; existing shell policy tests (`*_test.sh`) run via `make ci-policy-test`, except four with own make targets: `gci-hook-test`, `go-modules-test`, `helm-backup-restore`, `text-register-policy`.

## Operational Rules

- Stdlib only, Python 3.12+, Linux/macOS/Windows portable.
- windows-panic-rescan gh wrapper: allow-listed transient API errors (HTTP 5xx, 429), 3 attempts with backoff; else fail closed.
- `CI_SCOPE_BASE` empty: full mode; base set: diff mode.
- Portability gate: new untracked, non-ignored paths after module phases -> failure.
- python-symlink-tmpdir.sh: every scripts/ci/*_test.py replayed under symlinked TMPDIR (verify-all, pre-push); temp path comparisons via Path.resolve(); Windows skip (8.3 names CI-only).
- Exit codes: 0 ok or match, 1 `any` found no match, 3 error (fail closed); callers treat every other code as failure.
