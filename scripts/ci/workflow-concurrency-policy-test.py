#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Check GitHub workflow concurrency keys, groups, cancel-in-progress scope, push queue-branch filters, and job-level always() rules."""

from __future__ import annotations

import datetime
import re
import subprocess
import sys
import tempfile
import unittest
import unittest.mock
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[2]
# Gitea runs on its own runner without this queue; its ci.yml keeps a ref-wide group.
WORKFLOW_DIRS: tuple[str, ...] = (".github/workflows",)
PR_EVENTS: tuple[str, ...] = ("pull_request", "pull_request_target")
CANCEL_EVENTS: frozenset[str] = frozenset((*PR_EVENTS, "merge_group"))

# path -> (reason, expiry). An expired entry fails like a missing group.
EXCEPTIONS: dict[str, tuple[str, str]] = {}

_TOP_KEY = re.compile(
    r"^(?P<q>['\"]?)(?P<key>[A-Za-z_-]+)(?P=q):(?=[ \t]|$)(?P<rest>.*)$"
)
_CHILD_KEY = re.compile(r"^  (?P<key>[A-Za-z_-]+):(?=[ \t]|$)(?P<rest>.*)$")
_CONCURRENCY_KEYS: frozenset[str] = frozenset(("group", "cancel-in-progress"))
_PUSH_FILTER_KEYS: frozenset[str] = frozenset(
    ("branches", "tags", "paths", "paths-ignore", "tags-ignore")
)
_PUSH_KEY = re.compile(r"^    (?P<key>[A-Za-z_-]+):(?P<rest>(?:[ \t].*)?)$")
_PUSH_SEQ_ITEM = re.compile(r"^(?P<indent>     *)-[ \t]+(?P<rest>\S.*)$")
_PLAIN_FILTER_SCALAR = re.compile(r"\A[A-Za-z0-9_./-][A-Za-z0-9_./*?+\[\]-]*\Z")
_FLOW_ITEM = re.compile(
    r"""[ \t]*(?P<item>'(?:[^']|'')*'|"(?:[^"\\]|\\["\\])*"|[^\s,\[\]{}'"]+)[ \t]*(?:,(?=[ \t]*\S)|\Z)"""
)
_BRANCH_PATTERN = re.compile(r"\A(?P<fixed>[A-Za-z0-9_./-]+)(?P<glob>[*?+\[].*)?\Z")
_JOB_KEY = re.compile(
    r"^  (?P<q>['\"]?)(?P<key>[A-Za-z_][A-Za-z0-9_-]*)(?P=q):"
    r"(?=[ \t]|$)(?P<rest>.*)$"
)
_EVENT_NAME = re.compile(r"(?P<q>['\"]?)(?P<key>[A-Za-z_][A-Za-z0-9_-]*)(?P=q)")
_EVENT_SEQUENCE = re.compile(r"^  -[ \t]+" + _EVENT_NAME.pattern + r"[ \t]*(?:#.*)?$")
_EVENT_SEQUENCE_ITEM = re.compile(r"^  -(?:[ \t]|$)")
_JOB_IF = re.compile(r"^    (?P<q>['\"]?)if(?P=q):(?=[ \t]|$)(?P<rest>.*)$")
_JOB_FIELD = re.compile(r"^    (?P<q>['\"]?)[A-Za-z_][A-Za-z0-9_-]*(?P=q):(?:[ \t]|$)")
_JOB_SEQUENCE = re.compile(r"^    -(?:[ \t]|$)")
_ALWAYS = re.compile(r"\balways\s*\(\s*\)", re.IGNORECASE)
_EXPRESSION_STRING = re.compile(r"'(?:[^']|'')*'", re.DOTALL)
_DOUBLE_QUOTED_SCALAR = re.compile(r'"(?:[^"\\]|\\["\\])*"', re.DOTALL)
_BLOCK_SCALAR_HEADER = re.compile(r"[|>][-+]?[ \t]*")
_PLAIN_SCALAR_START = re.compile(r"[A-Za-z0-9$(]")
_QUOTED_EXPRESSION_START = re.compile(r"[A-Za-z0-9$(!']")
_YAML_COMMENT = re.compile(
    r"""(?P<quoted>'(?:[^']|'')*'|"(?:[^"\\]|\\.)*")|(?<!\S)#[^\n]*""",
    re.DOTALL,
)
_CANCEL_EXPRESSION = re.compile(
    r"\A\$\{\{\s*github\.event_name\s*==\s*'[A-Za-z_][A-Za-z0-9_-]*'"
    r"(?:\s*\|\|\s*github\.event_name\s*==\s*'[A-Za-z_][A-Za-z0-9_-]*')*\s*\}\}\Z"
)
_GROUP_PART = re.compile(r"\$\{\{(?:[^'{}]|'[^']*')*\}\}")
_GROUP_SCALAR = re.compile(
    r"\A(?=[A-Za-z0-9_$])(?:[A-Za-z0-9_./+ -]|" + _GROUP_PART.pattern + r")+\Z"
)
# normalized expression -> (scope, has_pr_number)
_GROUP_PARTS: dict[str, tuple[str, bool]] = {
    "github.workflow": ("prefix", False),
    "github.event.pull_request.number": ("pr", True),
    "github.event.number": ("pr", True),
    "github.ref": ("ref", False),
    "github.event.pull_request.number || github.ref": ("ref", True),
    "github.event.number || github.ref": ("ref", True),
    "inputs.version || github.ref": ("ref", False),
    "github.ref || github.run_id": ("ref", False),
    "github.run_id": ("run", False),
    "github.event.pull_request.number || github.run_id": ("run", True),
    "github.event.number || github.run_id": ("run", True),
}


def _top_blocks(text: str) -> dict[str, tuple[str, list[str]]]:
    """Map each top-level key to its inline value and indented body lines."""
    blocks: dict[str, tuple[str, list[str]]] = {}
    current = ""
    for line in text.splitlines():
        match = _TOP_KEY.match(line)
        if match:
            current = match.group("key")
            blocks[current] = (match.group("rest").strip(), [])
        elif current and (line.startswith(" ") or not line.strip()):
            blocks[current][1].append(line)
        elif line.strip() and not line.startswith("#"):
            current = ""
    return blocks


def _readable_event_content(line: str, empty_value: bool) -> bool:
    return line.startswith("   ") or (
        empty_value and bool(_EVENT_SEQUENCE_ITEM.match(line))
    )


def _inline_events(inline: str, body: list[str]) -> set[str] | None:
    if not inline or inline.startswith("#"):
        return set()
    if _significant_lines(body):
        return None
    value = _without_condition_comments(inline).strip()
    names = [value]
    if value.startswith("[") and value.endswith("]"):
        content = value[1:-1].strip(" \t")
        names = content.split(",") if content else []
    matches = [_EVENT_NAME.fullmatch(name.strip(" \t")) for name in names]
    if any(match is None for match in matches):
        return None
    return {match.group("key") for match in matches if match}


def _events(blocks: dict[str, tuple[str, list[str]]]) -> set[str] | None:
    inline, body = blocks.get("on", ("", []))
    events = _inline_events(inline, body)
    if events is None:
        return None
    has_mapping = False
    empty_value = False
    for line in _significant_lines(body):
        key, empty = _job_entry(line)
        if key:
            events.add(key)
            has_mapping = True
            empty_value = empty
        elif has_mapping:
            if not _readable_event_content(line, empty_value):
                return None
        else:
            match = _EVENT_SEQUENCE.fullmatch(line)
            if not match:
                return None
            events.add(match.group("key"))
    return events


def _exception_findings(name: str, today: datetime.date) -> list[str] | None:
    if name not in EXCEPTIONS:
        return None
    reason, expiry = EXCEPTIONS[name]
    if today > datetime.date.fromisoformat(expiry):
        return [f"{name}: exception expired {expiry} ({reason})"]
    return []


def _append_block_line(
    fields: dict[str, str], key: str, block_indent: int, line: str
) -> tuple[str, int]:
    if not line.strip():
        return key, block_indent
    indent = len(line) - len(line.lstrip(" "))
    if indent < (block_indent or 3):
        return "", 0
    fields[key] = f"{fields[key]} {line.strip()}".strip()
    return key, block_indent or indent


def _append_plain_line(fields: dict[str, str], key: str, line: str) -> None:
    """Join an indented, non-blank, non-comment continuation line to a plain field."""
    stripped = line.strip()
    if line.startswith("   ") and stripped and not stripped.startswith("#"):
        fields[key] = f"{fields[key]} {stripped}" if fields[key] else stripped


def _concurrency_fields(lines: list[str]) -> dict[str, str]:
    """Read concurrency mapping fields, folding block scalars and multiline plain values."""
    fields: dict[str, str] = {}
    active_key = ""
    is_block = False
    block_indent = 0
    for line in lines:
        match = _CHILD_KEY.match(line)
        if match:
            key = match.group("key")
            value = match.group("rest").strip()
            is_block = bool(_BLOCK_SCALAR_HEADER.fullmatch(value))
            fields[key] = "" if is_block else value
            active_key = "" if not is_block and value.startswith(("|", ">")) else key
            block_indent = 0
        elif active_key and is_block:
            active_key, block_indent = _append_block_line(
                fields, active_key, block_indent, line
            )
        elif active_key:
            _append_plain_line(fields, active_key, line)
    return fields


def _group_parts(group: str) -> tuple[str, ...] | None:
    """Parse an allowlisted concurrency group into normalized expression parts."""
    if not _GROUP_SCALAR.fullmatch(group):
        return None
    parts = tuple(
        " ".join(part[3:-2].split()) for part in _GROUP_PART.findall(group)
    )
    if any(part not in _GROUP_PARTS for part in parts):
        return None
    return parts


def _has_scope(parts: tuple[str, ...], scopes: tuple[str, ...]) -> bool:
    """Report whether any normalized group part belongs to scopes."""
    return any(_GROUP_PARTS[part][0] in scopes for part in parts)


def _has_pr_number(parts: tuple[str, ...]) -> bool:
    """Report whether any normalized group part carries a pull request number."""
    return any(_GROUP_PARTS[part][1] for part in parts)


def _pr_key_findings(
    name: str, parts: tuple[str, ...], events: set[str]
) -> list[str]:
    """Require pull-request workflows to key their concurrency group by PR number or ref."""
    has_pr_number = _has_pr_number(parts)
    if "pull_request_target" in events:
        if not has_pr_number:
            return [
                (
                    f"{name}: pull_request_target runs share github.ref with the base "
                    "branch; key the group by github.event.pull_request.number or "
                    "github.event.number"
                )
            ]
        return []
    if (
        "pull_request" in events
        and not has_pr_number
        and not _has_scope(parts, ("ref",))
    ):
        return [
            (
                f"{name}: concurrency group is not keyed by PR number "
                "(github.event.pull_request.number or github.event.number) or ref"
            )
        ]
    return []


def _called_prefix_finding(name: str) -> str:
    """Return the literal-prefix concurrency finding for a workflow_call workflow."""
    return (
        f"{name}: a called workflow shares github.workflow with its caller; "
        "start the group with a literal prefix"
    )


def _concurrency_key_findings(name: str, lines: list[str]) -> list[str]:
    """Refuse quoted, unknown, or unreadable child keys under concurrency."""
    has_key = False
    for line in _significant_lines(lines):
        if has_key and line.startswith("   "):
            continue
        match = _CHILD_KEY.match(line)
        if match is None or match.group("key") not in _CONCURRENCY_KEYS:
            return [f"{name}: concurrency has a key the check cannot read"]
        has_key = True
    return []


def _called_group_findings(
    name: str, blocks: dict[str, tuple[str, list[str]]]
) -> list[str]:
    """Require a literal concurrency-group prefix on a called workflow without PR or queue triggers."""
    if "concurrency" not in blocks:
        return []
    key_findings = _concurrency_key_findings(name, blocks["concurrency"][1])
    if key_findings:
        return key_findings
    group = _concurrency_fields(blocks["concurrency"][1]).get("group", "")
    if _GROUP_SCALAR.fullmatch(group) and not group.startswith("${{"):
        return []
    return [_called_prefix_finding(name)]


def _group_findings(name: str, group: str, events: set[str]) -> list[str]:
    """Require a readable concurrency group with workflow prefix and PR key."""
    parts = _group_parts(group)
    if parts is None:
        return [
            f"{name}: concurrency group is not a known form, got {group or 'nothing'}"
        ]
    findings: list[str] = []
    if group.startswith("${{"):
        if "workflow_call" in events:
            findings.append(_called_prefix_finding(name))
        elif not _has_scope(parts, ("prefix",)):
            findings.append(
                f"{name}: concurrency group has neither github.workflow nor a "
                "literal prefix",
            )
    return findings + _pr_key_findings(name, parts, events)


def _cancel_events(cancel: str) -> set[str]:
    """Parse an allowlisted cancel-in-progress expression into its event names."""
    if not _CANCEL_EXPRESSION.fullmatch(cancel):
        return set()
    return set(cancel.split("'")[1::2])


def _cancel_scoped(
    cancel: str | None, cancel_events: set[str], events: set[str]
) -> bool:
    """Report whether cancel-in-progress covers PR triggers without cancelling branch runs."""
    if cancel_events:
        return events.intersection(PR_EVENTS) <= cancel_events <= CANCEL_EVENTS
    if cancel == "true":
        return events == {"merge_group"}
    return cancel in ("false", None) and not events.intersection(PR_EVENTS)


def _cancel_findings(
    name: str, cancel: str | None, group: str, events: set[str]
) -> list[str]:
    """Require cancel-in-progress to scope to PR/queue runs and isolate queue entries."""
    findings: list[str] = []
    cancel_events = _cancel_events(cancel or "")
    if not _cancel_scoped(cancel, cancel_events, events):
        findings.append(
            f"{name}: cancel-in-progress must be scoped to pull-request events, "
            f"got {cancel or 'nothing'}",
        )
    if "merge_group" not in events:
        return findings
    parts = _group_parts(group) or ()
    if cancel == "true" or "merge_group" in cancel_events:
        if not _has_scope(parts, ("ref", "run")):
            findings.append(
                f"{name}: merge queue runs of different pull requests share "
                "the group; key it by github.ref",
            )
    elif not _has_scope(parts, ("run",)):
        findings.append(
            f"{name}: merge queue runs share github.ref when a pull request "
            "is queued again; cancel-in-progress must cover merge_group",
        )
    return findings


def _continues_condition(line: str, condition: str) -> bool:
    if line.startswith("     ") or not line.strip():
        return True
    # YAML may place a separation comment before the scalar while the value is still empty.
    return line.lstrip().startswith("#") and not _without_condition_comments(
        condition,
    ).strip()


def _job_conditions(lines: list[str]) -> dict[str, str]:
    """Map each job id to its job-level if: text, retaining continuation lines."""
    conditions: dict[str, str] = {}
    job = ""
    in_condition = False
    for line in lines:
        if in_condition and _continues_condition(line, conditions[job]):
            conditions[job] += "\n" + line
            continue
        in_condition = False
        job_match = _JOB_KEY.match(line)
        if job_match:
            job = job_match.group("key")
            continue
        if_match = _JOB_IF.match(line)
        if job and if_match:
            conditions[job] = if_match.group("rest").strip()
            in_condition = True
    return conditions


def _without_condition_comments(condition: str) -> str:
    """Remove YAML comments while preserving quoted spans and block content."""
    header, separator, body = condition.partition("\n")
    if not header.startswith(("|", ">")):
        header, separator, body = condition, "", ""
    header = _YAML_COMMENT.sub(lambda token: token.group("quoted") or "", header)
    return header + separator + body


def _significant_lines(lines: list[str]) -> list[str]:
    return [
        line for line in lines if line.strip() and not line.lstrip().startswith("#")
    ]


def _readable_workflow(text: str) -> bool:
    keys: set[str] = set()
    for index, line in enumerate(_significant_lines(text.splitlines())):
        if line == "---" and index == 0:
            continue
        if line[0].isspace():
            if not keys:
                return False
            continue
        match = _TOP_KEY.match(line)
        if not match:
            return False
        key = match.group("key")
        if key in keys:
            return False
        keys.add(key)
    return True


def _job_entry(line: str) -> tuple[str, bool]:
    match = _JOB_KEY.match(line)
    if not match:
        return "", False
    return match.group("key"), not _without_condition_comments(
        match.group("rest")
    ).strip()


def _readable_job_line(line: str, has_field: bool) -> bool:
    if _JOB_FIELD.match(line):
        return True
    indent = len(line) - len(line.lstrip(" "))
    return has_field and (indent >= 5 or bool(_JOB_SEQUENCE.match(line)))


def _unreadable_jobs(lines: list[str]) -> set[str]:
    """Accept only job entries, fields, and their indented value content."""
    unreadable: set[str] = set()
    job = ""
    has_field = False
    for line in _significant_lines(lines):
        if job and not has_field and not _JOB_FIELD.match(line):
            unreadable.add(job)
        if len(line) - len(line.lstrip(" ")) == 2:
            job, readable = _job_entry(line)
            has_field = False
            if not readable:
                unreadable.add(job)
        elif not job or not _readable_job_line(line, has_field):
            unreadable.add(job)
        else:
            has_field = True
    return unreadable


def _plain_mapping_finding(name: str, location: str) -> str:
    return f"{name}: {location}: always() check reads plain block mappings only"


def _decode_condition_scalar(condition: str) -> str:
    """Decode YAML quoting before interpreting GitHub expression literals."""
    condition = condition.strip()
    if len(condition) >= 2:
        if condition[0] == condition[-1] == "'":
            return condition[1:-1].replace("''", "'")
        if condition[0] == condition[-1] == '"':
            return re.sub(r'\\(["\\])', r"\1", condition[1:-1])
    return condition


def _condition_expression(condition: str) -> str:
    scalar = _decode_condition_scalar(_without_condition_comments(condition))
    return _EXPRESSION_STRING.sub("", scalar)


def _readable_quoted_condition(condition: str, pattern: re.Pattern[str]) -> bool:
    if not pattern.fullmatch(condition):
        return False
    expression = _decode_condition_scalar(condition).strip()
    return not expression or bool(_QUOTED_EXPRESSION_START.match(expression))


def _readable_condition(condition: str) -> bool:
    """Accept only scalar forms whose expression text the reader can inspect."""
    condition = _without_condition_comments(condition).strip()
    if not condition:
        return True
    if condition[0] == "'":
        return _readable_quoted_condition(condition, _EXPRESSION_STRING)
    if condition[0] == '"':
        return _readable_quoted_condition(condition, _DOUBLE_QUOTED_SCALAR)
    if condition[0] in "|>":
        return bool(_BLOCK_SCALAR_HEADER.fullmatch(condition.splitlines()[0]))
    return bool(_PLAIN_SCALAR_START.match(condition))


def _always_findings(name: str, blocks: dict[str, tuple[str, list[str]]]) -> list[str]:
    inline, lines = blocks.get("jobs", ("", []))
    if _without_condition_comments(inline).strip() not in ("", "{}"):
        return [_plain_mapping_finding(name, "jobs")]
    unreadable = _unreadable_jobs(lines)
    conditions = _job_conditions(lines)
    unreadable.update(
        job
        for job, condition in conditions.items()
        if not _readable_condition(condition)
    )
    findings = [
        _plain_mapping_finding(name, f"job {job}" if job else "jobs")
        for job in sorted(unreadable)
    ]
    return findings + [
        f"{name}: job {job} runs under always(), which survives cancellation and "
        "holds the concurrency group; use ${{ !cancelled() }}"
        for job, condition in sorted(conditions.items())
        if job not in unreadable and _ALWAYS.search(_condition_expression(condition))
    ]


def _decode_filter_token(token: str) -> str | None:
    """Decode a plain, single-quoted, or double-quoted YAML filter scalar."""
    if token.startswith("'") and _EXPRESSION_STRING.fullmatch(token):
        return token[1:-1].replace("''", "'")
    if token.startswith('"') and _DOUBLE_QUOTED_SCALAR.fullmatch(token):
        return re.sub(r'\\(["\\])', r"\1", token[1:-1])
    if _PLAIN_FILTER_SCALAR.fullmatch(token):
        return token
    return None


def _parse_filter_scalar(token: str) -> str | None:
    """Return a non-empty, non-negated filter pattern scalar, or None."""
    value = _decode_filter_token(token)
    if not value or value.startswith("!"):
        return None
    return value


def _flow_filter_items(value: str) -> list[str] | None:
    """Parse a YAML flow sequence of filter scalars."""
    if not (value.startswith("[") and value.endswith("]")):
        return None
    content = value[1:-1].strip(" \t")
    items: list[str] = []
    pos = 0
    for _ in range(len(content)):
        if pos == len(content):
            break
        match = _FLOW_ITEM.match(content, pos)
        if match is None:
            return None
        scalar = _parse_filter_scalar(match.group("item"))
        if scalar is None:
            return None
        items.append(scalar)
        pos = match.end()
    return items


def _append_push_item(
    items: list[str], seq_indent: int, line: str
) -> int | None:
    """Append one block-sequence filter item and return its indentation."""
    match = _PUSH_SEQ_ITEM.match(line)
    if match is None:
        return None
    indent = len(match.group("indent"))
    if seq_indent and indent != seq_indent:
        return None
    scalar = _parse_filter_scalar(
        _without_condition_comments(match.group("rest")).strip()
    )
    if scalar is None:
        return None
    items.append(scalar)
    return indent


def _start_push_filter(
    filters: dict[str, list[str]], key: str, raw_rest: str
) -> str | None:
    """Record a push filter key and return key when a block sequence follows."""
    if key not in _PUSH_FILTER_KEYS or key in filters:
        return None
    rest = _without_condition_comments(raw_rest).strip()
    if not rest:
        filters[key] = []
        return key
    items = _flow_filter_items(rest)
    if items is None:
        return None
    filters[key] = items
    return ""


def _push_filters(lines: list[str]) -> dict[str, list[str]] | None:
    """Parse allowlisted push filter lists from the significant lines of push:."""
    filters: dict[str, list[str]] = {}
    block_key = ""
    seq_indent = 0
    for line in lines:
        key_match = _PUSH_KEY.match(line)
        if key_match is not None:
            next_key = _start_push_filter(
                filters, key_match.group("key"), key_match.group("rest")
            )
            if next_key is None:
                return None
            block_key = next_key
            seq_indent = 0
            continue
        next_indent = (
            _append_push_item(filters[block_key], seq_indent, line)
            if block_key
            else None
        )
        if next_indent is None:
            return None
        seq_indent = next_indent
    return None if any(not items for items in filters.values()) else filters


def _push_lines(body: list[str]) -> list[str] | None:
    """Extract significant child lines of a block-mapping push: trigger."""
    lines: list[str] = []
    seen_push = False
    in_push = False
    for line in _significant_lines(body):
        key, empty = _job_entry(line)
        if key:
            if key == "push":
                if seen_push or not empty:
                    return None
                seen_push = True
                in_push = True
            else:
                in_push = False
        elif in_push:
            lines.append(line)
    return lines


def _valid_branch_pattern(pattern: str) -> bool:
    """Report whether a push branches pattern cannot match gh-readonly-queue refs."""
    match = _BRANCH_PATTERN.fullmatch(pattern)
    if match is None:
        return False
    fixed = match.group("fixed")
    glob = match.group("glob") or ""
    # In GitHub Actions filter patterns, '?' makes the preceding character optional.
    if glob.startswith("?"):
        fixed = fixed[:-1]
    if fixed.startswith("gh-readonly-queue"):
        return False
    return not (bool(glob) and "gh-readonly-queue/".startswith(fixed))


def _push_excludes_queue(on_block: tuple[str, list[str]]) -> bool:
    """Report whether on.push is a block mapping filtered away from queue branches."""
    lines = _push_lines(on_block[1])
    if lines is None:
        return False
    filters = _push_filters(lines)
    if filters is None or not ("branches" in filters or "tags" in filters):
        return False
    return all(
        _valid_branch_pattern(pattern) for pattern in filters.get("branches", ())
    )


def _push_queue_findings(
    name: str,
    on_block: tuple[str, list[str]],
    cancel: str | None,
    group: str,
    events: set[str],
) -> list[str]:
    """Require push to exclude merge queue branches when sharing a cancelling group."""
    if "push" not in events or "merge_group" not in events:
        return []
    cancel_events = _cancel_events(cancel or "")
    if cancel != "true" and "merge_group" not in cancel_events:
        return []
    parts = _group_parts(group) or ()
    if _has_scope(parts, ("run",)) or _push_excludes_queue(on_block):
        return []
    return [
        (
            f"{name}: push also runs on the merge queue branch and shares its "
            "group; limit push to named branches or tags"
        )
    ]


def _concurrency_findings(
    name: str, blocks: dict[str, tuple[str, list[str]]], events: set[str]
) -> list[str]:
    """Check top-level concurrency keys, group, cancel scope, and push/queue isolation."""
    lines = blocks["concurrency"][1]
    key_findings = _concurrency_key_findings(name, lines)
    if key_findings:
        return key_findings
    fields = _concurrency_fields(lines)
    group = fields.get("group", "")
    cancel = fields.get("cancel-in-progress")
    return (
        _group_findings(name, group, events)
        + _cancel_findings(name, cancel, group, events)
        + _push_queue_findings(name, blocks["on"], cancel, group, events)
    )


def _queue_only_findings(
    name: str, blocks: dict[str, tuple[str, list[str]]], events: set[str]
) -> list[str]:
    """Check concurrency and always() rules on a merge_group workflow without PR triggers."""
    always = (
        _always_findings(name, blocks)
        if "concurrency" in blocks or "workflow_call" in events
        else []
    )
    if "concurrency" not in blocks:
        return always
    return _concurrency_findings(name, blocks, events) + always


def check(name: str, text: str, today: datetime.date) -> list[str]:
    """Return the policy findings for one workflow file."""
    if not _readable_workflow(text):
        return [_plain_mapping_finding(name, "workflow")]
    blocks = _top_blocks(text)
    events = _events(blocks)
    if events is None:
        return [_plain_mapping_finding(name, "on")]
    if not events.intersection(CANCEL_EVENTS):
        if "workflow_call" not in events:
            return []
        # A called workflow runs inside its caller's run, so always() there holds the caller's group.
        return _called_group_findings(name, blocks) + _always_findings(name, blocks)
    exceptions = _exception_findings(name, today)
    if exceptions is not None:
        return exceptions
    if not events.intersection(PR_EVENTS):
        return _queue_only_findings(name, blocks, events)
    if "concurrency" not in blocks:
        return [f"{name}: pull-request workflow has no top-level concurrency group"]
    return _concurrency_findings(name, blocks, events) + _always_findings(name, blocks)


def scan(root: Path, today: datetime.date) -> list[str]:
    findings: list[str] = []
    for directory in WORKFLOW_DIRS:
        for path in sorted((root / directory).glob("*.y*ml")):
            name = path.relative_to(root).as_posix()
            findings.extend(check(name, path.read_text(encoding="utf-8"), today))
    return findings


_GOOD = """name: x
'on':
  pull_request:
  push:
    branches: [main]
concurrency:
  group: ${{ github.workflow }}-${{ github.event.pull_request.number || github.ref }}
  cancel-in-progress: ${{ github.event_name == 'pull_request' }}
jobs: {}
"""
_TODAY = datetime.date(2026, 10, 16)


def _with_jobs(body: str) -> str:
    return _GOOD.replace("jobs: {}\n", "jobs:\n" + body)


class WorkflowConcurrencyPolicyTest(unittest.TestCase):
    def assert_trigger_body_runs_always(self, body: str) -> None:
        """Swap body in as the on: block of an always() job and require that finding."""
        text = _with_jobs("  gate:\n    runs-on: x\n    if: always()\n")
        text = text.replace("  pull_request:\n  push:\n    branches: [main]\n", body + "\n")
        findings = check("w.yml", text, _TODAY)
        if "workflow_call" in body:
            self.assertEqual(findings[0], _called_prefix_finding("w.yml"))
            findings = findings[1:]
        self.assertEqual(len(findings), 1)
        self.assertIn("runs under always()", findings[0])

    def assert_condition_unreadable(self, condition: str) -> None:
        """Require one fail-closed finding for a job condition that is not plain."""
        text = _with_jobs(f"  gate:\n    if: {condition}\n")
        findings = check("w.yml", text, _TODAY)
        self.assertEqual(len(findings), 1)
        self.assertIn(
            "job gate: always() check reads plain block mappings only",
            findings[0],
        )

    def assert_gate_runs_always(self, condition: str) -> None:
        """Require one always() finding for a gate job with this condition."""
        text = _with_jobs(f"  gate:\n    if: {condition}\n    runs-on: x\n")
        findings = check("w.yml", text, _TODAY)
        self.assertEqual(len(findings), 1)
        self.assertIn("job gate runs under always()", findings[0])

    def test_scoped_group_passes(self) -> None:
        self.assertEqual(check("w.yml", _GOOD, _TODAY), [])

    def test_missing_group_fails(self) -> None:
        text = _GOOD.split("concurrency:")[0] + "jobs: {}\n"
        self.assertIn(
            "no top-level concurrency", " ".join(check("w.yml", text, _TODAY))
        )

    def test_unconditional_cancel_fails(self) -> None:
        text = _GOOD.replace(
            "${{ github.event_name == 'pull_request' }}",
            "true",
        )
        self.assertIn(
            "scoped to pull-request events", " ".join(check("w.yml", text, _TODAY))
        )

    def test_pull_request_target_needs_pr_number(self) -> None:
        text = (
            "on:\n  pull_request_target:\n    types: [opened]\n"
            "concurrency:\n  group: ${{ github.workflow }}-${{ github.ref }}\n"
            "  cancel-in-progress: ${{ github.event_name == 'pull_request_target' }}\n"
        )
        self.assertIn("pull_request.number", " ".join(check("w.yml", text, _TODAY)))

    def test_always_aggregate_fails(self) -> None:
        text = _with_jobs("  ci-success:\n    if: always()\n    needs: [lint]\n")
        self.assertIn(
            "job ci-success runs under always()", " ".join(check("w.yml", text, _TODAY))
        )

    def test_inline_event_forms_always_fails(self) -> None:
        """Refuse always() jobs across inline and commented on: trigger forms."""
        for trigger in (
            "'on': pull_request",
            "'on': 'pull_request'",
            "'on': \"pull_request\"",
            "'on': [push, pull_request]",
            "'on': [ 'push' ,\"pull_request\" ]",
            "'on': pull_request # pr",
            "'on': # c\n  pull_request:\n  push:\n    branches: [main]",
            "'on': workflow_call",
            "'on': [\tpull_request\t,\tpush\t] # pr",
        ):
            with self.subTest(trigger=trigger):
                text = _with_jobs("  gate:\n    runs-on: x\n    if: always()\n")
                text = text.replace(
                    "'on':\n  pull_request:\n  push:\n    branches: [main]\n",
                    trigger + "\n",
                )
                findings = check("w.yml", text, _TODAY)
                if "workflow_call" in trigger:
                    self.assertEqual(findings[0], _called_prefix_finding("w.yml"))
                    findings = findings[1:]
                self.assertEqual(len(findings), 1)
                self.assertIn("runs under always()", findings[0])

    def test_inline_events_always_fails_closed(self) -> None:
        for trigger in (
            "name: &ev pull_request\n'on': *ev",
            "'on': \"pull\\x5frequest\"",
            "'on': &ev pull_request",
            "'on': !!str pull_request",
            "'on': {pull_request: {}}",
            "'on': [pull_request, [push]]",
            "'on': pull_request#x",
            "'on': |\n  pull_request",
            "'on': push\n  pull_request:\n  push:\n    branches: [main]",
            "'on': !x pull_request",
            "'on': >\n  pull_request",
            "'on': [pull_request,]",
            "'on': [pull_request]#x",
            "'on': 'pull request'",
            "'on': 'pull_request",
        ):
            with self.subTest(trigger=trigger):
                text = _with_jobs("  gate:\n    runs-on: x\n    if: always()\n")
                text = text.replace(
                    "'on':\n  pull_request:\n  push:\n    branches: [main]\n",
                    trigger + "\n",
                )
                if trigger.startswith("name:"):
                    text = text.replace("name: x\n", "")
                self.assertEqual(
                    check("w.yml", text, _TODAY),
                    ["w.yml: on: always() check reads plain block mappings only"],
                )

    def test_duplicate_top_keys_and_documents_always_fails_closed(self) -> None:
        text = _with_jobs("  gate:\n    runs-on: x\n    if: always()\n")
        variants = (
            text + "'on':\n  push:\n",
            text + "jobs:\n  b:\n    runs-on: x\n",
            text.replace("jobs:", "---\njobs:"),
            text + '"on":\n  push:\n',
            text + "name: duplicate\n",
        )
        for variant in variants:
            with self.subTest(text=variant):
                self.assertEqual(
                    check("w.yml", variant, _TODAY),
                    ["w.yml: workflow: always() check reads plain block mappings only"],
                )

    def test_inline_non_pr_events_always_check_passes(self) -> None:
        for text in (
            "---\n" + _GOOD,
            "on: [push]\njobs: {}\n",
            "on: []\njobs: {}\n",
            "on: [ \t ] # empty\njobs: {}\n",
            "on: push # event\n  # body comment\njobs: {}\n",
        ):
            with self.subTest(text=text):
                self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_event_forms_always_fails(self) -> None:
        """Quoted and list pull_request triggers are read, so always() is refused."""
        for body in (
            "  'pull_request':",
            '  "pull_request":',
            "  - pull_request\n  - push",
            "  - 'pull_request'",
        ):
            with self.subTest(body=body):
                self.assert_trigger_body_runs_always(body)

    def test_event_mapping_always_fails_closed(self) -> None:
        for body in (
            "   pull_request:\n   push:",
            "   - pull_request",
            "  pull_request :",
            "  ? pull_request",
            "  <<: *base",
            " pull_request:",
            "  push: {}\n  - pull_request",
        ):
            with self.subTest(body=body):
                text = _with_jobs("  gate:\n    runs-on: x\n    if: always()\n")
                text = text.replace(
                    "  pull_request:\n  push:\n    branches: [main]\n", body + "\n"
                )
                self.assertEqual(
                    check("w.yml", text, _TODAY),
                    ["w.yml: on: always() check reads plain block mappings only"],
                )

    def test_event_content_always_check_passes(self) -> None:
        bodies = [
            "  schedule:\n  - cron: '0 0 * * *'\n  pull_request:",
            "\n  pull_request:\n\n  push:",
        ]
        bodies.extend(
            " " * indent + "# event comment\n  pull_request:\n  push:"
            for indent in range(7)
        )
        for body in bodies:
            with self.subTest(body=body):
                text = _GOOD.replace(
                    "  pull_request:\n  push:\n    branches: [main]\n", body + "\n"
                )
                self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_quoted_workflow_call_always_fails(self) -> None:
        """A quoted workflow_call trigger is read, so always() is refused."""
        for body in ("  'workflow_call':",):
            with self.subTest(body=body):
                self.assert_trigger_body_runs_always(body)

    def test_top_mapping_always_fails_closed(self) -> None:
        text = _with_jobs("  gate:\n    if: always()\n")
        variants = [
            text.replace("jobs:", key)
            for key in ("jobs :", "? jobs", "<<: *base", "jobs:x", "%YAML 1.2")
        ]
        variants.append(text.replace("'on':", "on :"))
        for variant in variants:
            with self.subTest(text=variant):
                findings = check("w.yml", variant, _TODAY)
                self.assertEqual(len(findings), 1)
                self.assertIn(
                    "workflow: always() check reads plain block mappings only",
                    findings[0],
                )

    def test_indented_root_always_fails_closed(self) -> None:
        text = _with_jobs("  gate:\n    runs-on: x\n    if: always()\n")
        indented = [
            "\n".join(
                " " * indent + line if line.strip() else line
                for line in text.splitlines()
            )
            for indent in (1, 2)
        ]
        for variant in (
            *indented,
            "# workflow comment\n" + indented[0],
            "---\n" + indented[0],
            "\t" + text,
        ):
            with self.subTest(text=variant):
                self.assertEqual(
                    check("w.yml", variant, _TODAY),
                    ["w.yml: workflow: always() check reads plain block mappings only"],
                )

    def test_workflow_prefix_always_check_passes(self) -> None:
        for prefix in ("# workflow comment\n", "---\n# workflow comment\n", "\n"):
            with self.subTest(prefix=prefix):
                self.assertEqual(check("w.yml", prefix + _GOOD, _TODAY), [])

    def test_job_mapping_always_fails_closed(self) -> None:
        for body in (
            "  gate:\n    if : always()\n",
            "  gate :\n    if: always()\n",
            "  gate:\n    'if' : always()\n",
            "  gate:\n    - if: always()\n",
            "  gate:\n    if:always()\n",
            "  1gate:\n    if: always()\n",
        ):
            with self.subTest(body=body):
                findings = check("w.yml", _with_jobs(body), _TODAY)
                self.assertEqual(len(findings), 1)
                self.assertIn(
                    "always() check reads plain block mappings only", findings[0]
                )

    def test_condition_scalar_always_fails_closed(self) -> None:
        """A condition the reader cannot parse is refused, not skipped."""
        for condition in (
            "&cond 'always()'",
            "!!str 'always()'",
            "!!str always()",
            "[always()]",
            "\n      &c always()",
            "{a: b}",
            "!cancelled()",
            "'always()",
            '"always()',
            "|0\n      always()",
        ):
            with self.subTest(condition=condition):
                self.assert_condition_unreadable(condition)

    def test_allowlisted_yaml_always_check_passes(self) -> None:
        variants = ["---\n" + _GOOD]
        variants.extend(
            _with_jobs(f"  gate:\n    if:{condition}\n")
            for condition in (
                " |-\n      ${{ !cancelled() }}",
                "\t${{ !cancelled() }}",
                " (github.event_name == 'push')",
                ' "${{ !cancelled() }}"',
                " '!cancelled()'",
                " 'x\n      y'",
            )
        )
        for text in variants:
            with self.subTest(text=text):
                self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_case_insensitive_always_fails(self) -> None:
        """always() is refused in any letter case."""
        for condition in ("ALWAYS()", "Always()", ">-\n      ALWAYS()"):
            with self.subTest(condition=condition):
                self.assert_gate_runs_always(condition)

    def test_escaped_yaml_always_fails_closed(self) -> None:
        for body in (
            '  gate:\n    if: "\\u0061lways()"\n    runs-on: x\n',
            '  gate:\n    if: "\\x61lways()"\n    runs-on: x\n',
            '  "g\\u0061te":\n    runs-on: x\n',
            '  "g\\\\ate":\n    runs-on: x\n',
            '  gate:\n    "\\u0069f": always()\n    runs-on: x\n',
            '  gate:\n    "\\x69f": always()\n    runs-on: x\n',
            '  gate:\n    "\\u0069f" : always()\n    runs-on: x\n',
            '  gate:\n    "na\\\\me": x\n    runs-on: x\n',
        ):
            with self.subTest(body=body):
                findings = check("w.yml", _with_jobs(body), _TODAY)
                self.assertEqual(len(findings), 1)
                self.assertIn(
                    "always() check reads plain block mappings only", findings[0]
                )

    def test_unreadable_indentation_always_fails_closed(self) -> None:
        for body, location in (
            ("    gate:\n        if: always()\n        runs-on: x\n", "jobs"),
            ("  gate:\n   if: always()\n   runs-on: x\n", "job gate"),
            (" gate:\n   if: always()\n", "jobs"),
            ("  [gate]:\n    if: always()\n", "jobs"),
            ("  gate:\n\n    # comment\n      if: always()\n", "job gate"),
        ):
            with self.subTest(body=body):
                findings = check("w.yml", _with_jobs(body), _TODAY)
                self.assertEqual(len(findings), 1)
                self.assertIn(f"{location}: always() check reads plain", findings[0])

    def test_explicit_keys_always_fail_closed(self) -> None:
        for body in (
            "  gate:\n    ? if\n    : always()\n    runs-on: x\n",
            "  gate:\n    : always()\n    runs-on: x\n",
            "  ? gate\n  : {if: always(), runs-on: x}\n",
            "  : {if: always(), runs-on: x}\n",
        ):
            with self.subTest(body=body):
                findings = check("w.yml", _with_jobs(body), _TODAY)
                self.assertEqual(len(findings), 1)
                self.assertIn(
                    "always() check reads plain block mappings only", findings[0]
                )

    def test_alias_condition_always_fails_closed(self) -> None:
        for condition in ("*cond", "*cond # comment", "'*cond'", '"*cond"'):
            with self.subTest(condition=condition):
                text = _with_jobs(f"  gate:\n    if: {condition}\n    runs-on: x\n")
                findings = check("w.yml", text, _TODAY)
                self.assertEqual(len(findings), 1)
                self.assertIn("job gate", findings[0])
                self.assertIn(
                    "always() check reads plain block mappings only", findings[0]
                )

    def test_decoded_condition_start_always_fails_closed(self) -> None:
        """A quoted condition that starts like YAML syntax is refused."""
        for condition in ("'&x always()'", '"[always()]"'):
            with self.subTest(condition=condition):
                self.assert_condition_unreadable(condition)

    def test_supported_yaml_always_check_passes(self) -> None:
        for text in (
            _with_jobs(
                "  gate:\n    needs:\n    - lint\n"
                "    if: ${{ !cancelled() }}\n    runs-on: x\n"
            ),
            _with_jobs("  gate:\n    steps: &s\n      - run: x\n"),
            _with_jobs('  gate:\n    if: "${{ !cancelled() }}"\n    runs-on: x\n'),
            _with_jobs('  gate:\n    if: "a \\"b\\" \\\\ c"\n    runs-on: x\n'),
            _with_jobs("  gate: # block job\n\n    # field comment\n    runs-on: x\n"),
            _GOOD,
        ):
            with self.subTest(text=text):
                self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_quoted_job_key_always_fails(self) -> None:
        for quote in ('"', "'"):
            with self.subTest(quote=quote):
                text = _with_jobs(
                    f"  {quote}gate{quote}:\n    if: always()\n    runs-on: x\n"
                )
                findings = check("w.yml", text, _TODAY)
                self.assertEqual(len(findings), 1)
                self.assertIn("job gate runs under always()", findings[0])

    def test_quoted_if_key_always_fails(self) -> None:
        for quote in ('"', "'"):
            with self.subTest(quote=quote):
                text = _with_jobs(
                    f"  gate:\n    {quote}if{quote}: always()\n    runs-on: x\n"
                )
                findings = check("w.yml", text, _TODAY)
                self.assertEqual(len(findings), 1)
                self.assertIn("job gate runs under always()", findings[0])

    def test_unreadable_job_always_fails(self) -> None:
        for body in (
            "  gate: {if: always(), runs-on: x}\n",
            "  gate: {runs-on: x}\n",
            "  gate: *base\n",
            "  gate: &base\n    if: always()\n    runs-on: x\n",
        ):
            with self.subTest(body=body):
                findings = check("w.yml", _with_jobs(body), _TODAY)
                self.assertEqual(len(findings), 1)
                self.assertIn("job gate", findings[0])
                self.assertIn(
                    "always() check reads plain block mappings only", findings[0]
                )

    def test_inline_jobs_always_check_fails_closed(self) -> None:
        for value in ("{gate: {runs-on: x}}", "*base", "&base"):
            with self.subTest(value=value):
                text = _GOOD.replace("jobs: {}", f"jobs: {value}")
                findings = check("w.yml", text, _TODAY)
                self.assertEqual(len(findings), 1)
                self.assertIn("jobs", findings[0])
                self.assertIn(
                    "always() check reads plain block mappings only", findings[0]
                )

    def test_empty_jobs_always_check_passes(self) -> None:
        self.assertEqual(check("w.yml", _GOOD, _TODAY), [])

    def test_mapping_comments_always_check_passes(self) -> None:
        text = _with_jobs("  gate: # block job\n    runs-on: x\n")
        self.assertEqual(check("w.yml", text, _TODAY), [])
        text = _GOOD.replace("jobs: {}", "jobs: {} # empty jobs")
        self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_job_merge_key_always_fails(self) -> None:
        for merge_key in ("<<", "'<<'", '"<<"'):
            with self.subTest(merge_key=merge_key):
                text = _with_jobs(f"  gate:\n    {merge_key}: *base\n    runs-on: x\n")
                findings = check("w.yml", text, _TODAY)
                self.assertEqual(len(findings), 1)
                self.assertIn("job gate", findings[0])
                self.assertIn(
                    "always() check reads plain block mappings only", findings[0]
                )

    def test_expression_string_always_passes(self) -> None:
        for condition in (
            "${{ contains(github.ref, 'always()') && !cancelled() }}",
            "'${{ contains(github.ref, ''always()'') }}'",
            "\"${{ contains(github.ref, 'always()') }}\"",
            "${{ contains(github.ref, 'it''s always()') }}",
        ):
            with self.subTest(condition=condition):
                text = _with_jobs(f"  gate:\n    if: {condition}\n    runs-on: x\n")
                self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_yaml_quoted_always_call_fails(self) -> None:
        """always() inside YAML quotes is refused."""
        for condition in ("'always()'", '"always()"'):
            with self.subTest(condition=condition):
                self.assert_gate_runs_always(condition)

    def test_expression_literal_then_always_call_fails(self) -> None:
        text = _with_jobs(
            "  gate:\n    if: ${{ contains(github.ref, 'x') || always() }}\n"
        )
        findings = check("w.yml", text, _TODAY)
        self.assertEqual(len(findings), 1)
        self.assertIn("job gate runs under always()", findings[0])

    def test_not_cancelled_aggregate_passes(self) -> None:
        text = _with_jobs(
            "  ci-success:\n    if: ${{ !cancelled() }}\n    needs: [lint]\n"
        )
        self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_always_in_block_scalar_fails(self) -> None:
        text = _with_jobs(
            "  gate:\n    if: >-\n      always() &&\n      github.event_name == 'push'\n"
            "    runs-on: ubuntu-26.04\n"
        )
        self.assertIn(
            "job gate runs under always()", " ".join(check("w.yml", text, _TODAY))
        )

    def test_plain_multiline_always_fails(self) -> None:
        text = _with_jobs("  gate:\n    if: ${{\n      always()\n      }}\n")
        self.assertIn(
            "job gate runs under always()", " ".join(check("w.yml", text, _TODAY))
        )

    def test_called_workflow_plain_multiline_always_fails(self) -> None:
        text = (
            "on:\n  workflow_call:\njobs:\n"
            "  gate:\n    if: ${{\n      always()\n      }}\n"
        )
        self.assertIn(
            "job gate runs under always()", " ".join(check("w.yml", text, _TODAY))
        )

    def test_quoted_multiline_always_fails(self) -> None:
        for quote in ("'", '"'):
            with self.subTest(quote=quote):
                text = _with_jobs(
                    f"  gate:\n    if: {quote}${{{{\n\n     always()\n     }}}}{quote}\n"
                )
                self.assertIn(
                    "job gate runs under always()",
                    " ".join(check("w.yml", text, _TODAY)),
                )

    def test_condition_comments_pass(self) -> None:
        for condition in (
            "${{ !cancelled() }} # unlike always()",
            "'${{ !cancelled() }}' # unlike always()",
            '"${{ !cancelled() }}" # unlike always()',
            ">- # note always()\n      !cancelled()",
            "|- # note always()\n      !cancelled()",
            "${{\n      !cancelled() # unlike always()\n      }}",
            "${{\n      # unlike always()\n      !cancelled()\n      }}",
        ):
            with self.subTest(condition=condition):
                text = _with_jobs(f"  gate:\n    if: {condition}\n")
                self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_always_before_comment_fails(self) -> None:
        text = _with_jobs("  gate:\n    if: always() # note\n")
        self.assertIn(
            "job gate runs under always()", " ".join(check("w.yml", text, _TODAY))
        )

    def test_quoted_hash_always_fails(self) -> None:
        for condition in (
            "${{ contains(github.ref, '#') && always() }}",
            '${{ contains(github.ref, "#") && always() }}',
            "'${{ contains(github.ref, ''#'') && always() }}'",
            '"${{ contains(github.ref, \\"#\\") && always() }}"',
            "${{ contains(github.ref, '\n      #') && always() }}",
        ):
            with self.subTest(condition=condition):
                text = _with_jobs(f"  gate:\n    if: {condition}\n")
                self.assertIn(
                    "job gate runs under always()",
                    " ".join(check("w.yml", text, _TODAY)),
                )

    def test_block_content_comment_always_fails(self) -> None:
        text = _with_jobs("  gate:\n    if: >-\n      !cancelled() # always()\n")
        self.assertIn(
            "job gate runs under always()", " ".join(check("w.yml", text, _TODAY))
        )

    def test_comment_without_whitespace_always_fails(self) -> None:
        for condition, expected in (
            (
                "!cancelled()#always()",
                "job gate: always() check reads plain block mappings only",
            ),
            ("${{ !cancelled() }}#always()", "job gate runs under always()"),
            ("success()#always()", "job gate runs under always()"),
        ):
            with self.subTest(condition=condition):
                text = _with_jobs(f"  gate:\n    if: {condition}\n")
                findings = check("w.yml", text, _TODAY)
                self.assertEqual(len(findings), 1)
                self.assertIn(expected, findings[0])

    def test_not_cancelled_before_step_level_always_passes(self) -> None:
        text = _with_jobs(
            "  upload:\n    if: ${{ !cancelled() }}\n"
            "    steps:\n      - run: 'true'\n        if: always()\n"
        )
        self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_step_level_always_passes(self) -> None:
        text = _with_jobs(
            "  upload:\n    steps:\n      - run: 'true'\n        if: always()\n"
        )
        self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_called_workflow_always_fails(self) -> None:
        text = "on:\n  workflow_call:\njobs:\n  gate:\n    if: ${{ always() }}\n"
        self.assertEqual(len(check("w.yml", text, _TODAY)), 1)

    def test_if_separation_comment_always_finds(self) -> None:
        def _probe(condition: str, sep: str, if_line: str = "    if:\n") -> str:
            return (
                "on: workflow_call\njobs:\n  gate:\n"
                + if_line
                + sep
                + "      "
                + condition
                + "\n    runs-on: ubuntu-latest\n    steps:\n      - run: 'true'\n"
            )

        always_find = (
            ("    # Explain the condition.\n", "    if:\n"),
            ("  # shallow\n", "    if:\n"),
            ("    # first\n    # second\n", "    if:\n"),
            ("    # after inline\n", "    if: # explain\n"),
        )
        for sep, if_line in always_find:
            with self.subTest(sep=sep, condition="always()"):
                findings = check("w.yml", _probe("always()", sep, if_line), _TODAY)
                self.assertEqual(len(findings), 1)
                self.assertIn("runs under always()", findings[0])
        for sep, if_line in always_find:
            with self.subTest(sep=sep, condition="not_cancelled"):
                findings = check(
                    "w.yml",
                    _probe("${{ !cancelled() }}", sep, if_line),
                    _TODAY,
                )
                self.assertEqual(findings, [])

    def test_restored_always_on_ci_aggregate_fails(self) -> None:
        ci = (REPO_ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        mutant = ci.replace("    if: ${{ !cancelled() }}\n", "    if: always()\n")
        self.assertNotEqual(mutant, ci)
        self.assertIn(
            "job ci-success runs under always()",
            " ".join(check(".github/workflows/ci.yml", mutant, _TODAY)),
        )

    def test_inline_trigger_list_is_seen(self) -> None:
        self.assertNotEqual(
            check("w.yml", "on: [push, pull_request]\njobs: {}\n", _TODAY), []
        )

    def test_non_pr_workflow_is_ignored(self) -> None:
        self.assertEqual(
            check("w.yml", "on:\n  schedule:\n    - cron: '0 0 * * *'\n", _TODAY), []
        )

    def test_exception_expires(self) -> None:
        text = "on:\n  pull_request:\n"
        with unittest.mock.patch.dict(EXCEPTIONS, {"w.yml": ("C: test", "2026-10-20")}):
            self.assertEqual(check("w.yml", text, datetime.date(2026, 10, 19)), [])
            self.assertIn(
                "exception expired",
                " ".join(check("w.yml", text, datetime.date(2026, 10, 21))),
            )

    def test_engine_event_number_group_passes(self) -> None:
        text = (
            "on:\n  pull_request:\n"
            "concurrency:\n"
            "  group: ${{ github.workflow }}-${{ github.event.number || github.run_id }}\n"
            "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"
            "jobs: {}\n"
        )
        self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_folded_engine_group_passes(self) -> None:
        text = (
            "on:\n  pull_request:\n"
            "concurrency:\n"
            "  group: >-\n"
            "    ${{ github.workflow }}-${{ github.event.pull_request.number ||\n"
            "    github.run_id }}\n"
            "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"
            "jobs: {}\n"
        )
        self.assertEqual(check("w.yml", text, _TODAY), [])
        unscoped_sibling = text.replace(
            "${{ github.event_name == 'pull_request' }}", "true"
        )
        self.assertIn(
            "cancel-in-progress must be scoped to pull-request events, got true",
            " ".join(check("w.yml", unscoped_sibling, _TODAY)),
        )

    def test_folded_run_id_only_group_fails(self) -> None:
        text = (
            "on:\n  pull_request:\n"
            "concurrency:\n"
            "  group: >-\n"
            "    ${{ github.workflow }}-${{ github.run_id }}\n"
            "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"
            "jobs: {}\n"
        )
        self.assertIn("not keyed", " ".join(check("w.yml", text, _TODAY)))

    def test_literal_block_group_passes(self) -> None:
        text = (
            "on:\n  pull_request:\n"
            "concurrency:\n"
            "  group: |-\n"
            "    ${{ github.workflow }}-${{ github.event.number ||\n"
            "    github.run_id }}\n"
            "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"
            "jobs: {}\n"
        )
        self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_folded_cancel_in_progress_without_event_name_fails(self) -> None:
        text = (
            "on:\n  pull_request:\n"
            "concurrency:\n"
            "  group: ${{ github.workflow }}-${{ github.event.number || github.run_id }}\n"
            "  cancel-in-progress: >-\n"
            "    ${{ true }}\n"
            "jobs: {}\n"
        )
        self.assertIn(
            "cancel-in-progress must be scoped to pull-request events, got ${{ true }}",
            " ".join(check("w.yml", text, _TODAY)),
        )
        scoped = text.replace(
            "${{ true }}", "${{ github.event_name == 'pull_request' }}"
        )
        self.assertEqual(check("w.yml", scoped, _TODAY), [])

    def test_folded_group_without_workflow_prefix_fails(self) -> None:
        text = (
            "on:\n  pull_request:\n"
            "concurrency:\n"
            "  group: >-\n"
            "    ${{ github.event.pull_request.number || github.ref }}\n"
            "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"
            "jobs: {}\n"
        )
        self.assertIn(
            "neither github.workflow nor a literal prefix",
            " ".join(check("w.yml", text, _TODAY)),
        )

    def test_folded_group_less_indented_comment_fails(self) -> None:
        text = (
            "on:\n  pull_request:\n"
            "concurrency:\n"
            "  group: >-\n"
            "    ${{ github.workflow }}-${{ github.run_id }}\n"
            "   # ${{ github.event.pull_request.number }}\n"
            "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"
            "jobs: {}\n"
        )
        self.assertIn("not keyed", " ".join(check("w.yml", text, _TODAY)))

    def test_folded_group_explicit_indent_indicator_fails(self) -> None:
        """Refuse a folded group header with an explicit indent indicator."""
        text = (
            "on:\n  pull_request:\n"
            "concurrency:\n"
            "  group: >-2\n"
            "    ${{ github.workflow }}-${{ github.event.pull_request.number ||\n"
            "    github.run_id }}\n"
            "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"
            "jobs: {}\n"
        )
        self.assertEqual(
            check("w.yml", text, _TODAY),
            ["w.yml: concurrency group is not a known form, got >-2"],
        )

    def test_folded_group_one_space_deeper_than_key_passes(self) -> None:
        text = (
            "on:\n  pull_request:\n"
            "concurrency:\n"
            "  group: >-\n"
            "   ${{ github.workflow }}-${{ github.event.pull_request.number ||\n"
            "   github.run_id }}\n"
            "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"
            "jobs: {}\n"
        )
        self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_run_id_only_group_fails(self) -> None:
        text = (
            "on:\n  pull_request:\n"
            "concurrency:\n"
            "  group: ${{ github.workflow }}-${{ github.run_id }}\n"
            "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"
            "jobs: {}\n"
        )
        self.assertIn("not keyed", " ".join(check("w.yml", text, _TODAY)))

    def test_group_needs_workflow_or_prefix(self) -> None:
        bare = _GOOD.replace("${{ github.workflow }}-", "")
        self.assertIn("literal prefix", " ".join(check("w.yml", bare, _TODAY)))
        prefixed = _GOOD.replace("${{ github.workflow }}-", "x-")
        self.assertEqual(check("w.yml", prefixed, _TODAY), [])

    def test_merge_group_without_queue_cancel_fails(self) -> None:
        """Refuse a merge_group workflow whose ref group cancels only pull_request."""
        text = (
            "on:\n  pull_request:\n  merge_group:\n"
            "concurrency:\n"
            "  group: ${{ github.workflow }}-${{ github.ref }}\n"
            "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"
            "jobs: {}\n"
        )
        self.assertEqual(
            check("w.yml", text, _TODAY),
            [
                (
                    "w.yml: merge queue runs share github.ref when a pull request "
                    "is queued again; cancel-in-progress must cover merge_group"
                )
            ],
        )

    def test_merge_group_with_queue_cancel_passes(self) -> None:
        """Accept a merge_group workflow that cancels pull_request and merge_group."""
        text = (
            "on:\n  pull_request:\n  merge_group:\n"
            "concurrency:\n"
            "  group: ${{ github.workflow }}-${{ github.ref }}\n"
            "  cancel-in-progress: ${{ github.event_name == 'pull_request' || "
            "github.event_name == 'merge_group' }}\n"
            "jobs: {}\n"
        )
        self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_merge_group_with_run_id_group_passes(self) -> None:
        """Accept pull_request-only cancel when merge_group runs key by github.run_id."""
        text = (
            "on:\n  pull_request:\n  merge_group:\n"
            "concurrency:\n"
            "  group: >-\n"
            "    ${{ github.workflow }}-${{ github.event.pull_request.number ||\n"
            "    github.run_id }}\n"
            "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"
            "jobs: {}\n"
        )
        self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_without_merge_group_pull_request_only_cancel_passes(self) -> None:
        """Keep accepting pull_request-only cancel when merge_group is not a trigger."""
        text = (
            "on:\n  pull_request:\n  push:\n    branches: [main]\n"
            "concurrency:\n"
            "  group: ${{ github.workflow }}-${{ github.ref }}\n"
            "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"
            "jobs: {}\n"
        )
        self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_merge_group_folded_cancel_without_merge_group_fails(self) -> None:
        """Refuse a folded cancel-in-progress block that omits merge_group."""
        text = (
            "on:\n  pull_request:\n  merge_group:\n"
            "concurrency:\n"
            "  group: ${{ github.workflow }}-${{ github.ref }}\n"
            "  cancel-in-progress: >-\n"
            "    ${{ github.event_name == 'pull_request' }}\n"
            "jobs: {}\n"
        )
        self.assertEqual(
            check("w.yml", text, _TODAY),
            [
                (
                    "w.yml: merge queue runs share github.ref when a pull request "
                    "is queued again; cancel-in-progress must cover merge_group"
                )
            ],
        )
        covered = text.replace(
            "${{ github.event_name == 'pull_request' }}",
            "${{ github.event_name == 'pull_request' ||\n"
            "    github.event_name == 'merge_group' }}",
        )
        self.assertEqual(check("w.yml", covered, _TODAY), [])

    def test_merge_group_ref_fallback_to_run_id_fails(self) -> None:
        """Refuse github.ref || github.run_id because github.ref is always set."""
        text = (
            "on:\n  pull_request:\n  merge_group:\n"
            "concurrency:\n"
            "  group: ${{ github.workflow }}-${{ github.ref || github.run_id }}\n"
            "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"
            "jobs: {}\n"
        )
        self.assertEqual(
            check("w.yml", text, _TODAY),
            [
                (
                    "w.yml: merge queue runs share github.ref when a pull request "
                    "is queued again; cancel-in-progress must cover merge_group"
                )
            ],
        )

    def test_merge_group_in_cancel_comment_fails(self) -> None:
        """Refuse a cancel expression that names merge_group only in a trailing comment."""
        text = (
            "on:\n  pull_request:\n  merge_group:\n"
            "concurrency:\n"
            "  group: ${{ github.workflow }}-${{ github.ref }}\n"
            "  cancel-in-progress: ${{ github.event_name == 'pull_request' }} "
            "# add 'merge_group' later\n"
            "jobs: {}\n"
        )
        self.assertEqual(
            check("w.yml", text, _TODAY),
            [
                (
                    "w.yml: cancel-in-progress must be scoped to pull-request events, "
                    "got ${{ github.event_name == 'pull_request' }} "
                    "# add 'merge_group' later"
                ),
                (
                    "w.yml: merge queue runs share github.ref when a pull request "
                    "is queued again; cancel-in-progress must cover merge_group"
                ),
            ],
        )

    def test_push_and_merge_group_with_pr_only_cancel_fails(self) -> None:
        """Require merge_group coverage even when pull_request is not a trigger."""
        text = (
            "on: [push, merge_group]\n"
            "concurrency:\n"
            "  group: ${{ github.workflow }}-${{ github.ref }}\n"
            "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"
            "jobs: {}\n"
        )
        self.assertEqual(
            check("w.yml", text, _TODAY),
            [
                (
                    "w.yml: merge queue runs share github.ref when a pull request "
                    "is queued again; cancel-in-progress must cover merge_group"
                )
            ],
        )

    def test_push_and_merge_group_with_false_cancel_fails(self) -> None:
        """Refuse cancel-in-progress: false on a push and merge_group workflow with a ref group."""
        text = (
            "on: [push, merge_group]\n"
            "concurrency:\n"
            "  group: queue-${{ github.ref }}\n"
            "  cancel-in-progress: false\n"
            "jobs: {}\n"
        )
        self.assertEqual(
            check("w.yml", text, _TODAY),
            [
                (
                    "w.yml: merge queue runs share github.ref when a pull request "
                    "is queued again; cancel-in-progress must cover merge_group"
                )
            ],
        )

    def test_negated_merge_group_cancel_fails(self) -> None:
        """Refuse != 'merge_group', which cancels main and leaves the queue uncancelled."""
        text = (
            "on:\n  pull_request:\n  merge_group:\n"
            "concurrency:\n"
            "  group: ${{ github.workflow }}-${{ github.ref }}\n"
            "  cancel-in-progress: ${{ github.event_name != 'merge_group' }}\n"
            "jobs: {}\n"
        )
        self.assertEqual(
            check("w.yml", text, _TODAY),
            [
                (
                    "w.yml: cancel-in-progress must be scoped to pull-request events, "
                    "got ${{ github.event_name != 'merge_group' }}"
                ),
                (
                    "w.yml: merge queue runs share github.ref when a pull request "
                    "is queued again; cancel-in-progress must cover merge_group"
                ),
            ],
        )

    def test_push_or_merge_group_cancel_fails(self) -> None:
        """Refuse cancel-in-progress expressions that include push."""
        text = (
            "on:\n  pull_request:\n  push:\n    branches: [main]\n  merge_group:\n"
            "concurrency:\n"
            "  group: ${{ github.workflow }}-${{ github.ref }}\n"
            "  cancel-in-progress: ${{ github.event_name == 'push' || "
            "github.event_name == 'merge_group' }}\n"
            "jobs: {}\n"
        )
        self.assertEqual(
            check("w.yml", text, _TODAY),
            [
                (
                    "w.yml: cancel-in-progress must be scoped to pull-request events, "
                    "got ${{ github.event_name == 'push' || "
                    "github.event_name == 'merge_group' }}"
                )
            ],
        )

    def test_conditional_ref_or_run_id_group_fails(self) -> None:
        """Refuse conditional && github.ref || github.run_id concurrency groups."""
        expr = "${{ github.event_name == 'merge_group' && github.ref || github.run_id }}"
        for triggers, group in (
            ("on: [push, merge_group]\n", expr),
            ("on:\n  pull_request:\n  merge_group:\n", "${{ github.workflow }}-" + expr),
        ):
            with self.subTest(triggers=triggers):
                text = (
                    f"{triggers}"
                    "concurrency:\n"
                    f"  group: {group}\n"
                    "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"
                    "jobs: {}\n"
                )
                self.assertEqual(
                    check("w.yml", text, _TODAY),
                    [
                        f"w.yml: concurrency group is not a known form, got {group}",
                        (
                            "w.yml: merge queue runs share github.ref when a pull "
                            "request is queued again; cancel-in-progress must cover "
                            "merge_group"
                        ),
                    ],
                )

    def test_quoted_hash_in_cancel_is_refused_uncut(self) -> None:
        """Refuse cancel values with # inside quotes as unreadable without cutting."""
        for cancel in (
            "${{ github.event_name == 'pull_request # not a comment' }}",
            "\"${{ github.event_name == 'pull_request' }} # not a comment\"",
            "'${{ github.event_name == ''pull_request'' }} # not a comment'",
        ):
            with self.subTest(cancel=cancel):
                self.assertEqual(_without_condition_comments(cancel), cancel)
                text = _GOOD.replace(
                    "${{ github.event_name == 'pull_request' }}",
                    cancel,
                )
                self.assertEqual(
                    check("w.yml", text, _TODAY),
                    [
                        (
                            "w.yml: cancel-in-progress must be scoped to pull-request "
                            f"events, got {cancel}"
                        )
                    ],
                )

    def test_merge_group_and_workflow_call_always_fails(self) -> None:
        """Refuse always() on a merge_group workflow that also has workflow_call."""
        called = "on: [merge_group, workflow_call]\njobs:\n  gate:\n    if: always()\n"
        self.assertIn("runs under always()", " ".join(check("w.yml", called, _TODAY)))

    def test_merge_group_expired_exception_fails(self) -> None:
        """Fail when a merge_group-only workflow exception expires."""
        failing = (
            "on: [push, merge_group]\n"
            "concurrency:\n"
            "  group: queue-${{ github.ref }}\n"
            "  cancel-in-progress: false\n"
            "jobs: {}\n"
        )
        with unittest.mock.patch.dict(EXCEPTIONS, {"w.yml": ("C: test", "2026-10-20")}):
            self.assertIn(
                "exception expired",
                " ".join(check("w.yml", failing, datetime.date(2026, 10, 21))),
            )

    def test_push_and_merge_group_with_queue_scoped_cancel_passes(self) -> None:
        """Accept merge_group workflows without PR triggers when main is not cancelled."""
        for text in (
            (
                "on:\n  push:\n    branches: [main]\n  merge_group:\n"
                "concurrency:\n"
                "  group: ${{ github.workflow }}-${{ github.ref }}\n"
                "  cancel-in-progress: ${{ github.event_name == 'merge_group' }}\n"
                "jobs: {}\n"
            ),
            (
                "on: merge_group\n"
                "concurrency:\n"
                "  group: queue-${{ github.ref }}\n"
                "  cancel-in-progress: true\n"
                "jobs: {}\n"
            ),
            "on: [push, merge_group]\njobs:\n  gate:\n    if: always()\n",
        ):
            with self.subTest(text=text):
                self.assertEqual(check("w.yml", text, _TODAY), [])
        failing = (
            "on: [push, merge_group]\n"
            "concurrency:\n"
            "  group: queue-${{ github.ref }}\n"
            "  cancel-in-progress: false\n"
            "jobs: {}\n"
        )
        with unittest.mock.patch.dict(EXCEPTIONS, {"w.yml": ("C: test", "2026-10-20")}):
            self.assertEqual(check("w.yml", failing, datetime.date(2026, 10, 19)), [])

    def test_push_and_merge_group_with_unscoped_cancel_fails(self) -> None:
        """Refuse cancel values on push + merge_group workflows that cancel main runs."""
        scope_prefix = (
            "w.yml: cancel-in-progress must be scoped to pull-request events, got "
        )
        for group, cancel in (
            ("queue-${{ github.ref }}", "true"),
            (
                "queue-${{ github.ref }}",
                "${{ github.event_name == 'push' || github.event_name == 'merge_group' }}",
            ),
            ("${{ github.workflow }}-${{ github.run_id }}", "${{ true }}"),
        ):
            with self.subTest(cancel=cancel):
                text = (
                    "on:\n  push:\n    branches: [main]\n  merge_group:\n"
                    "concurrency:\n"
                    f"  group: {group}\n"
                    f"  cancel-in-progress: {cancel}\n"
                    "jobs: {}\n"
                )
                self.assertEqual(
                    check("w.yml", text, _TODAY), [f"{scope_prefix}{cancel}"]
                )

    def test_pull_request_with_false_cancel_fails(self) -> None:
        """Refuse cancel-in-progress: false when a pull_request trigger is present."""
        text = (
            "on:\n  pull_request:\n"
            "concurrency:\n"
            "  group: ${{ github.workflow }}-${{ github.event.pull_request.number || "
            "github.run_id }}\n"
            "  cancel-in-progress: false\n"
            "jobs: {}\n"
        )
        self.assertEqual(
            check("w.yml", text, _TODAY),
            ["w.yml: cancel-in-progress must be scoped to pull-request events, got false"],
        )

    def test_cancel_with_trailing_comment_fails(self) -> None:
        """Refuse trailing comments and folded trailing text in concurrency fields."""
        scope_prefix = (
            "w.yml: cancel-in-progress must be scoped to pull-request events, got "
        )
        queue_finding = (
            "w.yml: merge queue runs share github.ref when a pull request "
            "is queued again; cancel-in-progress must cover merge_group"
        )
        pr_cancel = "${{ github.event_name == 'pull_request' }} # pr runs"
        pr_only = _GOOD.replace("${{ github.event_name == 'pull_request' }}", pr_cancel)
        self.assertEqual(check("w.yml", pr_only, _TODAY), [f"{scope_prefix}{pr_cancel}"])
        inline_both = (
            "${{ github.event_name == 'pull_request' || "
            "github.event_name == 'merge_group' }} # pr and queue runs"
        )
        folded_both = (
            ">-\n    ${{ github.event_name == 'pull_request' ||\n"
            "    github.event_name == 'merge_group' }} # x"
        )
        folded_raw = (
            "${{ github.event_name == 'pull_request' || "
            "github.event_name == 'merge_group' }} # x"
        )
        for cancel_line, raw_cancel in (
            (inline_both, inline_both),
            (folded_both, folded_raw),
        ):
            with self.subTest(cancel=cancel_line):
                text = (
                    "on:\n  pull_request:\n  merge_group:\n"
                    "concurrency:\n"
                    "  group: ${{ github.workflow }}-${{ github.ref }}\n"
                    f"  cancel-in-progress: {cancel_line}\n"
                    "jobs: {}\n"
                )
                self.assertEqual(
                    check("w.yml", text, _TODAY),
                    [f"{scope_prefix}{raw_cancel}", queue_finding],
                )
        folded_group = (
            "on:\n  pull_request:\n  merge_group:\n"
            "concurrency:\n"
            "  group: >-\n"
            "    ${{ github.workflow }}-${{ github.event.pull_request.number ||\n"
            "    github.run_id }} # x\n"
            "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"
            "jobs: {}\n"
        )
        raw_group = (
            "w.yml: concurrency group is not a known form, got "
            "${{ github.workflow }}-${{ github.event.pull_request.number || "
            "github.run_id }} # x"
        )
        self.assertEqual(
            check("w.yml", folded_group, _TODAY), [raw_group, queue_finding]
        )

    def test_queue_unique_group_forms_pass(self) -> None:
        """Accept only the three allowlisted run_id group expression parts."""
        for triggers, group, cancel in (
            (
                "on: [push, merge_group]\n",
                "${{ github.workflow }}-${{ github.run_id }}",
                "false",
            ),
            (
                "on:\n  pull_request:\n  merge_group:\n",
                (
                    "${{ github.workflow }}-${{ github.event.pull_request.number }}-"
                    "${{ github.run_id }}"
                ),
                "${{ github.event_name == 'pull_request' }}",
            ),
            (
                "on:\n  pull_request:\n  merge_group:\n",
                (
                    "${{ github.workflow }}-"
                    "${{ github.event.pull_request.number || github.run_id }}"
                ),
                "${{ github.event_name == 'pull_request' }}",
            ),
            (
                "on:\n  pull_request:\n  merge_group:\n",
                (
                    "${{ github.workflow }}-"
                    "${{ github.event.number || github.run_id }}"
                ),
                "${{ github.event_name == 'pull_request' }}",
            ),
        ):
            with self.subTest(group=group):
                text = (
                    f"{triggers}"
                    "concurrency:\n"
                    f"  group: {group}\n"
                    f"  cancel-in-progress: {cancel}\n"
                    "jobs: {}\n"
                )
                self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_non_plain_run_id_group_fails(self) -> None:
        """Refuse run_id groups wrapped in quotes or disallowed surrounding text."""
        for group in (
            "'${{ github.workflow }}-${{ github.run_id }}'",
            '"${{ github.workflow }}-${{ github.run_id }}"',
            "${{ github.workflow }}-${{ github.run_id }} # per run",
            "- ${{ github.run_id }}",
        ):
            with self.subTest(group=group):
                text = (
                    "on: [push, merge_group]\n"
                    "concurrency:\n"
                    f"  group: {group}\n"
                    "  cancel-in-progress: false\n"
                    "jobs: {}\n"
                )
                self.assertEqual(
                    check("w.yml", text, _TODAY),
                    [
                        f"w.yml: concurrency group is not a known form, got {group}",
                        (
                            "w.yml: merge queue runs share github.ref when a pull "
                            "request is queued again; cancel-in-progress must cover "
                            "merge_group"
                        ),
                    ],
                )

    def test_long_malformed_concurrency_values_fail(self) -> None:
        """Refuse 20000 quote pairs in group and a long malformed cancel in time."""
        try:
            proc = subprocess.run(  # noqa: S603 - fixed interpreter and this test file.
                [
                    sys.executable,
                    "-B",
                    str(Path(__file__).resolve()),
                    "--check-long-malformed",
                ],
                capture_output=True,
                text=True,
                check=False,
                timeout=20,
            )
        except subprocess.TimeoutExpired:
            self.fail("long malformed concurrency check exceeded 20s limit")
        self.assertEqual(proc.returncode, 0, proc.stderr or proc.stdout)

    def test_commented_ref_group_on_pr_queue_and_push_fails(self) -> None:
        """Refuse a constant group hiding github.ref in a comment or quotes across PR, queue, and push."""
        for group in ("ci # github.ref", '"ci # github.ref"'):
            with self.subTest(group=group):
                text = (
                    "on:\n  pull_request:\n  merge_group:\n  push:\n    branches: [main]\n"
                    "concurrency:\n"
                    f"  group: {group}\n"
                    "  cancel-in-progress: ${{ github.event_name == 'pull_request' || "
                    "github.event_name == 'merge_group' }}\n"
                    "jobs: {}\n"
                )
                self.assertEqual(
                    check("w.yml", text, _TODAY),
                    [
                        f"w.yml: concurrency group is not a known form, got {group}",
                        (
                            "w.yml: merge queue runs of different pull requests share "
                            "the group; key it by github.ref"
                        ),
                    ],
                )

    def test_pr_number_only_group_with_merge_group_cancel_fails(self) -> None:
        """Refuse PR-number-only groups on merge_group workflows because PR number is empty in the queue."""
        for part in ("github.event.pull_request.number", "github.event.number"):
            with self.subTest(part=part):
                text = (
                    "on:\n  pull_request:\n  merge_group:\n"
                    "concurrency:\n"
                    f"  group: ${{{{ github.workflow }}}}-${{{{ {part} }}}}\n"
                    "  cancel-in-progress: ${{ github.event_name == 'pull_request' || "
                    "github.event_name == 'merge_group' }}\n"
                    "jobs: {}\n"
                )
                self.assertEqual(
                    check("w.yml", text, _TODAY),
                    [
                        (
                            "w.yml: merge queue runs of different pull requests share "
                            "the group; key it by github.ref"
                        )
                    ],
                )

    def test_merge_group_only_constant_group_fails(self) -> None:
        """Refuse a constant concurrency group on a merge_group-only workflow."""
        text = (
            "on: merge_group\n"
            "concurrency:\n"
            "  group: ci\n"
            "  cancel-in-progress: true\n"
            "jobs: {}\n"
        )
        self.assertEqual(
            check("w.yml", text, _TODAY),
            [
                (
                    "w.yml: merge queue runs of different pull requests share "
                    "the group; key it by github.ref"
                )
            ],
        )

    def test_merge_group_only_empty_or_missing_group_fails(self) -> None:
        """Refuse empty or missing concurrency group fields on a merge_group-only workflow."""
        for group_line in ("", "  group:\n", "  group: >-\n"):
            with self.subTest(group_line=group_line):
                text = (
                    "on: merge_group\n"
                    "concurrency:\n"
                    f"{group_line}"
                    "  cancel-in-progress: true\n"
                    "jobs: {}\n"
                )
                self.assertEqual(
                    check("w.yml", text, _TODAY),
                    [
                        "w.yml: concurrency group is not a known form, got nothing",
                        (
                            "w.yml: merge queue runs of different pull requests share "
                            "the group; key it by github.ref"
                        ),
                    ],
                )

    def test_push_and_merge_group_constant_group_fails(self) -> None:
        """Refuse a constant concurrency group on a push and merge_group workflow."""
        text = (
            "on:\n  push:\n    branches: [main]\n  merge_group:\n"
            "concurrency:\n"
            "  group: ci\n"
            "  cancel-in-progress: ${{ github.event_name == 'merge_group' }}\n"
            "jobs: {}\n"
        )
        self.assertEqual(
            check("w.yml", text, _TODAY),
            [
                (
                    "w.yml: merge queue runs of different pull requests share "
                    "the group; key it by github.ref"
                )
            ],
        )

    def test_pull_request_only_non_known_group_form_fails(self) -> None:
        """Refuse quoted, commented, or unallowlisted concurrency groups on pull_request workflows."""
        for group in (
            "'${{ github.workflow }}-${{ github.ref }}'",
            '"${{ github.workflow }}-${{ github.ref }}"',
            "ci # github.ref",
            '"ci # github.ref"',
            "${{ github.workflow }}-${{ github.actor }}",
        ):
            with self.subTest(group=group):
                text = (
                    "on:\n  pull_request:\n"
                    "concurrency:\n"
                    f"  group: {group}\n"
                    "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"
                    "jobs: {}\n"
                )
                self.assertEqual(
                    check("w.yml", text, _TODAY),
                    [f"w.yml: concurrency group is not a known form, got {group}"],
                )

    def test_merge_group_concurrency_with_always_job_fails(self) -> None:
        """Refuse job-level always() on merge_group workflows that define concurrency."""
        for triggers, cancel in (
            ("on: merge_group\n", "true"),
            ("on: merge_group\n", "${{ github.event_name == 'merge_group' }}"),
            (
                "on:\n  push:\n    branches: [main]\n  merge_group:\n",
                "${{ github.event_name == 'merge_group' }}",
            ),
        ):
            with self.subTest(triggers=triggers, cancel=cancel):
                text = (
                    f"{triggers}"
                    "concurrency:\n"
                    "  group: ${{ github.workflow }}-${{ github.ref }}\n"
                    f"  cancel-in-progress: {cancel}\n"
                    "jobs:\n  gate:\n    runs-on: x\n    if: always()\n"
                )
                self.assertEqual(
                    check("w.yml", text, _TODAY),
                    [
                        (
                            "w.yml: job gate runs under always(), which survives "
                            "cancellation and holds the concurrency group; "
                            "use ${{ !cancelled() }}"
                        )
                    ],
                )

    def test_known_group_parts_and_workflow_forms_pass(self) -> None:
        """Accept every allowlisted expression part in its valid context and every real workflow form."""
        pr_cancel = "${{ github.event_name == 'pull_request' }}"
        prt_cancel = "${{ github.event_name == 'pull_request_target' }}"
        both_cancel = (
            "${{ github.event_name == 'pull_request' || "
            "github.event_name == 'merge_group' }}"
        )
        prt_both = (
            "${{ github.event_name == 'pull_request_target' || "
            "github.event_name == 'merge_group' }}"
        )
        filtered_pr_queue_push = (
            "\n  pull_request:\n  merge_group:\n  push:\n    branches: [main]"
        )
        cases = (
            ("pull_request", "${{ github.workflow }}-${{ github.event.pull_request.number }}", pr_cancel),
            ("pull_request_target", "${{ github.workflow }}-${{ github.event.number }}", prt_cancel),
            ("[pull_request, schedule]", "${{ github.workflow }}-${{ github.ref }}", pr_cancel),
            (filtered_pr_queue_push, "${{ github.workflow }}-${{ github.ref }}", both_cancel),
            ("[pull_request_target, merge_group]", "${{ github.workflow }}-${{ github.event.pull_request.number || github.ref }}", prt_both),
            ("[pull_request_target, merge_group]", "${{  github.workflow  }}-${{  github.event.number   ||   github.ref  }}", prt_both),
            (filtered_pr_queue_push, "tiny-trainers-${{ inputs.version || github.ref }}", both_cancel),
            ("[pull_request, merge_group]", "1_${{ github.ref || github.run_id }}", both_cancel),
            ("merge_group", "_queue-${{ github.run_id }}", "true"),
            ("[pull_request, merge_group, push]", ">-\n    ${{ github.workflow }}-${{ github.event.pull_request.number ||\n    github.run_id }}", pr_cancel),
            ("[pull_request_target, merge_group]", "${{ github.workflow }}-${{ github.event.number || github.run_id }}", prt_cancel),
        )
        seen_parts: set[str] = set()
        for triggers, group, cancel in cases:
            with self.subTest(triggers=triggers, group=group):
                text = (
                    f"on: {triggers}\nconcurrency:\n  group: {group}\n"
                    f"  cancel-in-progress: {cancel}\njobs: {{}}\n"
                )
                raw_group = _concurrency_fields(_top_blocks(text)["concurrency"][1])["group"]
                parts = _group_parts(raw_group)
                self.assertIsNotNone(parts)
                seen_parts.update(parts or ())
                self.assertEqual(check("w.yml", text, _TODAY), [])
        self.assertEqual(seen_parts, set(_GROUP_PARTS))
        self.assertEqual(
            scan(REPO_ROOT, datetime.datetime.now(datetime.UTC).date()), []
        )

    def test_multiline_plain_concurrency_fields_fail(self) -> None:
        """Refuse multiline plain concurrency fields whose folded YAML text is not allowlisted."""
        ref_group = "${{ github.workflow }}-${{ github.ref }}"
        queue_cancel = "${{ github.event_name == 'merge_group' }}"
        scope_prefix = (
            "w.yml: cancel-in-progress must be scoped to pull-request events, got "
        )
        group_prefix = "w.yml: concurrency group is not a known form, got "
        queue_finding = (
            "w.yml: merge queue runs share github.ref when a pull request "
            "is queued again; cancel-in-progress must cover merge_group"
        )
        shared_finding = (
            "w.yml: merge queue runs of different pull requests share "
            "the group; key it by github.ref"
        )
        for triggers, group, cancel, expected in (
            (
                "[push, merge_group]",
                ref_group,
                f"{queue_cancel}\n    || true",
                [f"{scope_prefix}{queue_cancel} || true", queue_finding],
            ),
            (
                "\n  push:\n    branches: [main]\n  merge_group:",
                f"{ref_group}\n    || true",
                queue_cancel,
                [f"{group_prefix}{ref_group} || true", shared_finding],
            ),
            (
                "pull_request",
                f"{ref_group}\n    -${{{{ github.actor }}}}",
                "${{ github.event_name == 'pull_request' }}",
                [f"{group_prefix}{ref_group} -${{{{ github.actor }}}}"],
            ),
        ):
            with self.subTest(triggers=triggers, group=group, cancel=cancel):
                text = (
                    f"on: {triggers}\nconcurrency:\n  group: {group}\n"
                    f"  cancel-in-progress: {cancel}\njobs: {{}}\n"
                )
                self.assertEqual(check("w.yml", text, _TODAY), expected)

    def test_multiline_plain_and_block_concurrency_forms_pass(self) -> None:
        """Accept allowed folded plain scalars, indented comments or blanks, and folded block scalars."""
        self.assertEqual(_concurrency_fields(["  group: ci", "  extra"])["group"], "ci")
        for text in (
            (
                "on: [pull_request, merge_group]\nconcurrency:\n"
                "  group: ${{ github.workflow }}-${{ github.event.pull_request.number ||\n"
                "    github.ref }}\n"
                "    # comment deeper than key\n"
                "  cancel-in-progress: ${{ github.event_name == 'pull_request' ||\n"
                "    github.event_name == 'merge_group' }}\n"
                "    \njobs: {}\n"
            ),
            (
                "on:\n  push:\n    branches: [main]\n  merge_group:\nconcurrency:\n"
                "  group: >-\n    ${{ github.workflow }}-${{ github.ref }}\n"
                "  cancel-in-progress: >-\n"
                "    ${{ github.event_name == 'merge_group' }}\njobs: {}\n"
            ),
            (
                "on:\n  push:\n    branches: [main]\n  merge_group:\nconcurrency:\n"
                "  group: ${{ github.workflow }}-${{ github.ref }}\n"
                "  cancel-in-progress: ${{ github.event_name == 'merge_group' }}\n"
                "jobs: {}\n"
            ),
        ):
            with self.subTest(text=text):
                self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_cancel_expression_missing_workflow_pr_event_fails(self) -> None:
        """Require a cancel-in-progress expression to include every PR trigger of the workflow."""
        for triggers, group, cancel in (
            (
                "[pull_request, merge_group]",
                "${{ github.workflow }}-${{ github.ref }}",
                "${{ github.event_name == 'merge_group' }}",
            ),
            (
                "[pull_request_target]",
                "${{ github.workflow }}-${{ github.event.number }}",
                "${{ github.event_name == 'pull_request' }}",
            ),
            (
                "[pull_request, pull_request_target]",
                "${{ github.workflow }}-${{ github.event.number }}",
                "${{ github.event_name == 'pull_request' }}",
            ),
        ):
            with self.subTest(triggers=triggers, cancel=cancel):
                text = (
                    f"on: {triggers}\nconcurrency:\n  group: {group}\n"
                    f"  cancel-in-progress: {cancel}\njobs: {{}}\n"
                )
                self.assertEqual(
                    check("w.yml", text, _TODAY),
                    [
                        (
                            "w.yml: cancel-in-progress must be scoped to pull-request "
                            f"events, got {cancel}"
                        )
                    ],
                )

    def test_omitted_cancel_in_progress_with_run_id_passes(self) -> None:
        """Accept an omitted cancel-in-progress key where explicit false passes."""
        for triggers, group in (
            ("[push, merge_group]", "${{ github.workflow }}-${{ github.run_id }}"),
            ("merge_group", "_queue-${{ github.run_id }}"),
        ):
            with self.subTest(triggers=triggers):
                text = f"on: {triggers}\nconcurrency:\n  group: {group}\njobs: {{}}\n"
                self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_omitted_or_empty_cancel_in_progress_fails(self) -> None:
        """Refuse omitted cancel-in-progress on PR or ref-queued workflows and empty present values."""
        got_nothing = (
            "w.yml: cancel-in-progress must be scoped to pull-request events, "
            "got nothing"
        )
        queue_finding = (
            "w.yml: merge queue runs share github.ref when a pull request "
            "is queued again; cancel-in-progress must cover merge_group"
        )
        for triggers, group, cancel_line, expected in (
            ("pull_request", "${{ github.workflow }}-${{ github.ref }}", "", [got_nothing]),
            (
                "[push, merge_group]",
                "${{ github.workflow }}-${{ github.ref }}",
                "",
                [queue_finding],
            ),
            (
                "[push, merge_group]",
                "${{ github.workflow }}-${{ github.run_id }}",
                "  cancel-in-progress:\n",
                [got_nothing],
            ),
            (
                "[push, merge_group]",
                "${{ github.workflow }}-${{ github.run_id }}",
                "  cancel-in-progress: >-\n",
                [got_nothing],
            ),
            (
                "[push, merge_group]",
                "${{ github.workflow }}-${{ github.run_id }}",
                "  cancel-in-progress: maybe\n",
                [got_nothing.replace("nothing", "maybe")],
            ),
        ):
            with self.subTest(triggers=triggers, cancel_line=cancel_line):
                text = (
                    f"on: {triggers}\nconcurrency:\n  group: {group}\n"
                    f"{cancel_line}jobs: {{}}\n"
                )
                self.assertEqual(check("w.yml", text, _TODAY), expected)

    def test_called_workflow_without_literal_prefix_fails(self) -> None:
        """Require workflow_call concurrency groups to start with a literal prefix."""
        expected = [
            (
                "w.yml: a called workflow shares github.workflow with its caller; "
                "start the group with a literal prefix"
            )
        ]
        for text in (
            (
                "on: [pull_request, merge_group, workflow_call]\nconcurrency:\n"
                "  group: ${{ github.workflow }}-${{ github.ref }}\n"
                "  cancel-in-progress: ${{ github.event_name == 'pull_request' || "
                "github.event_name == 'merge_group' }}\njobs: {}\n"
            ),
            (
                "on: [merge_group, workflow_call]\nconcurrency:\n"
                "  group: ${{ github.workflow }}-${{ github.ref }}\n"
                "  cancel-in-progress: ${{ github.event_name == 'merge_group' }}\n"
                "jobs: {}\n"
            ),
            (
                "on: workflow_call\nconcurrency:\n"
                "  group: ${{ github.workflow }}-${{ github.ref }}\n"
                "  cancel-in-progress: false\njobs: {}\n"
            ),
            (
                "on: workflow_call\nconcurrency:\n"
                "  group: '${{ github.workflow }}-${{ github.ref }}'\njobs: {}\n"
            ),
        ):
            with self.subTest(text=text):
                self.assertEqual(check("w.yml", text, _TODAY), expected)

    def test_called_workflow_with_literal_prefix_passes(self) -> None:
        """Accept workflow_call concurrency groups that start with a literal prefix."""
        for text in (
            (
                "on: [pull_request, merge_group, workflow_call]\nconcurrency:\n"
                "  group: scorecard-${{ github.workflow }}-${{ github.ref }}\n"
                "  cancel-in-progress: ${{ github.event_name == 'pull_request' || "
                "github.event_name == 'merge_group' }}\njobs: {}\n"
            ),
            (
                "on: [merge_group, workflow_call]\nconcurrency:\n"
                "  group: queue-${{ github.workflow }}-${{ github.ref }}\n"
                "  cancel-in-progress: ${{ github.event_name == 'merge_group' }}\n"
                "jobs: {}\n"
            ),
            (
                "on: workflow_call\nconcurrency:\n"
                "  group: release-go-${{ github.repository }}-${{ github.ref }}\n"
                "  cancel-in-progress: false\njobs: {}\n"
            ),
        ):
            with self.subTest(text=text):
                self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_push_and_merge_group_shared_queue_branch_fails(self) -> None:
        """Refuse push + merge_group triggers that can run on gh-readonly-queue branches."""
        expected = [
            (
                "w.yml: push also runs on the merge queue branch and shares its "
                "group; limit push to named branches or tags"
            )
        ]
        refused_triggers = (
            "on: [push, merge_group]",
            "on:\n  push:\n  merge_group:",
            "on:\n  merge_group:\n  push:\n    branches: ['**']",
            "on:\n  merge_group:\n  push:\n    branches: ['*']",
            "on:\n  merge_group:\n  push:\n    branches: ['g*']",
            "on:\n  merge_group:\n  push:\n    branches: ['gh-readonly-queue/**']",
            "on:\n  merge_group:\n  push:\n    branches: ['gh-readonly-queue/main/*']",
            "on:\n  merge_group:\n  push:\n    branches: ['x?gh-readonly-queue/**']",
            "on:\n  merge_group:\n  push:\n    branches-ignore: [main]",
            "on:\n  merge_group:\n  push:\n    tags: ['v*']\n    branches-ignore: [main]",
            "on:\n  merge_group:\n  push:\n    tags-ignore: ['v*']",
            "on:\n  merge_group:\n  push:\n    paths: ['src/**']",
            "on:\n  merge_group:\n  push:\n    branches: []",
            "on:\n  merge_group:\n  push:\n    branches:\n    tags: ['v*']",
            "on:\n  merge_group:\n  push:\n    branches: ['!main']",
            "on:\n  merge_group:\n  push:\n    branches: ['main branch']",
            "on:\n  merge_group:\n  push:\n    tags: ['!v1']",
            "on:\n  merge_group:\n  push:\n    tags: ['']",
            "on:\n  merge_group:\n  push: &p\n    branches: [main]",
            "on:\n  merge_group:\n  push:\n    branches: &b [main]",
            "on:\n  merge_group:\n  push:\n    branches:\n      - &b main",
            "on:\n  merge_group:\n  push:\n    tags: [*b]",
            "on:\n  push:\n    branches: [main]\n  push:\n  merge_group:",
            "on:\n  merge_group:\n  push:\n    branches: ['*']\n    branches: [main]",
            "on:\n  merge_group:\n  push:\n    branches: [main,]",
            "on:\n  merge_group:\n  push:\n    branches: [main\n  workflow_dispatch:",
            "on:\n  merge_group:\n  push:\n    branches: main]",
            "on:\n  merge_group:\n  push:\n    branches:\n      - 'main",
            'on:\n  merge_group:\n  push:\n    tags:\n      - "\\x6d"',
            "on:\n  merge_group:\n  push:\n    branches: [main]\n      - dev",
            "on:\n  merge_group:\n  push:\n    branches:\n      not-a-seq",
            "on:\n  merge_group:\n  push:\n    branches:\n      - main\n     - 'lts-*'",
            "on:\n  push:\n  workflow_dispatch:\n    branches: [main]\n  merge_group:",
        )
        for triggers in refused_triggers:
            with self.subTest(triggers=triggers):
                text = (
                    f"{triggers}\nconcurrency:\n"
                    "  group: ${{ github.workflow }}-${{ github.ref }}\n"
                    "  cancel-in-progress: ${{ github.event_name == 'merge_group' }}\n"
                    "jobs: {}\n"
                )
                self.assertEqual(check("w.yml", text, _TODAY), expected)

    def test_push_and_merge_group_filtered_push_passes(self) -> None:
        """Accept push + merge_group workflows whose push filter excludes queue branches."""
        accepted_pushes = (
            "    branches: [main]",
            "    branches:\n      - main\n      - 'lts-*'",
            "    tags:\n      - 'v*.*.*'",
            "    branches: [main]\n    tags: ['v*']",
            "    branches: [main] # default branch",
            "    branches:\n      - 'lts-*' # long-term support",
            '    branches: ["main", "release/v1_0.x"]',
            "    branches: [gh]",
            "    branches: ['lts-v?']",
            "    branches: [main]\n    paths: ['src/**']",
            "    branches: [main]\n    paths-ignore: ['docs/**']",
            "    branches: [main]\n    tags-ignore: ['v*']",
        )
        for push_body in accepted_pushes:
            with self.subTest(push_body=push_body):
                text = (
                    f"on:\n  push:\n{push_body}\n  merge_group:\n"
                    "concurrency:\n"
                    "  group: ${{ github.workflow }}-${{ github.ref }}\n"
                    "  cancel-in-progress: ${{ github.event_name == 'merge_group' }}\n"
                    "jobs: {}\n"
                )
                self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_pull_request_push_and_merge_group_unfiltered_push_fails(self) -> None:
        """Refuse unfiltered push with pull_request and merge_group when cancel names both."""
        finding = (
            "w.yml: push also runs on the merge queue branch and shares its "
            "group; limit push to named branches or tags"
        )
        text = (
            "on:\n  pull_request:\n  push:\n  merge_group:\n"
            "concurrency:\n"
            "  group: ${{ github.workflow }}-${{ github.ref }}\n"
            "  cancel-in-progress: ${{ github.event_name == 'pull_request' || "
            "github.event_name == 'merge_group' }}\n"
            "jobs: {}\n"
        )
        self.assertEqual(check("w.yml", text, _TODAY), [finding])
        unscoped_true = (
            "on: [push, merge_group]\nconcurrency:\n  group: queue-${{ github.ref }}\n"
            "  cancel-in-progress: true\njobs: {}\n"
        )
        self.assertEqual(
            check("w.yml", unscoped_true, _TODAY),
            [
                "w.yml: cancel-in-progress must be scoped to pull-request events, got true",
                finding,
            ],
        )

    def test_run_id_group_with_unfiltered_push_passes(self) -> None:
        """Accept an unfiltered push when github.run_id or absent merge_group prevents sharing."""
        for text in (
            (
                "on: [push, merge_group]\nconcurrency:\n"
                "  group: ${{ github.workflow }}-${{ github.run_id }}\n"
                "  cancel-in-progress: ${{ github.event_name == 'merge_group' }}\n"
                "jobs: {}\n"
            ),
            (
                "on: [pull_request, push]\nconcurrency:\n"
                "  group: ${{ github.workflow }}-${{ github.ref }}\n"
                "  cancel-in-progress: ${{ github.event_name == 'pull_request' || "
                "github.event_name == 'merge_group' }}\njobs: {}\n"
            ),
        ):
            with self.subTest(text=text):
                self.assertEqual(check("w.yml", text, _TODAY), [])

    def test_pr_number_or_ref_group_without_queue_cancel_fails(self) -> None:
        """Refuse pull_request-only cancel on merge_group when PR number falls back to ref."""
        expected = [
            (
                "w.yml: merge queue runs share github.ref when a pull request "
                "is queued again; cancel-in-progress must cover merge_group"
            )
        ]
        for part in (
            "github.event.pull_request.number || github.ref",
            "github.event.number || github.ref",
        ):
            with self.subTest(part=part):
                text = (
                    "on: [pull_request, merge_group]\n"
                    "concurrency:\n"
                    f"  group: ${{{{ github.workflow }}}}-${{{{ {part} }}}}\n"
                    "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"
                    "jobs: {}\n"
                )
                self.assertEqual(check("w.yml", text, _TODAY), expected)

    def test_group_part_without_prefix_or_pr_number_fails(self) -> None:
        """Refuse a bare PR number group and a ref group on pull_request_target."""
        no_prefix = (
            "w.yml: concurrency group has neither github.workflow nor a literal prefix"
        )
        shared_base = (
            "w.yml: pull_request_target runs share github.ref with the base "
            "branch; key the group by github.event.pull_request.number or "
            "github.event.number"
        )
        cases = (
            ("pull_request", "${{ github.event.pull_request.number }}", no_prefix),
            ("pull_request", "${{ github.event.number }}", no_prefix),
            ("pull_request_target", "x-${{ inputs.version || github.ref }}", shared_base),
            ("pull_request_target", "x-${{ github.ref || github.run_id }}", shared_base),
        )
        for event, group, finding in cases:
            with self.subTest(event=event, group=group):
                text = (
                    f"on: {event}\nconcurrency:\n  group: {group}\n"
                    f"  cancel-in-progress: ${{{{ github.event_name == '{event}' }}}}\n"
                    "jobs: {}\n"
                )
                self.assertEqual(check("w.yml", text, _TODAY), [finding])

    def test_concurrency_unreadable_or_unknown_key_fails(self) -> None:
        """Refuse quoted, unknown, or malformed child keys under top-level concurrency."""
        expected = ["w.yml: concurrency has a key the check cannot read"]
        cases = (
            (
                "on:\n  push:\n    branches: [main]\n  merge_group:\n",
                '  group: ${{ github.workflow }}-${{ github.run_id }}\n  "cancel-in-progress": true\n',
            ),
            (
                "on: pull_request\n",
                (
                    "  'group': ${{ github.workflow }}-${{ github.ref }}\n"
                    "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"
                ),
            ),
            (
                "on: pull_request\n",
                (
                    "  group: ${{ github.workflow }}-${{ github.ref }}\n"
                    "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"
                    "  extra: true\n"
                ),
            ),
            (
                "on: merge_group\n",
                "  group: ${{ github.workflow }}-${{ github.ref }}\n  cancel: true\n",
            ),
            (
                "on: pull_request\n",
                '    "cancel-in-progress": true\n',
            ),
            (
                "on: workflow_call\n",
                "  group:ci\n",
            ),
        )
        for triggers, concurrency_body in cases:
            with self.subTest(triggers=triggers, concurrency_body=concurrency_body):
                text = f"{triggers}concurrency:\n{concurrency_body}jobs: {{}}\n"
                self.assertEqual(check("w.yml", text, _TODAY), expected)

    def test_scan_reads_workflow_files(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / ".github/workflows").mkdir(parents=True)
            (root / ".github/workflows/ci.yml").write_text(
                "on: [pull_request]\n", encoding="utf-8"
            )
            self.assertEqual(len(scan(root, _TODAY)), 1)

    def test_repository_workflows_comply(self) -> None:
        self.assertEqual(
            scan(REPO_ROOT, datetime.datetime.now(datetime.UTC).date()), []
        )


def _check_long_malformed() -> int:
    """Verify pathological long group and cancel values are refused."""
    long_group = "${{ " + "''" * 20_000
    group_text = (
        "on: [push, merge_group]\n"
        "concurrency:\n"
        f"  group: {long_group}\n"
        "  cancel-in-progress: false\n"
        "jobs: {}\n"
    )
    long_cancel = (
        "${{ github.event_name == 'pull_request'"
        + " || github.event_name == 'pull_request'" * 5_000
        + " " * 20_000
        + "|| "
        + "''" * 20_000
    )
    cancel_text = (
        "on:\n  pull_request:\n  merge_group:\n"
        "concurrency:\n"
        "  group: ${{ github.workflow }}-${{ github.ref }}\n"
        f"  cancel-in-progress: {long_cancel}\n"
        "jobs: {}\n"
    )
    queue_finding = (
        "w.yml: merge queue runs share github.ref when a pull request "
        "is queued again; cancel-in-progress must cover merge_group"
    )
    scope_finding = (
        "w.yml: cancel-in-progress must be scoped to pull-request events, "
        f"got {long_cancel}"
    )
    group_finding = (
        f"w.yml: concurrency group is not a known form, got {long_group}"
    )
    if check("w.yml", group_text, _TODAY) != [group_finding, queue_finding]:
        return 1
    if check("w.yml", cancel_text, _TODAY) != [scope_finding, queue_finding]:
        return 1
    return 0


if __name__ == "__main__":
    if sys.argv[1:] == ["--check-long-malformed"]:
        sys.exit(_check_long_malformed())
    sys.exit(0 if unittest.main(exit=False).result.wasSuccessful() else 1)
