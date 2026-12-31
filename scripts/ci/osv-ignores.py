#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2
"""Generate osv-scanner.toml files from .trivy/openvex.json and refuse drift.

OpenSSF Scorecard Vulnerabilities check reads osv-scanner.toml only in the
directory of each manifest (no propagation to child directories). Single source
of truth for exceptions is .trivy/openvex.json.

    write       generate/update osv-scanner.toml files and delete obsolete ones
    check       refuse drift (missing, extra, differing content, expired VEX)
    pip-ignores print tab-separated lock, normalized package, version and advisory
    pip-verdict match indexed pip-audit JSON reports against validated waivers
    selftest    verify plant refusals and accepted cases on a fixture repository

Exit status: 0 success or no drift, 1 drift or check failure, 3 tool error.
"""

from __future__ import annotations

import argparse
import datetime
import json
import re
import subprocess
import sys
import tempfile
from pathlib import Path
from typing import Any, Never

import gomod
import repo_git
from regenerate import normalize_name

VEX_PATH = Path(".trivy/openvex.json")
DEFAULT_TIMEOUT_SECONDS = 60
GIT_TIMEOUT_SECONDS = 60
IGNORED_FIXTURE_TEXT = "# ignored fixture\n"
MODULES_DISCOVERY_TIMEOUT_SECONDS = 60
MAX_MODULES = 64
PYPI_PREFIX = "pkg:pypi/"
PYPI_NAME = r"[A-Za-z0-9](?:[A-Za-z0-9._-]*[A-Za-z0-9])?"
PYPI_PRODUCT = re.compile(rf"({PYPI_NAME})@([vV]?(?:[0-9]+!)?[0-9][A-Za-z0-9.+_-]*)")
LOCK_PIN = re.compile(rf"^({PYPI_NAME})==([^\\;\s]+)(?=[ \\;]|$)", re.MULTILINE)


class CheckError(Exception):
    """Raised when osv-ignores generation or verification cannot proceed."""


def parse_expiry(status_notes: str | None) -> datetime.date | None:
    """Distinguish undated notes from malformed expiry declarations."""
    if not isinstance(status_notes, str) or "expires:" not in status_notes:
        return None
    match = re.fullmatch(r"expires: ([0-9]{4}-[0-9]{2}-[0-9]{2})", status_notes)
    if not match:
        raise CheckError(f"VEX note has no parseable expiry: {status_notes!r}")
    try:
        return datetime.date.fromisoformat(match.group(1))
    except ValueError as error:
        raise CheckError(f"VEX note has no parseable expiry: {status_notes!r}") from error


def first_sentence(text: str) -> str:
    """Extract the first sentence from text, ending with a period."""
    s = text.strip()
    match = re.search(r"\.\s", s)
    if match:
        return s[: match.start() + 1]
    return s


def escape_toml_string(text: str) -> str:
    """Escape backslashes and double quotes for TOML basic string literal."""
    return (
        text.replace("\\", "\\\\")
        .replace('"', '\\"')
        .replace("\n", "\\n")
        .replace("\r", "\\r")
        .replace("\t", "\\t")
    )


def parse_npm_package_name(purl: str) -> str:
    """Extract npm package name from purl, supporting scoped packages."""
    rest = purl.removeprefix("pkg:npm/")
    if rest.startswith(("@", "%40")):
        rest = rest.replace("%40", "@", 1)
        if "@" in rest[1:]:
            idx = rest.index("@", 1)
            return rest[:idx]
        return rest
    return rest.split("@", 1)[0]


def run_cmd(
    cmd: list[str], cwd: Path, timeout: int = DEFAULT_TIMEOUT_SECONDS
) -> str:
    """Execute a subprocess and return stripped stdout or raise CheckError."""
    try:
        proc = subprocess.run(  # noqa: S603 - fixed command on repository scripts and tools.
            cmd,
            cwd=cwd,
            capture_output=True,
            text=True,
            timeout=timeout,
            check=False,
        )
    except (OSError, subprocess.TimeoutExpired) as error:
        raise CheckError(f"{' '.join(cmd)} failed to run: {error}") from error
    if proc.returncode != 0:
        err = proc.stderr.strip() or proc.stdout.strip()
        raise CheckError(f"{' '.join(cmd)} exited {proc.returncode}: {err}")
    return proc.stdout


def discover_modules(
    root: Path, timeout: int = MODULES_DISCOVERY_TIMEOUT_SECONDS
) -> list[str]:
    """Discover Go module paths in the repository using go-modules.sh."""
    script = root / "scripts" / "ci" / "go-modules.sh"
    if not script.is_file():
        raise CheckError(f"module discovery script not found: {script}")
    stdout = run_cmd(["bash", str(script), "list"], root, timeout)
    lines = [line.strip() for line in stdout.splitlines() if line.strip()]
    if not lines or len(lines) > MAX_MODULES:
        raise CheckError(f"unexpected module count: {len(lines)}")
    return lines


def find_tracked_package_locks(
    root: Path, timeout: int = GIT_TIMEOUT_SECONDS
) -> list[str]:
    """Find git-tracked package-lock.json files."""
    stdout = run_cmd(
        ["git", "ls-files", "-z", "--", "package-lock.json", "**/package-lock.json"],
        root,
        timeout,
    )
    tokens = stdout.split("\0")
    return [t.strip() for t in tokens if t.strip()]


def target_dirs_for_golang(
    root: Path, module_name: str, modules: list[str]
) -> list[str]:
    """Return module directories requiring module_name."""
    matching_dirs: list[str] = []
    for mod_dir in modules:
        mod_file = root / "go.mod" if mod_dir == "." else root / mod_dir / "go.mod"
        if not mod_file.is_file():
            continue
        try:
            mod_data = gomod.read_go_mod(mod_file)
        except gomod.GoModError as error:
            raise CheckError(f"could not read {mod_file}: {error}") from error
        if module_name in mod_data.requires:
            matching_dirs.append(mod_dir)
    return matching_dirs


def target_dirs_for_npm(
    root: Path, package_name: str, lock_paths: list[str]
) -> list[str]:
    """Return directories containing package-lock.json with package_name."""
    matching_dirs: list[str] = []
    target_suffix = f"node_modules/{package_name}"
    for lock_path in lock_paths:
        lock_file = root / lock_path
        try:
            data = json.loads(lock_file.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError) as error:
            raise CheckError(f"could not parse {lock_file}: {error}") from error
        packages = data.get("packages", {})
        if any(k == target_suffix or k.endswith("/" + target_suffix) for k in packages):
            parent = Path(lock_path).parent.as_posix()
            matching_dirs.append("." if parent == "" else parent)
    return matching_dirs


# REUSE-IgnoreStart
SPDX_TOML_HEADER = (
    "# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>\n"
    "#\n"
    "# SPDX-License-Identifier: EUPL-1.2\n"
    "\n"
    "# Generated by scripts/ci/osv-ignores.py from .trivy/openvex.json; do not edit."
)
# REUSE-IgnoreEnd


def render_osv_toml(entries: list[dict[str, Any]]) -> str:
    """Render osv-scanner.toml contents from sorted IgnoredVulns entries."""
    lines = [SPDX_TOML_HEADER]
    sorted_entries = sorted(entries, key=lambda e: e["id"])
    for entry in sorted_entries:
        lines.append("")
        lines.append("[[IgnoredVulns]]")
        lines.append(f'id = "{escape_toml_string(entry["id"])}"')
        lines.append(f'ignoreUntil = {entry["ignoreUntil"]}')
        reason = f"See .trivy/openvex.json: {first_sentence(entry['impact'])}"
        lines.append(f'reason = "{escape_toml_string(reason)}"')
    lines.append("")
    return "\n".join(lines)


def find_existing_osv_scanner_files(
    root: Path, timeout: int = GIT_TIMEOUT_SECONDS
) -> list[Path]:
    """Find tracked and untracked osv-scanner.toml files that git does not ignore."""
    try:
        return repo_git.worktree_files(root, "osv-scanner.toml", timeout)
    except repo_git.GitError as error:
        raise CheckError(str(error)) from error


def collect_statement_vuln_ids(statement: dict[str, Any]) -> list[str]:
    """Collect vulnerability name and aliases as unique IDs."""
    vuln = statement.get("vulnerability", {})
    name = vuln.get("name")
    aliases = vuln.get("aliases", [])
    ids: list[str] = []
    if name:
        ids.append(name)
    for alias in aliases:
        if alias and alias not in ids:
            ids.append(alias)
    return ids


def resolve_product_dirs(
    root: Path,
    purl: str,
    modules: list[str],
    locks: list[str],
) -> list[str]:
    """Find target directories affected by a product purl."""
    if purl.startswith("pkg:golang/"):
        module_name = purl.removeprefix("pkg:golang/").split("@", 1)[0]
        return target_dirs_for_golang(root, module_name, modules)
    if purl.startswith("pkg:npm/"):
        pkg_name = parse_npm_package_name(purl)
        return target_dirs_for_npm(root, pkg_name, locks)
    if purl.startswith(PYPI_PREFIX):
        return []  # Only pip-audit consumes the Python locks.
    raise CheckError(f"unsupported product purl: {purl}")


def record_dir_entry(
    existing: list[dict[str, Any]],
    vuln_id: str,
    expiry_iso: str,
    impact: str,
) -> None:
    """Record an IgnoredVulns entry if not already present."""
    if not any(e["id"] == vuln_id for e in existing):
        existing.append(
            {"id": vuln_id, "ignoreUntil": expiry_iso, "impact": impact}
        )


def add_statement_entries(
    dir_entries: dict[str, list[dict[str, Any]]],
    root: Path,
    stmt: dict[str, Any],
    modules: list[str],
    locks: list[str],
) -> None:
    """Extract and add entries from one VEX statement into dir_entries."""
    if stmt.get("status") != "not_affected":
        return
    expiry = parse_expiry(stmt.get("status_notes"))
    if expiry is None:
        return
    ids = collect_statement_vuln_ids(stmt)
    impact = stmt.get("impact_statement", "")
    for prod in stmt.get("products", []):
        dirs = resolve_product_dirs(root, prod.get("@id", ""), modules, locks)
        for d in dirs:
            existing = dir_entries.setdefault(d, [])
            for vuln_id in ids:
                record_dir_entry(existing, vuln_id, expiry.isoformat(), impact)


def validate_products(products: Any) -> None:
    """Require product IDs before filtering by ecosystem."""
    if not isinstance(products, list) or not products:
        raise CheckError("malformed OpenVEX products")
    for product in products:
        product_id = product.get("@id") if isinstance(product, dict) else None
        if not isinstance(product_id, str) or not product_id.strip():
            raise CheckError("malformed OpenVEX product")


def read_statements(root: Path) -> list[dict[str, Any]]:
    """Read the OpenVEX document without treating invalid input as an empty list."""
    vex_file = root / VEX_PATH
    if not vex_file.is_file():
        raise CheckError(f"OpenVEX file not found: {vex_file}")
    try:
        vex_data = json.loads(vex_file.read_text(encoding="utf-8"))
    except (OSError, ValueError) as error:
        raise CheckError(f"could not read {vex_file}: {error}") from error
    if not isinstance(vex_data, dict) or not isinstance(vex_data.get("statements"), list):
        raise CheckError(f"malformed OpenVEX statements in {vex_file}")
    for stmt in vex_data["statements"]:
        if not isinstance(stmt, dict) or not isinstance(stmt.get("status"), str):
            raise CheckError("malformed OpenVEX statement")
        vuln = stmt.get("vulnerability")
        if not isinstance(vuln, dict) or not isinstance(vuln.get("name"), str):
            raise CheckError("malformed OpenVEX vulnerability")
        validate_products(stmt.get("products"))
        parse_expiry(stmt.get("status_notes"))
    return vex_data["statements"]


def build_expected_files(root: Path) -> dict[str, str]:
    """Build mapping of relative path to expected osv-scanner.toml content."""
    statements = read_statements(root)
    modules = discover_modules(root)
    locks = find_tracked_package_locks(root)
    dir_entries: dict[str, list[dict[str, Any]]] = {}

    for stmt in statements:
        add_statement_entries(dir_entries, root, stmt, modules, locks)

    expected: dict[str, str] = {}
    for d, entries in dir_entries.items():
        if entries:
            rel = "osv-scanner.toml" if d == "." else f"{d}/osv-scanner.toml"
            expected[rel] = render_osv_toml(entries)
    return expected


def expiry_failure(
    stmt: dict[str, Any], today: datetime.date, *, required: bool
) -> str | None:
    """Keep an exception valid through its expiry day."""
    name = stmt["vulnerability"]["name"]
    expiry = parse_expiry(stmt.get("status_notes"))
    if expiry is None:
        return f"VEX statement {name} has no parseable expiry" if required else None
    if expiry < today:
        return f"VEX statement {name} expired on {expiry} (today {today})"
    return None


def check_vex_expiry(root: Path, today: datetime.date) -> list[str]:
    """Verify that no VEX statement with expiry has expired before today."""
    failures: list[str] = []
    for stmt in read_statements(root):
        if stmt.get("status") != "not_affected":
            continue
        if failure := expiry_failure(stmt, today, required=False):
            failures.append(failure)
    return failures


LockPins = dict[tuple[str, str], set[str]]
Waivers = dict[str, dict[tuple[str, str, str], None]]


def read_lock_pins(root: Path, locks: list[str]) -> LockPins:
    """Map each exact pin to the original lock arguments that contain it."""
    pins: LockPins = {}
    for lock in locks:
        if re.search(r"[\t\r\n]", lock):
            raise CheckError(f"invalid lock path: {lock!r}")
        path = root / lock
        try:
            if Path(lock).is_absolute() or not path.resolve().is_relative_to(root):
                raise CheckError(f"lock must be relative to root: {lock}")
            text = path.read_text(encoding="utf-8")
        except (OSError, UnicodeError) as error:
            raise CheckError(f"could not read lock {lock}: {error}") from error
        for name, version in LOCK_PIN.findall(text):
            pins.setdefault((normalize_name(name), version), set()).add(lock)
    return pins


def product_pin(name: str, purl: str) -> tuple[str, str]:
    """Read the exact pin that a PyPI product names."""
    match = PYPI_PRODUCT.fullmatch(purl.removeprefix(PYPI_PREFIX))
    if not match:
        raise CheckError(f"VEX statement {name} requires an exact version: {purl}")
    return normalize_name(match[1]), match[2]


def pinned_product(name: str, purl: str, pins: LockPins) -> tuple[str, str]:
    """Require each product to match at least one audited lock."""
    package, version = product_pin(name, purl)
    if (package, version) not in pins:
        raise CheckError(f"stale VEX statement {name}: no lock pins {package}=={version}")
    return package, version


def pip_advisory_id(stmt: dict[str, Any], today: datetime.date) -> str:
    """Only dated primary IDs may waive pip-audit findings."""
    name = stmt["vulnerability"]["name"]
    if not re.fullmatch(r"(GHSA|CVE|PYSEC)-[A-Za-z0-9-]+", name):
        raise CheckError(f"invalid advisory ID: {name!r}")
    if failure := expiry_failure(stmt, today, required=True):
        raise CheckError(failure)
    return name


def pip_waivers(
    statements: list[dict[str, Any]],
    locks: list[str],
    pins: LockPins,
    today: datetime.date,
    *,
    scoped: bool = False,
) -> Waivers:
    """Preserve lock, statement and product order while merging duplicate rows."""
    waivers: Waivers = {lock: {} for lock in locks}
    for stmt in statements:
        if stmt["status"] != "not_affected":
            continue
        products = [p["@id"] for p in stmt["products"] if p["@id"].startswith(PYPI_PREFIX)]
        if scoped:
            name = stmt["vulnerability"]["name"]
            products = [purl for purl in products if product_pin(name, purl) in pins]
        if not products:
            continue
        advisory = pip_advisory_id(stmt, today)
        for purl in products:
            pin = pinned_product(advisory, purl, pins)
            for lock in pins[pin]:
                waivers[lock][(*pin, advisory)] = None
    return waivers


def report_token(value: Any) -> bool:
    """Require a single nonempty field for each version and advisory ID."""
    return isinstance(value, str) and re.fullmatch(r"\S+", value) is not None


def report_tokens(values: Any) -> bool:
    """Reject strings and objects where pip-audit emits arrays of strings."""
    return isinstance(values, list) and all(report_token(value) for value in values)


def finding_ids(vuln: Any) -> list[str]:
    """Keep the original ID first when matching a finding through its aliases."""
    if (
        not isinstance(vuln, dict)
        or not report_token(vuln.get("id"))
        or not report_tokens(vuln.get("aliases"))
        or not report_tokens(vuln.get("fix_versions"))
        or not isinstance(vuln.get("description"), str)
    ):
        raise CheckError("invalid pip-audit vulnerability")
    return [vuln["id"], *vuln["aliases"]]


def resolved_pin(dep: Any) -> tuple[str, str]:
    """Refuse skipped or incomplete dependencies even alongside a valid pin."""
    if not isinstance(dep, dict) or "skip_reason" in dep:
        raise CheckError("invalid or skipped pip-audit dependency")
    name = dep.get("name")
    if (
        not isinstance(name, str)
        or not re.fullmatch(PYPI_NAME, name)
        or not report_token(dep.get("version"))
        or not isinstance(dep.get("vulns"), list)
    ):
        raise CheckError("invalid pip-audit dependency")
    return normalize_name(name), dep["version"]


def report_object(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
    """Prevent a repeated JSON field from replacing earlier findings."""
    fields = dict(pairs)
    if len(fields) != len(pairs):
        raise CheckError("duplicate pip-audit report field")
    return fields


def read_pip_report(path: Path, lock: str, pins: LockPins) -> list[tuple[str, str, list[str]]]:
    """Require evidence of the indexed lock without discarding findings on other pins."""
    try:
        data = json.loads(path.read_text(encoding="utf-8"), object_pairs_hook=report_object)
        if not isinstance(data, dict) or data.get("fixes") != []:
            raise CheckError("invalid pip-audit report")
        if not isinstance(data.get("dependencies"), list):
            raise CheckError("invalid pip-audit dependencies")
        matched = False
        findings = []
        for dep in data["dependencies"]:
            pin = resolved_pin(dep)
            if lock in pins.get(pin, ()):
                matched = True
            findings.extend((*pin, finding_ids(vuln)) for vuln in dep["vulns"])
        if not matched:
            raise CheckError("no dependency matches a lock pin")
    except (OSError, ValueError, RecursionError, CheckError) as error:
        raise CheckError(f"{path} for {lock}: {error}") from error
    return findings


def check_pip_status(path: Path, lock: str, found: bool) -> None:
    """Refuse a scanner status that disagrees with its report; pip-audit exits 1 for faults too."""
    try:
        status = path.read_text(encoding="utf-8").strip()
    except (OSError, ValueError) as error:
        raise CheckError(f"{path} for {lock}: {error}") from error
    if status != ("1" if found else "0"):
        raise CheckError(f"{path} for {lock}: exit {status!r} contradicts the report")


def pip_verdict(reports: Path, locks: list[str], pins: LockPins, waivers: Waivers) -> int:
    """Validate all reports before emitting a verdict so tool failures take precedence."""
    lines: list[str] = []
    flagged: dict[str, None] = {}
    for index, lock in enumerate(locks):
        findings = read_pip_report(reports / f"{index}.json", lock, pins)
        check_pip_status(reports / f"{index}.rc", lock, bool(findings))
        for package, version, ids in findings:
            row = f"{lock}\t{package}\t{version}\t{ids[0]}"
            if any((package, version, advisory) in waivers[lock] for advisory in ids):
                lines.append(f"excused\t{row}")
            else:
                lines.append(row)
                flagged[lock] = None
    for line in lines:
        print(line)
    if flagged:
        print(f"pip-audit failed for lock(s): {' '.join(flagged)}", file=sys.stderr)
        return 1
    return 0


def run_pip(root: Path, args: argparse.Namespace) -> int:
    """Use the same validated waiver rows for the preview and the final verdict."""
    if args.command == "pip-verdict" and (not args.lock or args.reports is None):
        raise CheckError("pip-verdict requires --lock and --reports")
    statements = read_statements(root)
    pins = read_lock_pins(root, args.lock)
    waivers = pip_waivers(statements, args.lock, pins, args.today, scoped=args.scoped)
    if args.command == "pip-verdict":
        return pip_verdict(args.reports, args.lock, pins, waivers)
    for lock, rows in waivers.items():
        for row in rows:
            print(lock, *row, sep="\t")
    return 0


def check_drift(root: Path, today: datetime.date | None = None) -> list[str]:
    """Check for drift against expected osv-scanner.toml and expired VEX."""
    ref_today = datetime.date.today() if today is None else today
    failures: list[str] = check_vex_expiry(root, ref_today)
    expected = build_expected_files(root)
    existing_files = {
        p.relative_to(root).as_posix(): p
        for p in find_existing_osv_scanner_files(root)
    }

    for rel_path in sorted(expected):
        if rel_path not in existing_files:
            failures.append(f"missing osv-scanner.toml: {rel_path}")
        else:
            try:
                actual = existing_files[rel_path].read_text(encoding="utf-8")
            except OSError as error:
                failures.append(f"unreadable osv-scanner.toml: {rel_path}: {error}")
                continue
            if actual != expected[rel_path]:
                failures.append(f"osv-scanner.toml content differs: {rel_path}")

    failures.extend(
        f"unexpected osv-scanner.toml: {rel_path}"
        for rel_path in sorted(existing_files)
        if rel_path not in expected
    )

    return failures


def write_osv_ignores(root: Path) -> tuple[int, int]:
    """Write expected osv-scanner.toml files and delete obsolete ones."""
    expected = build_expected_files(root)
    existing_files = {
        p.relative_to(root).as_posix(): p
        for p in find_existing_osv_scanner_files(root)
    }
    deleted = 0
    written = 0
    for rel_path, path in existing_files.items():
        if rel_path not in expected:
            path.unlink()
            deleted += 1
    for rel_path, content in expected.items():
        target = root / rel_path
        target.parent.mkdir(parents=True, exist_ok=True)
        if not target.is_file() or target.read_text(encoding="utf-8") != content:
            target.write_text(content, encoding="utf-8")
        written += 1
    return written, deleted


def setup_fixture_manifests(repo: Path) -> None:
    """Create fixture go.mod files, package-lock.json, and go-modules.sh."""
    (repo / "a").mkdir()
    (repo / "a" / "go.mod").write_text(
        "module a\n\ngo 1.22\n\nrequire example.com/x v1.0.0\n", encoding="utf-8"
    )
    (repo / "b").mkdir()
    (repo / "b" / "go.mod").write_text("module b\n\ngo 1.22\n", encoding="utf-8")

    (repo / "npm_pkg").mkdir()
    lock_data = {
        "name": "fixture-pkg",
        "version": "1.0.0",
        "lockfileVersion": 3,
        "packages": {
            "": {"name": "fixture-pkg", "version": "1.0.0"},
            "node_modules/braces": {"version": "3.0.3"},
        },
    }
    (repo / "npm_pkg" / "package-lock.json").write_text(
        json.dumps(lock_data, indent=2), encoding="utf-8"
    )

    (repo / "scripts" / "ci").mkdir(parents=True)
    script = repo / "scripts" / "ci" / "go-modules.sh"
    script.write_text(
        '#!/usr/bin/env bash\nset -euo pipefail\nif [ "${1:-}" = "list" ]; then\n  printf "a\\nb\\n"\nfi\n',
        encoding="utf-8",
    )
    script.chmod(0o755)


def setup_fixture_vex(repo: Path) -> None:
    """Create fixture .trivy/openvex.json document."""
    (repo / ".trivy").mkdir()
    vex_data = {
        "@context": "https://openvex.dev/ns/v0.2.0",
        "@id": "https://example.com/vex/fixture",
        "author": "https://example.com",
        "timestamp": "2026-10-15T00:00:00Z",
        "version": 1,
        "statements": [
            {
                "vulnerability": {
                    "name": "CVE-FIXTURE-1",
                    "aliases": ["GHSA-fixture-1"],
                },
                "products": [{"@id": "pkg:golang/example.com/x@v1.0.0"}],
                "status": "not_affected",
                "justification": "vulnerable_code_not_present",
                "impact_statement": "Fixture statement for Go module x. Additional context.",
                "status_notes": "expires: 2026-12-31",
            },
            {
                "vulnerability": {"name": "CVE-FIXTURE-2"},
                "products": [{"@id": "pkg:npm/braces@3.0.3"}],
                "status": "not_affected",
                "justification": "vulnerable_code_not_present",
                "impact_statement": "Fixture statement for npm braces. Extra context.",
                "status_notes": "expires: 2026-12-31",
            },
        ],
    }
    (repo / ".trivy" / "openvex.json").write_text(
        json.dumps(vex_data, indent=2), encoding="utf-8"
    )


def setup_selftest_fixture(temp_dir: Path) -> Path:
    """Build a minimal repository fixture with modules and package lock."""
    repo = temp_dir / "repo"
    repo.mkdir()
    run_cmd(["git", "init"], repo)
    run_cmd(["git", "config", "user.name", "test"], repo)
    run_cmd(["git", "config", "user.email", "test@example.com"], repo)
    setup_fixture_manifests(repo)
    setup_fixture_vex(repo)
    (repo / ".gitignore").write_text("/ignored/\n", encoding="utf-8")
    ignored = repo / "ignored" / "sub" / "osv-scanner.toml"
    ignored.parent.mkdir(parents=True)
    ignored.write_text(IGNORED_FIXTURE_TEXT, encoding="utf-8")
    run_cmd(["git", "add", "."], repo)
    return repo


def run_selftest_plants_1_to_3(
    repo: Path, test_today: datetime.date
) -> tuple[list[str], int]:
    """Execute plant cases 1 to 3 and return failures with refused count."""
    failures: list[str] = []
    refused = 0

    target_a = repo / "a" / "osv-scanner.toml"
    orig_a = target_a.read_text(encoding="utf-8")
    plant1 = (
        orig_a
        + '\n[[IgnoredVulns]]\nid = "CVE-EXTRA"\nignoreUntil = 2026-12-31\nreason = "plant"\n'
    )
    target_a.write_text(plant1, encoding="utf-8")
    if not check_drift(repo, today=test_today):
        failures.append("plant 1 (extra IgnoredVulns) was accepted")
    else:
        refused += 1
    target_a.write_text(orig_a, encoding="utf-8")

    plant2 = "\n".join(
        line for line in orig_a.splitlines() if "GHSA-fixture-1" not in line
    )
    target_a.write_text(plant2, encoding="utf-8")
    if not check_drift(repo, today=test_today):
        failures.append("plant 2 (missing entry) was accepted")
    else:
        refused += 1
    target_a.write_text(orig_a, encoding="utf-8")

    target_b = repo / "b" / "osv-scanner.toml"
    target_b.write_text(orig_a, encoding="utf-8")
    if not check_drift(repo, today=test_today):
        failures.append("plant 3 (extra file in dir b) was accepted")
    else:
        refused += 1
    target_b.unlink()

    return failures, refused


def run_selftest_plants_4_to_6(
    repo: Path, test_today: datetime.date
) -> tuple[list[str], int]:
    """Execute plant cases 4 to 6 and return failures with refused count."""
    failures: list[str] = []
    refused = 0

    target_a = repo / "a" / "osv-scanner.toml"
    orig_a = target_a.read_text(encoding="utf-8")
    target_a.unlink()
    if not check_drift(repo, today=test_today):
        failures.append("plant 4 (deleted file) was accepted")
    else:
        refused += 1
    target_a.write_text(orig_a, encoding="utf-8")

    future_today = datetime.date(2027, 1, 1)
    if not check_drift(repo, today=future_today):
        failures.append("plant 5 (expired VEX entry) was accepted")
    else:
        refused += 1

    vex_file = repo / ".trivy" / "openvex.json"
    orig_vex = vex_file.read_text(encoding="utf-8")
    vex_data = json.loads(orig_vex)
    vex_data["statements"] = [vex_data["statements"][0]]
    vex_file.write_text(json.dumps(vex_data, indent=2), encoding="utf-8")
    if not check_drift(repo, today=test_today):
        failures.append("plant 6 (VEX statement removed) was accepted")
    else:
        refused += 1
    vex_file.write_text(orig_vex, encoding="utf-8")

    return failures, refused


def run_selftest_plant_stray(
    repo: Path, test_today: datetime.date
) -> tuple[list[str], int]:
    """Execute plant 8: an untracked, not-ignored stray file is still reported."""
    stray = repo / "stray" / "osv-scanner.toml"
    stray.parent.mkdir()
    stray.write_text("# stray\n", encoding="utf-8")
    refused = check_drift(repo, today=test_today)
    stray.unlink()
    stray.parent.rmdir()
    if not refused:
        return ["plant 8 (untracked stray osv-scanner.toml) was accepted"], 0
    return [], 1


def run_selftest_plant_symlinks(
    repo: Path, test_today: datetime.date
) -> tuple[list[str], int]:
    """Execute plants 9 and 10: dangling osv-scanner.toml symlinks are reported."""
    stray = repo / "dangling" / "osv-scanner.toml"
    target_a = repo / "a" / "osv-scanner.toml"
    orig_a = target_a.read_text(encoding="utf-8")
    stray.parent.mkdir()
    try:
        stray.symlink_to(repo / "missing-target.toml")
    except OSError as error:
        stray.parent.rmdir()
        print(f"SKIP: plants 9-10 need symlink support: {error}", file=sys.stderr)
        return [], 0
    failures: list[str] = []
    refused = 0
    if check_drift(repo, today=test_today):
        refused += 1
    else:
        failures.append("plant 9 (dangling stray symlink) was accepted")
    stray.unlink()
    stray.parent.rmdir()
    target_a.unlink()
    target_a.symlink_to(repo / "missing-target.toml")
    if check_drift(repo, today=test_today):
        refused += 1
    else:
        failures.append("plant 10 (expected file is a dangling symlink) was accepted")
    target_a.unlink()
    target_a.write_text(orig_a, encoding="utf-8")
    return failures, refused


def check_cli_case(
    repo: Path, args: list[str], expected: str = "", error: str = "", *, flagged: str = ""
) -> list[str]:
    """Check the CLI status, exact output and refusal reason together."""
    cmd = [sys.executable, "-B", str(Path(__file__).resolve()), "--root", str(repo), *args]
    proc = subprocess.run(  # noqa: S603 - fixed CLI and fixture paths.
        cmd, capture_output=True, text=True, timeout=DEFAULT_TIMEOUT_SECONDS, check=False
    )
    status = 3 if error else int(bool(flagged))
    summary = f"pip-audit failed for lock(s): {flagged}\n" if flagged else ""
    stderr_ok = error in proc.stderr if error else proc.stderr == summary
    if proc.stdout != expected or proc.returncode != status or not stderr_ok:
        return [
            (
                f"{args!r} expected rc={status} {expected!r}, error {error or summary!r}, got "
                f"rc={proc.returncode} stdout={proc.stdout!r} stderr={proc.stderr!r}"
            )
        ]
    return []


def check_pip_case(
    repo: Path, expected: str = "", error: str = "", lock: str = "first.lock"
) -> list[str]:
    """Audit both fixture locks on the last valid day of the waiver."""
    args = ["pip-ignores", "--today", "2099-12-31", "--lock", lock, "--lock", "second.lock"]
    return check_cli_case(repo, args, expected, error)


def check_scoped_cases(repo: Path, data: dict[str, Any]) -> list[str]:
    """A waiver for another lock must not matter, while one for this lock stays strict."""
    args = ["pip-ignores", "--today", "2099-12-31", "--lock", "first.lock"]
    rows = "first.lock\tfoo-bar\t1.20\tCVE-first\nfirst.lock\ta\t1\tPYSEC-second\n"
    failures = check_cli_case(repo, args, error="no lock pins foo-bar==1.2.3")
    failures.extend(check_cli_case(repo, [*args, "--scoped"], rows))
    for name, expected, error in (
        ("GHSA-fixture", rows, ""),
        ("CVE-first", "", "CVE-first expired on 2000-01-01"),
    ):
        statements = [
            stmt | {"status_notes": "expires: 2000-01-01"}
            if stmt["vulnerability"]["name"] == name
            else stmt
            for stmt in data["statements"]
        ]
        (repo / VEX_PATH).write_text(json.dumps({"statements": statements}), encoding="utf-8")
        failures.extend(check_cli_case(repo, [*args, "--scoped"], expected, error))
    return failures


def pip_refusal_cases(stmt: dict[str, Any]) -> list[tuple[str, str]]:
    """Plant a bad statement after a good one to detect partial output."""
    plants = [
        ({"status_notes": None}, "no parseable expiry"),
        ({"status_notes": "expires: 2099-02-30"}, "no parseable expiry"),
        ({"status_notes": "expires: 2099-12-31 junk"}, "no parseable expiry"),
        ({"status_notes": "expires:2099-12-31"}, "no parseable expiry"),
        ({"status_notes": "expires: 2000-01-01"}, "GHSA-fixture expired on 2000-01-01"),
        ({"products": [{"@id": "pkg:pypi/foo-bar"}]}, "exact version"),
        ({"products": [{"@id": "pkg:pypi/foo-bar@1.*"}]}, "exact version"),
        ({"products": [{"@id": "pkg:pypi/foo-bar@1.2"}]}, "no lock pins foo-bar==1.2"),
        ({"products": [*stmt["products"], {"@id": "pkg:pypi/c@4"}]}, "no lock pins c==4"),
        ({"products": [*stmt["products"], {"@id": "pkg:pypi/e@6"}]}, "no lock pins e==6"),
        ({"vulnerability": {"name": "GHSA-fake --flag"}}, "invalid advisory ID"),
        ({"products": [{"@id": ""}]}, "malformed OpenVEX product"),
        ({"products": [{}]}, "malformed OpenVEX"),
        ({"products": []}, "malformed OpenVEX"),
        ({"vulnerability": None}, "malformed OpenVEX"),
    ]
    cases = [
        (json.dumps({"statements": [stmt, stmt | change]}), reason)
        for change, reason in plants
    ]
    return [
        *cases,
        ("{", "could not read"),
        ("{}", "malformed OpenVEX"),
        ('{"statements":[null]}', "malformed OpenVEX"),
    ]


def check_lock_path_cases(repo: Path) -> list[str]:
    """Refuse lock paths with control characters, a missing lock and one outside the root."""
    refusals = (
        ("bad\tlock", "invalid lock path"),
        ("bad\nlock", "invalid lock path"),
        ("missing.lock", "could not read lock"),
        ("../outside.lock", "relative to root"),
    )
    return [
        failure
        for lock, reason in refusals
        for failure in check_pip_case(repo, error=reason, lock=lock)
    ]


def selftest_pip_ignores(repo: Path, test_today: datetime.date) -> tuple[list[str], int, int]:
    """Exercise exact pins, expiry boundaries, empty output and OSV independence."""
    vex = repo / VEX_PATH
    original = vex.read_text(encoding="utf-8")
    (repo / "first.lock").write_text("foo-bar==1.20\na==1\n", encoding="utf-8")
    (repo / "second.lock").write_text(
        "Foo_..Bar==1.2.3; marker\nb==2\\\nc==3 # pin\nd==4\ne==5 ; sys_platform == 'win32' \\\n",
        encoding="utf-8",
    )
    stmt = {
        "status": "not_affected",
        "products": [{"@id": "pkg:pypi/foo-bar@1.2.3"}],
        "vulnerability": {"name": "GHSA-fixture", "aliases": ["CVE-alias"]},
        "status_notes": "expires: 2099-12-31",
    }
    data = json.loads(original)
    data["statements"].append(stmt | {"status": "affected"})
    vex.write_text(json.dumps(data), encoding="utf-8")
    failures = check_pip_case(repo)
    data["statements"].append(stmt)
    first_product = [{"@id": "pkg:pypi/foo-bar@1.20"}]
    data["statements"].append(
        stmt | {"products": first_product, "vulnerability": {"name": "CVE-first"}}
    )
    other_products = [
        {"@id": f"pkg:pypi/{pin}"} for pin in ("a@1", "b@2", "c@3", "d@4", "e@5")
    ]
    data["statements"].append(
        stmt | {"products": other_products, "vulnerability": {"name": "PYSEC-second"}}
    )
    vex.write_text(json.dumps(data), encoding="utf-8")
    expected = (
        "./first.lock\tfoo-bar\t1.20\tCVE-first\n./first.lock\ta\t1\tPYSEC-second\n"
        "second.lock\tfoo-bar\t1.2.3\tGHSA-fixture\nsecond.lock\tb\t2\tPYSEC-second\n"
        "second.lock\tc\t3\tPYSEC-second\nsecond.lock\td\t4\tPYSEC-second\n"
        "second.lock\te\t5\tPYSEC-second\n"
    )
    failures.extend(check_pip_case(repo, expected, lock="./first.lock"))
    failures.extend(check_scoped_cases(repo, data))
    vex.write_text(json.dumps(data), encoding="utf-8")
    failures.extend(check_drift(repo, today=test_today))
    data["statements"][-1]["status_notes"] = "expires: 2099-12-31 junk"
    vex.write_text(json.dumps(data), encoding="utf-8")
    check_args = ["check", "--today", test_today.isoformat()]
    failures.extend(check_cli_case(repo, check_args, error="no parseable expiry"))
    vex.write_text(original, encoding="utf-8")
    for invalid in ("bad", "20261018"):
        failures.extend(check_cli_case(repo, ["check", "--today", invalid], error="invalid --today"))
    failures.extend(check_cli_case(repo, ["pip-ignores", "--lock"], error="--lock"))
    failures.extend(check_lock_path_cases(repo))
    cases = pip_refusal_cases(stmt)
    for document, reason in cases:
        vex.write_text(document, encoding="utf-8")
        failures.extend(check_pip_case(repo, error=reason))
    vex.unlink()
    failures.extend(check_pip_case(repo, error="OpenVEX file not found"))
    vex.write_text(original, encoding="utf-8")
    return failures, len(cases) + 11, 5


def pip_report_plants(dep: dict[str, Any], vuln: dict[str, Any]) -> list[str]:
    """Keep a valid pin alongside damaged entries to catch partial acceptance."""
    changes = [
        {"id": ""},
        {"aliases": "GHSA-shared"},
        {"aliases": [1]},
        {"fix_versions": None},
        {"description": False},
    ]
    invalid = [
        None,
        {"name": "skipped", "skip_reason": "unavailable"},
        dep | {"skip_reason": ""},
        dep | {"name": ""},
        dep | {"version": 1},
        dep | {"vulns": {}},
        dep | {"vulns": [None]},
        *(dep | {"vulns": [vuln | change]} for change in changes),
    ]
    return [
        "{",
        "[]",
        "{}",
        '{"dependencies":{},"fixes":[]}',
        '{"dependencies":[{"name":"pillow","version":"13.0.0","vulns":[{}],"vulns":[]}],"fixes":[]}',
        json.dumps({"dependencies": [dep], "fixes": {}}),
        json.dumps({"dependencies": [], "fixes": []}),
        json.dumps({"dependencies": [dep | {"version": "13.0.1"}], "fixes": []}),
        *(json.dumps({"dependencies": [dep, bad], "fixes": []}) for bad in invalid),
    ]


def write_pip_report(path: Path, *deps: dict[str, Any]) -> None:
    """Write one complete no-fix report and its scanner status for a fixture lock."""
    path.write_text(json.dumps({"dependencies": deps, "fixes": []}), encoding="utf-8")
    found = any(dep["vulns"] for dep in deps)
    path.with_suffix(".rc").write_text(f"{int(found)}\n", encoding="utf-8")


def selftest_pip_status(repo: Path, args: list[str], *reports: dict[str, Any]) -> tuple[list[str], int]:
    """Plant statuses that contradict a waived finding and a clean report."""
    failures: list[str] = []
    first, status = repo / "0.json", repo / "0.rc"
    plants = ("0", "2", "", "1 1", None), ("1", "2", "", None)
    for report, values in zip(reports, plants, strict=True):
        write_pip_report(first, report)
        for value in values:
            status.unlink(missing_ok=True)
            if value is not None:
                status.write_text(value, encoding="utf-8")
            failures.extend(check_cli_case(repo, args, error="0.rc"))
    return failures, sum(len(values) for values in plants)


def selftest_pip_verdict(repo: Path) -> tuple[list[str], int, int]:
    """Exercise exact waiver scope, aliases, report order and error precedence."""
    stmt = {
        "status": "not_affected",
        "products": [{"@id": "pkg:pypi/Pillow@13.0.0"}],
        "vulnerability": {"name": "GHSA-shared"},
        "status_notes": "expires: 2099-12-31",
    }
    (repo / VEX_PATH).write_text(json.dumps({"statements": [stmt]}), encoding="utf-8")
    (repo / "a.lock").write_text("Pillow==13.0.0\nnumpy==1.25.0\n", encoding="utf-8")
    (repo / "b.lock").write_text("other==2\n", encoding="utf-8")
    args = ["pip-verdict", "--lock", "a.lock", "--reports", str(repo)]
    both = [*args, "--lock", "b.lock"]
    first, second = repo / "0.json", repo / "1.json"
    vuln = {"id": "GHSA-shared", "aliases": [], "fix_versions": [], "description": ""}
    pillow = {"name": "PILLOW", "version": "13.0.0", "vulns": [vuln]}
    numpy = {"name": "numpy", "version": "1.25.0", "vulns": [vuln]}
    excused = "excused\ta.lock\tpillow\t13.0.0\tGHSA-shared\n"
    failed = "a.lock\tnumpy\t1.25.0\tGHSA-shared\n"
    failures = check_cli_case(repo, args, error="0.json")
    plants = pip_report_plants(pillow, vuln)
    for plant in plants:
        first.write_text(plant, encoding="utf-8")
        failures.extend(check_cli_case(repo, args, error="0.json"))
    write_pip_report(first, pillow, numpy)
    failures.extend(check_cli_case(repo, args, excused + failed, flagged="a.lock"))
    failures.extend(check_cli_case(repo, both, error="1.json"))
    other = {"name": "other", "version": "2", "vulns": []}
    write_pip_report(second, other, pillow)
    output = excused + failed + "b.lock\tpillow\t13.0.0\tGHSA-shared\n"
    failures.extend(check_cli_case(repo, both, output, flagged="a.lock b.lock"))
    alias = vuln | {"id": "PYSEC-alias", "aliases": ["CVE-other", "GHSA-shared"]}
    pillow["vulns"] = [alias]
    numpy["vulns"] = []
    write_pip_report(first, pillow, numpy)
    failures.extend(check_cli_case(repo, args, excused.replace("GHSA-shared", "PYSEC-alias")))
    pillow["version"] = "13.0.1"
    write_pip_report(first, pillow, numpy)
    failures.extend(check_cli_case(repo, args, "a.lock\tpillow\t13.0.1\tPYSEC-alias\n", flagged="a.lock"))
    failures.extend(check_cli_case(repo, [*args, "--today", "2100-01-01"], error="expired"))
    failures.extend(check_cli_case(repo, args[:3], error="--reports"))
    failures.extend(check_cli_case(repo, ["pip-verdict", "--reports", "."], error="--lock"))
    waived = {"name": "pillow", "version": "13.0.0", "vulns": [vuln]}
    status_failures, refused = selftest_pip_status(repo, args, waived, numpy)
    failures.extend(status_failures)
    write_pip_report(first, numpy)
    failures.extend(check_cli_case(repo, args))
    return failures, len(plants) + refused + 8, 2


def selftest(root: Path | None = None) -> tuple[list[str], int, int]:
    """Execute selftest on a fixture repo with proven negative and positive cases."""
    with (
        tempfile.TemporaryDirectory(prefix="golusoris-osv-selftest-") as tmp,
        repo_git.scratch_environ(),
    ):
        repo = setup_selftest_fixture(Path(tmp))
        test_today = datetime.date(2026, 10, 18)

        write_osv_ignores(repo)
        fails = check_drift(repo, today=test_today)
        accepted = 0
        failures: list[str] = []
        if fails:
            failures.append(f"positive write-then-check failed: {fails}")
        else:
            accepted += 1
        ignored = repo / "ignored" / "sub" / "osv-scanner.toml"
        if ignored.is_file() and ignored.read_text(encoding="utf-8") == IGNORED_FIXTURE_TEXT:
            accepted += 1
        else:
            failures.append("write_osv_ignores changed a git-ignored osv-scanner.toml")

        fails_1_3, refused_1_3 = run_selftest_plants_1_to_3(repo, test_today)
        failures.extend(fails_1_3)

        fails_4_6, refused_4_6 = run_selftest_plants_4_to_6(repo, test_today)
        failures.extend(fails_4_6)

        fails_8, refused_8 = run_selftest_plant_stray(repo, test_today)
        failures.extend(fails_8)

        fails_9_10, refused_9_10 = run_selftest_plant_symlinks(repo, test_today)
        failures.extend(fails_9_10)

        pip_failures, pip_refused, pip_accepted = selftest_pip_ignores(repo, test_today)
        failures.extend(pip_failures)
        accepted += pip_accepted
        total_refused = refused_1_3 + refused_4_6 + refused_8 + refused_9_10 + pip_refused
        mod_file = repo / "a" / "go.mod"
        mod_file.write_text("module a\nrequire (\n", encoding="utf-8")
        try:
            check_drift(repo, today=test_today)
        except CheckError:
            total_refused += 1
        else:
            failures.append("plant 7 (malformed go.mod) was accepted")
        verdict_failures, refused, passed = selftest_pip_verdict(repo)
        return failures + verdict_failures, total_refused + refused, accepted + passed


def report(failures: list[str]) -> bool:
    """Print each failure to stderr and return True if any were printed."""
    for failure in failures:
        print(f"FAIL: {failure}", file=sys.stderr)
    return bool(failures)


def run_selftest(root: Path) -> int:
    """Run the selftest suite."""
    failures, refused, accepted = selftest(root)
    if report(failures):
        return 1
    print(f"PASS: osv-ignores selftest ({refused} plants refused, {accepted} accepted)")
    return 0


def run_check(root: Path, today: datetime.date | None = None) -> int:
    """Check repository osv-scanner.toml files against openvex.json."""
    failures = check_drift(root, today)
    if report(failures):
        return 1
    expected = build_expected_files(root)
    print(f"PASS: osv-ignores check ({len(expected)} files verified)")
    return 0


def run_write(root: Path) -> int:
    """Write generated osv-scanner.toml files to the repository."""
    written, deleted = write_osv_ignores(root)
    print(f"PASS: osv-ignores write ({written} files written, {deleted} deleted)")
    return 0


class ArgumentParser(argparse.ArgumentParser):
    """Use the repository tool-error status for malformed arguments."""

    def error(self, message: str) -> Never:
        """Report usage before routing the error through the CLI handler."""
        self.print_usage(sys.stderr)
        raise CheckError(message)


def parse_today(value: str) -> datetime.date:
    """Restrict the override to calendar dates in the advertised format."""
    try:
        today = datetime.date.fromisoformat(value)
    except ValueError as error:
        raise CheckError(f"invalid --today format: {value!r}") from error
    if today.isoformat() != value:
        raise CheckError(f"invalid --today format: {value!r}")
    return today


def parse_args() -> argparse.Namespace:
    """Preserve each lock argument verbatim for the audit consumer."""
    parser = ArgumentParser(description=(__doc__ or "").splitlines()[0])
    parser.add_argument(
        "command", choices=("write", "check", "pip-ignores", "pip-verdict", "selftest")
    )
    parser.add_argument("--reports", type=Path, help="Directory of numbered pip-audit reports")
    parser.add_argument(
        "--lock", action="append", default=[], help="Lock relative to root (repeatable)"
    )
    parser.add_argument(
        "--scoped", action="store_true", help="Skip waivers for pins that no --lock contains"
    )
    parser.add_argument(
        "--root", type=Path, default=Path(__file__).resolve().parents[2]
    )
    parser.add_argument(
        "--today", type=parse_today, default=datetime.date.today(), help="Override today (YYYY-MM-DD)"
    )
    return parser.parse_args()


def main() -> int:
    """Entry point for osv-ignores CLI."""
    try:
        args = parse_args()
        root = args.root.resolve()
        if args.command == "selftest":
            return run_selftest(root)
        if args.command == "check":
            return run_check(root, args.today)
        if args.command in ("pip-ignores", "pip-verdict"):
            return run_pip(root, args)
        return run_write(root)
    except (CheckError, repo_git.GitError, OSError, ValueError, subprocess.TimeoutExpired) as error:
        print(f"ERROR: {error}", file=sys.stderr)
        return 3


if __name__ == "__main__":
    sys.exit(main())
