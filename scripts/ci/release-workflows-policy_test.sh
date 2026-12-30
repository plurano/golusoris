#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root
# shellcheck source=scripts/ci/lib/policy-test.sh
. "$repo_root/scripts/ci/lib/policy-test.sh"
policy_suite_init "golusoris-release-policy"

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
		'bash scripts/ci/release-depth-evidence.sh check "${GITHUB_REF_NAME}" "${GITHUB_SHA}"' \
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

# Compare the complete normalised release.yml text so no partial parser leaves a job or key unchecked.
# An intended edit of .github/workflows/release.yml changes this expected text in the same commit.
core_release_caller_expected="$suite_root/release-caller-expected.txt"
readonly core_release_caller_expected
cat >"$core_release_caller_expected" <<'EOF'
name: release
on:
  push:
    tags:
      - 'v*.*.*'
      - 'core/v*.*.*'
permissions:
  contents: read
concurrency:
  group: release-${{ github.ref }}
  cancel-in-progress: false
jobs:
  require-green-ci:
    uses: ./.github/workflows/require-green-ci.yml
    permissions:
      contents: read
      checks: read
      actions: read
    with:
      ref: ${{ github.sha }}
  apidiff:
    name: API compatibility summary
    if: ${{ startsWith(github.ref_name, 'v') }}
    runs-on: ubuntu-26.04
    timeout-minutes: 30
    permissions:
      contents: read
    outputs:
      section: ${{ steps.section.outputs.section }}
    steps:
      - uses: actions/checkout@<sha>
        with:
          ref: ${{ github.sha }}
          fetch-depth: 0
        env:
          GIT_HTTP_LOW_SPEED_LIMIT: "500000"
          GIT_HTTP_LOW_SPEED_TIME: "60"
      - uses: ./.github/actions/setup-go
      # apidiff type-checks every module, including the cgo ones.
      - name: Install cgo system libraries
        timeout-minutes: 15
        uses: ./.github/actions/install-cgo-libs
      - name: Install apidiff
        shell: bash
        run: |
          set -euo pipefail
          . tools/tool-versions.env
          bash "$GITHUB_WORKSPACE/scripts/ci/retry.sh" go install "github.com/joelanford/go-apidiff@${GO_COMPAT_TOOL_VERSION}"
      - name: Compose the API compatibility section
        id: section
        shell: bash
        env:
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
          RELEASE_TAG: ${{ github.ref_name }}
        run: |
          set -euo pipefail
          previous="$(scripts/ci/previous-published-release.sh "$RELEASE_TAG")"
          if [[ -z "$previous" ]]; then
            scripts/ci/release-notes-breaking.sh api none \
              --unavailable 'there is no earlier published release to compare with' \
              >"$RUNNER_TEMP/api-section.md"
          else
            # A checker error leaves no coverage line; the section then says the run did not finish.
            if ! GO_APIDIFF_BIN="$(go env GOPATH)/bin/go-apidiff" \
              scripts/ci/go-apidiff.sh "$previous" HEAD >"$RUNNER_TEMP/apidiff.txt" 2>&1; then
              echo '::warning::go-apidiff.sh did not finish; the release notes state that.'
            fi
            cat "$RUNNER_TEMP/apidiff.txt"
            scripts/ci/release-notes-breaking.sh api "$previous" \
              --apidiff "$RUNNER_TEMP/apidiff.txt" >"$RUNNER_TEMP/api-section.md"
          fi
          cat "$RUNNER_TEMP/api-section.md"
          echo "section=$(base64 -w0 <"$RUNNER_TEMP/api-section.md")" >>"$GITHUB_OUTPUT"
  depth-evidence:
    name: Depth evidence for a minor or major release
    runs-on: ubuntu-26.04
    timeout-minutes: 10
    permissions:
      contents: read
    steps:
      - uses: actions/checkout@<sha>
        with:
          ref: ${{ github.sha }}
          fetch-depth: 0
          persist-credentials: false
        env:
          GIT_HTTP_LOW_SPEED_LIMIT: "500000"
          GIT_HTTP_LOW_SPEED_TIME: "60"
      - name: Require e2e, upgrade and dogfood evidence for the released range
        shell: bash
        env:
          GITHUB_REF_NAME: ${{ github.ref_name }}
        run: bash scripts/ci/release-depth-evidence.sh check "${GITHUB_REF_NAME}" "${GITHUB_SHA}"
  release-build:
    name: GoReleaser
    needs: [require-green-ci, apidiff, depth-evidence]
    if: ${{ !cancelled() && startsWith(github.ref_name, 'v') && needs.require-green-ci.result == 'success' && needs.depth-evidence.result == 'success' }}
    uses: ./.github/workflows/release-build.yml
    permissions:
      contents: write
      id-token: write
      attestations: write
      artifact-metadata: write
    with:
      api-result: ${{ needs.apidiff.result }}
      api-section: ${{ needs.apidiff.outputs.section }}
  publish-core:
    name: Publish core release
    needs: [require-green-ci, depth-evidence]
    if: ${{ startsWith(github.ref_name, 'core/v') }}
    runs-on: ubuntu-26.04
    timeout-minutes: 10
    permissions:
      contents: write
    steps:
      - uses: actions/checkout@<sha>
        with:
          ref: ${{ github.sha }}
          persist-credentials: false
        env:
          GIT_HTTP_LOW_SPEED_LIMIT: "500000"
          GIT_HTTP_LOW_SPEED_TIME: "60"
      - name: Publish verified immutable core release
        shell: bash
        env:
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
          RELEASE_TAG: ${{ github.ref_name }}
          SOURCE_SHA: ${{ github.sha }}
        run: bash scripts/ci/publish-core-release.sh "$RELEASE_TAG" "$SOURCE_SHA"
EOF

core_release_caller_check="$suite_root/core-release-caller-check.py"
readonly core_release_caller_check
cat >"$core_release_caller_check" <<'PY'
from itertools import islice
import re
import sys

MAX_LINES = 20000
USES_RE = re.compile(
    r"^(?P<indent> *)- uses: "
    r"(?P<action>[A-Za-z0-9_-][A-Za-z0-9_.-]*(?:/[A-Za-z0-9_.-]+)+)"
    r"@(?P<sha>[0-9a-f]{40})(?: # v\S+)?$"
)


class PolicyError(Exception):
    """Workflow policy check failure."""


def report(message, path):
    """Exit non-zero with one policy failure message naming the workflow path."""
    sys.exit(f"{message}: {path}")


def read_raw_text(path):
    """Read up to MAX_LINES + 1 physical lines without translating carriage returns."""
    with open(path, encoding="utf-8", newline="") as handle:
        return "".join(islice(handle, MAX_LINES + 1))


def split_raw_lines(text):
    """Split text on LF while preserving CR and enforcing the 20000-line ceiling."""
    if not text:
        return []
    body = text[:-1] if text.endswith("\n") else text
    lines = body.split("\n", MAX_LINES)
    if len(lines) > MAX_LINES:
        raise PolicyError("release workflow exceeds 20000 lines")
    return lines


def normalise_uses(line, digests):
    """Replace commit-pinned step uses digests with <sha> and reject mixed pins."""
    match = USES_RE.fullmatch(line)
    if match is None:
        return line
    action = match["action"]
    sha = match["sha"]
    previous = digests.setdefault(action, sha)
    if previous != sha:
        raise PolicyError(f"release caller pins {action} to multiple digests")
    return f"{match['indent']}- uses: {action}@<sha>"


def check_line_characters(lineno, line):
    """Reject carriage returns, tabs, and characters outside printable ASCII."""
    if "\r" in line:
        raise PolicyError(f"release workflow contains a carriage return at line {lineno}")
    if "\t" in line:
        raise PolicyError(f"release workflow contains a tab at line {lineno}")
    # YAML parsers end a line at U+0085, U+2028 and U+2029, so a comment could hide one.
    if not (line.isascii() and line.isprintable()):
        raise PolicyError(
            f"release workflow contains a character outside printable ASCII at line {lineno}"
        )


def skip_comment(lineno, stripped, indent, in_jobs, comment_line):
    """Classify comments, enforcing job-step comment rules once jobs: begins."""
    # Safe before jobs:: YAML ignores comments outside block scalars, and exact comparison of non-comment lines forbids opening one.
    if not in_jobs:
        return stripped.startswith("#"), 0
    if indent <= 4 and stripped.startswith("#"):
        return True, comment_line or lineno
    if comment_line and indent >= 8:
        raise PolicyError(
            f"release workflow has a comment inside a job step at line {comment_line}"
        )
    return False, 0


def normalise(text, *, allow_placeholder=False):
    """Normalise workflow text into [(lineno, line), ...] and total physical line count."""
    raw_lines = split_raw_lines(text)
    kept = []
    digests = {}
    last_line = ""
    in_jobs = False
    comment_line = 0
    for lineno, line in enumerate(raw_lines[:MAX_LINES], start=1):
        check_line_characters(lineno, line)
        if not allow_placeholder and "<sha>" in line:
            raise PolicyError(
                f"release workflow contains the placeholder <sha> at line {lineno}"
            )
        # A blank line after a trailing backslash changes the shell command.
        stripped = line.lstrip(" ")
        if not stripped and not last_line.endswith("\\"):
            continue
        skip, comment_line = skip_comment(
            lineno, stripped, len(line) - len(stripped), in_jobs, comment_line
        )
        if skip:
            continue
        if line == "jobs:":
            in_jobs = True
        last_line = normalise_uses(line, digests)
        kept.append((lineno, last_line))
    return kept, len(raw_lines)


def compare(actual, total_lines, expected):
    """Return the first line-difference message against expected, or None."""
    limit = min(len(actual), len(expected), MAX_LINES)
    for index in range(limit):
        lineno, got = actual[index]
        want = expected[index]
        if got != want:
            return (
                "release caller differs from the expected workflow: "
                f"expected {want}, got {got} (line {lineno})"
            )
    if len(actual) > len(expected):
        lineno, got = actual[len(expected)]
        return (
            "release caller differs from the expected workflow: "
            f"expected end of file, got {got} (line {lineno})"
        )
    if len(actual) < len(expected):
        want = expected[len(actual)]
        return (
            "release caller differs from the expected workflow: "
            f"expected {want}, got end of file (line {total_lines + 1})"
        )
    return None


def main():
    """Normalise actual and expected workflow texts, compare them, and report errors."""
    workflow_path = sys.argv[1]
    expected_path = sys.argv[2]
    try:
        actual, total_lines = normalise(read_raw_text(workflow_path))
    except PolicyError as err:
        report(str(err), workflow_path)
    try:
        expected_kept, _ = normalise(
            read_raw_text(expected_path), allow_placeholder=True
        )
    except PolicyError as err:
        report(str(err), expected_path)
    expected = [line for _, line in expected_kept[:MAX_LINES]]
    mismatch = compare(actual, total_lines, expected)
    if mismatch is not None:
        report(mismatch, workflow_path)


main()
PY

# check_core_release_caller verifies that release.yml matches the complete expected caller workflow.
check_core_release_caller() {
	python3 -B "$core_release_caller_check" "$1" "$core_release_caller_expected"
}

# build_core_caller_base builds the standalone core caller fixture from the expected workflow text.
build_core_caller_base() {
	local expected_path="$1"
	local dst_path="$2"
	python3 -B -c 'import re
import sys

pin = "3333333333333333333333333333333333333333"
with open(sys.argv[1], encoding="utf-8") as src:
    text = src.read()
text, digests = re.subn(r"@<sha>", f"@{pin} # v99.1.0", text)
if digests != 3:
    sys.exit(f"expected 3 @<sha> placeholders, replaced {digests}")
text, jobs = re.subn(
    r"^  depth-evidence:$",
    "  # Depth gate comment.\n\n  depth-evidence:",
    text,
    flags=re.MULTILINE,
)
if jobs != 1:
    sys.exit(f"expected 1 depth-evidence job header, replaced {jobs}")
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    dst.write("# Core caller fixture header.\n\n" + text)' "$expected_path" "$dst_path"
}

# rewrite_live_caller_accepted copies release.yml with rotated checkout pins, # v98, and a comment and blank line.
rewrite_live_caller_accepted() {
	local src_path="$1"
	local dst_path="$2"
	python3 -B -c 'import re
import sys


def rotate_checkout(match):
    """Replace an actions/checkout digest with a distinct digest and # v98."""
    old_sha = match.group(2)
    new_sha = "4" * 40 if old_sha != "4" * 40 else "5" * 40
    return f"{match.group(1)}{new_sha} # v98"


with open(sys.argv[1], encoding="utf-8") as src:
    text = src.read()
text, digests = re.subn(
    r"^( *- uses: actions/checkout@)([0-9a-f]{40})(?: # v\S+)?$",
    rotate_checkout,
    text,
    flags=re.MULTILINE,
)
if digests < 1:
    sys.exit("expected actions/checkout pins in live release workflow")
text, jobs = re.subn(
    r"^  depth-evidence:$",
    "  # Live caller comment.\n\n  depth-evidence:",
    text,
    flags=re.MULTILINE,
)
if jobs != 1:
    sys.exit(f"expected 1 depth-evidence job header, replaced {jobs}")
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    dst.write(text)' "$src_path" "$dst_path"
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

# Tag creation must remain possible, but no existing core release tag may move.
jq -e '
	.target == "tag" and .enforcement == "active" and .bypass_actors == [] and
	.conditions.ref_name == {"include":["refs/tags/core/v*"],"exclude":[]} and
	([.rules[].type] | sort) == ["deletion","update"] and
	any(.rules[]; .type == "update" and .parameters.update_allows_fetch_and_merge == false)
' "$repo_root/.github/rulesets/core-release-tags.json" >/dev/null || {
	echo "core release tags must reject updates and deletion" >&2
	exit 1
}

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
expect_failure_matching 'missing or invalid digest' env ARTIFACTS_JSON="$receipt" \
	EXPECTED_IMAGE_REF='ghcr.io/acme/app:v9.9.9' node "$parser"
printf '[{"name":"ghcr.io/acme/app:v1.2.3","type":"Docker Image","extra":{"Digest":"%s"}},{"name":"ghcr.io/acme/app:v1.2.3","type":"Docker Manifest","extra":{"Digest":"%s"}}]\n' \
	"$digest_a" "$digest_b" >"$receipt"
expect_failure_matching 'ambiguous digests' env ARTIFACTS_JSON="$receipt" \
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
expect_failure_matching 'does not match the workflow event SHA' run_rebuild_resolver \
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
expect_failure_matching 'release tag no longer exists' run_tag_binding \
	"$tag_repo" 'v9.9.9' "$tag_sha" "$tag_binding"
printf 'moved tag\n' >>"$tag_repo/input.txt"
git -C "$tag_repo" add input.txt
git -C "$tag_repo" commit -qm 'test: move release tag fixture'
git -C "$tag_repo" tag --no-sign -f -a -m 'moved release fixture' 'v1.2.3' >/dev/null
git -C "$tag_repo" push -q --force origin refs/tags/v1.2.3
expect_failure_matching 'release tag no longer resolves to the event commit' run_tag_binding \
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
expect_failure_matching 'valid OCI tag' run_oci_tag_validator \
	'v1.2.3+build.5' "$oci_validator"
expect_failure_matching 'valid OCI tag' run_oci_tag_validator \
	"$overlong_oci_tag" "$oci_validator"

negative="$suite_root/negative.yml"
sed '/^on:$/a\  workflow_dispatch:' "$release_build" >"$negative"
expect_failure_matching 'ref-ambiguous workflow_dispatch' check_tag_release "$negative"
sed '/Validate canonical release tag/d' "$release_go" >"$negative"
expect_failure_matching 'canonical-tag failure gate' check_release_go "$negative"
sed '/Publish verified immutable release/d' "$release_build" >"$negative"
expect_failure_matching 'publication contract' check_root_release "$negative"
sed '/release_smoke\.py/d' "$release_build" >"$negative"
expect_failure_matching 'release_smoke.py' check_root_release "$negative"
# Move the smoke step to the end of the file, after publication.
awk '/^      - name: Smoke-run the release binaries/ { held = 1; buf = $0 "\n"; next }
	held && /^      - name: / { held = 0 } held { buf = buf $0 "\n"; next } { print } END { printf "%s", buf }' \
	"$release_build" >"$negative"
expect_failure_matching 'publishes before its smoke run' check_root_release "$negative"
negative_isolated="$suite_root/negative-isolated.yml"
cp "$release_build" "$negative_isolated"
sed -i '/Run GoReleaser/i\      - uses: actions/download-artifact@v4' "$negative_isolated"
expect_failure_matching 'actions/download-artifact' check_isolated_release_build "$negative_isolated"
negative_caller="$suite_root/negative-caller.yml"
cp "$release" "$negative_caller"
printf '\n      - uses: actions/attest-build-provenance@v4\n' >>"$negative_caller"
expect_failure_matching 'release caller must not attest provenance' check_release_caller "$negative_caller"
negative_depth="$suite_root/negative-depth.yml"
sed 's/needs: \[require-green-ci, apidiff, depth-evidence\]/needs: [require-green-ci, apidiff]/' "$release" >"$negative_depth"
expect_failure_matching 'release caller lacks contract' check_release_caller "$negative_depth"
sed "s/ && needs.depth-evidence.result == 'success'//" "$release" >"$negative_depth"
expect_failure_matching 'release caller lacks contract' check_release_caller "$negative_depth"
core_caller_base="$suite_root/core-caller-base.yml"
readonly core_caller_base
build_core_caller_base "$core_release_caller_expected" "$core_caller_base"
check_core_release_caller "$core_caller_base"

negative_core="$suite_root/negative-core.yml"
awk '/^  publish-core:$/ { skip = 1; next } skip && /^  [a-z]/ { skip = 0 } !skip { print }' \
	"$core_caller_base" >"$negative_core"
expect_failure_matching 'release caller differs from the expected workflow: expected   publish-core:, got end of file' \
	check_core_release_caller "$negative_core"
awk '/^  publish-core:$/ { in_core = 1 } in_core && /^  [a-z]/ && !/^  publish-core:$/ { in_core = 0 } in_core && /^    needs:/ { sub(/require-green-ci, */, "") } { print }' \
	"$core_caller_base" >"$negative_core"
expect_failure_matching 'release caller differs from the expected workflow: expected     needs: [require-green-ci, depth-evidence], got     needs: [depth-evidence]' \
	check_core_release_caller "$negative_core"
awk '/^  publish-core:$/ { in_core = 1 } in_core && /^  [a-z]/ && !/^  publish-core:$/ { in_core = 0 } in_core && /^    needs:/ { sub(/, *depth-evidence/, "") } { print }' \
	"$core_caller_base" >"$negative_core"
expect_failure_matching 'release caller differs from the expected workflow: expected     needs: [require-green-ci, depth-evidence], got     needs: [require-green-ci]' \
	check_core_release_caller "$negative_core"
awk '/^  release-build:$/ { in_rb = 1 } in_rb && /^  [a-z]/ && !/^  release-build:$/ { in_rb = 0 } in_rb && /^    if:/ { sub(/startsWith\(github\.ref_name, '\''v'\''\) && /, "") } { print }' \
	"$core_caller_base" >"$negative_core"
# shellcheck disable=SC2016 # Match literal GitHub expression in workflow YAML.
expect_failure_matching 'release caller differs from the expected workflow: expected     if: ${{ !cancelled()' \
	check_core_release_caller "$negative_core"
awk '/^  require-green-ci:$/ { print; print "    if: ${{ startsWith(github.ref_name, '\''v'\'') }}"; next } { print }' \
	"$core_caller_base" >"$negative_core"
# shellcheck disable=SC2016 # Match literal GitHub expression in workflow YAML.
expect_failure_matching "release caller differs from the expected workflow: expected     uses: ./.github/workflows/require-green-ci.yml, got     if: \${{ startsWith(github.ref_name, 'v') }}" \
	check_core_release_caller "$negative_core"
awk '/^  publish-core:$/ { in_core = 1 } in_core && /^  [a-z]/ && !/^  publish-core:$/ { in_core = 0 } in_core && /^      contents: write$/ { print; print "      id-token: write"; next } { print }' \
	"$core_caller_base" >"$negative_core"
expect_failure_matching 'release caller differs from the expected workflow: expected     steps:, got       id-token: write' \
	check_core_release_caller "$negative_core"
awk '/^  publish-core:$/ { in_core = 1 } in_core && /^  [a-z]/ && !/^  publish-core:$/ { in_core = 0 } in_core && /persist-credentials: false/ { next } { print }' \
	"$core_caller_base" >"$negative_core"
expect_failure_matching 'release caller differs from the expected workflow: expected           persist-credentials: false, got         env:' \
	check_core_release_caller "$negative_core"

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

expect_failure_matching 'fixture expected one match' \
	rewrite_workflow_fixture "$core_caller_base" "$negative_core" '^no-such-workflow-line:$' 'unused: true'
expect_failure_matching 'fixture expected one match' \
	rewrite_workflow_fixture "$core_caller_base" "$negative_core" 'actions/checkout@' 'actions/other@'

six_space_base="$suite_root/six-space-tag-comment.yml"
rewrite_workflow_fixture "$core_caller_base" "$six_space_base" \
	"^      - 'core/v\\*\\.\\*\\.\\*'$" \
	"      # Fixture tag comment.\n      - 'core/v*.*.*'"
check_core_release_caller "$six_space_base"

six_space_changed="$suite_root/six-space-tag-comment-changed.yml"
rewrite_workflow_fixture "$six_space_base" "$six_space_changed" \
	'^      # Fixture tag comment\.$' \
	'      # Core tags publish their draft page without moving releases/latest.'
check_core_release_caller "$six_space_changed"

six_space_deleted="$suite_root/six-space-tag-comment-deleted.yml"
rewrite_workflow_fixture "$six_space_base" "$six_space_deleted" \
	'^      # Fixture tag comment\.\n' ''
check_core_release_caller "$six_space_deleted"

indent_eight_header="$suite_root/indent-eight-comment-before-jobs.yml"
rewrite_workflow_fixture "$release" "$indent_eight_header" \
	'^jobs:$' \
	'        # Indent-eight header note.\njobs:'
check_core_release_caller "$indent_eight_header"

indent_two_then_eight_header="$suite_root/indent-two-then-eight-comment-before-jobs.yml"
rewrite_workflow_fixture "$release" "$indent_two_then_eight_header" \
	'^jobs:$' \
	'  # Indent-two header note.\n        # Indent-eight header note.\njobs:'
check_core_release_caller "$indent_two_then_eight_header"

# refuse_core_caller_change mutates core_caller_base and asserts check_core_release_caller fails with reason.
refuse_core_caller_change() {
	local reason="$1"
	shift
	rewrite_workflow_fixture "$core_caller_base" "$negative_core" "$@"
	expect_failure_matching "$reason" check_core_release_caller "$negative_core"
}

refuse_core_caller_change 'release caller differs from the expected workflow: expected on:, got on: [push]' \
	'^on:$' 'on: [push]'
refuse_core_caller_change 'release caller differs from the expected workflow: expected permissions:, got on:' \
	"^      - 'core/v\\*\\.\\*\\.\\*'$" "      - 'core/v*.*.*'\non:\n  workflow_dispatch:"
refuse_core_caller_change 'release caller differs from the expected workflow: expected   push:, got     push:' \
	'^  push:$' '    push:'
refuse_core_caller_change 'release caller differs from the expected workflow: expected permissions:, got   push:' \
	"^      - 'core/v\\*\\.\\*\\.\\*'$" "      - 'core/v*.*.*'\n  push:"
refuse_core_caller_change 'release caller differs from the expected workflow: expected   push:, got   workflow_dispatch:' \
	'^on:$' "on:\n  workflow_dispatch:"
refuse_core_caller_change 'release caller differs from the expected workflow: expected     tags:, got   tags:' \
	'^    tags:$' '  tags:'
refuse_core_caller_change "release caller differs from the expected workflow: expected       - 'core/v*.*.*', got     tags:" \
	"^      - 'v\\*\\.\\*\\.\\*'$" "      - 'v*.*.*'\n    tags:"
refuse_core_caller_change 'release caller differs from the expected workflow: expected     tags:, got     branches:' \
	'^  push:$' "  push:\n    branches:"
refuse_core_caller_change "release caller differs from the expected workflow: expected       - 'core/v*.*.*', got         - 'core/v*.*.*'" \
	"^      - 'core/v\\*\\.\\*\\.\\*'$" "        - 'core/v*.*.*'"
refuse_core_caller_change "release caller differs from the expected workflow: expected     tags:, got       - 'v*.*.*'" \
	'^    tags:\n' ''
refuse_core_caller_change "release caller differs from the expected workflow: expected       - 'core/v*.*.*', got       tag: 'core/v*.*.*'" \
	"^      - 'core/v\\*\\.\\*\\.\\*'$" "      tag: 'core/v*.*.*'"
refuse_core_caller_change "release caller differs from the expected workflow: expected       - 'core/v*.*.*', got permissions:" \
	"^      - 'core/v\\*\\.\\*\\.\\*'\n" ''
refuse_core_caller_change "release caller differs from the expected workflow: expected permissions:, got       - 'other/v*.*.*'" \
	"^      - 'core/v\\*\\.\\*\\.\\*'$" "      - 'core/v*.*.*'\n      - 'other/v*.*.*'"
refuse_core_caller_change 'release caller differs from the expected workflow: expected permissions:, got     branches:' \
	"^      - 'core/v\\*\\.\\*\\.\\*'$" "      - 'core/v*.*.*'\n    branches:\n      - main"
refuse_core_caller_change 'release caller differs from the expected workflow: expected jobs:, got   jobs:' \
	'^jobs:$' '  jobs:'
refuse_core_caller_change 'release caller differs from the expected workflow: expected jobs:, got jobs: # x' \
	'^jobs:$' 'jobs: # x'
refuse_core_caller_change 'release caller differs from the expected workflow: expected             # A checker error leaves no coverage line; the section then says the run did not finish., got             # Changed comment inside run block.' \
	'^            # A checker error leaves no coverage line.*$' \
	'            # Changed comment inside run block.'
refuse_core_caller_change 'release caller differs from the expected workflow: expected       - '\''core/v*.*.*'\'', got       - "core/v*.*.*"' \
	"^      - 'core/v\\*\\.\\*\\.\\*'$" '      - "core/v*.*.*"'

python3 -B -c 'import sys
with open(sys.argv[1], encoding="utf-8") as src:
    body = src.read()
pad = 20000 - len(body.splitlines())
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    dst.write("# line\n" * pad + body)' "$core_caller_base" "$negative_core"
check_core_release_caller "$negative_core"
python3 -B -c 'import sys
with open(sys.argv[1], encoding="utf-8") as src:
    body = src.read()
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    dst.write("# line\n" * 20001 + body)' "$core_caller_base" "$negative_core"
expect_failure_matching 'release workflow exceeds 20000 lines' check_core_release_caller "$negative_core"
refuse_core_caller_change 'release workflow contains a tab' \
	'^  contents: read$' '\tcontents: read'
refuse_core_caller_change 'release workflow contains a carriage return' \
	'^name: release$' 'name: release\r'
refuse_core_caller_change 'release caller differs from the expected workflow: expected   require-green-ci:, got     stray: true' \
	'^jobs:$' "jobs:\n    stray: true"
refuse_core_caller_change 'release caller differs from the expected workflow: expected     uses: ./.github/workflows/require-green-ci.yml, got   extra-job: {}' \
	'^  require-green-ci:$' "  require-green-ci:\n  extra-job: {}"
# shellcheck disable=SC2016 # Match literal runtime variables in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected end of file, got   extra-job:' \
	'^(        run: bash scripts/ci/publish-core-release\.sh "\$RELEASE_TAG" "\$SOURCE_SHA")$' \
	'\1\n  extra-job:\n    runs-on: ubuntu-26.04\n    steps:\n      - run: echo extra'
# shellcheck disable=SC2016 # Match literal runtime variables in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected end of file, got   rogue:' \
	'^(        run: bash scripts/ci/publish-core-release\.sh "\$RELEASE_TAG" "\$SOURCE_SHA")$' \
	'\1\n  rogue:\n    runs-on: ubuntu-26.04\n    "permissions": write-all\n    steps:\n      - run: echo rogue'
refuse_core_caller_change 'release caller differs from the expected workflow: expected     name: Publish core release, got     runs-on: self-hosted' \
	'^  publish-core:$' "  publish-core:\n    runs-on: self-hosted\n  publish-core:"
awk '/^  require-green-ci:$/ { skip = 1; next } skip && /^  [a-z]/ { skip = 0 } !skip { print }' \
	"$core_caller_base" >"$negative_core"
expect_failure_matching 'release caller differs from the expected workflow: expected   require-green-ci:, got   apidiff:' \
	check_core_release_caller "$negative_core"
awk '/^  depth-evidence:$/ { skip = 1; next } skip && /^  [a-z]/ { skip = 0 } !skip { print }' \
	"$core_caller_base" >"$negative_core"
expect_failure_matching 'release caller differs from the expected workflow: expected   depth-evidence:, got   release-build:' \
	check_core_release_caller "$negative_core"
awk '/^  release-build:$/ { skip = 1; next } skip && /^  [a-z]/ { skip = 0 } !skip { print }' \
	"$core_caller_base" >"$negative_core"
expect_failure_matching 'release caller differs from the expected workflow: expected   release-build:, got   publish-core:' \
	check_core_release_caller "$negative_core"

refuse_core_caller_change 'release caller differs from the expected workflow: expected     uses: ./.github/workflows/require-green-ci.yml, got     needs: [apidiff]' \
	'^  require-green-ci:$' "  require-green-ci:\n    needs: [apidiff]"
refuse_core_caller_change 'release caller differs from the expected workflow: expected     uses: ./.github/workflows/require-green-ci.yml, got     needs: apidiff' \
	'^  require-green-ci:$' "  require-green-ci:\n    needs: apidiff"
refuse_core_caller_change 'release caller differs from the expected workflow: expected     name: Depth evidence for a minor or major release, got     needs: [apidiff]' \
	'^  depth-evidence:$' "  depth-evidence:\n    needs: [apidiff]"
refuse_core_caller_change 'release caller differs from the expected workflow: expected     name: Depth evidence for a minor or major release, got     needs: apidiff' \
	'^  depth-evidence:$' "  depth-evidence:\n    needs: apidiff"
refuse_core_caller_change 'release caller differs from the expected workflow: expected     uses: ./.github/workflows/require-green-ci.yml, got     continue-on-error: true' \
	'^  require-green-ci:$' "  require-green-ci:\n    continue-on-error: true"
refuse_core_caller_change 'release caller differs from the expected workflow: expected     uses: ./.github/workflows/require-green-ci.yml, got     "continue-on-error": true' \
	'^  require-green-ci:$' '  require-green-ci:\n    "continue-on-error": true'
refuse_core_caller_change 'release caller differs from the expected workflow: expected     uses: ./.github/workflows/require-green-ci.yml, got     "if":' \
	'^  require-green-ci:$' "  require-green-ci:\n    \"if\": \${{ startsWith(github.ref_name, 'v') }}"
refuse_core_caller_change 'release caller differs from the expected workflow: expected     uses: ./.github/workflows/require-green-ci.yml, got     if :' \
	'^  require-green-ci:$' "  require-green-ci:\n    if : \${{ startsWith(github.ref_name, 'v') }}"
refuse_core_caller_change 'release caller differs from the expected workflow: expected     name: Depth evidence for a minor or major release, got     if:' \
	'^  depth-evidence:$' "  depth-evidence:\n    if: \${{ startsWith(github.ref_name, 'v') }}"
refuse_core_caller_change 'release caller differs from the expected workflow: expected     name: Depth evidence for a minor or major release, got     "if":' \
	'^  depth-evidence:$' "  depth-evidence:\n    \"if\": \${{ startsWith(github.ref_name, 'v') }}"
refuse_core_caller_change 'release caller differs from the expected workflow: expected     name: Depth evidence for a minor or major release, got     if :' \
	'^  depth-evidence:$' "  depth-evidence:\n    if : \${{ startsWith(github.ref_name, 'v') }}"
refuse_core_caller_change 'release caller differs from the expected workflow: expected     name: Depth evidence for a minor or major release, got     continue-on-error: true' \
	'^  depth-evidence:$' "  depth-evidence:\n    continue-on-error: true"
refuse_core_caller_change 'release caller differs from the expected workflow: expected     name: Depth evidence for a minor or major release, got     "continue-on-error": true' \
	'^  depth-evidence:$' '  depth-evidence:\n    "continue-on-error": true'
refuse_core_caller_change 'release caller differs from the expected workflow: expected         shell: bash, got         if:' \
	'^      - name: Require e2e, upgrade and dogfood evidence for the released range$' \
	"      - name: Require e2e, upgrade and dogfood evidence for the released range\n        if: \${{ startsWith(github.ref_name, 'v') }}"
refuse_core_caller_change 'release caller differs from the expected workflow: expected         shell: bash, got         "if":' \
	'^      - name: Require e2e, upgrade and dogfood evidence for the released range$' \
	"      - name: Require e2e, upgrade and dogfood evidence for the released range\n        \"if\": \${{ startsWith(github.ref_name, 'v') }}"
refuse_core_caller_change 'release caller differs from the expected workflow: expected         shell: bash, got         if :' \
	'^      - name: Require e2e, upgrade and dogfood evidence for the released range$' \
	"      - name: Require e2e, upgrade and dogfood evidence for the released range\n        if : \${{ startsWith(github.ref_name, 'v') }}"
refuse_core_caller_change 'release caller differs from the expected workflow: expected         shell: bash, got         continue-on-error: true' \
	'^      - name: Require e2e, upgrade and dogfood evidence for the released range$' \
	"      - name: Require e2e, upgrade and dogfood evidence for the released range\n        continue-on-error: true"
refuse_core_caller_change 'release caller differs from the expected workflow: expected         shell: bash, got         "continue-on-error": true' \
	'^      - name: Require e2e, upgrade and dogfood evidence for the released range$' \
	'      - name: Require e2e, upgrade and dogfood evidence for the released range\n        "continue-on-error": true'
# shellcheck disable=SC2016 # Match literal runtime variable in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected         run: bash scripts/ci/release-depth-evidence.sh check "${GITHUB_REF_NAME}" "${GITHUB_SHA}", got         run: bash scripts/ci/release-depth-evidence.sh check "${GITHUB_REF_NAME}"' \
	'^(        run: bash scripts/ci/release-depth-evidence\.sh check "\$\{GITHUB_REF_NAME\}") "\$\{GITHUB_SHA\}"$' \
	'\1'
# shellcheck disable=SC2016 # Match literal runtime variable in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected         run: bash scripts/ci/release-depth-evidence.sh check "${GITHUB_REF_NAME}" "${GITHUB_SHA}", got         run: bash scripts/ci/release-depth-evidence.sh check "${GITHUB_REF_NAME}" "${GITHUB_SHA}" || true' \
	'^(        run: bash scripts/ci/release-depth-evidence\.sh check "\$\{GITHUB_REF_NAME\}" "\$\{GITHUB_SHA\}")$' \
	'\1 || true'
# shellcheck disable=SC2016 # Match literal runtime variable in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected   release-build:, got           || true' \
	'^(        run: bash scripts/ci/release-depth-evidence\.sh check "\$\{GITHUB_REF_NAME\}" "\$\{GITHUB_SHA\}")$' \
	'\1\n          || true'
# shellcheck disable=SC2016 # Match literal runtime variable in workflow YAML.
refuse_core_caller_change "release caller differs from the expected workflow: expected         run: bash scripts/ci/release-depth-evidence.sh check \"\${GITHUB_REF_NAME}\" \"\${GITHUB_SHA}\", got         run: bash scripts/ci/release-depth-evidence.sh check \"\${GITHUB_REF_NAME}\" \"\${GITHUB_SHA}\" \\" \
	'^(        run: bash scripts/ci/release-depth-evidence\.sh check "\$\{GITHUB_REF_NAME\}" "\$\{GITHUB_SHA\}")$' \
	'\1 \\\n          || true'
# shellcheck disable=SC2016 # Match literal runtime variable in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected         run: bash scripts/ci/release-depth-evidence.sh check "${GITHUB_REF_NAME}" "${GITHUB_SHA}", got         run: echo bash scripts/ci/release-depth-evidence.sh check "${GITHUB_REF_NAME}" "${GITHUB_SHA}"' \
	'^        run: (bash scripts/ci/release-depth-evidence\.sh .*)$' \
	'        run: echo \1'
# shellcheck disable=SC2016 # Match literal runtime variable in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected         run: bash scripts/ci/release-depth-evidence.sh check "${GITHUB_REF_NAME}" "${GITHUB_SHA}", got         run: >' \
	'^        run: (bash scripts/ci/release-depth-evidence\.sh .*)$' \
	'        run: >\n          \1'
# shellcheck disable=SC2016 # Match literal GitHub expression in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected       ref: ${{ github.sha }}, got       ref: main' \
	'^(  require-green-ci:\n(?:    .*\n)*?      ref:) \$\{\{ github\.sha \}\}$' \
	'\1 main'
# shellcheck disable=SC2016 # Match literal GitHub expression in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected           ref: ${{ github.sha }}, got           ref: main' \
	'^(  depth-evidence:\n(?:    .*\n)*?          ref:) \$\{\{ github\.sha \}\}$' \
	'\1 main'
# shellcheck disable=SC2016 # Match literal GitHub expression in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected   apidiff:, got       check-name: DCO' \
	'^(  require-green-ci:\n(?:    .*\n)*?      ref: \$\{\{ github\.sha \}\})$' \
	'\1\n      check-name: DCO'
refuse_core_caller_change 'release caller differs from the expected workflow: expected     uses: ./.github/workflows/require-green-ci.yml, got     uses: ./.github/workflows/other-gate.yml' \
	'^    uses: \./\.github/workflows/require-green-ci\.yml$' \
	'    uses: ./.github/workflows/other-gate.yml'
refuse_core_caller_change 'release caller differs from the expected workflow: expected     permissions:, got     uses: ./.github/workflows/other-gate.yml' \
	'^(    uses: \./\.github/workflows/require-green-ci\.yml)$' \
	'\1\n    uses: ./.github/workflows/other-gate.yml'
refuse_core_caller_change 'release caller differs from the expected workflow: expected       contents: read, got       contents: "write"' \
	'^(  depth-evidence:\n(?:    .*\n)*?      contents:) read$' \
	'\1 "write"'
refuse_core_caller_change 'release caller differs from the expected workflow: expected       contents: read, got       "contents": write' \
	'^(  depth-evidence:\n(?:    .*\n)*?      )contents: read$' \
	'\1"contents": write'
refuse_core_caller_change 'release caller differs from the expected workflow: expected     permissions:, got     permissions: &ro' \
	'^(  depth-evidence:\n(?:    .*\n)*?    permissions:)$' \
	'\1 &ro'
refuse_core_caller_change 'release caller differs from the expected workflow: expected     permissions:, got     permissions: {contents: read}' \
	'^(  depth-evidence:\n(?:    .*\n)*?    permissions:)\n      contents: read$' \
	'\1 {contents: read}'
refuse_core_caller_change 'release caller differs from the expected workflow: expected               --unavailable '\''there is no earlier published release to compare with'\'' \, got               # injected comment inside backslash continuation' \
	'^(            scripts/ci/release-notes-breaking\.sh api none \\)$' \
	'\1\n              # injected comment inside backslash continuation'
refuse_core_caller_change 'release caller differs from the expected workflow: expected               --unavailable '\''there is no earlier published release to compare with'\'' \, got ' \
	'^(            scripts/ci/release-notes-breaking\.sh api none \\)$' \
	'\1\n'
refuse_core_caller_change 'release workflow contains a character outside printable ASCII' \
	'^permissions:$' $'# note\xe2\x80\xa8env: {X: y}\npermissions:'
refuse_core_caller_change 'release caller differs from the expected workflow: expected   depth-evidence:, got      # indent-five comment' \
	'^  depth-evidence:$' \
	'     # indent-five comment\n  depth-evidence:'
# shellcheck disable=SC2016 # Match literal GitHub expression in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected     if: ${{ startsWith(github.ref_name, '\''v'\'') }}, got     strategy:' \
	'^(  apidiff:\n    name: [^\n]+)$' \
	'\1\n    strategy:\n      matrix:\n        shard: [1]'
refuse_core_caller_change 'release caller differs from the expected workflow: expected     steps:, got       contents: write' \
	'^(  apidiff:\n(?:    .*\n)*?    outputs:\n      section: [^\n]+)$' \
	'\1\n      contents: write'
refuse_core_caller_change 'release caller differs from the expected workflow: expected         env:, got           if: allowed' \
	'^(  depth-evidence:\n(?:    .*\n)*?          persist-credentials: false)$' \
	'\1\n          if: allowed'
# shellcheck disable=SC2016 # Match literal GitHub expression in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected     if: ${{ !cancelled()' \
	"^(    if: \\$\\{\\{ !cancelled\\(\\) && startsWith\\(github\\.ref_name, 'v'\\)[^\\n]*)\\}\\}$" \
	'\1 || true }}'
refuse_core_caller_change 'release caller differs from the expected workflow: expected       contents: read, got       contents: write' \
	'^(  apidiff:\n(?:    .*\n)*?      contents:) read$' '\1 write'
refuse_core_caller_change 'release caller differs from the expected workflow: expected     permissions:, got     permissions: write-all' \
	'^(  apidiff:\n(?:    .*\n)*?    permissions:)\n      contents: read$' '\1 write-all'
refuse_core_caller_change 'release caller differs from the expected workflow: expected jobs:, got env:' \
	'^jobs:$' 'env:\n  BASH_ENV: ./hook\n\njobs:'
refuse_core_caller_change 'release caller differs from the expected workflow: expected jobs:, got defaults:' \
	'^jobs:$' 'defaults:\n  run:\n    shell: sh\n\njobs:'
refuse_core_caller_change 'release caller differs from the expected workflow: expected   contents: read, got   contents: write' \
	'^  contents: read$' '  contents: write'
refuse_core_caller_change 'release caller differs from the expected workflow: expected permissions:, got permissions: write-all' \
	'^permissions:\n  contents: read$' 'permissions: write-all'
refuse_core_caller_change 'release caller differs from the expected workflow: expected       - uses: actions/checkout@<sha>, got       - uses: actions/checkout@v7 # v99.1.0' \
	'^(  depth-evidence:\n(?:    .*\n)*?      - uses: actions/checkout@)[0-9a-f]{40}( # v\S+)$' \
	'\1v7\2'
refuse_core_caller_change 'release caller differs from the expected workflow: expected       - uses: actions/checkout@<sha>, got       - uses: actions/checkout@' \
	'^(  depth-evidence:\n(?:    .*\n)*?      - uses: actions/checkout@[0-9a-f]{40}) # v\S+$' \
	'\1 # main'
refuse_core_caller_change 'release caller pins actions/checkout to multiple digests' \
	'^(  depth-evidence:\n(?:    .*\n)*?      - uses: actions/checkout@)[0-9a-f]{40}( # v\S+)$' \
	'\g<1>2222222222222222222222222222222222222222\2'
: >"$negative_core"
expect_failure_matching 'release caller differs from the expected workflow: expected name: release, got end of file' \
	check_core_release_caller "$negative_core"

# shellcheck disable=SC2016 # Match literal runtime variables in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected         run: bash scripts/ci/publish-core-release.sh "$RELEASE_TAG" "$SOURCE_SHA", got         run: echo bad' \
	'^(        run: bash scripts/ci/publish-core-release\.sh .*)$' \
	'        run: echo bad\n\1'
refuse_core_caller_change 'release caller differs from the expected workflow: expected       - uses: actions/checkout@<sha>, got       uses: extra' \
	'^(  publish-core:\n(?:    .*\n)*?    steps:)$' '\1\n      uses: extra'
refuse_core_caller_change 'release caller differs from the expected workflow: expected       - name: Publish verified immutable core release, got         - name: Publish verified immutable core release' \
	'^      (- name: Publish verified immutable core release)$' '        \1'
# shellcheck disable=SC2016 # Match literal runtime variables and expressions in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected           SOURCE_SHA: ${{ github.sha }}, got         run: bash scripts/ci/publish-core-release.sh "$RELEASE_TAG" "$SOURCE_SHA"' \
	'^(          SOURCE_SHA: \$\{\{ github\.sha \}\}\n)(        run: .*)$' '\2\n\1'
# shellcheck disable=SC2016 # Match literal GitHub expressions in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected           SOURCE_SHA: ${{ github.sha }}, got             SOURCE_SHA: ${{ github.sha }}' \
	'^          (SOURCE_SHA: \$\{\{ github\.sha \}\})$' '            \1'
refuse_core_caller_change 'release caller differs from the expected workflow: expected         env:, got           extra: 1' \
	'^(      - name: Publish verified immutable core release\n        shell: bash)$' \
	'\1\n          extra: 1'
refuse_core_caller_change 'release caller differs from the expected workflow: expected     permissions:, got       extra: 1' \
	'^(  publish-core:\n(?:    .*\n)*?    timeout-minutes: 10)$' '\1\n      extra: 1'
refuse_core_caller_change 'release caller differs from the expected workflow: expected       contents: write, got         contents: write' \
	'^(  publish-core:\n(?:    .*\n)*?    permissions:\n)      contents: write$' \
	'\1        contents: write'
# shellcheck disable=SC2016 # Match literal GitHub expression in workflow YAML.
refuse_core_caller_change "release caller differs from the expected workflow: expected     needs: [require-green-ci, depth-evidence], got     if: \${{ startsWith(github.ref_name, 'core/v') }}" \
	'^    needs: \[require-green-ci, depth-evidence\]\n' ''
refuse_core_caller_change 'release caller differs from the expected workflow: expected     needs: [require-green-ci, depth-evidence], got     needs: [require-green-ci, depth-evidence, apidiff]' \
	'^    needs: \[require-green-ci, depth-evidence\]$' \
	'    needs: [require-green-ci, depth-evidence, apidiff]'
refuse_core_caller_change 'release caller differs from the expected workflow: expected     name: Publish core release, got     continue-on-error: true' \
	'^  publish-core:$' "  publish-core:\n    continue-on-error: true"
refuse_core_caller_change 'release caller differs from the expected workflow: expected     timeout-minutes: 10, got     permissions:' \
	'^(  publish-core:\n(?:    .*\n)*?)    timeout-minutes: 10\n' '\1'
# shellcheck disable=SC2016 # Match literal GitHub expressions in workflow YAML.
refuse_core_caller_change "release caller differs from the expected workflow: expected     if: \${{ startsWith(github.ref_name, 'core/v') }}, got     if: \${{ startsWith(github.ref_name, 'v') }}" \
	"^    if: \\$\\{\\{ startsWith\\(github\\.ref_name, 'core/v'\\) \\}\\}$" \
	"    if: \${{ startsWith(github.ref_name, 'v') }}"
refuse_core_caller_change 'release caller differs from the expected workflow: expected     permissions:, got     steps:' \
	'^(  publish-core:\n(?:    .*\n)*?)    permissions:\n      contents: write\n' '\1'
refuse_core_caller_change 'release caller differs from the expected workflow: expected     name: Publish core release, got     env:' \
	'^  publish-core:$' "  publish-core:\n    env:\n      EXTRA: 1"
refuse_core_caller_change 'release caller differs from the expected workflow: expected       contents: write, got       contents: read' \
	'^(  publish-core:\n(?:    .*\n)*?    permissions:\n      contents:) write$' '\1 read'
refuse_core_caller_change 'release caller differs from the expected workflow: expected end of file, got       - run: echo extra' \
	'^(        run: bash scripts/ci/publish-core-release\.sh .*)$' \
	'\1\n      - run: echo extra'
refuse_core_caller_change 'release caller differs from the expected workflow: expected       - uses: actions/checkout@<sha>, got       - name: Publish verified immutable core release' \
	'^(  publish-core:\n(?:    .*\n)*?    steps:\n)(      - uses: .*\n        with:\n          ref: .*\n          persist-credentials: false\n        env:\n(?:          .*\n)+)(      - name: Publish verified immutable core release\n(?:        .*\n?)+)' \
	'\1\3\n\2'
refuse_core_caller_change 'release caller differs from the expected workflow: expected         with:, got         continue-on-error: true' \
	'^(  publish-core:\n(?:    .*\n)*?      - uses: actions/checkout@.*)$' \
	'\1\n        continue-on-error: true'
refuse_core_caller_change 'release caller pins actions/checkout to multiple digests' \
	'^(  publish-core:\n(?:    .*\n)*?      - uses: actions/checkout@)[0-9a-f]{40}( # v\S+)$' \
	'\g<1>0000000000000000000000000000000000000000\2'
refuse_core_caller_change 'release caller differs from the expected workflow: expected         with:, got         env:' \
	'^(  publish-core:\n(?:    .*\n)*?      - uses: .*\n)        with:\n          ref: .*\n          persist-credentials: false\n' \
	'\1'
# shellcheck disable=SC2016 # Match literal GitHub expressions in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected           ref: ${{ github.sha }}, got           ref: ${{ github.ref }}' \
	'^(  publish-core:\n(?:    .*\n)*?        with:\n          ref:) \$\{\{ github\.sha \}\}$' \
	'\1 ${{ github.ref }}'
refuse_core_caller_change 'release caller differs from the expected workflow: expected         env:, got           fetch-depth: 0' \
	'^(  publish-core:\n(?:    .*\n)*?          persist-credentials: false)$' \
	'\1\n          fetch-depth: 0'
refuse_core_caller_change 'release caller differs from the expected workflow: expected       - name: Publish verified immutable core release, got           BASH_ENV: ./hook' \
	'^(  publish-core:\n(?:    .*\n)*?          GIT_HTTP_LOW_SPEED_TIME: "60")$' \
	'\1\n          BASH_ENV: ./hook'
refuse_core_caller_change 'release caller differs from the expected workflow: expected         shell: bash, got         continue-on-error: true' \
	'^      - name: Publish verified immutable core release$' \
	"      - name: Publish verified immutable core release\n        continue-on-error: true"
refuse_core_caller_change 'release caller differs from the expected workflow: expected         shell: bash, got         if: true' \
	'^      - name: Publish verified immutable core release$' \
	"      - name: Publish verified immutable core release\n        if: true"
# shellcheck disable=SC2016 # Match literal runtime variables in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected         run: bash scripts/ci/publish-core-release.sh "$RELEASE_TAG" "$SOURCE_SHA", got         run: echo scripts/ci/publish-core-release.sh' \
	'^        run: bash scripts/ci/publish-core-release\.sh "\$RELEASE_TAG" "\$SOURCE_SHA"$' \
	'        run: echo scripts/ci/publish-core-release.sh'
# shellcheck disable=SC2016 # Match literal runtime variables in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected         run: bash scripts/ci/publish-core-release.sh "$RELEASE_TAG" "$SOURCE_SHA", got         run: bash scripts/ci/publish-core-release.sh "$RELEASE_TAG" "$SOURCE_SHA" || true' \
	'^(        run: bash scripts/ci/publish-core-release\.sh "\$RELEASE_TAG" "\$SOURCE_SHA")$' \
	'\1 || true'
# shellcheck disable=SC2016 # Match literal runtime variables and expressions in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected         run: bash scripts/ci/publish-core-release.sh "$RELEASE_TAG" "$SOURCE_SHA", got         run: bash scripts/ci/publish-core-release.sh "${{ github.ref_name }}" "$SOURCE_SHA"' \
	'^        run: bash scripts/ci/publish-core-release\.sh "\$RELEASE_TAG" "\$SOURCE_SHA"$' \
	'        run: bash scripts/ci/publish-core-release.sh "${{ github.ref_name }}" "$SOURCE_SHA"'
# shellcheck disable=SC2016 # Match literal runtime variables in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected         env:, got         run: bash scripts/ci/publish-core-release.sh "$RELEASE_TAG" "$SOURCE_SHA"' \
	'^(      - name: Publish verified immutable core release\n        shell: bash\n)        env:\n(?:          .*\n)+' \
	'\1'
# shellcheck disable=SC2016 # Match literal runtime variables and expressions in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected           SOURCE_SHA: ${{ github.sha }}, got         run: bash scripts/ci/publish-core-release.sh "$RELEASE_TAG" "$SOURCE_SHA"' \
	'^          SOURCE_SHA: \$\{\{ github\.sha \}\}\n' ''
# shellcheck disable=SC2016 # Match literal GitHub expressions in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected           SOURCE_SHA: ${{ github.sha }}, got           SOURCE_SHA: ${{ github.ref }}' \
	'^          SOURCE_SHA: \$\{\{ github\.sha \}\}$' \
	'          SOURCE_SHA: ${{ github.ref }}'
# shellcheck disable=SC2016 # Match literal runtime variables in workflow YAML.
refuse_core_caller_change 'release caller differs from the expected workflow: expected         run: bash scripts/ci/publish-core-release.sh "$RELEASE_TAG" "$SOURCE_SHA", got           POLL_ATTEMPTS: 1' \
	'^(          SOURCE_SHA: \$\{\{ github\.sha \}\})$' \
	'\1\n          POLL_ATTEMPTS: 1'

new_pin='1111111111111111111111111111111111111111'
rewrite_workflow_fixture "$core_caller_base" "$negative_core" \
	'^(  apidiff:\n(?:    .*\n)*?      - uses: actions/checkout@)[0-9a-f]{40} # v\S+$' "\\g<1>$new_pin # v8.1.0" \
	'^(  depth-evidence:\n(?:    .*\n)*?      - uses: actions/checkout@)[0-9a-f]{40} # v\S+$' "\\g<1>$new_pin" \
	'^(  publish-core:\n(?:    .*\n)*?      - uses: actions/checkout@)[0-9a-f]{40} # v\S+$' "\\g<1>$new_pin # v8.1.0" \
	'^  depth-evidence:$' '  # Extra indent-2 note.\n\n    # Extra indent-4 note.\n  depth-evidence:'
check_core_release_caller "$negative_core"

live_accepted="$suite_root/live-accepted.yml"
rewrite_live_caller_accepted "$release" "$live_accepted"
check_core_release_caller "$live_accepted"

rewrite_workflow_fixture "$core_caller_base" "$negative_core" \
	'^      - name: Compose the API compatibility section$' \
	'  # Section step follows the go-apidiff install run block.\n      - name: Compose the API compatibility section'
check_core_release_caller "$negative_core"
refuse_core_caller_change 'release workflow has a comment inside a job step' \
	'^      - name: Publish verified immutable core release$' \
	'      - name: Publish verified immutable core release\n  # step comment\n'
refuse_core_caller_change 'release workflow contains the placeholder <sha>' \
	'^(  publish-core:\n(?:    .*\n)*?      - uses: actions/checkout@)[0-9a-f]{40} # v\S+$' \
	'\1<sha>'
# shellcheck disable=SC2016 # Match literal runtime variables in workflow YAML.
sed '/"$remote_sha" != "$SOURCE_SHA"/d' "$release_go" >"$negative"
# shellcheck disable=SC2016 # Match literal runtime variables in workflow YAML.
expect_failure_matching '"$remote_sha" != "$SOURCE_SHA"' check_release_go "$negative"
sed -E 's/version: v\$\{\{ env\.BUILDX_VERSION \}\}/version: latest/' "$rebuild" >"$negative"
expect_failure_matching 'pinned Buildx binary' check_rebuild "$negative"
sed 's/@sha256:[0-9a-f]\{64\}//' "$rebuild" >"$negative"
expect_failure_matching 'QEMU installer image' check_rebuild "$negative"
sed '/at least one verification mode must be enabled/d' "$verifier" >"$negative"
expect_failure_matching 'at least one verification mode' check_verifier "$negative"
sed '/--signer-digest/d' "$verifier" >"$negative"
expect_failure_matching '--signer-digest' check_verifier "$negative"
sed '/GitHub token login is restricted/d' "$verifier" >"$negative"
expect_failure_matching 'GitHub token login is restricted' check_verifier "$negative"
sed '/signer-digest:/,/required: true/d' "$verifier" >"$negative"
expect_failure_matching 'immutable signer digest' check_verifier "$negative"
sed '/artifact-metadata: write/d' "$template" >"$negative"
expect_failure_matching 'artifact-metadata: write' check_caller_permissions "$negative"
sed '/attestations: write/d' "$downstream_docs" >"$negative"
expect_failure_matching 'attestations: write' check_caller_permissions "$negative"
sed '/use_existing_draft: true/d' "$goreleaser_config" >"$negative"
expect_failure_matching 'use_existing_draft: true' check_release_draft_contract "$negative"
sed '/^[[:space:]]*signer-digest:/d' "$downstream_docs" >"$negative"
expect_failure_matching 'signer digest' check_downstream_signer_contract "$negative"
sed '/- "{{ \.Tag }}"/d' "$downstream_docs" >"$negative"
expect_failure_matching 'image receipt contract' check_downstream_signer_contract "$negative"

negative_config="$suite_root/negative-release-please-config.json"
sed '/"force-tag-creation": true,/d' "$release_please_config" >"$negative_config"
expect_failure_matching 'force-tag-creation must be true' \
	check_release_please_tagging "$negative_config" "$release_please"
python3 -B -c 'import json,sys
with open(sys.argv[1], encoding="utf-8") as src:
    c = json.load(src)
c["packages"]["core"]["force-tag-creation"] = False
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    json.dump(c, dst)' \
	"$release_please_config" "$negative_config"
expect_failure_matching 'core overrides force-tag-creation to false' \
	check_release_please_tagging "$negative_config" "$release_please"
python3 -B -c 'import json,sys
with open(sys.argv[1], encoding="utf-8") as src:
    c = json.load(src)
c["skip-github-release"] = True
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    json.dump(c, dst)' \
	"$release_please_config" "$negative_config"
expect_failure_matching 'top-level config skips tags and releases' \
	check_release_please_tagging "$negative_config" "$release_please"
python3 -B -c 'import json,sys
with open(sys.argv[1], encoding="utf-8") as src:
    c = json.load(src)
c["packages"]["."]["draft"] = False
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    json.dump(c, dst)' \
	"$release_please_config" "$negative_config"
expect_failure_matching 'root package draft must be true' \
	check_release_please_tagging "$negative_config" "$release_please"
python3 -B -c 'import json,sys
with open(sys.argv[1], encoding="utf-8") as src:
    c = json.load(src)
del c["packages"]["."]["exclude-paths"]
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    json.dump(c, dst)' \
	"$release_please_config" "$negative_config"
expect_failure_matching 'root package must exclude core from its commits' \
	check_release_please_tagging "$negative_config" "$release_please"
python3 -B -c 'import json,sys
with open(sys.argv[1], encoding="utf-8") as src:
    c = json.load(src)
c["packages"]["."]["package-name"] = "golusoris"
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    json.dump(c, dst)' \
	"$release_please_config" "$negative_config"
expect_failure_matching '. package must not set package-name' \
	check_release_please_tagging "$negative_config" "$release_please"
python3 -B -c 'import json,sys
with open(sys.argv[1], encoding="utf-8") as src:
    c = json.load(src)
c["packages"]["core"]["draft"] = False
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    json.dump(c, dst)' \
	"$release_please_config" "$negative_config"
expect_failure_matching 'core package draft must be true' \
	check_release_please_tagging "$negative_config" "$release_please"
python3 -B -c 'import json,sys
with open(sys.argv[1], encoding="utf-8") as src:
    c = json.load(src)
c["packages"]["core"]["skip-github-release"] = True
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    json.dump(c, dst)' \
	"$release_please_config" "$negative_config"
expect_failure_matching 'core skips its tag and release' \
	check_release_please_tagging "$negative_config" "$release_please"
python3 -B -c 'import json,sys
with open(sys.argv[1], encoding="utf-8") as src:
    c = json.load(src)
c["packages"]["core"]["tag-separator"] = "-"
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    json.dump(c, dst)' \
	"$release_please_config" "$negative_config"
expect_failure_matching "core package tag-separator must be '/'" \
	check_release_please_tagging "$negative_config" "$release_please"
python3 -B -c 'import json,sys
with open(sys.argv[1], encoding="utf-8") as src:
    c = json.load(src)
c["packages"]["."]["include-v-in-tag"] = False
with open(sys.argv[2], "w", encoding="utf-8") as dst:
    json.dump(c, dst)' \
	"$release_please_config" "$negative_config"
expect_failure_matching '. package include-v-in-tag must be true' \
	check_release_please_tagging "$negative_config" "$release_please"
# rewrite_release_please_workflow mutates release-please.yml into negative fixture path.
rewrite_release_please_workflow() {
	rewrite_workflow_fixture "$release_please" "$negative" "$@"
}

rewrite_release_please_workflow '^    with:\n' '    with:\n      skip-github-release: true\n'
expect_failure_matching 'release-please skips the tag and release step' \
	check_release_please_tagging "$release_please_config" "$negative"
rewrite_release_please_workflow '^    with:\n' '    with:\n      skip-github-release: "true"\n'
expect_failure_matching 'release-please skips the tag and release step' \
	check_release_please_tagging "$release_please_config" "$negative"

rewrite_release_please_workflow '^(    uses: plurano/horistes/.*)@[0-9a-f]{40}$' '\1@main'
expect_failure_matching 'release-please does not call the shared horistes workflow by commit' \
	check_release_please_tagging "$release_please_config" "$negative"
rewrite_release_please_workflow '^    uses: plurano/horistes/' '    uses: example/horistes/'
expect_failure_matching 'release-please does not call the shared horistes workflow by commit' \
	check_release_please_tagging "$release_please_config" "$negative"
rewrite_release_please_workflow '^(    uses: plurano/horistes/.*@[0-9a-f]{39})[0-9a-f]$' '\1'
expect_failure_matching 'release-please does not call the shared horistes workflow by commit' \
	check_release_please_tagging "$release_please_config" "$negative"
rewrite_release_please_workflow '^    (uses: plurano/horistes/.*)$' \
	'    # \1\n    uses: ./.github/workflows/release-please-local.yml'
expect_failure_matching 'release-please does not call the shared horistes workflow by commit' \
	check_release_please_tagging "$release_please_config" "$negative"

rewrite_release_please_workflow '^      app_client_id: .*\n' ''
expect_failure_matching 'release-please does not pass the release app id and key' \
	check_release_please_tagging "$release_please_config" "$negative"
rewrite_release_please_workflow '^      app_private_key: .*\n' ''
expect_failure_matching 'release-please does not pass the release app id and key' \
	check_release_please_tagging "$release_please_config" "$negative"
rewrite_release_please_workflow '^    secrets:\n      app_private_key: .*\n' '    secrets: inherit\n'
expect_failure_matching 'release-please does not pass the release app id and key' \
	check_release_please_tagging "$release_please_config" "$negative"
rewrite_release_please_workflow \
	'^(      app_client_id: .*\n)((?:      .*\n)*    secrets:\n)' '\2\1'
expect_failure_matching 'release-please does not pass the release app id and key' \
	check_release_please_tagging "$release_please_config" "$negative"

rewrite_release_please_workflow '^      issues_permission: .*\n' ''
expect_failure_matching 'release-please asks for the issues permission the release app lacks' \
	check_release_please_tagging "$release_please_config" "$negative"
rewrite_release_please_workflow '^      issues_permission: .*$' '      issues_permission: write'
expect_failure_matching 'release-please asks for the issues permission the release app lacks' \
	check_release_please_tagging "$release_please_config" "$negative"

refuse_approval_change() {
	local reason="$1"
	shift
	rewrite_release_please_workflow "$@"
	expect_failure_matching "$reason" check_release_please_tagging "$release_please_config" "$negative"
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
