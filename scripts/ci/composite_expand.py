#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Expose reviewed publish steps to line-based policies without evaluating expressions."""

from __future__ import annotations

import re
import sys
from pathlib import Path
from textwrap import indent

MAX_LINES = 4096
MAX_DEPTH = 4
MAX_LINE_CHARS = 65536
ACTIONS = ("publish-tiny-image", "setup-image-signing")
LOCAL = "./.github/actions/"
EXEMPT_ACTIONS = (LOCAL + "setup-go", LOCAL + "install-cgo-libs")
INPUT = re.compile(r"\$\{\{ inputs\.([a-z][a-z0-9-]*) \}\}")
STEP = re.compile(r"(?m)(?=^      -(?:[ \t]|$)|^ {0,5}\S)")
CANONICAL_USE = re.compile(r"(?:      - |        )uses: (\./[^\s#'\"{}[\],]+)")
LOCAL_ACTION = re.compile(r"(?:\.|\\[xuU][0-9a-fA-F]+)/\.github\\?/actions\b")
LOCAL_USE_KEY = re.compile(
    r"""(?:^|[-{,\s?])['"]?uses['"]?\s*:\s*(?:[|>][-+0-9]*\s*)?(?:['"]?\./|"[^"]*\\)"""
)
ESCAPED_KEY = re.compile(r'(?m)^\s*(?:-\s+)?[{?]?\s*"[^"]*\\[^"]*"\s*:')
RUN_KEY = re.compile(r"(?:      - |        )run:(?:[ \t]+(?![\[{]).*)?")
WORKFLOW_CALL = re.compile(r"    uses: \./\.github/workflows/[\w.-]+\.ya?ml")
PATH_HEADER = re.compile(r"    paths(?:-ignore)?:\s*(?:\[.*)?")
BLOCK_SCALAR = re.compile(r"[|>][-+0-9]*(?:\s+#.*)?\s*")
FIELD = re.compile(r"""(['"]?)([\w-]+)\1: *(.*)""")


def read_bounded_lines(path: Path) -> list[str]:
    """Fail on overflow so a policy cannot silently check a prefix."""
    with path.open(encoding="utf-8") as source:
        lines = []
        for _ in range(MAX_LINES + 1):
            line = source.readline()
            if not line:
                return lines
            lines.append(line)
    raise ValueError(f"{path}: more than {MAX_LINES} lines")


def parse_field_header(line: str, column: int, seen: dict[str, str]) -> tuple[str, str]:
    """Read one mapping entry at column and reject ambiguous or duplicate keys."""
    match = FIELD.fullmatch(line[column:])
    if not match or line[:column] != " " * column:
        raise ValueError(f"unsupported composite field: {line.strip()}")
    quote, key, value = match.groups()
    if key in seen:
        raise ValueError(f"duplicate key: {key}")
    if quote and key not in {"if", "continue-on-error"}:
        raise ValueError(f"unsupported quoted key: {key}")
    return key, value


def keep_block_comment(line: str, column: int, key: str, block: bool) -> tuple[bool, str, bool]:
    """Classify a comment line as block-scalar text or a block-closing YAML comment."""
    if block and line.startswith(" " * (column + 1)):
        return True, key, True
    return False, ("" if block else key), False


def fields(text: str, column: int) -> dict[str, str]:
    """Keep nested text with its parent and reject ambiguous mappings."""
    result: dict[str, str] = {}
    key = ""
    block = False
    for line in text.split("\n")[:MAX_LINES]:
        stripped = line.lstrip()
        if not stripped:
            continue
        if stripped.startswith("#"):
            keep, key, block = keep_block_comment(line, column, key, block)
            if keep:
                result[key] += "\n" + line
            continue
        if key and line.startswith(" " * (column + 2)):
            result[key] += "\n" + line
            continue
        key, value = parse_field_header(line, column, result)
        result[key] = value
        block = BLOCK_SCALAR.fullmatch(value) is not None
    return result


def input_value(key: str, spec: dict[str, str], supplied: dict[str, str]) -> str:
    """Identity and other mandatory inputs cannot acquire a fallback."""
    if spec.get("required") == "true" and "default" not in spec:
        if supplied.get(key, "") in ("", "''"):
            raise ValueError(f"missing required input: {key}")
        return supplied[key]
    optional = {"trainer", "sidecar-skip-build", "build-contexts", "version"}
    if key in optional and spec.get("required") == "false" and spec.get("default") == "''":
        return supplied.get(key, "''")
    raise ValueError(f"unsupported input declaration: {key}")


def call_inputs(call: dict[str, str], declarations: str) -> dict[str, str]:
    """Accept only flat, explicit caller values and reviewed empty defaults."""
    supplied = fields(call.get("with", ""), 10)
    specs = fields(declarations, 2)
    unknown = supplied.keys() - specs.keys()
    if unknown:
        raise ValueError(f"unknown input: {min(unknown)}")
    for key, block in specs.items():
        value = input_value(key, fields(block, 4), supplied)
        if not re.fullmatch(r"''|'1'|[\w./=-]+|[\w./=-]*\$\{\{ [\w.-]+ \}\}[\w.-]*", value):
            raise ValueError(f"unsupported input value: {key}")
        supplied[key] = value
    return supplied


def check_token(chunk: str, step: dict[str, str]) -> None:
    """Bind the caller token to the registry password and the verifier environment."""
    expected = []
    if step.get("uses", "").startswith("docker/login-action@"):
        expected = ["          password: ${{ inputs.token }}"]
    elif step.get("name") == "Verify published supply-chain identity":
        expected = ["          GH_TOKEN: ${{ inputs.token }}"]
    lines = [line for line in chunk.splitlines()[:MAX_LINES] if "inputs.token" in line]
    if lines != expected or "github.token" in chunk.lower():
        raise ValueError("unexpected publish token use")


def validate_step(chunk: str) -> None:
    """Refuse duplicate step inputs and expressions that could become shell source."""
    step = fields("        " + chunk[8:], 8)
    check_token(chunk, step)
    for section in ("env", "with"):
        if section in step:
            fields(step[section], 10)
    if "run" in step:
        command = step["run"]
        if "${{" in command:
            raise ValueError("expression in composite run")
        if step.get("shell") != "bash":
            raise ValueError("composite run requires shell: bash")
        if "\n" in command and command.splitlines()[:2] != ["|", "          set -euo pipefail"]:
            raise ValueError("composite run requires set -euo pipefail")


def output_bindings(header: dict[str, str], call: dict[str, str]) -> dict[str, str]:
    """Expose only declared step outputs, under the id assigned by this caller."""
    outputs = {}
    for key, block in fields(header.get("outputs", ""), 2).items():
        value = fields(block, 4).get("value", "")
        if not re.fullmatch(r"\$\{\{ steps\.[\w-]+\.outputs\.[\w-]+ \}\}", value):
            raise ValueError(f"unsupported composite output: {key}")
        if not call.get("id"):
            raise ValueError(f"missing composite id: {call['uses']}")
        outputs["${{ steps." + call["id"] + ".outputs." + key + " }}"] = value
    return outputs


def action_body(path: Path, call: dict[str, str]) -> tuple[str, dict[str, str]]:
    """Read only the literal action grammar used by the signing and publishing steps."""
    text = "".join(read_bounded_lines(path))
    header = fields(text, 0)
    runs = fields(header.get("runs", ""), 2)
    if runs.get("using") != "composite" or not runs.get("steps"):
        raise ValueError(f"invalid composite steps: {path}")
    values = call_inputs(call, header.get("inputs", ""))
    body = indent(text.split("\n  steps:\n", 1)[-1], "  ")
    if not re.match(r"      -(?:[ \t]|$)", body):
        raise ValueError(f"invalid composite steps: {path}")
    for chunk in STEP.split(body)[1:MAX_LINES + 1]:
        local_call(chunk)
        validate_step(chunk)
    missing = set(INPUT.findall(body)) - values.keys()
    if missing:
        raise ValueError(f"unknown input: {min(missing)}")
    if re.search(r"\$\{\{[^}]*\binputs\b", INPUT.sub("", body)):
        raise ValueError("unsupported composite input expression")
    return INPUT.sub(lambda m: values[m[1]], body), output_bindings(header, call)


def next_quote_state(quote: str, escaped: bool, char: str) -> tuple[str, bool]:
    """Advance YAML quote and backslash-escape state by one character."""
    if escaped:
        return quote, False
    if quote == '"' and char == "\\":
        return quote, True
    if not quote and char in ("'", '"'):
        return char, False
    if char == quote:
        return "", False
    return quote, False


def strip_yaml_comment(line: str) -> str:
    """Remove an unquoted YAML comment while preserving hashes inside quotes."""
    if len(line) > MAX_LINE_CHARS:
        raise ValueError(f"workflow line exceeds {MAX_LINE_CHARS} characters")
    quote = ""
    escaped = False
    for index, char in enumerate(line[:MAX_LINE_CHARS]):
        if not quote and char == "#" and line[index - 1 : index] in ("", " ", "\t"):
            return line[:index].rstrip(" \t")
        quote, escaped = next_quote_state(quote, escaped, char)
    return line


def non_script_lines(chunk: str) -> list[str]:
    """Drop comments and step run scripts so action paths in shell text are ignored."""
    kept: list[str] = []
    in_run = False
    for raw in chunk.splitlines()[:MAX_LINES]:
        if in_run and (not raw.strip() or raw.startswith(" " * 9)):
            continue
        in_run = False
        line = strip_yaml_comment(raw)
        if not line.strip():
            continue
        if RUN_KEY.fullmatch(line):
            in_run = True
            continue
        kept.append(line)
    return kept


def has_local_signal(text: str) -> bool:
    """Detect any local action path or local uses mapping, regardless of YAML style."""
    return any(pattern.search(text) for pattern in (LOCAL_ACTION, LOCAL_USE_KEY, ESCAPED_KEY))


def is_path_filter_item(line: str) -> bool:
    """Allow one path-filter list entry that names a local composite directory or file."""
    if not line.startswith("      - "):
        return False
    item = line[8:]
    if len(item) >= 2 and item[0] == item[-1] == "'":
        return item[1:-1].startswith(LOCAL) and "'" not in item[1:-1]
    if len(item) >= 2 and item[0] == item[-1] == '"':
        return item[1:-1].startswith(LOCAL) and '"' not in item[1:-1] and "\\" not in item[1:-1]
    return re.fullmatch(r"\./\.github/actions/[^\s:#{}'\"]+", item) is not None


def is_allowed_non_call(lines: list[str]) -> bool:
    """Allow local paths in workflow path filters and job-level reusable workflow calls."""
    if PATH_HEADER.fullmatch(lines[0]):
        return True
    if len(lines) != 1:
        return False
    return is_path_filter_item(lines[0]) or WORKFLOW_CALL.fullmatch(lines[0]) is not None


def canonical_local_target(chunk: str, lines: list[str]) -> str:
    """Extract the single canonical local uses target or refuse nonstandard YAML."""
    if not chunk.startswith("      - "):
        raise ValueError("unsupported local composite syntax")
    targets: list[str] = []
    for line in lines[:MAX_LINES]:
        match = CANONICAL_USE.fullmatch(line)
        if match:
            targets.append(match[1])
        elif has_local_signal(line):
            raise ValueError("unsupported local composite syntax")
    if len(targets) != 1:
        raise ValueError("unsupported local composite syntax")
    pattern = r"      - [^\s{?!]" if targets[0] in EXEMPT_ACTIONS else r"      - [^\s{?!&]"
    if not re.match(pattern, lines[0]):
        raise ValueError("unsupported local composite syntax")
    return targets[0]


def local_call(chunk: str) -> tuple[str, dict[str, str]] | None:
    """Only unconditional calls can stand in for mandatory publication controls."""
    lines = non_script_lines(chunk)
    if not lines or not has_local_signal("\n".join(lines)) or is_allowed_non_call(lines):
        return None
    target = canonical_local_target(chunk, lines)
    if target in EXEMPT_ACTIONS:
        return None
    name = target.removeprefix(LOCAL)
    if target != LOCAL + name or name not in ACTIONS:
        raise ValueError(f"unknown local composite: {target}")
    return name, checked_call(chunk, target)


def checked_call(chunk: str, target: str) -> dict[str, str]:
    """Reject wrappers whose conditions or environment would be lost by inlining."""
    if not chunk.startswith("      - "):
        raise ValueError(f"unsupported composite call: {target}")
    call = fields("        " + chunk[8:], 8)
    for key in ("if", "continue-on-error"):
        if key in call:
            raise ValueError(f"conditional composite call: {key}")
    if call.keys() - {"uses", "id", "name", "with"} or call.get("uses") != target:
        raise ValueError(f"unsupported composite call: {target}")
    return call


def expand_level(text: str, root: Path, depth: int) -> tuple[str, bool]:
    """Limit output references to later steps of the same job and bound expansion."""
    result = []
    aliases: dict[str, str] = {}
    count = 0
    changed = False
    for chunk in STEP.split(text)[:MAX_LINES + 1]:
        if not re.match(r"      -(?:[ \t]|$)", chunk):
            aliases.clear()
        for alias, value in aliases.items():
            chunk = chunk.replace(alias, value)
        found = local_call(chunk)
        if found:
            if depth == MAX_DEPTH:
                raise ValueError(f"composite expansion exceeds {MAX_DEPTH} levels")
            name, call = found
            chunk, outputs = action_body(root / ".github/actions" / name / "action.yml", call)
            aliases.update(outputs)
            chunk += "\n"
            changed = True
        count += len(chunk.splitlines())
        if count > MAX_LINES:
            raise ValueError(f"expanded workflow: more than {MAX_LINES} lines")
        result.append(chunk)
    return "".join(result), changed


def expand_workflow(path: Path, root: Path | None = None) -> str:
    """Expand nested calls iteratively so cycles and excessive depth fail closed."""
    text = "".join(read_bounded_lines(path))
    if root is None:
        root = path.resolve().parent.parent.parent
    for depth in range(MAX_DEPTH + 1):
        text, changed = expand_level(text, root, depth)
        if not changed:
            return text
    raise ValueError("unresolved composite call")


def main(arguments: list[str]) -> int:
    """Print one completed workflow for shell policies and their fixture copies."""
    if len(arguments) != 1:
        raise ValueError("usage: composite_expand.py WORKFLOW")
    print(expand_workflow(Path(arguments[0])), end="")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main(sys.argv[1:]))
    except (OSError, ValueError) as error:
        sys.exit(f"composite expansion failed: {error}")
