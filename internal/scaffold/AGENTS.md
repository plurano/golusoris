<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — internal/scaffold

Bounded subprocess runner. User today: `golusoris bump`; application builder joins later (ADR-0030).

## Contract

- `NewRunner(ctx)` runs `git rev-parse --local-env-vars` once; missing `git`, non-zero exit, empty/invalid name, or truncated output -> error (no fallback list). Git stderr goes into error text, never into list.
- Child env strips listed Git repo-local names (case-insensitive on Windows, exact elsewhere); keeps `HOME`, `PATH`, SSH vars, identity set through `GIT_AUTHOR_*`/`GIT_COMMITTER_*`. Config passed through `GIT_CONFIG_COUNT` or `GIT_CONFIG_PARAMETERS` goes too: Git lists both names. `Command.Dir` sets `PWD`.
- `Runner.Run(ctx, Command)` defaults `Timeout` = 5m and `OutputLimit` = 64 KiB, rejects negative limits, sets 1s `WaitDelay`, honors earlier caller cancel/deadline.
- Timeout/cancel -> direct child killed only, descendants may outlive `Run`. Exit 0 + descendant holding output open past `WaitDelay` -> `exec.ErrWaitDelay` + incomplete output.
- Combined stdout/stderr caps at `OutputLimit` with truncation marker; errors wrap `"scaffold: ..."` once, preserving `errors.Is`/`errors.As` for context errors and `*exec.ExitError`.
