#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root

# shellcheck source=scripts/ci/lib/policy-test.sh
. "$repo_root/scripts/ci/lib/policy-test.sh"
suite_root="$(mktemp -d "${TMPDIR:-/tmp}/golusoris-actionlint-policy.XXXXXX")"
readonly suite_root
trap 'find "$suite_root" -depth -delete' EXIT

new_repo() {
	local name="$1"
	local root="$suite_root/$name"
	mkdir -p "$root/scripts/ci/lib" "$root/tools" "$root/.github/workflows" \
		"$root/.gitea/workflows"
	install -m 0755 "$repo_root/scripts/ci/actionlint.sh" \
		"$root/scripts/ci/actionlint.sh"
	install -m 0644 "$repo_root/scripts/ci/lib/lint-tools.sh" \
		"$root/scripts/ci/lib/lint-tools.sh"
	install -m 0644 "$repo_root/tools/tool-versions.env" \
		"$root/tools/tool-versions.env"
	install -m 0644 "$repo_root/.github/actionlint.yaml" \
		"$root/.github/actionlint.yaml"
	git -C "$root" init -q
	printf '%s\n' '.workingdir/' >"$root/.gitignore"
	printf '%s\n' "$root"
}

check_rebuild_trigger_contract() {
	local path="$1"
	if ! grep -Fq '  workflow_call:' "$path" || \
		! grep -Fq '      image-name:' "$path" || \
		! grep -Fq '        required: true' "$path"; then
		printf 'rebuild workflow lacks required workflow_call image input\n' >&2
		return 1
	fi
	if grep -Eq '^  (repository_dispatch|workflow_dispatch):' "$path"; then
		printf 'rebuild workflow must only expose workflow_call inputs\n' >&2
		return 1
	fi
}

check_yq() {
	local bin="$1" version
	if [[ ! -x "$bin" ]] || ! version="$("$bin" --version)" ||
		[[ "$version" != "yq (https://github.com/mikefarah/yq/) version $YQ_VERSION" ]]; then
		printf 'pinned yq %s is required (got %s); run make tools-bootstrap\n' \
			"$YQ_VERSION" "${version:-unavailable}" >&2
		return 1
	fi
}

check_scorecard_policy_contract() {
	local workflow="$1" ruleset="$2"
	"$yq_bin" -o=json '.' "$workflow" >"$suite_root/scorecard-analysis.json" || return
	python3 - "$suite_root/scorecard-analysis.json" "$ruleset" <<'PY'
import json
import pathlib
import sys

workflow, ruleset = (json.loads(pathlib.Path(p).read_text(encoding="utf-8")) for p in sys.argv[1:])
events = workflow["on"]
if (events.get("pull_request") or {}).get("branches") != ["main"]:
    raise SystemExit("scorecard workflow lacks pull_request main trigger")
if set(events) != {"pull_request", "merge_group", "workflow_dispatch", "workflow_call"}:
    raise SystemExit("scorecard analysis triggers changed")
job = workflow["jobs"].get("analysis", {})
if job.get("name") != "Scorecard Analysis":
    raise SystemExit("scorecard workflow must emit Scorecard Analysis")
settings = [
    step.get("with", {}).get("publish_results") for step in job["steps"]
    if step.get("uses", "").partition("@")[0] == "ossf/scorecard-action"
]
if len(settings) != 1 or settings[0] is not False:
    raise SystemExit("scorecard analysis must disable publication")

contexts = []
for rule in ruleset.get("rules", []):
    if rule.get("type") != "required_status_checks":
        continue
    checks = rule.get("parameters", {}).get("required_status_checks", [])
    contexts.extend(check.get("context") for check in checks)
if contexts.count("Scorecard Analysis") != 1:
    raise SystemExit("ruleset must require Scorecard Analysis exactly once")
PY
}

check_scorecard_publish_contract() {
	python3 - "$1" <<'PY'
import json
import pathlib
import re
import sys

workflow = json.loads(pathlib.Path(sys.argv[1]).read_text(encoding="utf-8"))
events = workflow["on"]
if (set(events) != {"push", "schedule", "workflow_call", "workflow_dispatch"}
        or events["push"] != {"branches": ["main"]}
        or events["schedule"] != [{"cron": "15 6 * * 1"}]):
    raise SystemExit("scorecard publish triggers must cover main, the weekly scan and both invocations")
if workflow["permissions"] != {"contents": "read"}:
    raise SystemExit("scorecard workflow permissions must be contents: read")
if workflow.keys() - {"name", "run-name", "on", "permissions", "concurrency", "jobs"}:
    raise SystemExit("scorecard publish workflow fields must exclude env and defaults")
if len(workflow["jobs"]) != 1:
    raise SystemExit("scorecard publish workflow must contain exactly one job")
job = next(iter(workflow["jobs"].values()))
if job.get("name") == "Scorecard Analysis":
    raise SystemExit("scorecard publish job must not emit the required context")
if job.keys() - {"name", "runs-on", "timeout-minutes", "permissions", "steps"}:
    raise SystemExit("scorecard publish job fields must describe only the runner, permissions and steps")
if job["runs-on"] != "ubuntu-26.04":
    raise SystemExit("scorecard publish job must use the literal runner ubuntu-26.04")
if job["permissions"] != {"contents": "read", "security-events": "write", "id-token": "write"}:
    raise SystemExit("scorecard publish job permissions must allow signing and SARIF upload")

required = {"actions/checkout", "ossf/scorecard-action", "actions/upload-artifact",
            "github/codeql-action/upload-sarif"}
allowed = required | {"step-security/harden-runner"}
actions = []
for step in job["steps"]:
    if "run" in step or "uses" not in step:
        raise SystemExit("scorecard publish steps must use actions")
    action, _, ref = step["uses"].partition("@")
    if action not in allowed:
        raise SystemExit(f"scorecard publish job has unallowed action: {step['uses']}")
    if not re.fullmatch(r"[0-9a-f]{40}", ref):
        raise SystemExit(f"scorecard publish job must pin {action} to a full commit SHA: {step['uses']}")
    actions.append(action)
    inputs = step.get("with", {})
    if action == "ossf/scorecard-action" and inputs.get("publish_results") is not True:
        raise SystemExit("scorecard action must enable publication")
    if action == "actions/checkout" and inputs.get("persist-credentials") is not False:
        raise SystemExit("scorecard checkout must disable persisted credentials")
if any(actions.count(action) != 1 for action in required):
    raise SystemExit("scorecard publish job must run its four required actions once each")
PY
}

reject_publish_change() {
	local mutation="$1" diagnostic="$2"
	local fixture="$suite_root/scorecard-publish-mutated.json"
	"$yq_bin" -o=json "$mutation" "$publish_workflow" >"$fixture" || return
	expect_failure_matching "$diagnostic" check_scorecard_publish_contract "$fixture" || {
		printf 'Scorecard mutation: %s\n' "$mutation" >&2
		return 1
	}
}

test_scorecard_publish_contract() {
	local publish_workflow="$repo_root/.github/workflows/scorecard-publish.yml"
	"$yq_bin" -o=json '.' "$publish_workflow" >"$suite_root/scorecard-publish.json"
	check_scorecard_publish_contract "$suite_root/scorecard-publish.json"
	local failed=0 key draft_step ref
	draft_step="$("$yq_bin" -o=json -I=0 '.jobs.analysis.steps[0]' "$repo_root/.github/workflows/scorecard.yml")"
	reject_publish_change ".jobs[].steps += [$draft_step]" 'unallowed action' || failed=1
	for ref in v7 3d3c42e5aac5ba805825da76410c181273ba90b 3D3C42E5AAC5BA805825DA76410C181273BA90B1 ''; do
		reject_publish_change "(.jobs[].steps[] | select(.uses | test(\"^actions/checkout@\"))).uses = \"actions/checkout@$ref\"" \
			'must pin actions/checkout to a full commit SHA' || failed=1
	done
	reject_publish_change '.jobs[].steps += [{"run": "echo notice"}]' 'steps must use actions' || failed=1
	reject_publish_change 'del(.jobs[].steps[] | select(.uses | test("^actions/upload-artifact@")))' 'required actions' || failed=1
	reject_publish_change '(.jobs[].steps[] | select(.with | has("persist-credentials"))).with.persist-credentials = true' 'checkout must disable' || failed=1
	reject_publish_change '(.jobs[].steps[] | select(.with | has("publish_results"))).with.publish_results = false' 'must enable publication' || failed=1
	reject_publish_change '.on.push.branches = ["other"]' 'publish triggers' || failed=1
	reject_publish_change 'del(.on.schedule)' 'publish triggers' || failed=1
	reject_publish_change '.on.pull_request = {}' 'publish triggers' || failed=1
	reject_publish_change '.permissions.contents = "write"' 'workflow permissions' || failed=1
	for key in env defaults; do
		reject_publish_change ".$key = {}" 'workflow fields' || failed=1
	done
	for key in env defaults container services; do
		reject_publish_change ".jobs[].$key = {}" 'job fields' || failed=1
	done
	reject_publish_change '.jobs.extra = .jobs.publish' 'exactly one job' || failed=1
	reject_publish_change '.jobs[].name = "Scorecard Analysis"' 'required context' || failed=1
	reject_publish_change '.jobs[].runs-on = ["ubuntu-26.04"]' 'literal runner' || failed=1
	reject_publish_change 'del(.jobs[].permissions.id-token)' 'job permissions' || failed=1
	(( failed == 0 ))
}

check_required_contexts_label_free() {
	local ruleset="$1"
	python3 - "$ruleset" <<'PY'
import json
import pathlib
import re
import sys

ruleset = json.loads(pathlib.Path(sys.argv[1]).read_text(encoding="utf-8"))
rules = ruleset.get("rules", [])
if len(rules) > 128:
    raise SystemExit("required context scan exceeds 128 rules")
runner_label = re.compile(r"(?:ubuntu|macos|windows)-(?:[0-9]+(?:\.[0-9]+)?|latest)")
for rule in rules:
    if rule.get("type") != "required_status_checks":
        continue
    checks = rule.get("parameters", {}).get("required_status_checks", [])
    if len(checks) > 512:
        raise SystemExit("required context scan exceeds 512 checks per rule")
    for check in checks:
        context = check["context"]
        if runner_label.search(context):
            raise SystemExit(f"required context contains runner label: {context}")
PY
}

check_workflow_job_timeouts() {
	local root="$1"
	python3 - "$root" <<'PY'
import pathlib
import re
import sys

root = pathlib.Path(sys.argv[1])
paths = sorted((root / ".github" / "workflows").glob("*.y*ml"))
if not paths or len(paths) > 128:
    raise SystemExit(f"workflow timeout scan requires 1..128 files, got {len(paths)}")

missing = []
job_pattern = re.compile(r"^  ([A-Za-z0-9_-]+):\s*$")
for path in paths:
    lines = path.read_text(encoding="utf-8").splitlines()
    try:
        jobs_index = lines.index("jobs:")
    except ValueError:
        continue
    starts = [
        index
        for index in range(jobs_index + 1, len(lines))
        if job_pattern.match(lines[index])
    ]
    if len(starts) > 128:
        raise SystemExit(f"workflow job bound exceeded: {path}")
    for position, start in enumerate(starts):
        end = starts[position + 1] if position + 1 < len(starts) else len(lines)
        block = lines[start + 1 : end]
        if any(re.match(r"^    uses:\s*", line) for line in block):
            continue
        if not any(re.match(r"^    timeout-minutes: [1-9][0-9]*$", line) for line in block):
            name = job_pattern.match(lines[start]).group(1)
            missing.append(f"{path.relative_to(root)}:{name}")

if missing:
    raise SystemExit("workflow jobs lack timeout-minutes: " + ", ".join(missing))
PY
}

# Cache contracts need identical workflow job boundaries.
workflow_jobs_prelude() {
	cat <<'PY'
import pathlib
import re
import sys

path = pathlib.Path(sys.argv[1])
sys.path.insert(0, sys.argv[-1])
sys.dont_write_bytecode = True
import workflow_aliases

try:
    lines = workflow_aliases.expand(path.read_text(encoding="utf-8").splitlines())
except ValueError as err:
    raise SystemExit(f"{path}: {err}") from err
job_pattern = re.compile(r"^  ([A-Za-z0-9_-]+):\s*$")
starts = [index for index, line in enumerate(lines) if job_pattern.match(line)]
jobs = {}
for position, start in enumerate(starts):
    end = starts[position + 1] if position + 1 < len(starts) else len(lines)
    jobs[job_pattern.match(lines[start]).group(1)] = lines[start:end]
PY
}

# Require build to remain the sole setup-go cache writer and every reader to depend on it.
check_go_cache_writer_contract() {
	local workflow="$1"
	local action="${2:-$repo_root/.github/actions/setup-go/action.yml}"
	{
		workflow_jobs_prelude
		cat <<'PY'

action = pathlib.Path(sys.argv[2]).read_text(encoding="utf-8")
keys = [line for line in action.splitlines() if line.startswith("        key: ")]
if not keys or any("hashFiles('**/go.sum')" not in line for line in keys):
    raise SystemExit("setup-go composite does not use the all-module key")
prefix = "        key: go-${{ runner.os }}-${{ runner.arch }}-${{ steps.image.outputs.name }}-"
if len(keys) != 2 or any(not line.startswith(prefix) for line in keys):
    raise SystemExit("setup-go composite does not partition both keys by runner image")
linux_x64 = "runner.os == 'Linux' && runner.arch == 'X64'"
for ref_test in ("github.ref == 'refs/heads/main'", "github.ref != 'refs/heads/main'"):
    if f"      if: inputs.cache == 'true' && {linux_x64} && {ref_test}" not in action.splitlines():
        raise SystemExit("setup-go composite does not forward the cache input")
default = re.search(r"(?m)^    default: '(true|false)'$", action)
if default is None:
    raise SystemExit("setup-go composite lacks a cache default")

cache_jobs = []
for name, block in jobs.items():
    for index, line in enumerate(block):
        if "uses: ./.github/actions/setup-go" not in line:
            continue
        end = index + 1
        while end < len(block) and not block[end].startswith("      - "):
            end += 1
        step = block[index:end]
        if "          cache: false" in step or default.group(1) != "true":
            continue
        cache_jobs.append(name)

if cache_jobs.count("build") != 1:
    raise SystemExit("build must be the sole setup-go cache writer")
for name in cache_jobs:
    if name == "build":
        continue
    if "    needs: build" not in jobs[name]:
        raise SystemExit(f"cache reader {name} does not depend on build")

build = jobs["build"]
timeout_re = re.compile(r"^    timeout-minutes: ([1-9][0-9]*)$")
timeout = max((int(m.group(1)) for line in build if (m := timeout_re.match(line))), default=0)
if timeout < 60:
    raise SystemExit("cache writer build timeout must cover the measured upload bound")
if "        run: scripts/ci/go-modules.sh verify" not in build:
    raise SystemExit("cache writer build does not verify every module before saving")
PY
	} | python3 - "$workflow" "$action" "$repo_root/scripts/ci"
}

check_reusable_go_cache_writer_contract() {
	local workflow="$1"
	check_reusable_go_cache_users "$workflow" || return
	check_reusable_go_cache_writer_timeout "$workflow"
}

# check_reusable_go_cache_users requires every setup-go cache user to share one key and to read
# only after the build job wrote it.
check_reusable_go_cache_users() {
	local workflow="$1"
	{
		workflow_jobs_prelude
		cat <<'PY'

cache_jobs = {}
for name, block in jobs.items():
    for index, line in enumerate(block):
        if "uses: actions/setup-go@" not in line:
            continue
        end = index + 1
        while end < len(block) and not block[end].startswith("      - "):
            end += 1
        step = block[index:end]
        if "          cache: true" not in step:
            continue
        dependency_path = next(
            (
                line
                for line in step
                if line.startswith("          cache-dependency-path:")
            ),
            "",
        )
        if not dependency_path:
            raise SystemExit(f"setup-go cache user {name} lacks a dependency path")
        if name in cache_jobs:
            raise SystemExit(f"reusable setup-go cache user {name} is duplicated")
        cache_jobs[name] = dependency_path

expected = {"build", "lint", "gosec", "vuln", "test", "apidiff"}
if set(cache_jobs) != expected:
    raise SystemExit(
        f"reusable setup-go cache users changed: {sorted(cache_jobs)}, expected {sorted(expected)}"
    )
if len(set(cache_jobs.values())) != 1:
    raise SystemExit("reusable setup-go cache users do not share one cache key")
for name in sorted(expected - {"build"}):
    if "    needs: build" not in jobs[name]:
        raise SystemExit(f"reusable cache reader {name} does not depend on build")
PY
	} | python3 - "$workflow" "$repo_root/scripts/ci"
}

check_reusable_go_cache_writer_timeout() {
	local workflow="$1"
	{
		workflow_jobs_prelude
		cat <<'PY'

build = jobs["build"]
timeout = next(
    (
        int(match.group(1))
        for line in build
        if (match := re.match(r"^    timeout-minutes: ([1-9][0-9]*)$", line))
    ),
    0,
)
if timeout < 60:
    raise SystemExit("reusable cache writer build timeout must cover cache upload")
PY
	} | python3 - "$workflow" "$repo_root/scripts/ci"
}

ryuk_module_default() {
	python3 - "$1" <<'PYM'
import pathlib
import re
import sys

source = pathlib.Path(sys.argv[1]).read_text(encoding="utf-8")
pattern = r'^\s*: "\$\{RYUK_RECONNECTION_TIMEOUT:=([^}]+)\}"$'
defaults = re.findall(pattern, source, re.MULTILINE)
if len(defaults) != 1 or "export RYUK_RECONNECTION_TIMEOUT" not in source:
    raise SystemExit("go-modules.sh must export one Ryuk reconnection timeout default")
phase = re.search(r'(?ms)^run_phase\(\) \{.*?^\s*case "\$phase" in\n(?P<arms>.*?)^\s*esac', source)
arm = re.search(
    r'(?m)^\t\ttest \| test-short\)\n(?:[ \t]*#[^\n]*\n)*' + pattern.lstrip('^'),
    phase.group("arms") if phase else "",
)
if arm is None:
    raise SystemExit("Ryuk default case arm must be exactly test | test-short)")
print(defaults[0])
PYM
}

check_ryuk_workflow() {
	python3 - "$@" <<'PYM'
import pathlib
import re
import sys

path, default, references, *contracts = sys.argv[1:]
text = pathlib.Path(path).read_text(encoding="utf-8")
lines = text.splitlines()
steps = []
for start, line in enumerate(lines):
    if not line.startswith("      - "):
        continue
    end = next((i for i in range(start + 1, len(lines)) if lines[i].strip()
                and not lines[i].lstrip().startswith("#") and not lines[i].startswith("        ")), len(lines))
    name = line.removeprefix("      - name: ") if line.startswith("      - name: ") else ""
    steps.append((start, end, name, "\n".join(lines[start:end])))
markers = [(i, re.fullmatch(r'\s+RYUK_RECONNECTION_TIMEOUT: (\S+)', line))
           for i, line in enumerate(lines) if re.match(r'\s*RYUK_RECONNECTION_TIMEOUT:', line)]
if not markers or any(match is None or match[1] != default for _, match in markers):
    raise SystemExit(f"{path}: Ryuk reconnection timeout must be {default}")
for name in contracts:
    matches = [step for step in steps if step[2] == name]
    if len(matches) != 1:
        raise SystemExit(f"{path}: missing or duplicate test step {name}")
    start, end, _, step = matches[0]
    if sum(start <= i < end for i, _ in markers) != 1:
        raise SystemExit(f"{path}: Ryuk reconnection timeout must be {default} in {name}")
    if "TESTCONTAINERS_RYUK_RECONNECTION_TIMEOUT" in step:
        raise SystemExit(f"{path}: Ryuk timeout must use the supported bare variable")
    if references == "1":
        for upstream in ("testcontainers/testcontainers-go#3867", "testcontainers/testcontainers-go#3868"):
            if upstream not in step:
                raise SystemExit(f"{path}: Ryuk mitigation lacks upstream reference {upstream}")
for index, _ in markers:
    owner = next((step for step in steps if step[0] <= index < step[1]), None)
    run = re.search(r'(?ms)^        run: (?P<body>.*?)(?=^        \S|\Z)', owner[3]) if owner else None
    if owner is None or (owner[2] not in contracts and
                         (run is None or re.search(r'\bgo[ \t]+test\b', run["body"]) is None)):
        raise SystemExit(f"{path}: marker outside a test step")
PYM
}

check_ryuk_reconnection_contract() {
	local primary_workflow="$1" reusable_workflow="$2" default
	local modules="${3:-$repo_root/scripts/ci/go-modules.sh}"
	local soak="${4:-$repo_root/.github/workflows/soak.yml}"
	default="$(ryuk_module_default "$modules")" || return $?
	check_ryuk_workflow "$primary_workflow" "$default" 1 \
		'Run primary-module tests with race detector and coverage' || return $?
	check_ryuk_workflow "$reusable_workflow" "$default" 1 \
		'Run tests (Linux — full suite)' || return $?
	check_ryuk_workflow "$soak" "$default" 0 'Run soak tests (go -p 4)' \
		'Measure examples/minimal against the Pulumi Fargate task size'
}

write_clean_workflow() {
	local path="$1"
	cat >"$path" <<'EOF'
name: Clean
on:
  workflow_dispatch: {}
permissions:
  contents: read
jobs:
  test:
    runs-on: ubuntu-latest
    timeout-minutes: 5
    steps:
      - run: echo clean
EOF
}

write_bad_workflow() {
	local path="$1"
	cat >"$path" <<'EOF'
name: Broken
on: push
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - run: echo '${{ unknown }}'
EOF
}

test_ryuk_reconnection_contract() {
	local primary="$repo_root/.github/workflows/ci.yml"
	local reusable="$repo_root/.github/workflows/ci-go.yml"
	local modules="$repo_root/scripts/ci/go-modules.sh"
	check_ryuk_reconnection_contract "$primary" "$reusable"
	python3 - "$modules" "$reusable" "$suite_root" "$repo_root/.github/workflows/soak.yml" "$primary" <<'PY'
import pathlib
import re
import sys

modules, workflow, root, soak, primary = map(pathlib.Path, sys.argv[1:])
source = modules.read_text()
pattern = r'^\s*: "\$\{RYUK_RECONNECTION_TIMEOUT:=[^}]+\}"$'
missing, count = re.subn(pattern, "", source, flags=re.MULTILINE)
if count != 1:
    raise SystemExit("Ryuk default mutation requires exactly one marker")
(root / "missing-default.sh").write_text(missing)
(root / "drift-default.sh").write_text(re.sub(pattern, ': "${RYUK_RECONNECTION_TIMEOUT:=10m}"', source, flags=re.MULTILINE))
(root / "drift-workflow.yml").write_text(re.sub(r'RYUK_RECONNECTION_TIMEOUT: \S+', "RYUK_RECONNECTION_TIMEOUT: 1ns", workflow.read_text()))
if source.count("\n\t\ttest | test-short)\n") != 1:
    raise SystemExit("Ryuk arm mutation requires exactly one arm")
(root / "narrow-arm.sh").write_text(source.replace("\n\t\ttest | test-short)\n", "\n\t\ttest)\n"))
soak_source = soak.read_text()
marker = "          RYUK_RECONNECTION_TIMEOUT: 30m\n"
if soak_source.count(marker) != 2:
    raise SystemExit("soak mutations require exactly two markers")
(root / "missing-soak.yml").write_text(soak_source.replace(marker, "", 1))
sizing = soak_source.index("      - name: Measure examples/minimal against the Pulumi Fargate task size")
(root / "missing-sizing.yml").write_text(soak_source[:sizing] + soak_source[sizing:].replace(marker, "", 1))
primary_source = primary.read_text()
start = primary_source.index("      - name: Run the ClamAV integration suite\n")
moved = primary_source[:start] + primary_source[start:].replace(marker, "", 1)
(root / "misplaced-primary.yml").write_text(moved + "      - name: Non-test step\n        env:\n" + marker + "        run: echo clean\n")
(root / "duplicate-soak.yml").write_text(soak_source.replace(marker, marker + marker, 1))
PY
	expect_failure_matching 'must export one Ryuk reconnection timeout default' \
		check_ryuk_reconnection_contract "$primary" "$reusable" "$suite_root/missing-default.sh"
	expect_failure_matching 'Ryuk reconnection timeout must be 10m' \
		check_ryuk_reconnection_contract "$primary" "$reusable" "$suite_root/drift-default.sh"
	expect_failure_matching 'Ryuk reconnection timeout must be' \
		check_ryuk_reconnection_contract "$primary" "$suite_root/drift-workflow.yml"
	local failures=0 planted
	expect_failure_matching 'Ryuk default case arm must be exactly test | test-short)' \
		check_ryuk_reconnection_contract "$primary" "$reusable" "$suite_root/narrow-arm.sh" || failures=1
	for planted in missing-soak missing-sizing duplicate-soak; do
		expect_failure_matching 'Ryuk reconnection timeout must be' \
			check_ryuk_reconnection_contract "$primary" "$reusable" "$modules" "$suite_root/$planted.yml" || failures=1
	done
	expect_failure_matching 'marker outside a test step' \
		check_ryuk_reconnection_contract "$suite_root/misplaced-primary.yml" "$reusable" "$modules" || failures=1
	(( failures == 0 )) || return 1
	printf 'Ryuk reconnection contract: real files, defaults, arm, soak steps, marker placement passed\n'
}

if [[ "${1:-}" == --ryuk-only ]]; then
	test_ryuk_reconnection_contract
	exit 0
fi

# shellcheck source=tools/tool-versions.env
. "$repo_root/tools/tool-versions.env"
# shellcheck source=scripts/ci/lib/lint-tools.sh
. "$repo_root/scripts/ci/lib/lint-tools.sh"
yq_bin="$(locate_tool "${YQ_BIN:-}" yq)"
readonly yq_bin
check_yq "$yq_bin"

cat >"$suite_root/yq-wrong" <<'EOF'
#!/usr/bin/env bash
printf 'yq (https://github.com/mikefarah/yq/) version v0.0.0\n'
EOF
chmod +x "$suite_root/yq-wrong"
expect_failure_matching 'run make tools-bootstrap' check_yq "$suite_root/yq-wrong"
expect_failure_matching 'run make tools-bootstrap' check_yq "$suite_root/yq-missing"

clean_root="$(new_repo clean)"
write_clean_workflow "$clean_root/.github/workflows/clean.yml"
write_clean_workflow "$clean_root/.gitea/workflows/clean.yml"
git -C "$clean_root" add .
expect_success bash "$clean_root/scripts/ci/actionlint.sh" --root "$clean_root"

github_root="$(new_repo github-negative)"
write_bad_workflow "$github_root/.github/workflows/bad.yml"
git -C "$github_root" add .
expect_failure_matching 'undefined variable "unknown"' \
	bash "$github_root/scripts/ci/actionlint.sh" --root "$github_root"

gitea_root="$(new_repo gitea-negative)"
write_bad_workflow "$gitea_root/.gitea/workflows/bad.yml"
git -C "$gitea_root" add .
expect_failure_matching '.gitea/workflows/bad.yml' \
	bash "$gitea_root/scripts/ci/actionlint.sh" --root "$gitea_root"

untracked_root="$(new_repo untracked)"
write_clean_workflow "$untracked_root/.github/workflows/clean.yml"
git -C "$untracked_root" add .
write_bad_workflow "$untracked_root/.gitea/workflows/untracked.yml"
expect_failure_matching '.gitea/workflows/untracked.yml' \
	bash "$untracked_root/scripts/ci/actionlint.sh" --root "$untracked_root"

symlink_root="$(new_repo symlink)"
write_clean_workflow "$suite_root/outside.yml"
ln -s "$suite_root/outside.yml" "$symlink_root/.github/workflows/external.yml"
git -C "$symlink_root" add .
expect_failure_matching 'actionlint refuses symlink input' \
	bash "$symlink_root/scripts/ci/actionlint.sh" --root "$symlink_root"

wrong_version_root="$(new_repo wrong-version)"
write_clean_workflow "$wrong_version_root/.github/workflows/clean.yml"
git -C "$wrong_version_root" add .
cat >"$suite_root/actionlint-wrong" <<'EOF'
#!/usr/bin/env bash
printf 'v0.0.0\n'
EOF
chmod +x "$suite_root/actionlint-wrong"
expect_failure_matching 'actionlint version is v0.0.0' env ACTIONLINT_BIN="$suite_root/actionlint-wrong" \
	bash "$wrong_version_root/scripts/ci/actionlint.sh" --root "$wrong_version_root"

failure_root="$(new_repo scanner-failure)"
write_clean_workflow "$failure_root/.github/workflows/clean.yml"
git -C "$failure_root" add .
cat >"$suite_root/actionlint-failure" <<'EOF'
#!/usr/bin/env bash
if [[ "${1:-}" == '-version' ]]; then
  printf 'v1.7.12\n'
  exit 0
fi
printf '.github/workflows/clean.yml: scanner failure\n' >&2
exit 9
EOF
chmod +x "$suite_root/actionlint-failure"
expect_failure_matching '.github/workflows/clean.yml' env ACTIONLINT_BIN="$suite_root/actionlint-failure" \
	bash "$failure_root/scripts/ci/actionlint.sh" --root "$failure_root"

expect_failure_matching 'undefined variable "unknown"' actionlint -no-color \
	-config-file "$repo_root/.github/actionlint.yaml" \
	"$repo_root/.config/hiss/testdata/HISS-10/workflow-yaml/positive/undefined-expression.yml"
actionlint -no-color -config-file "$repo_root/.github/actionlint.yaml" \
	"$repo_root/.config/hiss/testdata/HISS-10/workflow-yaml/negative/clean-workflow.yml" \
	"$repo_root/.config/hiss/testdata/HISS-10/workflow-yaml/gap/unpinned-action.yml"

rebuild_workflow="$repo_root/.github/workflows/rebuild-on-base.yml"
check_rebuild_trigger_contract "$rebuild_workflow"
rebuild_dispatch_negative="$suite_root/rebuild-dispatch.yml"
sed '/^on:$/a\  repository_dispatch:\n    types: [base-image-updated]' \
	"$rebuild_workflow" >"$rebuild_dispatch_negative"
expect_failure_matching 'must only expose workflow_call inputs' \
	check_rebuild_trigger_contract "$rebuild_dispatch_negative"

check_scorecard_policy_contract "$repo_root/.github/workflows/scorecard.yml" \
	"$repo_root/.github/rulesets/main.json"

test_scorecard_publish_contract

check_required_contexts_label_free "$repo_root/.github/rulesets/main.json"
required_label_negative="$suite_root/ruleset-runner-label.json"
python3 - "$repo_root/.github/rulesets/main.json" "$required_label_negative" <<'PY'
import pathlib
import sys

source = pathlib.Path(sys.argv[1]).read_text(encoding="utf-8")
marker = '"context": "Test (race + coverage) (module)"'
if source.count(marker) != 1:
    raise SystemExit("required context runner-label mutation requires exactly one marker")
pathlib.Path(sys.argv[2]).write_text(
    source.replace(marker, '"context": "Test (race + coverage) (ubuntu-24.04, module)"', 1),
    encoding="utf-8",
)
PY
expect_failure_matching 'required context contains runner label' \
	check_required_contexts_label_free "$required_label_negative"

scorecard_pr_negative="$suite_root/scorecard-no-pr.yml"
"$yq_bin" 'del(.on.pull_request)' "$repo_root/.github/workflows/scorecard.yml" >"$scorecard_pr_negative"
expect_failure_matching 'scorecard workflow lacks pull_request main trigger' \
	check_scorecard_policy_contract "$scorecard_pr_negative" \
	"$repo_root/.github/rulesets/main.json"

scorecard_push_negative="$suite_root/scorecard-analysis-push.yml"
"$yq_bin" '.on.push = {"branches": ["main"]}' "$repo_root/.github/workflows/scorecard.yml" >"$scorecard_push_negative"
expect_failure_matching 'scorecard analysis triggers changed' \
	check_scorecard_policy_contract "$scorecard_push_negative" "$repo_root/.github/rulesets/main.json"

scorecard_guard_negative="$suite_root/scorecard-analysis-publish.yml"
sed 's/publish_results: false/publish_results: true/' "$repo_root/.github/workflows/scorecard.yml" >"$scorecard_guard_negative"
expect_failure_matching 'scorecard analysis must disable publication' \
	check_scorecard_policy_contract "$scorecard_guard_negative" "$repo_root/.github/rulesets/main.json"

scorecard_name_negative="$suite_root/scorecard-renamed-job.yml"
sed 's/^    name: Scorecard Analysis$/    name: Scorecard Security/' \
	"$repo_root/.github/workflows/scorecard.yml" >"$scorecard_name_negative"
expect_failure_matching 'scorecard workflow must emit Scorecard Analysis' \
	check_scorecard_policy_contract "$scorecard_name_negative" \
	"$repo_root/.github/rulesets/main.json"

scorecard_ruleset_negative="$suite_root/ruleset-no-scorecard.json"
python3 - "$repo_root/.github/rulesets/main.json" "$scorecard_ruleset_negative" <<'PY'
import json
import pathlib
import sys

source = pathlib.Path(sys.argv[1])
ruleset = json.loads(source.read_text(encoding="utf-8"))
for rule in ruleset["rules"]:
    if rule.get("type") != "required_status_checks":
        continue
    checks = rule["parameters"]["required_status_checks"]
    rule["parameters"]["required_status_checks"] = [
        check for check in checks if check.get("context") != "Scorecard Analysis"
    ]
pathlib.Path(sys.argv[2]).write_text(json.dumps(ruleset), encoding="utf-8")
PY
expect_failure_matching 'ruleset must require Scorecard Analysis exactly once' \
	check_scorecard_policy_contract "$repo_root/.github/workflows/scorecard.yml" \
	"$scorecard_ruleset_negative"

check_workflow_job_timeouts "$repo_root"
check_go_cache_writer_contract "$repo_root/.github/workflows/ci.yml"
check_reusable_go_cache_writer_contract "$repo_root/.github/workflows/ci-go.yml"
check_ryuk_reconnection_contract "$repo_root/.github/workflows/ci.yml" \
	"$repo_root/.github/workflows/ci-go.yml"

timeout_negative_root="$(new_repo timeout-negative)"
write_clean_workflow "$timeout_negative_root/.github/workflows/no-timeout.yml"
sed -i '/^[[:space:]]*timeout-minutes:/d' \
	"$timeout_negative_root/.github/workflows/no-timeout.yml"
expect_failure_matching 'workflow jobs lack timeout-minutes' \
	check_workflow_job_timeouts "$timeout_negative_root"

cache_reader_negative="$suite_root/ci-cache-reader-without-writer.yml"
python3 - "$repo_root/.github/workflows/ci.yml" "$cache_reader_negative" <<'PY'
import pathlib
import sys

source = pathlib.Path(sys.argv[1]).read_text(encoding="utf-8")
marker = "    needs: build\n"
if marker not in source:
    raise SystemExit("cache-reader dependency mutation failed")
pathlib.Path(sys.argv[2]).write_text(source.replace(marker, "", 1), encoding="utf-8")
PY
expect_failure_matching 'cache reader lint does not depend on build' \
	check_go_cache_writer_contract "$cache_reader_negative"

cache_action="$repo_root/.github/actions/setup-go/action.yml"
cache_key_negative="$suite_root/setup-go-cache-key-drift.yml"
sed "s|hashFiles('\*\*/go.sum')|hashFiles('go.sum')|" "$cache_action" >"$cache_key_negative"
expect_failure_matching 'setup-go composite does not use the all-module key' \
	check_go_cache_writer_contract "$repo_root/.github/workflows/ci.yml" "$cache_key_negative"

cache_image_negative="$suite_root/setup-go-cache-image-drift.yml"
sed 's/steps\.image\.outputs\.name/env.ImageOS/g' "$cache_action" >"$cache_image_negative"
expect_failure_matching 'setup-go composite does not partition both keys by runner image' \
	check_go_cache_writer_contract "$repo_root/.github/workflows/ci.yml" "$cache_image_negative"

cache_input_negative="$suite_root/setup-go-cache-input-drift.yml"
sed "s/inputs.cache == 'true'/true/" "$cache_action" >"$cache_input_negative"
expect_failure_matching 'setup-go composite does not forward the cache input' \
	check_go_cache_writer_contract "$repo_root/.github/workflows/ci.yml" "$cache_input_negative"

cache_default_negative="$suite_root/setup-go-cache-default-drift.yml"
sed "s/default: 'true'/default: 'false'/" "$cache_action" >"$cache_default_negative"
expect_failure_matching 'build must be the sole setup-go cache writer' \
	check_go_cache_writer_contract "$repo_root/.github/workflows/ci.yml" "$cache_default_negative"

cache_missing_default="$suite_root/setup-go-cache-default-missing.yml"
sed '/default:/d' "$cache_action" >"$cache_missing_default"
expect_failure_matching 'setup-go composite lacks a cache default' \
	check_go_cache_writer_contract "$repo_root/.github/workflows/ci.yml" "$cache_missing_default"

cache_warm_negative="$suite_root/ci-cache-without-module-warm.yml"
sed '/run: scripts\/ci\/go-modules.sh verify/d' \
	"$repo_root/.github/workflows/ci.yml" >"$cache_warm_negative"
expect_failure_matching 'cache writer build does not verify every module before saving' \
	check_go_cache_writer_contract "$cache_warm_negative"

# The ci-go.yml mutations below edit the steps as written out.
reusable_expanded="$suite_root/ci-go-expanded.yml"
python3 -B "$repo_root/scripts/ci/workflow_aliases.py" "$repo_root/.github/workflows/ci-go.yml" \
	>"$reusable_expanded"

reusable_cache_reader_negative="$suite_root/ci-go-cache-reader-without-writer.yml"
python3 - "$reusable_expanded" "$reusable_cache_reader_negative" <<'PY'
import pathlib
import sys

source = pathlib.Path(sys.argv[1]).read_text(encoding="utf-8")
marker = "    needs: build\n"
if marker not in source:
    raise SystemExit("reusable cache-reader dependency mutation failed")
pathlib.Path(sys.argv[2]).write_text(source.replace(marker, "", 1), encoding="utf-8")
PY
expect_failure_matching 'reusable cache reader lint does not depend on build' \
	check_reusable_go_cache_writer_contract "$reusable_cache_reader_negative"

reusable_cache_key_negative="$suite_root/ci-go-cache-key-drift.yml"
python3 - "$reusable_expanded" "$reusable_cache_key_negative" <<'PY'
import pathlib
import sys

source = pathlib.Path(sys.argv[1]).read_text(encoding="utf-8")
marker = "          cache-dependency-path: ${{ inputs.working-directory != '.' && format('{0}/go.sum', inputs.working-directory) || '' }}"
if source.count(marker) != 6:
    raise SystemExit("reusable cache-key mutation requires six exact markers")
pathlib.Path(sys.argv[2]).write_text(
    source.replace(marker, "          cache-dependency-path: go.sum", 1),
    encoding="utf-8",
)
PY
expect_failure_matching 'reusable setup-go cache users do not share one cache key' \
	check_reusable_go_cache_writer_contract "$reusable_cache_key_negative"

reusable_cache_duplicate_negative="$suite_root/ci-go-cache-duplicate-setup.yml"
python3 - "$reusable_expanded" "$reusable_cache_duplicate_negative" <<'PY'
import pathlib
import sys

source = pathlib.Path(sys.argv[1]).read_text(encoding="utf-8")
build_marker = "  build:\n"
build_start = source.find(build_marker)
if build_start < 0:
    raise SystemExit("reusable cache duplicate mutation lacks build job")
setup_marker = "      - uses: actions/setup-go@"
setup_start = source.find(setup_marker, build_start)
if setup_start < 0:
    raise SystemExit("reusable cache duplicate mutation lacks build setup-go")
duplicate = (
    "      - uses: actions/setup-go@duplicate-cache-fixture\n"
    "        with:\n"
    "          cache: true\n"
    "          cache-dependency-path: divergent-go.sum\n"
)
pathlib.Path(sys.argv[2]).write_text(
    source[:setup_start] + duplicate + source[setup_start:], encoding="utf-8"
)
PY
expect_failure_matching 'reusable setup-go cache user build is duplicated' \
	check_reusable_go_cache_writer_contract "$reusable_cache_duplicate_negative"

reusable_cache_timeout_negative="$suite_root/ci-go-cache-writer-short-timeout.yml"
python3 - "$reusable_expanded" "$reusable_cache_timeout_negative" <<'PY'
import pathlib
import sys

source = pathlib.Path(sys.argv[1]).read_text(encoding="utf-8")
marker = "  build:\n    name: Build\n"
if marker not in source:
    raise SystemExit("reusable cache-writer job mutation failed")
build_start = source.index(marker)
timeout = "    timeout-minutes: 60\n"
timeout_index = source.find(timeout, build_start)
if timeout_index < 0:
    raise SystemExit("reusable cache-writer timeout mutation failed")
pathlib.Path(sys.argv[2]).write_text(
    source[:timeout_index]
    + "    timeout-minutes: 59\n"
    + source[timeout_index + len(timeout) :],
    encoding="utf-8",
)
PY
expect_failure_matching 'reusable cache writer build timeout must cover cache upload' \
	check_reusable_go_cache_writer_contract "$reusable_cache_timeout_negative"

# Step aliases: a good anchored step passes, a wrong one and an unknown one fail.
write_alias_workflow() {
	local path="$1" cache="$2" alias="$3" name
	{
		printf 'jobs:\n  build:\n    steps:\n      - &go\n        uses: actions/setup-go@v0\n'
		printf '        with:\n          cache: %s\n          cache-dependency-path: go.sum\n' "$cache"
		for name in lint gosec vuln test apidiff; do
			printf '  %s:\n    needs: build\n    steps:\n      - *%s\n' "$name" "$alias"
		done
	} >"$path"
}

write_alias_workflow "$suite_root/alias-good.yml" true go
check_reusable_go_cache_users "$suite_root/alias-good.yml"
write_alias_workflow "$suite_root/alias-wrong.yml" false go
expect_failure_matching 'reusable setup-go cache users changed' \
	check_reusable_go_cache_users "$suite_root/alias-wrong.yml"
write_alias_workflow "$suite_root/alias-unknown.yml" true missing
expect_failure_matching 'has no earlier step anchor' \
	check_reusable_go_cache_users "$suite_root/alias-unknown.yml"

test_ryuk_reconnection_contract

printf 'actionlint workflow policy tests passed\n'
