<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Docstring Go helper

- Purpose: Go side of `scripts/ci/docstring_coverage_policy.py`; function spans, doc comments, complexity.
- Input: stdin, one Go source file; output: stdout JSON `{funcs, generated, error, line}`.
- Function keys: `name` (`Type.Method` for methods), `doc_line`, `line`, `end`, `doc`, `complexity`.
- Doc: `FuncDecl.Doc.Text()` non-empty; directive-only comments (`//go:noinline`) count as none.
- Complexity: gocyclo rule; 1 + `if`, `for`, `range`, non-default `case`/comm clause, `&&`, `||`; function literals included.
- Generated files (`ast.IsGenerated`): `generated: true`, no functions.
- Syntax error: `error` + `line` in JSON, exit 0; policy reports `parse-error`.
- Bounds: 8 MiB input, 65,536 functions, receiver unwrap depth 8; 20 s I/O deadline.
- Exit: 0 JSON response; 3 bound, transport or context error.
- Build: root module, standard library only; built once per process via `scripts/ci/go_helper.py`.
