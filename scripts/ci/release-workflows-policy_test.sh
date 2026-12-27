#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root
suite_root="$(mktemp -d "${TMPDIR:-/tmp}/golusoris-release-policy.XXXXXX")"
readonly suite_root
trap 'find "$suite_root" -depth -delete' EXIT

expect_failure() {
	local pattern="$1"
	shift
	local output status=0
	output="$("$@" 2>&1)" || status=$?
	if ((status == 0)) || [[ "$output" != *"$pattern"* ]]; then
		printf 'expected failure containing %q: %s\n' "$pattern" "$output" >&2
		return 1
	fi
}

check_tag_release() {
	local path="$1"
	grep -Fq '      - name: Validate canonical release tag' "$path" || {
		printf 'release workflow lacks the canonical-tag failure gate: %s\n' "$path" >&2
		return 1
	}
	if grep -Eq '^  workflow_dispatch:' "$path"; then
		printf 'release publisher exposes ref-ambiguous workflow_dispatch: %s\n' "$path" >&2
		return 1
	fi
	# shellcheck disable=SC2016 # Match the literal GitHub expression in YAML.
	grep -Fq 'ref: ${{ github.sha }}' "$path" || {
		printf 'release checkout is not bound to the event SHA: %s\n' "$path" >&2
		return 1
	}
}

check_release_go() {
	local path="$1"
	check_tag_release "$path" || return 1
	# shellcheck disable=SC2016 # Match literal runtime variables and expressions.
	for contract in \
		'dist/artifacts.json' \
		'group: release-go-${{ github.repository }}-${{ github.ref }}' \
		'release-receipt-parser:start' \
		'release-receipt-parser:end' \
		'release-oci-tag:start' \
		'release-oci-tag:end' \
		'release-tag-binding:start' \
		'release-tag-binding:end' \
		'goreleaser release --config="$GORELEASER_CONFIG" --clean --draft' \
		'      - name: Publish verified release' \
		'"$REMOTE_DIGEST" != "$DIGEST"' \
		'"$remote_sha" != "$SOURCE_SHA"'; do
		grep -Fq -- "$contract" "$path" || {
			printf 'release-go lacks receipt binding %s\n' "$contract" >&2
			return 1
		}
	done
	if grep -Fq 'gh release upload' "$path"; then
		printf 'release-go mutates a release after GoReleaser publication\n' >&2
		return 1
	fi
}

extract_receipt_parser() {
	local workflow="$1"
	awk '/release-receipt-parser:start/{capture=1} capture {print} /release-receipt-parser:end/{capture=0}' \
		"$workflow" | sed 's/^          //'
}

extract_rebuild_resolver() {
	local workflow="$1"
	awk '/rebuild-tag-resolver:start/{capture=1} capture {print} /rebuild-tag-resolver:end/{capture=0}' \
		"$workflow" | sed 's/^          //'
}

extract_tag_binding() {
	local workflow="$1"
	awk '/release-tag-binding:start/{capture=1} capture {print} /release-tag-binding:end/{capture=0}' \
		"$workflow" | sed 's/^          //'
}

extract_oci_tag_validator() {
	local workflow="$1"
	awk '/release-oci-tag:start/{capture=1} capture {print} /release-oci-tag:end/{capture=0}' \
		"$workflow" | sed 's/^          //'
}

run_rebuild_resolver() (
	cd "$1"
	EVENT_SHA="$2" GITHUB_OUTPUT="$3" bash -euo pipefail "$4"
)

run_tag_binding() (
	cd "$1"
	RELEASE_TAG="$2" SOURCE_SHA="$3" bash -euo pipefail "$4"
)

run_oci_tag_validator() {
	RELEASE_REF_NAME="$1" bash -euo pipefail "$2"
}

# Rebuild workflow must drop dead inputs, share the release Buildx pin, digest-pin QEMU, and keep immutable tag contracts.
check_rebuild() {
	local path="$1"
	local qemu_image
	for dead_input in 'go-version-file:' 'goreleaser-config:' 'COSIGN_PASSWORD' 'actions/setup-go@'; do
		if grep -Fq "$dead_input" "$path"; then
			printf 'rebuild exposes dead contract %s\n' "$dead_input" >&2
			return 1
		fi
	done
	# Renovate bumps every Buildx pin together; rebuild must name the release workflow's.
	local buildx release_buildx
	buildx="$(grep -oE 'version: v\$\{\{ env\.BUILDX_VERSION \}\}' "$path" | sed -n '1p')"
	release_buildx="$(grep -oE 'version: v\$\{\{ env\.BUILDX_VERSION \}\}' "$repo_root/.github/workflows/release-go.yml" | sed -n '1p')"
	[[ -n "$buildx" && "$buildx" == "$release_buildx" ]] || {
		printf 'rebuild does not select the pinned Buildx binary\n' >&2
		return 1
	}
	qemu_image="$(sed -n 's/^[[:space:]]*image: \(docker\.io\/tonistiigi\/binfmt:.*\)$/\1/p' "$path")"
	[[ "$qemu_image" =~ ^docker\.io/tonistiigi/binfmt:qemu-v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)@sha256:[0-9a-f]{64}$ ]] || {
		printf 'rebuild does not pin the QEMU installer image by tag and digest\n' >&2
		return 1
	}
	# shellcheck disable=SC2016 # Match literal runtime variables and expressions.
	for contract in \
		'group: rebuild-on-base-${{ github.repository }}-${{ github.ref }}' \
		'rebuild-tag-resolver:start' \
		'rebuild-tag-resolver:end' \
		'"$checkout_sha" != "$EVENT_SHA"' \
		"--match 'v[0-9]*.[0-9]*.[0-9]*'" \
		"printf 'sha=sha-%s\\n'" \
		'org.opencontainers.image.created=${{ steps.tag.outputs.created }}'; do
		grep -Fq -- "$contract" "$path" || {
			printf 'rebuild lacks immutable tag contract %s\n' "$contract" >&2
			return 1
		}
	done
}

check_root_release() {
	local path="$1"
	check_tag_release "$path" || return 1
	# shellcheck disable=SC2016 # Match literal runtime variables in workflow YAML.
	for contract in \
		'      - name: Publish verified immutable release' \
		'      - name: Compose the breaking-change notes header' \
		'scripts/ci/release-notes-breaking.sh notes "$RELEASE_TAG" "$previous"' \
		'header+=(--release-header="$RUNNER_TEMP/release-header.md")' \
		'scripts/ci/release-notes-breaking.sh api "${previous:-none}"' \
		'--unavailable "the apidiff job ended with ${APIDIFF_RESULT}"' \
		'release-tag-binding:start' \
		'release-tag-binding:end' \
		'"$remote_sha" != "$SOURCE_SHA"' \
		"'\\tfalse\\ttrue'" \
		'python3 -B scripts/ci/release_smoke.py --version "$RELEASE_TAG" --target linux/amd64'; do
		grep -Fq -- "$contract" "$path" || {
			printf 'root release lacks publication contract %s\n' "$contract" >&2
			return 1
		}
	done
	# The binaries must be smoke-run before the draft is published.
	awk '/release_smoke.py/ && !smoke { smoke = NR } /- name: Publish verified immutable release/ { publish = NR }
		END { exit !(smoke && publish && smoke < publish) }' "$path" || {
		printf 'root release publishes before its smoke run\n' >&2
		return 1
	}
}

# check_release_caller verifies root release caller contracts and forbids caller provenance or goreleaser runs.
check_release_caller() {
	local path="$1"
	# shellcheck disable=SC2016 # Match literal runtime variables in workflow YAML.
	for contract in \
		'    needs: [require-green-ci, apidiff, depth-evidence]' \
		"if: \${{ !cancelled() && startsWith(github.ref_name, 'v') && needs.require-green-ci.result == 'success' && needs.depth-evidence.result == 'success' }}" \
		'bash scripts/ci/release-depth-evidence.sh check "${GITHUB_REF_NAME}"' \
		'uses: ./.github/workflows/release-build.yml'; do
		grep -Fq -- "$contract" "$path" || {
			printf 'release caller lacks contract %s\n' "$contract" >&2
			return 1
		}
	done
	if grep -Fq 'attest-build-provenance' "$path"; then
		printf 'release caller must not attest provenance: %s\n' "$path" >&2
		return 1
	fi
	if grep -Fq 'goreleaser release' "$path"; then
		printf 'release caller must not run goreleaser: %s\n' "$path" >&2
		return 1
	fi
}

core_release_caller_check="$suite_root/core-release-caller-check.py"
readonly core_release_caller_check
cat >"$core_release_caller_check" <<'PY'
import re
import sys

MAX_LINES = 20000
KEY_RE = re.compile(r"[A-Za-z0-9_-]+")
EXPECTED_SECTIONS = ("", "name: release", "on:", "permissions:", "concurrency:", "jobs:")
EXPECTED_CORE_PROPS = {
    "name": "Publish core release",
    "if": "${{ startsWith(github.ref_name, 'core/v') }}",
    "runs-on": "ubuntu-26.04",
    "timeout-minutes": "10",
}
EXPECTED_PUBLISH_PROPS = {
    "name": "Publish verified immutable core release",
    "shell": "bash",
    "run": 'bash scripts/ci/publish-core-release.sh "$RELEASE_TAG" "$SOURCE_SHA"',
}
EXPECTED_PUBLISH_ENV = {
    "GH_TOKEN": "${{ secrets.GITHUB_TOKEN }}",
    "RELEASE_TAG": "${{ github.ref_name }}",
    "SOURCE_SHA": "${{ github.sha }}",
}


def fail(message):
    """Exit non-zero with policy failure message and workflow path."""
    sys.exit(f"{message}: {sys.argv[1]}")


def read_sections(path):
    """Read top-level workflow sections as {header: [(indent, line), ...]}."""
    sections = {"": []}
    current = ""
    with open(path, encoding="utf-8") as handle:
        for index, raw in enumerate(handle):
            if index >= MAX_LINES:
                fail("release workflow exceeds 20000 lines")
            stripped = raw.lstrip()
            if not stripped or stripped.startswith("#"):
                continue
            indent = len(raw) - len(stripped)
            line = stripped.partition(" #")[0].rstrip()
            if indent == 0:
                if line in sections:
                    fail(f"duplicate top-level section {line}")
                current = line
                sections[current] = []
            else:
                sections[current].append((indent, line))
    return sections


def check_workflow_level(sections):
    """Refuse workflow-level env, defaults, or write permissions, which every job inherits."""
    for header in sections:
        if header not in EXPECTED_SECTIONS:
            fail(f"release caller has unexpected top-level section {header}")
    if sections.get("permissions:") != [(2, "contents: read")]:
        fail("release caller permissions must be only contents: read")


def check_on_triggers(on_lines):
    """Require on to hold only push.tags with exact v*.*.* and core/v*.*.* patterns."""
    if on_lines is None:
        fail("release caller lacks on trigger block")
    state = "on"
    tags = []
    for indent, line in on_lines:
        if (indent, state, line) == (2, "on", "push:"):
            state = "push"
        elif (indent, state, line) == (4, "push", "tags:"):
            state = "tags"
        elif indent == 6 and state == "tags" and line.startswith("- "):
            tags.append(re.sub(r"^(['\"])(.*)\1$", r"\2", line[2:].strip()))
        else:
            fail(f"release caller on has unexpected trigger line: {line}")
    if sorted(tags) != ["core/v*.*.*", "v*.*.*"]:
        fail(f"release caller on.push.tags must be v*.*.* and core/v*.*.*, got {tags}")


def parse_jobs_block(lines):
    """Split jobs section lines into {job_name: [(indent, line), ...]}."""
    jobs = {}
    current = None
    for indent, line in lines:
        if indent == 2 and line.endswith(":"):
            current = line[:-1]
            if current in jobs:
                fail(f"duplicate job {current}")
            jobs[current] = []
        elif indent > 2 and current is not None:
            jobs[current].append((indent, line))
        else:
            fail(f"unexpected jobs line: {line}")
    return jobs


def parse_job(lines):
    """Parse non-publish-core job keys, permissions map, and step-level lines."""
    props = {}
    permissions = {}
    steps = []
    mode = ""
    for indent, line in lines:
        if indent == 4:
            key, _, val = line.partition(":")
            props[key] = val.lstrip()
            mode = key
        elif mode == "steps" and indent == 6:
            steps.append([line.removeprefix("-").lstrip()])
        elif mode == "steps" and indent == 8:
            steps[-1].append(line)
        elif mode == "permissions":
            k, _, v = line.partition(":")
            permissions[k.strip()] = v.strip()
    return props, permissions, steps


def check_gate_job(jobs, job_name):
    """Require gate job to exist without if or continue-on-error at job or step level."""
    lines = jobs.get(job_name)
    if lines is None:
        fail(f"release caller lacks {job_name} job")
    props, _, steps = parse_job(lines)
    for forbidden in ("if", "continue-on-error"):
        if forbidden in props:
            fail(f"{job_name} must run for core tags without {forbidden}")
    for step in steps:
        step_keys = {sline.partition(":")[0].strip() for sline in step}
        for forbidden in ("if", "continue-on-error"):
            if forbidden in step_keys:
                fail(f"{job_name} step must run for core tags without {forbidden}")
    return steps


def parse_kv(scope, line, seen):
    """Parse 'key: value' inside scope, refusing malformed lines or duplicate keys."""
    key, sep, val = line.partition(":")
    if not sep or not KEY_RE.fullmatch(key):
        fail(f"{scope} has unrecognized line: {line}")
    if key in seen:
        fail(f"{scope} has duplicate key {key}")
    seen.add(key)
    return key, val.lstrip(" ")


def start_job_entry(props, maps, key, val):
    """Record one indent-4 publish-core entry and return active child mode."""
    if val:
        props[key] = val
        return None, set()
    if key == "steps":
        return "steps", set()
    maps[key] = {}
    return key, set()


def append_step_line(raw_steps, indent, line):
    """Collect one line inside publish-core steps, refusing lines before the first step."""
    if indent == 6 and line.startswith("- "):
        raw_steps.append([(8, line[2:])])
    elif raw_steps:
        raw_steps[-1].append((indent, line))
    else:
        fail(f"publish-core steps has unrecognized line: {line}")


def parse_strict_step(index, raw_lines):
    """Parse one publish-core step [(indent, line), ...] into (props, maps)."""
    scope = f"publish-core step {index}"
    seen = set()
    props = {}
    maps = {}
    submap = None
    subseen = set()
    for indent, line in raw_lines:
        if indent == 8:
            key, val = parse_kv(scope, line, seen)
            if val:
                props[key] = val
                submap = None
            else:
                maps[key] = {}
                submap = key
                subseen = set()
        elif indent == 10 and submap is not None:
            k, v = parse_kv(f"{scope} {submap}", line, subseen)
            maps[submap][k] = v
        else:
            fail(f"{scope} has unrecognized line: {line}")
    return props, maps


def parse_strict_job(lines):
    """Parse publish-core lines strictly into (props, maps, steps)."""
    seen = set()
    props = {}
    maps = {}
    mode = None
    subseen = set()
    raw_steps = []
    for indent, line in lines:
        if indent == 4:
            key, val = parse_kv("publish-core", line, seen)
            mode, subseen = start_job_entry(props, maps, key, val)
        elif mode == "steps":
            append_step_line(raw_steps, indent, line)
        elif mode is not None and indent == 6:
            k, v = parse_kv(f"publish-core {mode}", line, subseen)
            maps[mode][k] = v
        else:
            fail(f"publish-core has unrecognized line: {line}")
    steps = [parse_strict_step(i + 1, s) for i, s in enumerate(raw_steps)]
    return props, maps, steps


def require_exact_keys(scope, actual, expected_keys):
    """Refuse any missing or unexpected key in actual relative to expected_keys."""
    for key in expected_keys:
        if key not in actual:
            fail(f"{scope} missing key {key}")
    for key in actual:
        if key not in expected_keys:
            fail(f"{scope} has unexpected key {key}")


def require_exact_map(scope, actual, expected):
    """Refuse any missing, unexpected, or changed key-value entry in actual."""
    for key, want in expected.items():
        if key not in actual:
            fail(f"missing key {key}: {scope} must set {key}: {want}")
    for key in actual:
        if key not in expected:
            fail(f"{scope} has unexpected key {key}")
    for key, want in expected.items():
        if actual[key] != want:
            fail(f"changed key {key}: {scope} must set {key}: {want}, got {actual[key]}")


def check_core_needs(raw):
    """Require publish-core needs to name exact jobs require-green-ci and depth-evidence."""
    if not (raw.startswith("[") and raw.endswith("]")):
        fail("publish-core needs must be a bracketed job list")
    needs = [item.strip() for item in raw[1:-1].split(",")]
    if "require-green-ci" not in needs:
        fail("publish-core lacks require-green-ci need")
    if "depth-evidence" not in needs:
        fail("publish-core lacks depth-evidence need")
    if len(needs) != 2:
        extra = next((n for n in needs if n not in ("require-green-ci", "depth-evidence")), needs[0])
        fail(f"publish-core has unexpected need {extra}")


def check_publish_core(core_lines, depth_checkout):
    """Verify publish-core job keys, needs, permissions, and exact two-step allow-list."""
    core_props, core_maps, core_steps = parse_strict_job(core_lines)
    if "needs" not in core_props:
        fail("publish-core missing key needs")
    scalar_props = dict(core_props)
    check_core_needs(scalar_props.pop("needs"))
    require_exact_map("publish-core", scalar_props, EXPECTED_CORE_PROPS)
    require_exact_keys("publish-core", core_maps, ("permissions",))
    require_exact_map("publish-core permissions", core_maps["permissions"], {"contents": "write"})
    if len(core_steps) != 2:
        fail(f"publish-core must have 2 steps, got {len(core_steps)}")
    checkout_props, checkout_maps = core_steps[0]
    require_exact_map("publish-core checkout", checkout_props, {"uses": depth_checkout})
    require_exact_keys("publish-core checkout", checkout_maps, ("with",))
    require_exact_map(
        "publish-core checkout",
        checkout_maps["with"],
        {"ref": "${{ github.sha }}", "persist-credentials": "false"},
    )
    publish_props, publish_maps = core_steps[1]
    require_exact_map("publish-core publish step", publish_props, EXPECTED_PUBLISH_PROPS)
    require_exact_keys("publish-core publish step", publish_maps, ("env",))
    require_exact_map("publish-core publish env", publish_maps["env"], EXPECTED_PUBLISH_ENV)


def check_release_build_and_permissions(jobs):
    """Require release-build root-tag guard and forbid contents: write on non-publishers."""
    rb = jobs.get("release-build")
    if rb is None:
        fail("release caller lacks release-build job")
    rb_props, _, _ = parse_job(rb)
    rb_if = rb_props.get("if", "").strip().removeprefix("${{").removesuffix("}}").strip()
    rb_terms = [term.strip() for term in rb_if.split("&&")]
    if "||" in rb_if or "startsWith(github.ref_name, 'v')" not in rb_terms:
        fail("release-build can run for a core tag")
    for other_name, other_lines in jobs.items():
        if other_name in ("release-build", "publish-core"):
            continue
        other_props, other_perms, _ = parse_job(other_lines)
        if other_props.get("permissions"):
            fail(f"{other_name} permissions must be a block map")
        if other_perms.get("contents") == "write":
            fail(f"unexpected contents: write on {other_name}")


def find_depth_checkout(depth_steps):
    """Extract and verify the 40-hex commit-pinned checkout reference from depth-evidence."""
    depth_checkout = ""
    for step in depth_steps:
        for sline in step:
            if sline.startswith("uses: actions/checkout@"):
                depth_checkout = sline.partition("uses:")[2].strip()
    if not re.fullmatch(r"actions/checkout@[0-9a-f]{40}", depth_checkout):
        fail("depth-evidence lacks commit-pinned checkout")
    return depth_checkout


def main():
    """Verify release.yml trigger, gate jobs, release-build guard, and publish-core allow-list."""
    sections = read_sections(sys.argv[1])
    check_on_triggers(sections.get("on:"))
    check_workflow_level(sections)
    jobs = parse_jobs_block(sections.get("jobs:", []))
    check_gate_job(jobs, "require-green-ci")
    depth_steps = check_gate_job(jobs, "depth-evidence")
    check_release_build_and_permissions(jobs)
    depth_checkout = find_depth_checkout(depth_steps)
    core = jobs.get("publish-core")
    if core is None:
        fail("release caller lacks core publish job")
    check_publish_core(core, depth_checkout)


main()
PY

# check_core_release_caller verifies that release.yml gates and publishes core tags while isolating release-build to root tags.
check_core_release_caller() {
	python3 -B "$core_release_caller_check" "$1"
}

check_isolated_release_build() {
	local path="$1"
	if ! grep -Eq '^on:[[:space:]]*$' "$path" || ! grep -Fq 'workflow_call:' "$path" || \
		grep -Eq '^  (push|pull_request|workflow_dispatch|schedule):' "$path"; then
		printf 'release-build trigger is not only workflow_call: %s\n' "$path" >&2
		return 1
	fi
	if ! grep -Fq 'goreleaser release --config=tools/.goreleaser.yml --clean' "$path"; then
		printf 'release-build lacks clean goreleaser command: %s\n' "$path" >&2
		return 1
	fi
	awk '
		/goreleaser release --config=tools\/\.goreleaser\.yml --clean/ && !build { build = NR }
		/actions\/attest-build-provenance@/ && !attest { attest = NR }
		END { exit !(build && attest && build < attest) }
	' "$path" || {
		printf 'release-build lacks provenance attestation after goreleaser: %s\n' "$path" >&2
		return 1
	}
	for forbidden in 'actions/download-artifact' 'actions/cache' 'gh run download'; do
		if grep -Fq "$forbidden" "$path"; then
			printf 'release-build contains forbidden artifact transfer %s: %s\n' "$forbidden" "$path" >&2
			return 1
		fi
	done
	# shellcheck disable=SC2016 # Match literal runtime variable in workflow YAML.
	if ! grep -Fq 'release-build.yml@${GITHUB_REF}' "$path"; then
		printf 'release-build lacks expected keyless verify identity: %s\n' "$path" >&2
		return 1
	fi
}

# check_unprivileged_apidiff fails when the job that runs the tagged code can write anything.
check_unprivileged_apidiff() {
	local path="$1" block
	block="$(awk '/^  apidiff:$/ { inside = 1; next } inside && /^  [a-z]/ { exit } inside { print }' "$path")"
	if [[ -z "$block" ]]; then
		printf 'root release lacks the apidiff job: %s\n' "$path" >&2
		return 1
	fi
	if ! grep -Fq '      contents: read' <<<"$block" || grep -Eq ':[[:space:]]+write' <<<"$block"; then
		printf 'apidiff job must hold contents: read and no write permission: %s\n' "$path" >&2
		return 1
	fi
}

check_release_draft_contract() {
	local config="$1"
	for contract in 'draft: true' 'use_existing_draft: true' \
		'replace_existing_artifacts: true'; do
		grep -Fq "$contract" "$config" || {
			printf 'GoReleaser lacks resumable draft contract %s\n' "$contract" >&2
			return 1
		}
	done
}

check_release_please_tagging() {
	# The merged release pull request is tagged by release-please, never by hand.
	check_release_please_workflow "$2" || return 1
	check_release_please_config "$1"
}

# The caller check runs as one Python program; it lives outside the function to keep the function short.
release_please_caller_check="$(
	cat <<'PY'
import re
import sys

MAX_LINES = 20000


def fail(message):
    sys.exit(f"{message}: {sys.argv[1]}")


def read_jobs(handle):
    jobs = {"release-please:": [], "release-pr-ci:": []}
    in_jobs = False
    job = None
    for index, raw in enumerate(handle):
        if index >= MAX_LINES:
            fail("release-please workflow exceeds 20000 lines")
        line = raw.lstrip()
        if not line or line.startswith("#"):
            continue
        indent = len(raw) - len(line)
        line = line.partition(" #")[0].rstrip()
        if indent == 0:
            in_jobs = line == "jobs:"
            job = None
        elif in_jobs and indent == 2:
            job = jobs.get(line)
        elif indent > 2 and job is not None:
            job.append((indent, line))
    return jobs


def read_caller(lines):
    properties = {}
    mappings = {}
    if not lines:
        return properties, mappings
    job_indent = lines[0][0]
    for indent, line in lines:
        key, _, value = line.partition(":")
        if indent == job_indent:
            property_name = key
            properties[key] = value.lstrip()
            mappings[key] = {}
            child_indent = None
            block = re.fullmatch(r"[|>](?:[-+][1-9]?|[1-9][-+]?)?", properties[key])
        elif block:
            properties[property_name] += "\n" + line
        elif not properties[property_name]:
            if child_indent is None:
                child_indent = indent
            if indent == child_indent:
                mappings[property_name][key] = value.lstrip()
    return properties, mappings


def read_steps(lines):
    steps = []
    if not lines:
        return steps
    job_indent = lines[0][0]
    in_steps = False
    item_indent = None
    for indent, line in lines:
        if indent == job_indent:
            in_steps = line == "steps:"
        elif in_steps and item_indent is None:
            item_indent = indent
        if indent == job_indent or not in_steps:
            continue
        if indent == item_indent and line.startswith("- "):
            steps.append([(indent + 2, line[2:].lstrip())])
        elif indent > item_indent and steps:
            steps[-1].append((indent, line))
    return steps


def check_approval_steps(lines):
    """Require the shared action by commit and bind its input on every call."""
    action = "plurano/horistes/actions/release-pr-ci"
    expected = "${{ needs.release-please.outputs.prs_created == 'true' }}"
    pin_error = "release-pr-ci does not call the shared horistes action by commit"
    approvals = []
    for properties, mappings in map(read_caller, read_steps(lines)):
        name, _, ref = properties.get("uses", "").partition("@")
        if name != action:
            continue
        if not re.fullmatch(r"[0-9a-f]{40}", ref):
            fail(pin_error)
        approvals.append(mappings.get("with", {}))
    if not approvals:
        fail(pin_error)
    if any(inputs.get("expected") != expected for inputs in approvals):
        fail("release-pr-ci does not read prs_created from the shared workflow")


with open(sys.argv[1], encoding="utf-8") as handle:
    jobs = read_jobs(handle)
properties, mappings = read_caller(jobs["release-please:"])
if not re.fullmatch(
    r"plurano/horistes/\.github/workflows/release-please\.yml@[0-9a-f]{40}",
    properties.get("uses", ""),
):
    fail("release-please does not call the shared horistes workflow by commit")
inputs = mappings.get("with", {})
secrets = mappings.get("secrets", {})
if (
    inputs.get("app_client_id") != "${{ vars.RELEASE_APP_CLIENT_ID }}"
    or secrets.get("app_private_key") != "${{ secrets.RELEASE_APP_PRIVATE_KEY }}"
):
    fail("release-please does not pass the release app id and key")
if inputs.get("issues_permission") not in ('""', "''"):
    fail("release-please asks for the issues permission the release app lacks")
check_approval_steps(jobs["release-pr-ci:"])
PY
)"
readonly release_please_caller_check
if [[ -z "$release_please_caller_check" ]]; then
	printf 'release-please caller check program is empty\n' >&2
	exit 1
fi

# Refuse a release-please workflow that skips the release step or does not call the shared horistes workflow as required.
check_release_please_workflow() {
	local workflow="$1"
	if grep -Eiq '^[[:space:]]*skip-github-release:[[:space:]]*['\''"]?true['\''"]?' "$workflow"; then
		printf 'release-please skips the tag and release step: %s\n' "$workflow" >&2
		return 1
	fi
	python3 -B -c "$release_please_caller_check" "$workflow" || return 1
}

# Refuse a release-please config that breaks the tagging, draft or package-scope contract.
check_release_please_config() {
	local config="$1"
	python3 -B - "$config" <<'PY' || return 1
import json
import sys

with open(sys.argv[1], encoding="utf-8") as handle:
    config = json.load(handle)
packages = config["packages"]
problems = []
if config.get("force-tag-creation") is not True:
    problems.append("force-tag-creation must be true")
if config.get("skip-github-release") is True:
    problems.append("top-level config skips tags and releases")
if config.get("include-v-in-tag") is not True:
    problems.append("top-level include-v-in-tag must be true")
if config.get("include-component-in-tag") is not False:
    problems.append("top-level include-component-in-tag must be false")
if packages["."].get("draft") is not True:
    problems.append("root package draft must be true for the GoReleaser draft")
# Why: core is its own module and release; a core-only commit must not bump the root version.
if "core" not in packages["."].get("exclude-paths", []):
    problems.append("root package must exclude core from its commits")
if packages["core"].get("draft") is not True:
    problems.append("core package draft must be true so core tags never take releases/latest")
core = packages.get("core", {})
if core.get("component") != "core":
    problems.append("core package component must be 'core'")
if core.get("include-component-in-tag") is not True:
    problems.append("core package include-component-in-tag must be true")
if core.get("tag-separator") != "/":
    problems.append("core package tag-separator must be '/'")
for pkg_name, expected_keys in {
    ".": {
        "include-v-in-tag": True,
        "include-component-in-tag": False,
        "component": None,
        "package-name": None,  # Why: release-please leaves root-only release PRs untagged (#1457).
        "tag-separator": None,
    },
    "core": {"include-v-in-tag": True},
}.items():
    pkg = packages.get(pkg_name, {})
    for key, expected_val in expected_keys.items():
        if expected_val is None:
            if key in pkg:
                problems.append(f"{pkg_name} package must not set {key}")
        elif key in pkg and pkg[key] != expected_val:
            val_repr = str(expected_val).lower() if isinstance(expected_val, bool) else repr(expected_val)
            problems.append(f"{pkg_name} package {key} must be {val_repr}")
for path, package in packages.items():
    if package.get("force-tag-creation") is False:
        problems.append(f"{path} overrides force-tag-creation to false")
    if package.get("skip-github-release") is True:
        problems.append(f"{path} skips its tag and release")
if problems:
    sys.exit("release-please tagging contract: " + "; ".join(problems))
PY
}

# Provenance verifier must keep its verification contracts, mint no OIDC tokens, and require a fixed signer digest.
check_verifier() {
	local path="$1"
	# shellcheck disable=SC2016 # Match literal runtime variables in workflow YAML.
	for contract in \
		'at least one verification mode must be enabled' \
		'--bundle-from-oci' \
		"gh_verify_help=\"\$(gh attestation verify --help)\" && grep -Fq -- '--signer-digest' <<<\"\$gh_verify_help\"" \
		'GitHub token login is restricted to matching ghcr.io images' \
		'--signer-workflow' \
		'--signer-digest' \
		'--source-ref' \
		'--source-digest' \
		'--certificate-identity "https://github.com/${SIGNER_WORKFLOW}@${SIGNER_DIGEST}"' \
		'--certificate-github-workflow-repository' \
		'https://slsa.dev/provenance/v1' \
		'https://spdx.dev/Document/v2.3'; do
		grep -Fq -- "$contract" "$path" || {
			printf 'provenance verifier lacks contract %s\n' "$contract" >&2
			return 1
		}
	done
	if grep -Fq 'id-token: write' "$path"; then
		printf 'verification-only workflow requests OIDC minting permission\n' >&2
		return 1
	fi
	if grep -Fq 'certificate-identity-regexp' "$path"; then
		printf 'provenance verifier permits a mutable signer identity regexp\n' >&2
		return 1
	fi
	awk '
		$0 == "      signer-digest:" { in_input = 1; next }
		in_input && $0 ~ /^      [^ ]/ { exit }
		in_input && $0 == "        required: true" { found = 1 }
		END { exit !found }
	' "$path" || {
		printf 'provenance verifier does not require an immutable signer digest\n' >&2
		return 1
	}
}

check_downstream_signer_contract() {
	local path="$1"
	grep -Eq 'uses: plurano/golusoris/\.github/workflows/release-go\.yml@[0-9a-f]{40}$' \
		"$path" || {
		printf 'downstream release example does not pin the signer commit\n' >&2
		return 1
	}
	grep -Eq 'uses: plurano/golusoris/\.github/workflows/verify-provenance\.yml@[0-9a-f]{40}$' \
		"$path" || {
		printf 'downstream verifier example is not commit-pinned\n' >&2
		return 1
	}
	grep -Eq '^[[:space:]]+signer-digest: [0-9a-f]{40}$' "$path" || {
		printf 'downstream verifier example lacks the signer digest\n' >&2
		return 1
	}
	for contract in 'dockers_v2:' 'ghcr.io/myorg/myapp' '- "{{ .Tag }}"'; do
		grep -Fq -- "$contract" "$path" || {
			printf 'downstream release example lacks image receipt contract %s\n' \
				"$contract" >&2
			return 1
		}
	done
}

check_caller_permissions() {
	local path="$1"
	for permission in 'contents: write' 'packages: write' 'id-token: write' \
		'attestations: write' 'artifact-metadata: write'; do
		grep -Fq "$permission" "$path" || {
			printf 'release caller lacks permission %s: %s\n' "$permission" "$path" >&2
			return 1
		}
	done
}

release_go="$repo_root/.github/workflows/release-go.yml"
release="$repo_root/.github/workflows/release.yml"
release_build="$repo_root/.github/workflows/release-build.yml"
sbom="$repo_root/.github/workflows/sbom.yml"
rebuild="$repo_root/.github/workflows/rebuild-on-base.yml"
verifier="$repo_root/.github/workflows/verify-provenance.yml"
template="$repo_root/template/.github/workflows/release.yml"
downstream_docs="$repo_root/docs/ci-downstream.md"
goreleaser_config="$repo_root/tools/.goreleaser.yml"
release_please="$repo_root/.github/workflows/release-please.yml"
release_please_config="$repo_root/release-please-config.json"

check_release_go "$release_go"
check_root_release "$release_build"
check_isolated_release_build "$release_build"
check_release_caller "$release"
check_core_release_caller "$release"
check_unprivileged_apidiff "$release"
check_tag_release "$sbom"
check_rebuild "$rebuild"
check_verifier "$verifier"
check_caller_permissions "$template"
check_caller_permissions "$downstream_docs"
check_release_draft_contract "$goreleaser_config"
check_release_draft_contract "$downstream_docs"
check_downstream_signer_contract "$downstream_docs"
check_release_please_tagging "$release_please_config" "$release_please"

parser="$suite_root/release-receipt-parser.mjs"
extract_receipt_parser "$release_go" >"$parser"
digest_a='sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
digest_b='sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb'
receipt="$suite_root/artifacts.json"
printf '[{"name":"ghcr.io/acme/app:v1.2.3","type":"Docker Image","extra":{}},{"name":"ghcr.io/acme/app:v1.2.3","type":"Published Docker Image","extra":{"Digest":"%s"}}]\n' \
	"$digest_a" >"$receipt"
actual="$(ARTIFACTS_JSON="$receipt" EXPECTED_IMAGE_REF='ghcr.io/acme/app:v1.2.3' \
	node "$parser")"
[[ "$actual" == "$digest_a" ]] || {
	printf 'receipt parser returned %s, want %s\n' "$actual" "$digest_a" >&2
	exit 1
}
expect_failure 'missing or invalid digest' env ARTIFACTS_JSON="$receipt" \
	EXPECTED_IMAGE_REF='ghcr.io/acme/app:v9.9.9' node "$parser"
printf '[{"name":"ghcr.io/acme/app:v1.2.3","type":"Docker Image","extra":{"Digest":"%s"}},{"name":"ghcr.io/acme/app:v1.2.3","type":"Docker Manifest","extra":{"Digest":"%s"}}]\n' \
	"$digest_a" "$digest_b" >"$receipt"
expect_failure 'ambiguous digests' env ARTIFACTS_JSON="$receipt" \
	EXPECTED_IMAGE_REF='ghcr.io/acme/app:v1.2.3' node "$parser"

resolver="$suite_root/rebuild-tag-resolver.sh"
extract_rebuild_resolver "$rebuild" >"$resolver"
tag_repo="$suite_root/tag-repo"
mkdir -p "$tag_repo"
git -C "$tag_repo" init -q
git -C "$tag_repo" config user.name 'Release Policy Test'
git -C "$tag_repo" config user.email 'release-policy@example.invalid'
printf 'release policy\n' >"$tag_repo/input.txt"
git -C "$tag_repo" add input.txt
git -C "$tag_repo" commit -qm 'test: release policy fixture'
tag_sha="$(git -C "$tag_repo" rev-parse HEAD)"
git -C "$tag_repo" tag --no-sign -a -m 'root release fixture' 'v1.2.3+build.5'
git -C "$tag_repo" tag --no-sign -a -m 'module release fixture' 'core/v9.9.9'
resolver_output="$suite_root/rebuild-output"
run_rebuild_resolver "$tag_repo" "$tag_sha" "$resolver_output" "$resolver"
grep -Fxq 'tag=v1.2.3_build.5' "$resolver_output"
grep -Fxq "sha=sha-$tag_sha" "$resolver_output"
git -C "$tag_repo" tag -d 'v1.2.3+build.5' >/dev/null
: >"$resolver_output"
run_rebuild_resolver "$tag_repo" "$tag_sha" "$resolver_output" "$resolver"
grep -Fxq "tag=sha-$tag_sha" "$resolver_output"
expect_failure 'does not match the workflow event SHA' run_rebuild_resolver \
	"$tag_repo" '0000000000000000000000000000000000000000' \
	"$resolver_output" "$resolver"

tag_binding="$suite_root/release-tag-binding.sh"
extract_tag_binding "$release_go" >"$tag_binding"
tag_remote="$suite_root/tag-remote.git"
git -C "$tag_repo" tag --no-sign -a -m 'annotated release fixture' 'v1.2.3'
git -C "$tag_repo" tag --no-sign 'v1.2.4'
git init -q --bare "$tag_remote"
git -C "$tag_repo" remote add origin "$tag_remote"
git -C "$tag_repo" push -q origin HEAD:refs/heads/main --tags
run_tag_binding "$tag_repo" 'v1.2.3' "$tag_sha" "$tag_binding"
run_tag_binding "$tag_repo" 'v1.2.4' "$tag_sha" "$tag_binding"
expect_failure 'release tag no longer exists' run_tag_binding \
	"$tag_repo" 'v9.9.9' "$tag_sha" "$tag_binding"
printf 'moved tag\n' >>"$tag_repo/input.txt"
git -C "$tag_repo" add input.txt
git -C "$tag_repo" commit -qm 'test: move release tag fixture'
git -C "$tag_repo" tag --no-sign -f -a -m 'moved release fixture' 'v1.2.3' >/dev/null
git -C "$tag_repo" push -q --force origin refs/tags/v1.2.3
expect_failure 'release tag no longer resolves to the event commit' run_tag_binding \
	"$tag_repo" 'v1.2.3' "$tag_sha" "$tag_binding"

tag_pattern="$(sed -n "s/.*TAG_PATTERN='\(.*\)'/\1/p" "$release_go" | sed -n '1p')"
for publisher in "$release_build" "$sbom" "$rebuild"; do
	publisher_pattern="$(sed -n "s/.*TAG_PATTERN='\(.*\)'/\1/p" "$publisher" | sed -n '1p')"
	[[ "$publisher_pattern" == "$tag_pattern" ]] || {
		printf 'release tag validators diverge: %s\n' "$publisher" >&2
		exit 1
	}
done
for tag in v0.0.0 v1.2.3 v1.2.3-rc.1 v1.2.3-rc.1+build.5; do
	[[ "$tag" =~ $tag_pattern ]] || {
		printf 'canonical tag rejected: %s\n' "$tag" >&2
		exit 1
	}
done
for tag in main 1.2.3 v01.2.3 v1.2.03 v1.2.3-01 v1.2.3-rc..1; do
	if [[ "$tag" =~ $tag_pattern ]]; then
		printf 'noncanonical tag accepted: %s\n' "$tag" >&2
		exit 1
	fi
done

oci_validator="$suite_root/release-oci-tag.sh"
extract_oci_tag_validator "$release_go" >"$oci_validator"
run_oci_tag_validator 'v1.2.3' "$oci_validator"
max_oci_tag="v1.2.3-$(printf '%0121d' 0 | tr '0' a)"
overlong_oci_tag="${max_oci_tag}a"
run_oci_tag_validator "$max_oci_tag" "$oci_validator"
expect_failure 'valid OCI tag' run_oci_tag_validator \
	'v1.2.3+build.5' "$oci_validator"
expect_failure 'valid OCI tag' run_oci_tag_validator \
	"$overlong_oci_tag" "$oci_validator"

negative="$suite_root/negative.yml"
sed '/^on:$/a\  workflow_dispatch:' "$release_build" >"$negative"
expect_failure 'ref-ambiguous workflow_dispatch' check_tag_release "$negative"
sed '/Validate canonical release tag/d' "$release_go" >"$negative"
expect_failure 'canonical-tag failure gate' check_release_go "$negative"
sed '/Publish verified immutable release/d' "$release_build" >"$negative"
expect_failure 'publication contract' check_root_release "$negative"
sed '/release_smoke\.py/d' "$release_build" >"$negative"
expect_failure 'release_smoke.py' check_root_release "$negative"
# Move the smoke step to the end of the file, after publication.
awk '/^      - name: Smoke-run the release binaries/ { held = 1; buf = $0 "\n"; next }
	held && /^      - name: / { held = 0 } held { buf = buf $0 "\n"; next } { print } END { printf "%s", buf }' \
	"$release_build" >"$negative"
expect_failure 'publishes before its smoke run' check_root_release "$negative"
negative_isolated="$suite_root/negative-isolated.yml"
cp "$release_build" "$negative_isolated"
sed -i '/Run GoReleaser/i\      - uses: actions/download-artifact@v4' "$negative_isolated"
expect_failure 'actions/download-artifact' check_isolated_release_build "$negative_isolated"
negative_caller="$suite_root/negative-caller.yml"
cp "$release" "$negative_caller"
printf '\n      - uses: actions/attest-build-provenance@v4\n' >>"$negative_caller"
expect_failure 'release caller must not attest provenance' check_release_caller "$negative_caller"
negative_depth="$suite_root/negative-depth.yml"
sed 's/needs: \[require-green-ci, apidiff, depth-evidence\]/needs: [require-green-ci, apidiff]/' "$release" >"$negative_depth"
expect_failure 'release caller lacks contract' check_release_caller "$negative_depth"
sed "s/ && needs.depth-evidence.result == 'success'//" "$release" >"$negative_depth"
expect_failure 'release caller lacks contract' check_release_caller "$negative_depth"
negative_core="$suite_root/negative-core.yml"
awk '/^  publish-core:$/ { skip = 1; next } skip && /^  [a-z]/ { skip = 0 } !skip { print }' \
	"$release" >"$negative_core"
expect_failure 'release caller lacks core publish job' check_core_release_caller "$negative_core"
awk '/^  publish-core:$/ { in_core = 1 } in_core && /^  [a-z]/ && !/^  publish-core:$/ { in_core = 0 } in_core && /^    needs:/ { sub(/require-green-ci, */, "") } { print }' \
	"$release" >"$negative_core"
expect_failure 'publish-core lacks require-green-ci need' check_core_release_caller "$negative_core"
awk '/^  publish-core:$/ { in_core = 1 } in_core && /^  [a-z]/ && !/^  publish-core:$/ { in_core = 0 } in_core && /^    needs:/ { sub(/, *depth-evidence/, "") } { print }' \
	"$release" >"$negative_core"
expect_failure 'publish-core lacks depth-evidence need' check_core_release_caller "$negative_core"
awk '/^  release-build:$/ { in_rb = 1 } in_rb && /^  [a-z]/ && !/^  release-build:$/ { in_rb = 0 } in_rb && /^    if:/ { sub(/startsWith\(github\.ref_name, '\''v'\''\) && /, "") } { print }' \
	"$release" >"$negative_core"
expect_failure 'release-build can run for a core tag' check_core_release_caller "$negative_core"
awk '/^  require-green-ci:$/ { print; print "    if: ${{ startsWith(github.ref_name, '\''v'\'') }}"; next } { print }' \
	"$release" >"$negative_core"
expect_failure 'require-green-ci must run for core tags' check_core_release_caller "$negative_core"
awk '/^  publish-core:$/ { in_core = 1 } in_core && /^  [a-z]/ && !/^  publish-core:$/ { in_core = 0 } in_core && /^      contents: write$/ { print; print "      id-token: write"; next } { print }' \
	"$release" >"$negative_core"
expect_failure 'publish-core permissions has unexpected key id-token' check_core_release_caller "$negative_core"
awk '/^  publish-core:$/ { in_core = 1 } in_core && /^  [a-z]/ && !/^  publish-core:$/ { in_core = 0 } in_core && /persist-credentials: false/ { next } { print }' \
	"$release" >"$negative_core"
expect_failure 'publish-core checkout must set persist-credentials: false' check_core_release_caller "$negative_core"

# rewrite_workflow_fixture writes a regex-mutated copy of src workflow to dst.
rewrite_workflow_fixture() {
	local src_path="$1"
	local dst_path="$2"
	shift 2
	python3 -B -c 'import re
import sys
from itertools import islice

MAX_LINES = 20000
with open(sys.argv[1], encoding="utf-8") as src:
    lines = list(islice(src, MAX_LINES + 1))
if len(lines) > MAX_LINES:
    sys.exit(f"fixture source exceeds {MAX_LINES} lines: {sys.argv[1]}")
workflow = "".join(lines)
for pattern, replacement in zip(sys.argv[3::2], sys.argv[4::2], strict=True):
    workflow, count = re.subn(pattern, replacement, workflow, flags=re.MULTILINE)
    if count != 1:
        sys.exit(f"fixture expected one match for {pattern!r}, found {count}")
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    dst.write(workflow)' "$src_path" "$dst_path" "$@"
}

# refuse_core_caller_change mutates release.yml and asserts check_core_release_caller fails with reason.
refuse_core_caller_change() {
	local reason="$1"
	shift
	rewrite_workflow_fixture "$release" "$negative_core" "$@"
	expect_failure "$reason" check_core_release_caller "$negative_core"
}

refuse_core_caller_change 'release caller lacks on trigger block' '^on:$' 'on: [push]'
refuse_core_caller_change 'duplicate top-level section on:' '^on:$' \
	"on:\n  workflow_dispatch:\non:"
refuse_core_caller_change 'release caller on has unexpected trigger line: push:' \
	'^  push:$' '    push:'
refuse_core_caller_change 'release caller on has unexpected trigger line: push:' \
	"^      - 'core/v\\*\\.\\*\\.\\*'$" "      - 'core/v*.*.*'\n  push:"
refuse_core_caller_change 'release caller on has unexpected trigger line: workflow_dispatch:' \
	'^on:$' "on:\n  workflow_dispatch:"
refuse_core_caller_change 'release caller on has unexpected trigger line: tags:' \
	'^    tags:$' '  tags:'
refuse_core_caller_change 'release caller on has unexpected trigger line: tags:' \
	"^      - 'v\\*\\.\\*\\.\\*'$" "      - 'v*.*.*'\n    tags:"
refuse_core_caller_change 'release caller on has unexpected trigger line: branches:' \
	'^  push:$' "  push:\n    branches:"
refuse_core_caller_change 'release caller on has unexpected trigger line' \
	"^      - 'core/v\\*\\.\\*\\.\\*'$" "        - 'core/v*.*.*'"
refuse_core_caller_change 'release caller on has unexpected trigger line' \
	'^    tags:\n' ''
refuse_core_caller_change 'release caller on has unexpected trigger line' \
	"^      - 'core/v\\*\\.\\*\\.\\*'$" "      tag: 'core/v*.*.*'"
refuse_core_caller_change 'release caller on.push.tags must be v*.*.* and core/v*.*.*' \
	"^      - 'core/v\\*\\.\\*\\.\\*'\n" ''
refuse_core_caller_change 'release caller on.push.tags must be v*.*.* and core/v*.*.*' \
	"^      - 'core/v\\*\\.\\*\\.\\*'$" "      - 'core/v*.*.*'\n      - 'other/v*.*.*'"

python3 -B -c 'import sys
with open(sys.argv[1], encoding="utf-8") as src:
    body = src.read()
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    dst.write("# line\n" * 20001 + body)' "$release" "$negative_core"
expect_failure 'release workflow exceeds 20000 lines' check_core_release_caller "$negative_core"
refuse_core_caller_change 'unexpected jobs line: stray: true' \
	'^jobs:$' "jobs:\n    stray: true"
refuse_core_caller_change 'unexpected jobs line: extra-job: {}' \
	'^  require-green-ci:$' "  require-green-ci:\n  extra-job: {}"
refuse_core_caller_change 'duplicate job publish-core' \
	'^  publish-core:$' "  publish-core:\n    runs-on: self-hosted\n  publish-core:"
awk '/^  require-green-ci:$/ { skip = 1; next } skip && /^  [a-z]/ { skip = 0 } !skip { print }' \
	"$release" >"$negative_core"
expect_failure 'release caller lacks require-green-ci job' check_core_release_caller "$negative_core"
awk '/^  depth-evidence:$/ { skip = 1; next } skip && /^  [a-z]/ { skip = 0 } !skip { print }' \
	"$release" >"$negative_core"
expect_failure 'release caller lacks depth-evidence job' check_core_release_caller "$negative_core"
awk '/^  release-build:$/ { skip = 1; next } skip && /^  [a-z]/ { skip = 0 } !skip { print }' \
	"$release" >"$negative_core"
expect_failure 'release caller lacks release-build job' check_core_release_caller "$negative_core"
refuse_core_caller_change 'require-green-ci must run for core tags without continue-on-error' \
	'^  require-green-ci:$' "  require-green-ci:\n    continue-on-error: true"
refuse_core_caller_change 'depth-evidence must run for core tags without if' \
	'^  depth-evidence:$' "  depth-evidence:\n    if: \${{ startsWith(github.ref_name, 'v') }}"
refuse_core_caller_change 'depth-evidence must run for core tags without continue-on-error' \
	'^  depth-evidence:$' "  depth-evidence:\n    continue-on-error: true"
refuse_core_caller_change 'depth-evidence step must run for core tags without if' \
	'^      - name: Require e2e, upgrade and dogfood evidence for the released range$' \
	"      - name: Require e2e, upgrade and dogfood evidence for the released range\n        if: \${{ startsWith(github.ref_name, 'v') }}"
refuse_core_caller_change 'depth-evidence step must run for core tags without continue-on-error' \
	'^      - name: Require e2e, upgrade and dogfood evidence for the released range$' \
	"      - name: Require e2e, upgrade and dogfood evidence for the released range\n        continue-on-error: true"
refuse_core_caller_change 'release-build can run for a core tag' \
	"^(    if: \\$\\{\\{ !cancelled\\(\\) && startsWith\\(github\\.ref_name, 'v'\\)[^\\n]*)\\}\\}$" \
	'\1 || true }}'
refuse_core_caller_change 'unexpected contents: write on apidiff' \
	'^(  apidiff:\n(?:    .*\n)*?      contents:) read$' '\1 write'
refuse_core_caller_change 'apidiff permissions must be a block map' \
	'^(  apidiff:\n(?:    .*\n)*?    permissions:)\n      contents: read$' '\1 write-all'
refuse_core_caller_change 'release caller has unexpected top-level section env:' \
	'^jobs:$' 'env:\n  BASH_ENV: ./hook\n\njobs:'
refuse_core_caller_change 'release caller has unexpected top-level section defaults:' \
	'^jobs:$' 'defaults:\n  run:\n    shell: sh\n\njobs:'
refuse_core_caller_change 'release caller permissions must be only contents: read' \
	'^  contents: read$' '  contents: write'
refuse_core_caller_change 'release caller has unexpected top-level section permissions: write-all' \
	'^permissions:\n  contents: read$' 'permissions: write-all'
refuse_core_caller_change 'depth-evidence lacks commit-pinned checkout' \
	'^(  depth-evidence:\n(?:    .*\n)*?      - uses: actions/checkout@)[0-9a-f]{40}( # v7)$' \
	'\1v7\2'

refuse_core_caller_change 'publish-core step 2 has unrecognized line: bareword' \
	'^      - name: Publish verified immutable core release$' \
	"      - name: Publish verified immutable core release\n        bareword"
refuse_core_caller_change 'publish-core step 2 has unrecognized line: bad key: 1' \
	'^      - name: Publish verified immutable core release$' \
	"      - name: Publish verified immutable core release\n        bad key: 1"
refuse_core_caller_change 'publish-core step 2 has duplicate key run' \
	'^(        run: bash scripts/ci/publish-core-release\.sh .*)$' \
	'        run: echo bad\n\1'
refuse_core_caller_change 'publish-core steps has unrecognized line: uses: extra' \
	'^(  publish-core:\n(?:    .*\n)*?    steps:)$' '\1\n      uses: extra'
refuse_core_caller_change 'publish-core step 1 has unrecognized line: - name: Publish verified immutable core release' \
	'^      (- name: Publish verified immutable core release)$' '        \1'
refuse_core_caller_change 'publish-core step 2 has unrecognized line: SOURCE_SHA:' \
	'^(          SOURCE_SHA: \$\{\{ github\.sha \}\}\n)(        run: .*)$' '\2\n\1'
refuse_core_caller_change 'publish-core step 2 has unrecognized line: SOURCE_SHA:' \
	'^          (SOURCE_SHA: \$\{\{ github\.sha \}\})$' '            \1'
refuse_core_caller_change 'publish-core step 2 has unrecognized line: extra: 1' \
	'^(      - name: Publish verified immutable core release\n        shell: bash)$' \
	'\1\n          extra: 1'
refuse_core_caller_change 'publish-core has unrecognized line: extra: 1' \
	'^(  publish-core:\n(?:    .*\n)*?    timeout-minutes: 10)$' '\1\n      extra: 1'
refuse_core_caller_change 'publish-core has unrecognized line: contents: write' \
	'^(  publish-core:\n(?:    .*\n)*?    permissions:\n)      contents: write$' \
	'\1        contents: write'
refuse_core_caller_change 'publish-core missing key needs' \
	'^    needs: \[require-green-ci, depth-evidence\]\n' ''
refuse_core_caller_change 'publish-core needs must be a bracketed job list' \
	'^    needs: \[require-green-ci, depth-evidence\]$' \
	'    needs: (require-green-ci, depth-evidence]'
refuse_core_caller_change 'publish-core needs must be a bracketed job list' \
	'^    needs: \[require-green-ci, depth-evidence\]$' \
	'    needs: [require-green-ci, depth-evidence)'
refuse_core_caller_change 'publish-core has unexpected need apidiff' \
	'^    needs: \[require-green-ci, depth-evidence\]$' \
	'    needs: [require-green-ci, depth-evidence, apidiff]'
refuse_core_caller_change 'publish-core has unexpected key continue-on-error' \
	'^  publish-core:$' "  publish-core:\n    continue-on-error: true"
refuse_core_caller_change 'missing key timeout-minutes: publish-core must set timeout-minutes: 10' \
	'^(  publish-core:\n(?:    .*\n)*?)    timeout-minutes: 10\n' '\1'
refuse_core_caller_change 'changed key if: publish-core must set if:' \
	"^    if: \\$\\{\\{ startsWith\\(github\\.ref_name, 'core/v'\\) \\}\\}$" \
	"    if: \${{ startsWith(github.ref_name, 'v') }}"
refuse_core_caller_change 'publish-core missing key permissions' \
	'^(  publish-core:\n(?:    .*\n)*?)    permissions:\n      contents: write\n' '\1'
refuse_core_caller_change 'publish-core has unexpected key env' \
	'^  publish-core:$' "  publish-core:\n    env:\n      EXTRA: 1"
refuse_core_caller_change 'changed key contents: publish-core permissions must set contents: write' \
	'^(  publish-core:\n(?:    .*\n)*?    permissions:\n      contents:) write$' '\1 read'
refuse_core_caller_change 'publish-core must have 2 steps, got 3' \
	'^(        run: bash scripts/ci/publish-core-release\.sh .*)$' \
	'\1\n      - run: echo extra'
refuse_core_caller_change 'missing key uses: publish-core checkout must set uses:' \
	'^(  publish-core:\n(?:    .*\n)*?    steps:\n)(      - uses: .*\n        with:\n          ref: .*\n          persist-credentials: false\n)\n(      - name: Publish verified immutable core release\n(?:        .*\n?)+)' \
	'\1\3\n\2'
refuse_core_caller_change 'publish-core checkout has unexpected key continue-on-error' \
	'^(  publish-core:\n(?:    .*\n)*?      - uses: actions/checkout@.*)$' \
	'\1\n        continue-on-error: true'
refuse_core_caller_change 'changed key uses: publish-core checkout must set uses:' \
	'^(  publish-core:\n(?:    .*\n)*?      - uses: actions/checkout@)[0-9a-f]{40}( # v7)$' \
	'\g<1>0000000000000000000000000000000000000000\2'
refuse_core_caller_change 'publish-core checkout missing key with' \
	'^(  publish-core:\n(?:    .*\n)*?      - uses: .*\n)        with:\n          ref: .*\n          persist-credentials: false\n' \
	'\1'
# shellcheck disable=SC2016 # Match literal GitHub expression in workflow YAML.
refuse_core_caller_change 'changed key ref: publish-core checkout must set ref: ${{ github.sha }}' \
	'^(  publish-core:\n(?:    .*\n)*?        with:\n          ref:) \$\{\{ github\.sha \}\}$' \
	'\1 ${{ github.ref }}'
refuse_core_caller_change 'publish-core checkout has unexpected key fetch-depth' \
	'^(  publish-core:\n(?:    .*\n)*?          persist-credentials: false)$' \
	'\1\n          fetch-depth: 0'
refuse_core_caller_change 'publish-core publish step has unexpected key continue-on-error' \
	'^      - name: Publish verified immutable core release$' \
	"      - name: Publish verified immutable core release\n        continue-on-error: true"
refuse_core_caller_change 'publish-core publish step has unexpected key if' \
	'^      - name: Publish verified immutable core release$' \
	"      - name: Publish verified immutable core release\n        if: true"
# shellcheck disable=SC2016 # Match literal runtime variables in workflow YAML.
refuse_core_caller_change 'changed key run: publish-core publish step must set run:' \
	'^        run: bash scripts/ci/publish-core-release\.sh "\$RELEASE_TAG" "\$SOURCE_SHA"$' \
	'        run: echo scripts/ci/publish-core-release.sh'
# shellcheck disable=SC2016 # Match literal runtime variables in workflow YAML.
refuse_core_caller_change 'changed key run: publish-core publish step must set run:' \
	'^(        run: bash scripts/ci/publish-core-release\.sh "\$RELEASE_TAG" "\$SOURCE_SHA")$' \
	'\1 || true'
# shellcheck disable=SC2016 # Match literal runtime variables and expressions in workflow YAML.
refuse_core_caller_change 'changed key run: publish-core publish step must set run:' \
	'^        run: bash scripts/ci/publish-core-release\.sh "\$RELEASE_TAG" "\$SOURCE_SHA"$' \
	'        run: bash scripts/ci/publish-core-release.sh "${{ github.ref_name }}" "$SOURCE_SHA"'
refuse_core_caller_change 'publish-core publish step missing key env' \
	'^(      - name: Publish verified immutable core release\n        shell: bash\n)        env:\n(?:          .*\n)+' \
	'\1'
# shellcheck disable=SC2016 # Match literal GitHub expression in workflow YAML.
refuse_core_caller_change 'missing key SOURCE_SHA: publish-core publish env must set SOURCE_SHA: ${{ github.sha }}' \
	'^          SOURCE_SHA: \$\{\{ github\.sha \}\}\n' ''
# shellcheck disable=SC2016 # Match literal GitHub expressions in workflow YAML.
refuse_core_caller_change 'changed key SOURCE_SHA: publish-core publish env must set SOURCE_SHA: ${{ github.sha }}' \
	'^          SOURCE_SHA: \$\{\{ github\.sha \}\}$' \
	'          SOURCE_SHA: ${{ github.ref }}'
refuse_core_caller_change 'publish-core publish env has unexpected key POLL_ATTEMPTS' \
	'^(          SOURCE_SHA: \$\{\{ github\.sha \}\})$' \
	'\1\n          POLL_ATTEMPTS: 1'

new_pin='1111111111111111111111111111111111111111'
rewrite_workflow_fixture "$release" "$negative_core" \
	"^      - 'core/v\\*\\.\\*\\.\\*'$" '      - "core/v*.*.*"' \
	'^(  depth-evidence:\n(?:    .*\n)*?      - uses: actions/checkout@)[0-9a-f]{40}' "\\g<1>$new_pin" \
	'^(  publish-core:\n(?:    .*\n)*?      - uses: actions/checkout@)[0-9a-f]{40}' "\\g<1>$new_pin" \
	'^(  apidiff:\n    name: [^\n]+)$' "\1\n    strategy:\n      matrix:\n        shard: [1]" \
	'^(  apidiff:\n(?:    .*\n)*?    outputs:\n      section: [^\n]+)$' "\1\n      contents: write" \
	'^(  depth-evidence:\n(?:    .*\n)*?          persist-credentials: false)$' "\1\n          if: allowed"
check_core_release_caller "$negative_core"
# shellcheck disable=SC2016 # Match literal runtime variables in workflow YAML.
sed '/"$remote_sha" != "$SOURCE_SHA"/d' "$release_go" >"$negative"
# shellcheck disable=SC2016 # Match literal runtime variables in workflow YAML.
expect_failure '"$remote_sha" != "$SOURCE_SHA"' check_release_go "$negative"
sed -E 's/version: v\$\{\{ env\.BUILDX_VERSION \}\}/version: latest/' "$rebuild" >"$negative"
expect_failure 'pinned Buildx binary' check_rebuild "$negative"
sed 's/@sha256:[0-9a-f]\{64\}//' "$rebuild" >"$negative"
expect_failure 'QEMU installer image' check_rebuild "$negative"
sed '/at least one verification mode must be enabled/d' "$verifier" >"$negative"
expect_failure 'at least one verification mode' check_verifier "$negative"
sed '/--signer-digest/d' "$verifier" >"$negative"
expect_failure '--signer-digest' check_verifier "$negative"
sed '/GitHub token login is restricted/d' "$verifier" >"$negative"
expect_failure 'GitHub token login is restricted' check_verifier "$negative"
sed '/signer-digest:/,/required: true/d' "$verifier" >"$negative"
expect_failure 'immutable signer digest' check_verifier "$negative"
sed '/artifact-metadata: write/d' "$template" >"$negative"
expect_failure 'artifact-metadata: write' check_caller_permissions "$negative"
sed '/attestations: write/d' "$downstream_docs" >"$negative"
expect_failure 'attestations: write' check_caller_permissions "$negative"
sed '/use_existing_draft: true/d' "$goreleaser_config" >"$negative"
expect_failure 'use_existing_draft: true' check_release_draft_contract "$negative"
sed '/^[[:space:]]*signer-digest:/d' "$downstream_docs" >"$negative"
expect_failure 'signer digest' check_downstream_signer_contract "$negative"
sed '/- "{{ \.Tag }}"/d' "$downstream_docs" >"$negative"
expect_failure 'image receipt contract' check_downstream_signer_contract "$negative"

negative_config="$suite_root/negative-release-please-config.json"
sed '/"force-tag-creation": true,/d' "$release_please_config" >"$negative_config"
expect_failure 'force-tag-creation must be true' \
	check_release_please_tagging "$negative_config" "$release_please"
python3 -B -c 'import json,sys
with open(sys.argv[1], encoding="utf-8") as src:
    c = json.load(src)
c["packages"]["core"]["force-tag-creation"] = False
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    json.dump(c, dst)' \
	"$release_please_config" "$negative_config"
expect_failure 'core overrides force-tag-creation to false' \
	check_release_please_tagging "$negative_config" "$release_please"
python3 -B -c 'import json,sys
with open(sys.argv[1], encoding="utf-8") as src:
    c = json.load(src)
c["skip-github-release"] = True
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    json.dump(c, dst)' \
	"$release_please_config" "$negative_config"
expect_failure 'top-level config skips tags and releases' \
	check_release_please_tagging "$negative_config" "$release_please"
python3 -B -c 'import json,sys
with open(sys.argv[1], encoding="utf-8") as src:
    c = json.load(src)
c["packages"]["."]["draft"] = False
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    json.dump(c, dst)' \
	"$release_please_config" "$negative_config"
expect_failure 'root package draft must be true' \
	check_release_please_tagging "$negative_config" "$release_please"
python3 -B -c 'import json,sys
with open(sys.argv[1], encoding="utf-8") as src:
    c = json.load(src)
del c["packages"]["."]["exclude-paths"]
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    json.dump(c, dst)' \
	"$release_please_config" "$negative_config"
expect_failure 'root package must exclude core from its commits' \
	check_release_please_tagging "$negative_config" "$release_please"
python3 -B -c 'import json,sys
with open(sys.argv[1], encoding="utf-8") as src:
    c = json.load(src)
c["packages"]["."]["package-name"] = "golusoris"
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    json.dump(c, dst)' \
	"$release_please_config" "$negative_config"
expect_failure '. package must not set package-name' \
	check_release_please_tagging "$negative_config" "$release_please"
python3 -B -c 'import json,sys
with open(sys.argv[1], encoding="utf-8") as src:
    c = json.load(src)
c["packages"]["core"]["draft"] = False
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    json.dump(c, dst)' \
	"$release_please_config" "$negative_config"
expect_failure 'core package draft must be true' \
	check_release_please_tagging "$negative_config" "$release_please"
python3 -B -c 'import json,sys
with open(sys.argv[1], encoding="utf-8") as src:
    c = json.load(src)
c["packages"]["core"]["skip-github-release"] = True
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    json.dump(c, dst)' \
	"$release_please_config" "$negative_config"
expect_failure 'core skips its tag and release' \
	check_release_please_tagging "$negative_config" "$release_please"
python3 -B -c 'import json,sys
with open(sys.argv[1], encoding="utf-8") as src:
    c = json.load(src)
c["packages"]["core"]["tag-separator"] = "-"
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    json.dump(c, dst)' \
	"$release_please_config" "$negative_config"
expect_failure "core package tag-separator must be '/'" \
	check_release_please_tagging "$negative_config" "$release_please"
python3 -B -c 'import json,sys
with open(sys.argv[1], encoding="utf-8") as src:
    c = json.load(src)
c["packages"]["."]["include-v-in-tag"] = False
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    json.dump(c, dst)' \
	"$release_please_config" "$negative_config"
expect_failure '. package include-v-in-tag must be true' \
	check_release_please_tagging "$negative_config" "$release_please"
# rewrite_release_please_workflow mutates release-please.yml into negative fixture path.
rewrite_release_please_workflow() {
	rewrite_workflow_fixture "$release_please" "$negative" "$@"
}

rewrite_release_please_workflow '^    with:\n' '    with:\n      skip-github-release: true\n'
expect_failure 'release-please skips the tag and release step' \
	check_release_please_tagging "$release_please_config" "$negative"
rewrite_release_please_workflow '^    with:\n' '    with:\n      skip-github-release: "true"\n'
expect_failure 'release-please skips the tag and release step' \
	check_release_please_tagging "$release_please_config" "$negative"

rewrite_release_please_workflow '^(    uses: plurano/horistes/.*)@[0-9a-f]{40}$' '\1@main'
expect_failure 'release-please does not call the shared horistes workflow by commit' \
	check_release_please_tagging "$release_please_config" "$negative"
rewrite_release_please_workflow '^    uses: plurano/horistes/' '    uses: example/horistes/'
expect_failure 'release-please does not call the shared horistes workflow by commit' \
	check_release_please_tagging "$release_please_config" "$negative"
rewrite_release_please_workflow '^(    uses: plurano/horistes/.*@[0-9a-f]{39})[0-9a-f]$' '\1'
expect_failure 'release-please does not call the shared horistes workflow by commit' \
	check_release_please_tagging "$release_please_config" "$negative"
rewrite_release_please_workflow '^    (uses: plurano/horistes/.*)$' \
	'    # \1\n    uses: ./.github/workflows/release-please-local.yml'
expect_failure 'release-please does not call the shared horistes workflow by commit' \
	check_release_please_tagging "$release_please_config" "$negative"

rewrite_release_please_workflow '^      app_client_id: .*\n' ''
expect_failure 'release-please does not pass the release app id and key' \
	check_release_please_tagging "$release_please_config" "$negative"
rewrite_release_please_workflow '^      app_private_key: .*\n' ''
expect_failure 'release-please does not pass the release app id and key' \
	check_release_please_tagging "$release_please_config" "$negative"
rewrite_release_please_workflow '^    secrets:\n      app_private_key: .*\n' '    secrets: inherit\n'
expect_failure 'release-please does not pass the release app id and key' \
	check_release_please_tagging "$release_please_config" "$negative"
rewrite_release_please_workflow \
	'^(      app_client_id: .*\n)((?:      .*\n)*    secrets:\n)' '\2\1'
expect_failure 'release-please does not pass the release app id and key' \
	check_release_please_tagging "$release_please_config" "$negative"

rewrite_release_please_workflow '^      issues_permission: .*\n' ''
expect_failure 'release-please asks for the issues permission the release app lacks' \
	check_release_please_tagging "$release_please_config" "$negative"
rewrite_release_please_workflow '^      issues_permission: .*$' '      issues_permission: write'
expect_failure 'release-please asks for the issues permission the release app lacks' \
	check_release_please_tagging "$release_please_config" "$negative"

refuse_approval_change() {
	local reason="$1"
	shift
	rewrite_release_please_workflow "$@"
	expect_failure "$reason" check_release_please_tagging "$release_please_config" "$negative"
}

approval_pin='release-pr-ci does not call the shared horistes action by commit'
approval_input='release-pr-ci does not read prs_created from the shared workflow'
approval_step='^(      - uses: plurano/horistes/actions/release-pr-ci@)[0-9a-f]{40}$'
for ref in main v1; do
	refuse_approval_change "$approval_pin" "$approval_step" "\\1$ref"
done
refuse_approval_change "$approval_pin" \
	'^(      - uses: plurano/horistes/actions/release-pr-ci@[0-9a-f]{39})[0-9a-f]$' '\1'
refuse_approval_change "$approval_pin" "$approval_step" '      - uses: example/other@main'
refuse_approval_change "$approval_pin" "$approval_step" '\1main\n\g<0>'
refuse_approval_change "$approval_input" '^          expected: .*\n' ''
refuse_approval_change "$approval_input" '^          expected:' '          unused:'
refuse_approval_change "$approval_input" '^(          expected: .*)prs_created' '\1prs-created'
refuse_approval_change "$approval_input" "^(          expected: .*)'true'" "\\1'false'"
refuse_approval_change "$approval_input" '^(          expected: .*)$' '        env:\n\1'
refuse_approval_change "$approval_input" '^          expected:' '          # expected:'
refuse_approval_change "$approval_input" \
	'^(      - uses: .*\n)(        with:\n          repository: .*\n)(          expected: .*\n)' \
	'\1\2\3\1\2'

rewrite_release_please_workflow
check_release_please_tagging "$release_please_config" "$negative"
rewrite_release_please_workflow \
	'^(    with:\n(?:      .*\n)+)(    secrets:\n      app_private_key: .*\n)' '\2\1'
check_release_please_tagging "$release_please_config" "$negative"
rewrite_release_please_workflow '^(    uses: plurano/horistes/.*)$' '\1 # main'
check_release_please_tagging "$release_please_config" "$negative"
rewrite_release_please_workflow '^(          repository: .*\n)(          expected: .*\n)' '\2\1'
check_release_please_tagging "$release_please_config" "$negative"
rewrite_release_please_workflow "$approval_step" '\g<0> # pinned'
check_release_please_tagging "$release_please_config" "$negative"

printf 'release workflow policy tests passed\n'
