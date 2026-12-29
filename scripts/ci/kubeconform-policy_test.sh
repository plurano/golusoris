#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root
suite_root="$(mktemp -d "${TMPDIR:-/tmp}/golusoris-kubeconform-policy.XXXXXX")"
readonly suite_root
trap 'rm -rf "$suite_root"' EXIT
mkdir -p "$suite_root/tmp"
export TMPDIR="$suite_root/tmp"

# Strip inherited Git hook variables and isolate fixtures from user or system Git config.
for git_var in "${!GIT_@}"; do unset "$git_var"; done
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1

# Expected pins come from the pin file, so a version bump never needs a test edit.
# shellcheck source=/dev/null
source "$repo_root/tools/tool-versions.env"
# shellcheck source=scripts/ci/lib/schemas.sh
source "$repo_root/scripts/ci/lib/schemas.sh"

# Aborts the suite with a diagnostic message when a policy invariant fails.
fail_case() {
	printf '%s\n' "$*" >&2
	exit 1
}

# Asserts two strings match so callers avoid repeating inline failure branches.
assert_eq() {
	if [[ "$1" != "$2" ]]; then
		fail_case "$3: got '$1', want '$2'"
	fi
}

# Asserts a regular file exists at the given path.
require_file() {
	if [[ ! -f "$1" ]]; then
		fail_case "$2: missing $1"
	fi
}

# Asserts a path is completely absent from the filesystem.
forbid_path() {
	if [[ -e "$1" || -L "$1" ]]; then
		fail_case "$2: unexpected $1"
	fi
}

# Lists direct entry names in a directory sorted and comma-joined, including hidden files.
dir_entries() {
	(
		cd "$1"
		shopt -s dotglob nullglob
		local -a items=(*)
		if ((${#items[@]} > 0)); then
			printf '%s\n' "${items[@]}" | LC_ALL=C sort | tr '\n' ','
		fi
	)
}

# Prints the filesystem inode identifier of a path across POSIX and Windows platforms.
path_inode() {
	python3 -c 'import os, sys; print(os.stat(sys.argv[1]).st_ino)' "$1" 2>/dev/null
}

# Keeps passing live steps silent while printing combined output whenever a step fails.
run_quiet() {
	local output status=0
	output="$("$@" 2>&1)" || status=$?
	if ((status != 0)); then
		printf '%s\n' "$output" >&2
		return "$status"
	fi
}

# Verifies that a command fails non-zero and surfaces the expected diagnostic text.
expect_failure() {
	local expected="$1"
	shift
	local output
	if output="$("$@" 2>&1)"; then
		printf 'expected failure: %s\n' "$*" >&2
		exit 1
	fi
	if [[ "$output" != *"$expected"* ]]; then
		printf 'missing diagnostic %q in: %s\n' "$expected" "$output" >&2
		exit 1
	fi
}

# Verifies both the exact non-zero exit status and the expected diagnostic substring.
expect_exit() {
	local want_rc="$1"
	local expected="$2"
	shift 2
	local output rc=0
	output="$("$@" 2>&1)" || rc=$?
	if ((rc != want_rc)); then
		printf 'expected exit %d, got %d for %s: %s\n' "$want_rc" "$rc" "$*" "$output" >&2
		exit 1
	fi
	if [[ "$output" != *"$expected"* ]]; then
		printf 'missing diagnostic %q in: %s\n' "$expected" "$output" >&2
		exit 1
	fi
}

# Restores path permissions right after running a command so failed assertions never leave 000 trees.
expect_exit_with_chmod() {
	local target_path="$1"
	local restore_mode="$2"
	local want_rc="$3"
	local expected="$4"
	shift 4
	local output="" rc=0
	output="$("$@" 2>&1)" || rc=$?
	chmod "$restore_mode" "$target_path"
	if ((rc != want_rc)); then
		printf 'expected exit %d, got %d for %s: %s\n' "$want_rc" "$rc" "$*" "$output" >&2
		exit 1
	fi
	if [[ "$output" != *"$expected"* ]]; then
		printf 'missing diagnostic %q in: %s\n' "$expected" "$output" >&2
		exit 1
	fi
}

# Reports when uid 0 must skip chmod-based unreadable-path checks because root bypasses mode 000.
is_root_uid() {
	if [[ "$(id -u)" -eq 0 ]]; then
		printf 'skipping %s: uid 0 bypasses mode 000 read restrictions\n' "$1"
		return 0
	fi
	return 1
}

# Commits fixture trees deterministically without ambient user or GPG configuration.
commit_fixture() {
	local root="$1"
	local message="$2"
	git -C "$root" -c user.name=policy -c user.email=policy@example.invalid -c commit.gpgsign=false \
		commit -q -m "$message"
}

# Creates a fixture repository with a minimal Helm chart and one selected static HISS manifest.
new_fixture() {
	local name="$1"
	local shape="$2"
	local root="$suite_root/$name"
	mkdir -p "$root/deploy/helm/templates"
	printf '%s\n' 'apiVersion: v2' 'name: fixture' 'version: 0.1.0' \
		>"$root/deploy/helm/Chart.yaml"
	cat >"$root/deploy/helm/templates/configmap.yaml" <<'EOF'
apiVersion: v1
kind: ConfigMap
metadata:
  name: chart-fixture
EOF
	cp "$repo_root/.config/hiss/testdata/HISS-10/kubernetes-yaml/$shape" \
		"$root/deploy/static.yaml"
	git -C "$root" init -q
	git -C "$root" add deploy
	printf '%s\n' "$root"
}

# Builds a local partial-clone-capable Git repository to exercise fetch_pinned_tree offline.
init_local_schema_repo() {
	origin_repo="$suite_root/schema-origin"
	mkdir -p "$origin_repo/wanted" "$origin_repo/other"
	printf '# root doc\n' >"$origin_repo/README.md"
	printf '{"type":"object"}\n' >"$origin_repo/wanted/widget_v1.json"
	printf '{"type":"object"}\n' >"$origin_repo/other/ignored_v1.json"
	git -C "$origin_repo" init -q --template= -b main
	git -C "$origin_repo" config uploadpack.allowFilter true
	git -C "$origin_repo" config uploadpack.allowAnySHA1InWant true
	git -C "$origin_repo" add .
	commit_fixture "$origin_repo" 'pinned schema tree'
	origin_commit="$(git -C "$origin_repo" rev-parse HEAD)"
	printf '{"type":"object"}\n' >"$origin_repo/wanted/later_v1.json"
	git -C "$origin_repo" add .
	commit_fixture "$origin_repo" 'later unpinned commit'
	origin_url="file://$origin_repo"
}

# Writes fake kubeconform, docker, and sleep executables for deterministic contract checks.
write_fake_validators() {
	fake="$suite_root/kubeconform"
	cat >"$fake" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
if [[ "${1:-}" == -v ]]; then
	printf '%s\n' "${FAKE_VERSION:-v0.8.0}"
	exit 0
fi
printf '%s\n' "$*" >"${FAKE_LOG:?}"
if [[ "${FAKE_FAIL:-false}" == true ]]; then
	printf 'synthetic kubeconform failure\n' >&2
	exit 9
fi
EOF
	chmod +x "$fake"

	fake_docker="$suite_root/docker"
	printf '%s\n' '#!/usr/bin/env bash' 'exit 0' >"$fake_docker"
	chmod +x "$fake_docker"

	fake_bin="$suite_root/fake-bin"
	mkdir -p "$fake_bin"
	cat >"$fake_bin/sleep" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >>"${FAKE_SLEEP_LOG:?}"
EOF
	chmod +x "$fake_bin/sleep"

	local real_sort
	real_sort="$(command -v sort)"
	cat >"$fake_bin/sort" <<EOF
#!/usr/bin/env bash
set -euo pipefail
if [[ "\${FAKE_SORT_FAIL:-0}" == 1 ]]; then
	printf 'deploy/static.yaml\0'
	exit 2
fi
exec '$real_sort' "\$@"
EOF
	chmod +x "$fake_bin/sort"
}

# Appends fault-injection and race-publication branches to the fake Git wrapper script.
append_fake_git_modes() {
	cat >>"$fake_bin/git" <<'EOF'
if [[ -n "${FAKE_GIT_RACE_SRC:-}" && "$subcmd" == fetch && -d "$FAKE_GIT_RACE_SRC" && ! -e "${FAKE_GIT_RACE_DST:-}" ]]; then
	mv "$FAKE_GIT_RACE_SRC" "$FAKE_GIT_RACE_DST"
fi
if [[ -n "${FAKE_GIT_FAIL_SUBCMD:-}" && "$subcmd" == "$FAKE_GIT_FAIL_SUBCMD" ]]; then
	if [[ "${FAKE_GIT_QUIET_FAIL:-0}" != 1 ]]; then
		printf 'fatal: synthetic git %s failure\n' "$subcmd" >&2
	fi
	exit 128
fi
if [[ "${FAKE_GIT_MODE:-}" == fetch_then_checkout ]]; then
	step=0
	[[ -f "$FAKE_GIT_STATE" ]] && step="$(<"$FAKE_GIT_STATE")"
	if [[ "$subcmd" == fetch ]] && ((step == 0)); then
		printf '1\n' >"$FAKE_GIT_STATE"
		printf '1\n' >>"$FAKE_GIT_ATTEMPTS"
		printf 'fatal: transient fetch failure\n' >&2
		exit 128
	fi
	if [[ "$subcmd" == checkout ]] && ((step == 1)); then
		printf '2\n' >"$FAKE_GIT_STATE"
		printf '2\n' >>"$FAKE_GIT_ATTEMPTS"
		: >"$target_dir/stale-from-attempt-2"
		printf 'fatal: transient promisor checkout failure\n' >&2
		exit 128
	fi
	if [[ "$subcmd" == fetch ]] && ((step == 2)); then
		printf '3\n' >"$FAKE_GIT_STATE"
		printf '3\n' >>"$FAKE_GIT_ATTEMPTS"
	fi
elif [[ "${FAKE_GIT_MODE:-}" == always_fail_fetch && "$subcmd" == fetch ]]; then
	printf 'x\n' >>"$FAKE_GIT_ATTEMPTS"
	printf 'fatal: synthetic permanent git fetch error\n' >&2
	exit "${FAKE_GIT_EXIT:-128}"
elif [[ "${FAKE_GIT_MODE:-}" == drop_stage_after_rev_parse && "$subcmd" == rev-parse ]]; then
	sha="$("$real_git" "$@")"
	rm -rf -- "$target_dir"
	printf '%s\n' "$sha"
	exit 0
fi
exec "$real_git" "$@"
EOF
}

# Writes a PATH-prepended Git wrapper that injects controlled fetch, checkout, and race states.
write_fake_git() {
	local real_git
	real_git="$(command -v git)"
	cat >"$fake_bin/git" <<EOF
#!/usr/bin/env bash
set -euo pipefail
real_git='$real_git'
if [[ -n "\${FAKE_GIT_LOG:-}" ]]; then
	printf 'proto=%s prompt=%s args=%s\n' "\${GIT_ALLOW_PROTOCOL-unset}" "\${GIT_TERMINAL_PROMPT-unset}" "\$*" >>"\$FAKE_GIT_LOG"
fi
target_dir=""
if [[ "\${1:-}" == -C ]]; then
	target_dir="\${2:-}"
fi
subcmd=""
for tok in "\$@"; do
	case "\$tok" in
	init | config | sparse-checkout | fetch | checkout | rev-parse | status | diff | update-index | diff-files | diff-index | ls-files)
		subcmd="\$tok"
		break
		;;
	esac
done
EOF
	append_fake_git_modes
	chmod +x "$fake_bin/git"
}

# Writes a driver that runs one function of the sourced scripts in its own strict shell and prints the arrays it set.
write_call_driver() {
	call="$suite_root/call.sh"
	cat >"$call" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
. "$CALL_ROOT/scripts/ci/lib/schemas.sh"
. "$CALL_ROOT/scripts/ci/kubeconform.sh"
work_root="${CALL_WORK_ROOT:-}"
staged_files=(${CALL_MANIFEST:+"$CALL_MANIFEST"})
static_files=()
crd_patterns=()
validator_cmd=()
"$@"
printf '%s\n' ${static_files[@]+"${static_files[@]}"} ${crd_patterns[@]+"${crd_patterns[@]}"} ${validator_cmd[@]+"${validator_cmd[@]}"}
EOF
	chmod +x "$call"
	export CALL_ROOT="$repo_root"
}

# Verifies sparse partial checkout, low-speed settings, commit pinning, and bad-delay rejection.
test_fetch_sparse_and_validation() {
	local dest="$suite_root/fetch-clean"
	SCHEMA_FETCH_DELAY_SECONDS=0 run_quiet fetch_pinned_tree "$origin_url" "$origin_commit" "$dest" '/wanted/'
	require_file "$dest/wanted/widget_v1.json" 'sparse wanted file'
	forbid_path "$dest/wanted/later_v1.json" 'historical commit pin'
	forbid_path "$dest/other" 'unselected folder'
	forbid_path "$dest/README.md" 'root file outside non-cone pattern'
	assert_eq "$(git -C "$dest" rev-parse HEAD)" "$origin_commit" 'fetched HEAD'
	assert_eq "$(git -C "$dest" config --get http.lowSpeedLimit)" '1000' 'http.lowSpeedLimit'
	assert_eq "$(git -C "$dest" config --get http.lowSpeedTime)" '60' 'http.lowSpeedTime'
	assert_eq "$(git -C "$dest" config --get maintenance.auto)" 'false' 'maintenance.auto'

	expect_failure '0000000000000000000000000000000000000000' \
		env SCHEMA_FETCH_DELAY_SECONDS=0 "$call" fetch_pinned_tree \
		"$origin_url" 0000000000000000000000000000000000000000 "$suite_root/fetch-unknown" /wanted/

	expect_exit 1 'schema checkout HEAD is' \
		env SCHEMA_FETCH_DELAY_SECONDS=0 "$call" fetch_pinned_tree \
		"$origin_url" main "$suite_root/fetch-branch" /wanted/

	local bad_delay git_log="$suite_root/bad-delay.git.log"
	for bad_delay in 61 x; do
		rm -f "$git_log"
		expect_exit 2 'SCHEMA_FETCH_DELAY_SECONDS' \
			env PATH="$fake_bin:$PATH" FAKE_GIT_LOG="$git_log" SCHEMA_FETCH_DELAY_SECONDS="$bad_delay" \
			"$call" fetch_pinned_tree "$origin_url" "$origin_commit" "$suite_root/fetch-bad" /wanted/
		forbid_path "$git_log" "git invocation on bad delay $bad_delay"
	done
}

# Verifies fetch+checkout retries from an empty destination, warning counts, backoff, and error text.
test_fetch_retries() {
	local state="$suite_root/retry.state" attempts="$suite_root/retry.attempts"
	local git_log="$suite_root/retry.git.log" sleep_log="$suite_root/retry.sleep.log"
	local dest="$suite_root/fetch-transient"
	rm -f "$state" "$attempts" "$git_log" "$sleep_log"
	local rc=0 out=""
	out="$(
		PATH="$fake_bin:$PATH" \
			FAKE_GIT_MODE=fetch_then_checkout \
			FAKE_GIT_STATE="$state" \
			FAKE_GIT_ATTEMPTS="$attempts" \
			FAKE_GIT_LOG="$git_log" \
			FAKE_SLEEP_LOG="$sleep_log" \
			SCHEMA_FETCH_DELAY_SECONDS=0 \
			fetch_pinned_tree "$origin_url" "$origin_commit" "$dest" '/wanted/' 2>&1
	)" || rc=$?
	assert_eq "$rc" '0' "2 failures then success exit status ($out)"
	assert_eq "$(wc -l <"$attempts" | tr -d ' ')" '3' 'transient retry attempt count'
	assert_eq "$(grep -c '^::warning::' <<<"$out")" '2' "transient retry warnings ($out)"
	forbid_path "$dest/stale-from-attempt-2" 'stale file from failed checkout attempt'
	require_file "$dest/wanted/widget_v1.json" 'recovered sparse file'
	forbid_path "$dest/other" 'recovered sparse exclusion'
	forbid_path "$sleep_log" 'sleep call when delay is 0'
	if ! grep -Fq 'prompt=0 args=-C' "$git_log"; then
		fail_case 'missing GIT_TERMINAL_PROMPT=0 on git calls'
	fi

	rm -f "$attempts" "$sleep_log"
	rc=0
	out="$(
		PATH="$fake_bin:$PATH" \
			FAKE_GIT_MODE=always_fail_fetch \
			FAKE_GIT_EXIT=128 \
			FAKE_GIT_ATTEMPTS="$attempts" \
			FAKE_SLEEP_LOG="$sleep_log" \
			fetch_pinned_tree "$origin_url" "$origin_commit" "$suite_root/fetch-perm" '/wanted/' 2>&1
	)" || rc=$?
	assert_eq "$rc" '128' "4th failure propagated exit status ($out)"
	assert_eq "$(wc -l <"$attempts" | tr -d ' ')" '4' 'permanent failure attempt count'
	assert_eq "$(grep -c '^::warning::' <<<"$out")" '3' "permanent failure warnings ($out)"
	if [[ "$out" != *'fatal: synthetic permanent git fetch error'* ]]; then
		fail_case "missing git error in: $out"
	fi
	assert_eq "$(tr '\n' ',' <"$sleep_log")" '10,20,40,' 'exponential backoff seconds'
}

# Verifies CRD group extraction across indentation, quotes, trailing comments, character allow-list, and 1..64 bounds.
test_crd_group_extraction() {
	local grp_dir="$suite_root/groups"
	mkdir -p "$grp_dir"
	cat >"$grp_dir/sample.yaml" <<'EOF'
# apiVersion: comment.ignored.io/v1
apiVersion: v1
---
apiVersion: "v1"
---
apiVersion: "v1" # "quoted.comment.io/v1"
apiVersion: 'v1' # 'single.comment.io/v1'
---
apiVersion: "alpha-1.example.io/v1"
---
  apiVersion: 'beta.example.io/v1alpha1'
---
      apiVersion: gamma.example.io/v2
---
apiVersion: alpha-1.example.io/v1beta1
---
apiVersion: "delta.example.io/v1alpha1" # double-quoted note
  apiVersion: 'epsilon.example.io/v1alpha1' # 'single-quoted' note
apiVersion: zeta.example.io/v2 # unquoted note
EOF
	local got
	got="$("$call" collect_crd_groups "$grp_dir/sample.yaml" | tr '\n' ',')"
	assert_eq "$got" \
		'/alpha-1.example.io/,/beta.example.io/,/delta.example.io/,/epsilon.example.io/,/gamma.example.io/,/zeta.example.io/,' \
		'extracted CRD patterns'

	printf 'apiVersion: v1\nkind: ConfigMap\n' >"$grp_dir/core-only.yaml"
	expect_exit 1 'CRD API group count outside bound 1..64: 0' \
		"$call" collect_crd_groups "$grp_dir/core-only.yaml"

	local i
	: >"$grp_dir/many.yaml"
	for ((i = 1; i <= 65; i++)); do
		printf 'apiVersion: g%02d.example.io/v1\n---\n' "$i" >>"$grp_dir/many.yaml"
	done
	expect_exit 1 'CRD API group count outside bound 1..64: 65' \
		"$call" collect_crd_groups "$grp_dir/many.yaml"

	printf 'apiVersion: BadGroup.io/v1\n' >"$grp_dir/upper.yaml"
	expect_exit 1 'invalid CRD API group: BadGroup.io' \
		"$call" collect_crd_groups "$grp_dir/upper.yaml"

	printf 'apiVersion: bad-ä.io/v1\n' >"$grp_dir/locale.yaml"
	expect_exit 1 'invalid CRD API group:' \
		"$call" collect_crd_groups "$grp_dir/locale.yaml"

	printf 'apiVersion: bad_group.io/v1\n' >"$grp_dir/underscore.yaml"
	expect_exit 1 'invalid CRD API group: bad_group.io' \
		"$call" collect_crd_groups "$grp_dir/underscore.yaml"
}

# Creates local core and CRD stub repositories for offline prepare_schemas contract checks.
init_stub_schema_pair() {
	core_stub="$suite_root/core-stub"
	crd_stub="$suite_root/crd-stub"
	mkdir -p "$core_stub/${KUBERNETES_SCHEMA_VERSION}-standalone-strict" "$core_stub/v1.0.0-standalone"
	printf '*.ignored\n' >"$core_stub/.gitignore"
	printf '{}\n' >"$core_stub/${KUBERNETES_SCHEMA_VERSION}-standalone-strict/configmap-v1.json"
	printf '{}\n' >"$core_stub/v1.0.0-standalone/old.json"
	git -C "$core_stub" init -q --template= -b main
	git -C "$core_stub" config uploadpack.allowFilter true
	git -C "$core_stub" config uploadpack.allowAnySHA1InWant true
	git -C "$core_stub" add .
	commit_fixture "$core_stub" 'core stub'
	core_stub_sha="$(git -C "$core_stub" rev-parse HEAD)"

	mkdir -p "$crd_stub/argoproj.io" "$crd_stub/unrequested.io"
	printf '*.ignored\n' >"$crd_stub/.gitignore"
	printf '{}\n' >"$crd_stub/argoproj.io/application_v1alpha1.json"
	printf '{}\n' >"$crd_stub/unrequested.io/other_v1.json"
	git -C "$crd_stub" init -q --template= -b main
	git -C "$crd_stub" config uploadpack.allowFilter true
	git -C "$crd_stub" config uploadpack.allowAnySHA1InWant true
	git -C "$crd_stub" add .
	commit_fixture "$crd_stub" 'crd stub'
	crd_stub_sha="$(git -C "$crd_stub" rev-parse HEAD)"
}

# Verifies per-run sparse schema fetch and offline KUBECONFORM_SCHEMA_DIR reuse with uncheckouted root .gitignore.
test_schema_preparation() {
	init_stub_schema_pair
	local per_run_work="$suite_root/per-run-work" manifest="$suite_root/per-run.yaml"
	mkdir -p "$per_run_work"
	printf 'apiVersion: argoproj.io/v1alpha1\nkind: Application\n' >"$manifest"
	run_quiet env -u KUBECONFORM_SCHEMA_DIR CALL_WORK_ROOT="$per_run_work" CALL_MANIFEST="$manifest" \
		KUBERNETES_SCHEMA_VERSION="$KUBERNETES_SCHEMA_VERSION" \
		KUBERNETES_SCHEMA_COMMIT="$core_stub_sha" CRD_SCHEMA_COMMIT="$crd_stub_sha" \
		"$call" prepare_schemas "file://$core_stub" "file://$crd_stub"
	require_file "$per_run_work/schemas/core/${KUBERNETES_SCHEMA_VERSION}-standalone-strict/configmap-v1.json" \
		'per-run core folder'
	forbid_path "$per_run_work/schemas/core/v1.0.0-standalone" 'per-run unselected core version'
	forbid_path "$per_run_work/schemas/core/.gitignore" 'per-run core root .gitignore outside sparse pattern'
	require_file "$per_run_work/schemas/crds/argoproj.io/application_v1alpha1.json" 'per-run requested CRD group'
	forbid_path "$per_run_work/schemas/crds/unrequested.io" 'per-run unrequested CRD group'

	cache_dir="$suite_root/cache-stub"
	local -a cached=(env SCHEMA_FETCH_DELAY_SECONDS=0 KUBECONFORM_SCHEMA_DIR="$cache_dir"
		KUBERNETES_SCHEMA_VERSION="$KUBERNETES_SCHEMA_VERSION")
	local -a pins=(KUBERNETES_SCHEMA_COMMIT="$core_stub_sha" CRD_SCHEMA_COMMIT="$crd_stub_sha")
	run_quiet "${cached[@]}" "${pins[@]}" "$call" prepare_schemas "file://$core_stub" "file://$crd_stub"
	forbid_path "$cache_dir/core/.gitignore" 'shared core root .gitignore outside sparse pattern'
	assert_eq "$(dir_entries "$cache_dir")" 'core,crds,' 'cold shared schema entries'
	run_quiet "${cached[@]}" "${pins[@]}" GIT_ALLOW_PROTOCOL=none \
		"$call" prepare_schemas file:///nonexistent file:///nonexistent
	require_file "$cache_dir/crds/unrequested.io/other_v1.json" 'full CRD catalogue in KUBECONFORM_SCHEMA_DIR'

	local warm_git_log="$suite_root/warm-verify.git.log"
	touch -t 202001010000 "$cache_dir/core/${KUBERNETES_SCHEMA_VERSION}-standalone-strict/configmap-v1.json"
	run_quiet "${cached[@]}" "${pins[@]}" PATH="$fake_bin:$PATH" FAKE_GIT_LOG="$warm_git_log" \
		"$call" prepare_schemas file:///nonexistent file:///nonexistent
	if ! grep -Fq 'proto=none ' "$warm_git_log" || grep -Fq 'proto=unset ' "$warm_git_log"; then
		fail_case "verify_schema_tree must enforce GIT_ALLOW_PROTOCOL=none: $(<"$warm_git_log")"
	fi
	if grep -Fvq 'args=--no-optional-locks ' "$warm_git_log" ||
		! grep -Fq 'diff --quiet --no-ext-diff --no-textconv --ignore-submodules=none' "$warm_git_log" ||
		! grep -Fq 'diff-index --cached --quiet HEAD' "$warm_git_log"; then
		fail_case "verify_schema_tree must run lockless diff checks: $(<"$warm_git_log")"
	fi

	# A CI cache packs the folder and unpacks it with new inodes; the copy must pass offline too.
	local unpacked="$suite_root/cache-unpacked"
	mkdir -p "$unpacked"
	tar -cf "$suite_root/cache.tar" -C "$cache_dir" .
	tar -xf "$suite_root/cache.tar" -C "$unpacked"
	run_quiet "${cached[@]}" "${pins[@]}" KUBECONFORM_SCHEMA_DIR="$unpacked" GIT_ALLOW_PROTOCOL=none \
		"$call" prepare_schemas file:///nonexistent file:///nonexistent

	expect_exit 1 "$cache_dir/core" "${cached[@]}" KUBERNETES_SCHEMA_COMMIT="$origin_commit" \
		CRD_SCHEMA_COMMIT="$crd_stub_sha" "$call" prepare_schemas x y
}

# Verifies shared tree drift refusal across ignored, hidden-untracked, modified, deleted, and staged states.
test_schema_tree_cleanliness() {
	local -a cached=(env SCHEMA_FETCH_DELAY_SECONDS=0 KUBECONFORM_SCHEMA_DIR="$cache_dir"
		KUBERNETES_SCHEMA_VERSION="$KUBERNETES_SCHEMA_VERSION"
		KUBERNETES_SCHEMA_COMMIT="$core_stub_sha" CRD_SCHEMA_COMMIT="$crd_stub_sha")
	mkdir -p "$cache_dir/core/.git/info"
	printf 'ignored.tmp\n' >"$cache_dir/core/.git/info/exclude"
	: >"$cache_dir/core/ignored.tmp"
	expect_exit 1 'must be clean at' "${cached[@]}" "$call" prepare_schemas x y
	rm -f "$cache_dir/core/ignored.tmp" "$cache_dir/core/.git/info/exclude"
	run_quiet "${cached[@]}" "$call" prepare_schemas file:///nonexistent file:///nonexistent

	git -C "$cache_dir/core" config status.showUntrackedFiles no
	: >"$cache_dir/core/untracked.tmp"
	expect_exit 1 'must be clean at' "${cached[@]}" "$call" prepare_schemas x y
	rm -f "$cache_dir/core/untracked.tmp"
	git -C "$cache_dir/core" config --unset status.showUntrackedFiles
	run_quiet "${cached[@]}" "$call" prepare_schemas file:///nonexistent file:///nonexistent

	local tracked="$cache_dir/crds/unrequested.io/other_v1.json"
	printf '{"tampered":true}\n' >"$tracked"
	expect_exit 1 'must be clean at' "${cached[@]}" "$call" prepare_schemas x y
	git -C "$cache_dir/crds" checkout -q -- .
	run_quiet "${cached[@]}" "$call" prepare_schemas file:///nonexistent file:///nonexistent

	rm -f "$tracked"
	expect_exit 1 'must be clean at' "${cached[@]}" "$call" prepare_schemas x y
	git -C "$cache_dir/crds" checkout -q -- .
	run_quiet "${cached[@]}" "$call" prepare_schemas file:///nonexistent file:///nonexistent

	printf '{"staged":true}\n' >"$tracked"
	git -C "$cache_dir/crds" add unrequested.io/other_v1.json
	expect_exit 1 'must be clean at' "${cached[@]}" "$call" prepare_schemas x y
	git -C "$cache_dir/crds" reset -q HEAD -- .
	git -C "$cache_dir/crds" checkout -q -- .
	run_quiet "${cached[@]}" "$call" prepare_schemas file:///nonexistent file:///nonexistent
}

# Verifies shared tree reuse under held index.lock, touched timestamps, mode drift, and unreadable folders.
test_schema_tree_locks_and_modes() {
	local -a cached=(env SCHEMA_FETCH_DELAY_SECONDS=0 KUBECONFORM_SCHEMA_DIR="$cache_dir"
		KUBERNETES_SCHEMA_VERSION="$KUBERNETES_SCHEMA_VERSION"
		KUBERNETES_SCHEMA_COMMIT="$core_stub_sha" CRD_SCHEMA_COMMIT="$crd_stub_sha")
	local tracked="$cache_dir/crds/unrequested.io/other_v1.json"

	touch -t 202102030405 "$tracked"
	run_quiet "${cached[@]}" "$call" prepare_schemas file:///nonexistent file:///nonexistent

	chmod +x "$tracked"
	expect_exit 1 'must be clean at' "${cached[@]}" "$call" prepare_schemas x y
	git -C "$cache_dir/crds" checkout -q -- .
	run_quiet "${cached[@]}" "$call" prepare_schemas file:///nonexistent file:///nonexistent

	: >"$cache_dir/core/.git/index.lock"
	: >"$cache_dir/crds/.git/index.lock"
	run_quiet "${cached[@]}" "$call" prepare_schemas file:///nonexistent file:///nonexistent
	require_file "$cache_dir/core/.git/index.lock" 'core index.lock untouched'
	printf '{"tampered":true}\n' >"$tracked"
	expect_exit 1 'must be clean at' "${cached[@]}" "$call" prepare_schemas x y
	rm -f "$cache_dir/core/.git/index.lock" "$cache_dir/crds/.git/index.lock"
	git -C "$cache_dir/crds" checkout -q -- .
	run_quiet "${cached[@]}" "$call" prepare_schemas file:///nonexistent file:///nonexistent

	if ! is_root_uid 'unreadable extra schema folder'; then
		local extra_locked="$cache_dir/core/extra-locked"
		mkdir -p "$extra_locked"
		: >"$extra_locked/hidden.json"
		chmod 000 "$extra_locked"
		expect_exit_with_chmod "$extra_locked" 0700 1 'must be clean at' \
			"${cached[@]}" "$call" prepare_schemas x y
		rm -rf "$extra_locked"
		run_quiet "${cached[@]}" "$call" prepare_schemas file:///nonexistent file:///nonexistent
	fi
}

# Verifies refusal on Git plumbing errors, unborn repositories without commits, and uninitialized nested folders.
test_schema_tree_invalid_git() {
	local -a pins=(SCHEMA_FETCH_DELAY_SECONDS=0 KUBERNETES_SCHEMA_VERSION="$KUBERNETES_SCHEMA_VERSION"
		KUBERNETES_SCHEMA_COMMIT="$core_stub_sha" CRD_SCHEMA_COMMIT="$crd_stub_sha")
	local subcmd
	for subcmd in diff ls-files; do
		expect_exit 1 'must be clean at' env KUBECONFORM_SCHEMA_DIR="$cache_dir" "${pins[@]}" \
			PATH="$fake_bin:$PATH" FAKE_GIT_FAIL_SUBCMD="$subcmd" "$call" prepare_schemas x y
	done
	expect_exit 1 'must be clean at' env KUBECONFORM_SCHEMA_DIR="$cache_dir" "${pins[@]}" \
		PATH="$fake_bin:$PATH" FAKE_GIT_FAIL_SUBCMD=ls-files FAKE_GIT_QUIET_FAIL=1 "$call" prepare_schemas x y

	mkdir -p "$core_stub/nested-cache/core"
	expect_exit 1 'HEAD=none' env KUBECONFORM_SCHEMA_DIR="$core_stub/nested-cache" "${pins[@]}" \
		"$call" prepare_schemas x y
	rm -rf "$core_stub/nested-cache"

	local unborn_dir="$suite_root/unborn-schemas" unborn_out="" unborn_rc=0
	mkdir -p "$unborn_dir/core"
	git -C "$unborn_dir/core" init -q --template=
	unborn_out="$(env LC_ALL=C KUBECONFORM_SCHEMA_DIR="$unborn_dir" "${pins[@]}" \
		"$call" prepare_schemas x y 2>&1)" || unborn_rc=$?
	assert_eq "$unborn_rc" '1' "unborn schema tree exit code ($unborn_out)"
	if [[ "$unborn_out" != *'must be clean at'* || "$unborn_out" != *'HEAD=none'* ||
		"$unborn_out" == *'ambiguous argument'* ]]; then
		fail_case "unexpected unborn schema tree diagnostic: $unborn_out"
	fi
}

# Verifies concurrent schema publication keeps the winning inode and rejects a bad winner without leaking staging folders.
test_schema_publish_races() {
	local winner_src="$suite_root/race-winner-core" race_dir="$suite_root/race-cache"
	SCHEMA_FETCH_DELAY_SECONDS=0 run_quiet fetch_pinned_tree "file://$core_stub" "$core_stub_sha" \
		"$winner_src" "/${KUBERNETES_SCHEMA_VERSION}-standalone-strict/"
	local winner_ino
	winner_ino="$(path_inode "$winner_src")"
	run_quiet env PATH="$fake_bin:$PATH" FAKE_GIT_RACE_SRC="$winner_src" \
		FAKE_GIT_RACE_DST="$race_dir/core" SCHEMA_FETCH_DELAY_SECONDS=0 \
		KUBECONFORM_SCHEMA_DIR="$race_dir" KUBERNETES_SCHEMA_VERSION="$KUBERNETES_SCHEMA_VERSION" \
		KUBERNETES_SCHEMA_COMMIT="$core_stub_sha" CRD_SCHEMA_COMMIT="$crd_stub_sha" \
		"$call" prepare_schemas "file://$core_stub" "file://$crd_stub"
	assert_eq "$(path_inode "$race_dir/core")" "$winner_ino" 'winning published tree inode'
	assert_eq "$(dir_entries "$race_dir")" 'core,crds,' 'race cache has no leftover private folder'

	local wrong_src="$suite_root/race-wrong-core" bad_race_dir="$suite_root/bad-race-cache"
	SCHEMA_FETCH_DELAY_SECONDS=0 run_quiet fetch_pinned_tree "$origin_url" "$origin_commit" \
		"$wrong_src" '/wanted/'
	local wrong_ino
	wrong_ino="$(path_inode "$wrong_src")"
	expect_exit 1 'must be clean at' env PATH="$fake_bin:$PATH" FAKE_GIT_RACE_SRC="$wrong_src" \
		FAKE_GIT_RACE_DST="$bad_race_dir/core" SCHEMA_FETCH_DELAY_SECONDS=0 \
		KUBECONFORM_SCHEMA_DIR="$bad_race_dir" KUBERNETES_SCHEMA_VERSION="$KUBERNETES_SCHEMA_VERSION" \
		KUBERNETES_SCHEMA_COMMIT="$core_stub_sha" CRD_SCHEMA_COMMIT="$crd_stub_sha" \
		"$call" prepare_schemas "file://$core_stub" "file://$crd_stub"
	assert_eq "$(path_inode "$bad_race_dir/core")" "$wrong_ino" 'wrong published tree not deleted'
	assert_eq "$(dir_entries "$bad_race_dir")" 'core,' 'failed race has no leftover private folder'
}

# Verifies recovery past leftover private staging folders, failed-fetch cleanup on exit, and rename-error diagnostics.
test_schema_interrupted_fill() {
	local partial_dir="$suite_root/partial-cache" leftover
	mkdir -p "$partial_dir"
	leftover="$(mktemp -d "$partial_dir/core.tmp.XXXXXX")"
	git -C "$leftover" init -q --template=
	: >"$leftover/half-written.json"
	run_quiet env SCHEMA_FETCH_DELAY_SECONDS=0 KUBECONFORM_SCHEMA_DIR="$partial_dir" \
		KUBERNETES_SCHEMA_VERSION="$KUBERNETES_SCHEMA_VERSION" \
		KUBERNETES_SCHEMA_COMMIT="$core_stub_sha" CRD_SCHEMA_COMMIT="$crd_stub_sha" \
		"$call" prepare_schemas "file://$core_stub" "file://$crd_stub"
	require_file "$partial_dir/core/${KUBERNETES_SCHEMA_VERSION}-standalone-strict/configmap-v1.json" \
		'fetched core despite leftover private folder'
	assert_eq "$(dir_entries "$partial_dir")" "core,$(basename "$leftover"),crds," \
		'only pre-existing leftover plus published trees remain'

	local fail_dir="$suite_root/fail-cache" fail_attempts="$suite_root/fail-cache.attempts"
	expect_exit 128 'fatal: synthetic permanent git fetch error' \
		env PATH="$fake_bin:$PATH" FAKE_GIT_MODE=always_fail_fetch FAKE_GIT_ATTEMPTS="$fail_attempts" \
		SCHEMA_FETCH_DELAY_SECONDS=0 KUBECONFORM_SCHEMA_DIR="$fail_dir" \
		KUBERNETES_SCHEMA_VERSION="$KUBERNETES_SCHEMA_VERSION" \
		KUBERNETES_SCHEMA_COMMIT="$core_stub_sha" CRD_SCHEMA_COMMIT="$crd_stub_sha" \
		"$call" prepare_schemas "file://$core_stub" "file://$crd_stub"
	assert_eq "$(wc -l <"$fail_attempts" | tr -d ' ')" '4' 'failed shared fetch attempt count'
	forbid_path "$fail_dir/core" 'final path absent when all fetch attempts fail'
	assert_eq "$(dir_entries "$fail_dir")" '' 'no private folder left after script exit'

	local vanish_dir="$suite_root/vanish-cache"
	expect_exit 1 'No such file or directory' \
		env PATH="$fake_bin:$PATH" FAKE_GIT_MODE=drop_stage_after_rev_parse \
		SCHEMA_FETCH_DELAY_SECONDS=0 KUBECONFORM_SCHEMA_DIR="$vanish_dir" \
		KUBERNETES_SCHEMA_VERSION="$KUBERNETES_SCHEMA_VERSION" \
		KUBERNETES_SCHEMA_COMMIT="$core_stub_sha" CRD_SCHEMA_COMMIT="$crd_stub_sha" \
		"$call" prepare_schemas "file://$core_stub" "file://$crd_stub"
	forbid_path "$vanish_dir/core" 'final path absent when rename fails without winner'
	assert_eq "$(dir_entries "$vanish_dir")" '' 'no private folder left on rename error'
}

# Verifies Docker --network none, /schemas read-only mount, and native local path templates.
test_validator_cmd() {
	local docker_args
	local -a pins=(KUBERNETES_SCHEMA_VERSION="$KUBERNETES_SCHEMA_VERSION" KUBECONFORM_VERSION="$KUBECONFORM_VERSION"
		KUBECONFORM_IMAGE_DIGEST="$KUBECONFORM_IMAGE_DIGEST")
	docker_args="$(env "${pins[@]}" DOCKER_BIN="$fake_docker" \
		"$call" build_validator_cmd "" /host/schemas /host/manifests)"
	local flag
	for flag in \
		'--network' 'none' '--read-only' '--cap-drop' 'ALL' '--security-opt' 'no-new-privileges' \
		'/host/manifests:/manifests:ro' '/host/schemas:/schemas:ro' \
		'-strict' "${KUBERNETES_SCHEMA_VERSION#v}" '-skip' 'AppStack' \
		'/schemas/core/{{.NormalizedKubernetesVersion}}-standalone{{.StrictSuffix}}/{{.ResourceKind}}{{.KindSuffix}}.json' \
		'/schemas/crds/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json' \
		'/manifests'; do
		if ! grep -Fxq -- "$flag" <<<"$docker_args"; then
			fail_case "Docker validator lacks $flag in: $docker_args"
		fi
	done
	if grep -Fq 'http' <<<"$docker_args" || grep -Fq -- '-cache' <<<"$docker_args"; then
		fail_case "Docker validator retained network or cache flag: $docker_args"
	fi

	local native_args
	native_args="$(env "${pins[@]}" "$call" build_validator_cmd "$fake" /host/schemas /host/manifests)"
	for flag in \
		"$fake" '-strict' "${KUBERNETES_SCHEMA_VERSION#v}" '-skip' 'AppStack' \
		'/host/schemas/core/{{.NormalizedKubernetesVersion}}-standalone{{.StrictSuffix}}/{{.ResourceKind}}{{.KindSuffix}}.json' \
		'/host/schemas/crds/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json' \
		'/host/manifests'; do
		if ! grep -Fxq -- "$flag" <<<"$native_args"; then
			fail_case "native validator lacks $flag in: $native_args"
		fi
	done
	if grep -Fq 'http' <<<"$native_args" || grep -Fq -- '-cache' <<<"$native_args"; then
		fail_case "native validator retained network or cache flag: $native_args"
	fi
}

# Verifies usage, layout, version-mismatch, and symlink guards on the kubeconform.sh entrypoint.
test_cli_guards() {
	expect_exit 2 'usage:' bash "$repo_root/scripts/ci/kubeconform.sh" --bad
	mkdir -p "$suite_root/no-deploy"
	expect_exit 1 'Kubernetes validation requires deploy/' \
		bash "$repo_root/scripts/ci/kubeconform.sh" --root "$suite_root/no-deploy"

	local wrong_root symlink_root fake_log="$suite_root/fake.log"
	wrong_root="$(new_fixture wrong-version negative/clean-configmap.yaml)"
	expect_failure 'kubeconform version is v0.0.0, want v0.8.0' \
		env FAKE_LOG="$fake_log" FAKE_VERSION=v0.0.0 KUBECONFORM_BIN="$fake" \
		bash "$repo_root/scripts/ci/kubeconform.sh" --root "$wrong_root"

	symlink_root="$(new_fixture symlink negative/clean-configmap.yaml)"
	ln -s static.yaml "$symlink_root/deploy/alias.yaml"
	expect_failure 'kubeconform refuses symlink input' \
		env FAKE_LOG="$fake_log" KUBECONFORM_BIN="$fake" \
		bash "$repo_root/scripts/ci/kubeconform.sh" --root "$symlink_root"
}

# Verifies --cache-key exact format, per-pin sensitivity, missing-pin errors, and zero Git invocations.
test_cache_key() {
	local git_log="$suite_root/cache-key.git.log"
	local want="kubeconform-schemas-${KUBERNETES_SCHEMA_VERSION}-${KUBERNETES_SCHEMA_COMMIT}-${CRD_SCHEMA_COMMIT}-${KUBECONFORM_VERSION}"
	rm -f "$git_log"
	local got
	got="$(PATH="$fake_bin:$PATH" FAKE_GIT_LOG="$git_log" bash "$repo_root/scripts/ci/kubeconform.sh" --cache-key)"
	assert_eq "$got" "$want" 'exact --cache-key line'
	forbid_path "$git_log" 'git call during --cache-key'
	expect_exit 2 'usage:' bash "$repo_root/scripts/ci/kubeconform.sh" --cache-key extra

	local key_repo="$suite_root/key-repo" pin mutated seen="$want,"
	mkdir -p "$key_repo/scripts/ci" "$key_repo/tools"
	install -m 0755 "$repo_root/scripts/ci/kubeconform.sh" "$key_repo/scripts/ci/kubeconform.sh"
	for pin in KUBERNETES_SCHEMA_VERSION KUBERNETES_SCHEMA_COMMIT CRD_SCHEMA_COMMIT KUBECONFORM_VERSION; do
		sed "s/^${pin}=.*/${pin}=changed-${pin}/" "$repo_root/tools/tool-versions.env" \
			>"$key_repo/tools/tool-versions.env"
		mutated="$(PATH="$fake_bin:$PATH" FAKE_GIT_LOG="$git_log" bash "$key_repo/scripts/ci/kubeconform.sh" --cache-key)"
		if [[ -z "$mutated" || ",$seen" == *",$mutated,"* ]]; then
			fail_case "--cache-key did not change uniquely for $pin: $mutated"
		fi
		seen="${seen}${mutated},"
		grep -Ev "^${pin}=" "$repo_root/tools/tool-versions.env" >"$key_repo/tools/tool-versions.env"
		expect_exit 1 "$pin" env "${pin}=ambient-leak" PATH="$fake_bin:$PATH" FAKE_GIT_LOG="$git_log" \
			bash "$key_repo/scripts/ci/kubeconform.sh" --cache-key
		sed "s/^${pin}=.*/${pin}=/" "$repo_root/tools/tool-versions.env" >"$key_repo/tools/tool-versions.env"
		expect_exit 1 "$pin" env PATH="$fake_bin:$PATH" FAKE_GIT_LOG="$git_log" \
			bash "$key_repo/scripts/ci/kubeconform.sh" --cache-key
		forbid_path "$git_log" "git call during --cache-key ($pin)"
	done
}

# Python validator kept outside check_workflow_kubeconform_cache so every shell function stays concise.
workflow_cache_check="$(
	cat <<'PY'
import json
import pathlib
import re
import sys

job = json.loads(pathlib.Path(sys.argv[1]).read_text(encoding="utf-8"))
ref = json.loads(pathlib.Path(sys.argv[2]).read_text(encoding="utf-8"))
wf_text = pathlib.Path(sys.argv[3]).read_text(encoding="utf-8")
ref_text = pathlib.Path(sys.argv[4]).read_text(encoding="utf-8")

job_match = re.search(r"(?ms)^  kubeconform:\n.*?(?=^  [a-zA-Z0-9_-]+:|\Z)", wf_text)
job_block = job_match.group(0) if job_match else ""
ref_steps = (ref.get("runs") or {}).get("steps") or []
ref_uses = {
    s["uses"].split("@", 1)[0]: s["uses"]
    for s in ref_steps
    if isinstance(s, dict) and isinstance(s.get("uses"), str)
}
want_restore = ref_uses["actions/cache/restore"]
want_save = ref_uses["actions/cache/save"]
for action_ref in (want_restore, want_save):
    m = re.search(rf"uses:\s+{re.escape(action_ref)}\s+#\s+\S+", ref_text)
    if not m or m.group(0) not in job_block:
        sys.exit(f"missing pinned cache action line with comment: {action_ref}")

steps = job.get("steps") or []
if any(isinstance(s, dict) and str(s.get("uses", "")).startswith("actions/cache@") for s in steps):
    sys.exit("kubeconform job must use restore/save, not post-job actions/cache")


def find_one(label, pred):
    hits = [i for i, s in enumerate(steps) if isinstance(s, dict) and pred(s)]
    if len(hits) != 1:
        sys.exit(f"expected 1 {label} step, got {len(hits)}")
    return hits[0], steps[hits[0]]


mirror_i, _ = find_one(
    "docker-hub-mirror",
    lambda s: str(s.get("uses", "")).startswith("plurano/horistes/actions/docker-hub-mirror@"),
)
key_i, key_s = find_one(
    "cache-key",
    lambda s: "scripts/ci/kubeconform.sh --cache-key" in str(s.get("run", "")),
)
res_i, res_s = find_one(
    "cache-restore",
    lambda s: str(s.get("uses", "")).startswith("actions/cache/restore@"),
)
val_i, val_s = find_one(
    "validate",
    lambda s: "scripts/ci/kubeconform.sh" in str(s.get("run", ""))
    and "--cache-key" not in str(s.get("run", "")),
)
sav_i, sav_s = find_one(
    "cache-save",
    lambda s: str(s.get("uses", "")).startswith("actions/cache/save@"),
)

if not (mirror_i < key_i < res_i < val_i and sav_i == val_i + 1):
    sys.exit(f"bad step order: mirror={mirror_i} key={key_i} restore={res_i} validate={val_i} save={sav_i}")

key_id = key_s.get("id") or ""
if not key_id:
    sys.exit("cache-key step lacks id")
key_lines = [
    ln.strip()
    for ln in str(key_s.get("run", "")).splitlines()
    if ln.strip() and not ln.strip().startswith("#")
]
if any(
    ("GITHUB_OUTPUT" in ln or ln.startswith(("echo ", "printf "))) and ("$(" in ln or "`" in ln)
    for ln in key_lines
):
    sys.exit("cache-key step uses command substitution inside output write")
want_key_lines = [
    'key="$(bash scripts/ci/kubeconform.sh --cache-key)"',
    "printf 'key=%s\\n' \"$key\" >> \"$GITHUB_OUTPUT\"",
]
if key_lines != want_key_lines:
    sys.exit("cache-key step must compute the key with --cache-key and write it to GITHUB_OUTPUT")

if res_s.get("uses") != want_restore or sav_s.get("uses") != want_save:
    sys.exit("restore/save action pin mismatches install-cgo-libs")
cache_id = res_s.get("id") or ""
if not cache_id:
    sys.exit("restore step lacks id")

res_w = res_s.get("with") or {}
sav_w = sav_s.get("with") or {}
if "restore-keys" in res_w or "restore-keys" in sav_w:
    sys.exit("restore-keys must not be set")
if set(res_w) != {"path", "key"} or set(sav_w) != {"path", "key"}:
    sys.exit("cache steps must set only path and key")

want_key_expr = f"${{{{ steps.{key_id}.outputs.key }}}}"
if res_w.get("key") != want_key_expr or sav_w.get("key") != want_key_expr:
    sys.exit(f"cache steps must use {want_key_expr}")

cache_path = str(res_w.get("path", ""))
if cache_path != sav_w.get("path"):
    sys.exit("restore and save paths differ")
if not re.fullmatch(r"~/\.cache/[A-Za-z0-9._-]+(?:/[A-Za-z0-9._-]+)*", cache_path) or ".." in cache_path.split("/"):
    sys.exit(f"cache path must be below ~/.cache/: {cache_path}")

subpath = cache_path[2:]
val_env = val_s.get("env") or {}
if "KUBECONFORM_SCHEMA_DIR" in val_env:
    sys.exit("validate step must not set unexpanded KUBECONFORM_SCHEMA_DIR in YAML env")
want_run = f'KUBECONFORM_SCHEMA_DIR="$HOME/{subpath}" bash scripts/ci/kubeconform.sh'
if str(val_s.get("run", "")).strip() != want_run:
    sys.exit(f"validate step run must equal {want_run!r}")

want_if = f"success() && steps.{cache_id}.outputs.cache-hit != 'true'"
if str(sav_s.get("if", "")).strip() != want_if:
    sys.exit(f"save step if must equal {want_if!r}")
PY
)"
readonly workflow_cache_check

# Parses job kubeconform and install-cgo-libs with yq and validates schema cache invariants.
check_workflow_kubeconform_cache() {
	local workflow="$1"
	local ref_action="$2"
	local yq_bin="${YQ_BIN:-}"
	if [[ -z "$yq_bin" ]]; then
		yq_bin="$(command -v yq)" || {
			printf 'yq is required to check workflow cache wiring\n' >&2
			return 1
		}
	fi
	local job_json="$suite_root/kubeconform-job.json"
	local ref_json="$suite_root/install-cgo-libs.json"
	"$yq_bin" -e -o=json '.jobs.kubeconform' "$workflow" >"$job_json" || return 1
	"$yq_bin" -e -o=json '.' "$ref_action" >"$ref_json" || return 1
	python3 -B -c "$workflow_cache_check" "$job_json" "$ref_json" "$workflow" "$ref_action"
}

# Mutates ci.yml with yq and asserts check_workflow_kubeconform_cache rejects the broken workflow.
reject_workflow_mutation() {
	local yq_bin="$1" wf="$2" ref="$3" expr="$4" expected="$5"
	local mut="$suite_root/ci-mutated.yml"
	"$yq_bin" "$expr" "$wf" >"$mut"
	expect_failure "$expected" check_workflow_kubeconform_cache "$mut" "$ref"
}

# Verifies ci.yml kubeconform schema cache wiring and planted negative workflow mutations.
test_workflow_cache_wiring() {
	local wf="$repo_root/.github/workflows/ci.yml"
	local ref="$repo_root/.github/actions/install-cgo-libs/action.yml"
	check_workflow_kubeconform_cache "$wf" "$ref"

	local yq_bin="${YQ_BIN:-}"
	[[ -n "$yq_bin" ]] || yq_bin="$(command -v yq)"
	reject_workflow_mutation "$yq_bin" "$wf" "$ref" \
		'(.jobs.kubeconform.steps[] | select((.uses // "") | test("^actions/cache/save@"))).with.path = "~/.cache/other"' \
		'restore and save paths differ'
	reject_workflow_mutation "$yq_bin" "$wf" "$ref" \
		'(.jobs.kubeconform.steps[] | select((.uses // "") | test("^actions/cache/(restore|save)@"))).with.path = "~/other"' \
		'below ~/.cache/'
	reject_workflow_mutation "$yq_bin" "$wf" "$ref" \
		'(.jobs.kubeconform.steps[] | select((.uses // "") | test("^actions/cache/restore@"))).with."restore-keys" = "kubeconform-"' \
		'restore-keys must not be set'
	# shellcheck disable=SC2016 # Match literal GitHub Actions expression substring.
	reject_workflow_mutation "$yq_bin" "$wf" "$ref" \
		'(.jobs.kubeconform.steps[] | select((.uses // "") | test("^actions/cache/save@"))).with.key = "literal"' \
		'must use ${{ steps.'
	reject_workflow_mutation "$yq_bin" "$wf" "$ref" \
		'(.jobs.kubeconform.steps[] | select((.run // "") | test("kubeconform\\.sh$"))).run = "bash scripts/ci/kubeconform.sh"' \
		'validate step run'
	reject_workflow_mutation "$yq_bin" "$wf" "$ref" \
		'(.jobs.kubeconform.steps[] | select((.run // "") | test("kubeconform\\.sh$"))).env.KUBECONFORM_SCHEMA_DIR = "~/.cache/kubeconform-schemas"' \
		'unexpanded KUBECONFORM_SCHEMA_DIR'
	reject_workflow_mutation "$yq_bin" "$wf" "$ref" \
		'del(.jobs.kubeconform.steps[] | select((.uses // "") | test("^actions/cache/save@")).if)' \
		'save step if must equal'
	reject_workflow_mutation "$yq_bin" "$wf" "$ref" \
		'(.jobs.kubeconform.steps[] | select((.uses // "") | test("^actions/cache/save@"))).if = "steps.schema-cache.outputs.cache-hit != '\''true'\''"' \
		'save step if must equal'
	reject_workflow_mutation "$yq_bin" "$wf" "$ref" \
		'(.jobs.kubeconform.steps[] | select((.uses // "") | test("^actions/cache/save@"))).if = "success()"' \
		'save step if must equal'
	# shellcheck disable=SC2016 # Plant literal command substitution inside GITHUB_OUTPUT write.
	reject_workflow_mutation "$yq_bin" "$wf" "$ref" \
		'(.jobs.kubeconform.steps[] | select(.id == "schema-key")).run = "echo \"key=$(bash scripts/ci/kubeconform.sh --cache-key)\" >> \"$GITHUB_OUTPUT\""' \
		'command substitution inside output write'
	# shellcheck disable=SC2016 # Plant a constant key write after discarding the computed key.
	reject_workflow_mutation "$yq_bin" "$wf" "$ref" \
		'(.jobs.kubeconform.steps[] | select(.id == "schema-key")).run = "bash scripts/ci/kubeconform.sh --cache-key >/dev/null\nprintf '\''key=%s\\n'\'' \"static\" >> \"$GITHUB_OUTPUT\""' \
		'must compute the key'
	# shellcheck disable=SC2016 # Plant a constant in place of the computed key in the write.
	reject_workflow_mutation "$yq_bin" "$wf" "$ref" \
		'(.jobs.kubeconform.steps[] | select(.id == "schema-key")).run = "key=\"$(bash scripts/ci/kubeconform.sh --cache-key)\"\nprintf '\''key=%s\\n'\'' \"static\" >> \"$GITHUB_OUTPUT\""' \
		'must compute the key'
	reject_workflow_mutation "$yq_bin" "$wf" "$ref" \
		'.jobs.kubeconform.steps = ([.jobs.kubeconform.steps[] | select((.uses // "") | test("^actions/cache/save@") | not)] + [.jobs.kubeconform.steps[] | select((.uses // "") | test("^actions/cache/save@"))])' \
		'bad step order'
}

# Verifies static manifest filtering, deleted-file skipping, work_root lifecycle, and Git/sort error refusal.
test_static_manifest_selection() {
	local skip_root fake_log="$suite_root/fake.log"
	skip_root="$(new_fixture skip-cases negative/clean-configmap.yaml)"
	printf 'config:\n  env: dev\n' >"$skip_root/deploy/no-headers.yaml"
	printf 'apiVersion: v1\n\n' >"$skip_root/deploy/no-kind.yml"
	cp "$skip_root/deploy/static.yaml" "$skip_root/deploy/deleted.yaml"
	git -C "$skip_root" add deploy/no-headers.yaml deploy/no-kind.yml deploy/deleted.yaml
	commit_fixture "$skip_root" 'track headerless and soon-deleted files'
	rm -f "$skip_root/deploy/deleted.yaml"
	cp "$skip_root/deploy/static.yaml" "$skip_root/deploy/untracked.yml"
	assert_eq "$("$call" collect_static_manifests "$skip_root" | tr '\n' ',')" \
		'deploy/static.yaml,deploy/untracked.yml,' \
		'headerless and tracked-deleted files skipped while valid manifests remain'
	assert_eq "$(dir_entries "$TMPDIR")" '' 'direct caller work_root removed on exit'

	local preset_work="$suite_root/preset-work"
	mkdir -p "$preset_work"
	assert_eq "$(CALL_WORK_ROOT="$preset_work" "$call" collect_static_manifests "$skip_root" | tr '\n' ',')" \
		'deploy/static.yaml,deploy/untracked.yml,' 'preset work_root direct call'
	require_file "$preset_work/static-sorted.nul" 'preset work_root reused'
	assert_eq "$(dir_entries "$TMPDIR")" '' 'preset work_root creates no extra temp folder'

	expect_exit 1 'fatal: synthetic git ls-files failure' \
		env PATH="$fake_bin:$PATH" FAKE_GIT_FAIL_SUBCMD=ls-files \
		FAKE_LOG="$fake_log" KUBECONFORM_BIN="$fake" \
		bash "$repo_root/scripts/ci/kubeconform.sh" --root "$skip_root"
	expect_exit 1 "failed to list static manifests under $skip_root" \
		env PATH="$fake_bin:$PATH" FAKE_GIT_FAIL_SUBCMD=ls-files FAKE_GIT_QUIET_FAIL=1 \
		"$call" collect_static_manifests "$skip_root"
	expect_exit 1 "failed to sort static manifests under $skip_root" \
		env PATH="$fake_bin:$PATH" FAKE_SORT_FAIL=1 \
		"$call" collect_static_manifests "$skip_root"
	assert_eq "$(dir_entries "$TMPDIR")" '' 'failed listing work_root removed on exit'
}

# Verifies unreadable deploy folders and unreadable tracked manifests fail closed and name the path.
test_static_manifest_modes() {
	if is_root_uid 'unreadable static manifest and folder checks'; then
		return 0
	fi
	local fake_log="$suite_root/fake.log"

	local folder_root
	folder_root="$(new_fixture unreadable-folder negative/clean-configmap.yaml)"
	mkdir -p "$folder_root/deploy/locked-dir"
	cp "$folder_root/deploy/static.yaml" "$folder_root/deploy/locked-dir/hidden.yaml"
	chmod 000 "$folder_root/deploy/locked-dir"
	expect_exit_with_chmod "$folder_root/deploy/locked-dir" 0700 1 'deploy/locked-dir' \
		"$call" collect_static_manifests "$folder_root"
	chmod 000 "$folder_root/deploy/locked-dir"
	expect_exit_with_chmod "$folder_root/deploy/locked-dir" 0700 1 'deploy/locked-dir' \
		env FAKE_LOG="$fake_log" KUBECONFORM_BIN="$fake" \
		bash "$repo_root/scripts/ci/kubeconform.sh" --root "$folder_root"

	local file_root
	file_root="$(new_fixture unreadable-manifest negative/clean-configmap.yaml)"
	cp "$file_root/deploy/static.yaml" "$file_root/deploy/locked-manifest.yaml"
	git -C "$file_root" add deploy/locked-manifest.yaml
	commit_fixture "$file_root" 'track unreadable manifest next to readable one'
	chmod 000 "$file_root/deploy/locked-manifest.yaml"
	expect_exit_with_chmod "$file_root/deploy/locked-manifest.yaml" 0600 1 'deploy/locked-manifest.yaml' \
		"$call" collect_static_manifests "$file_root"
	chmod 000 "$file_root/deploy/locked-manifest.yaml"
	expect_exit_with_chmod "$file_root/deploy/locked-manifest.yaml" 0600 1 'deploy/locked-manifest.yaml' \
		env FAKE_LOG="$fake_log" KUBECONFORM_BIN="$fake" \
		bash "$repo_root/scripts/ci/kubeconform.sh" --root "$file_root"
	assert_eq "$(dir_entries "$TMPDIR")" '' 'mode-failure work_root removed on exit'
}

# Populates shared KUBECONFORM_SCHEMA_DIR once and checks required arguments, failure, and drift guards.
test_shared_schema_contract() {
	shared_schemas="$suite_root/shared-schemas"
	export KUBECONFORM_SCHEMA_DIR="$shared_schemas"

	local clean_root fake_log="$suite_root/fake.log"
	clean_root="$(new_fixture fake-clean negative/clean-configmap.yaml)"
	# The one download runs with a Git hook's variables, which must never redirect it into the caller's repository.
	local victim="$suite_root/hook-victim" before
	git clone -q "$origin_url" "$victim"
	before="$(cat "$victim/.git/HEAD" "$victim/.git/config")"
	run_quiet env GIT_DIR="$victim/.git" GIT_WORK_TREE="$victim" \
		FAKE_LOG="$fake_log" KUBECONFORM_BIN="$fake" \
		bash "$repo_root/scripts/ci/kubeconform.sh" --root "$clean_root"
	assert_eq "$(cat "$victim/.git/HEAD" "$victim/.git/config")" "$before" 'repository of the calling Git hook'
	local required
	for required in \
		'-strict' \
		"-kubernetes-version ${KUBERNETES_SCHEMA_VERSION#v}" \
		'-skip AppStack' \
		"$shared_schemas/core/{{.NormalizedKubernetesVersion}}-standalone{{.StrictSuffix}}/{{.ResourceKind}}{{.KindSuffix}}.json" \
		"$shared_schemas/crds/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json"; do
		if ! grep -Fq -- "$required" "$fake_log"; then
			fail_case "kubeconform contract lacks: $required"
		fi
	done
	if grep -Fq 'http' "$fake_log"; then
		fail_case "kubeconform arguments must not hold http: $(<"$fake_log")"
	fi

	local failure_root
	failure_root="$(new_fixture scanner-failure negative/clean-configmap.yaml)"
	expect_failure 'synthetic kubeconform failure' \
		env FAKE_LOG="$fake_log" FAKE_FAIL=true KUBECONFORM_BIN="$fake" \
		bash "$repo_root/scripts/ci/kubeconform.sh" --root "$failure_root"

	local bad_head_dir="$suite_root/bad-head-schemas"
	mkdir -p "$bad_head_dir"
	run_quiet fetch_pinned_tree "$origin_url" "$origin_commit" "$bad_head_dir/core" '/wanted/'
	expect_exit 1 "$bad_head_dir/core" \
		env KUBECONFORM_SCHEMA_DIR="$bad_head_dir" FAKE_LOG="$fake_log" KUBECONFORM_BIN="$fake" \
		bash "$repo_root/scripts/ci/kubeconform.sh" --root "$clean_root"

	local core_cm="$shared_schemas/core/${KUBERNETES_SCHEMA_VERSION}-standalone-strict/configmap-v1.json"
	printf '\n' >>"$core_cm"
	expect_exit 1 "$shared_schemas/core" \
		env FAKE_LOG="$fake_log" KUBECONFORM_BIN="$fake" \
		bash "$repo_root/scripts/ci/kubeconform.sh" --root "$clean_root"
	git --git-dir="$shared_schemas/core/.git" --work-tree="$shared_schemas/core" checkout -q -- .
}

# Verifies kubeconform.sh removes its unpublished private staging folder on entrypoint exit after failed fetches.
test_shared_schema_failed_fetch_cleanup() {
	local fail_root fail_dir="$suite_root/e2e-fail-schemas"
	local fail_attempts="$suite_root/e2e-fail.attempts" fake_log="$suite_root/e2e-fake.log"
	fail_root="$(new_fixture e2e-fail-fetch negative/clean-configmap.yaml)"
	expect_exit 128 'fatal: synthetic permanent git fetch error' \
		env PATH="$fake_bin:$PATH" FAKE_GIT_MODE=always_fail_fetch FAKE_GIT_ATTEMPTS="$fail_attempts" \
		SCHEMA_FETCH_DELAY_SECONDS=0 KUBECONFORM_SCHEMA_DIR="$fail_dir" \
		FAKE_LOG="$fake_log" KUBECONFORM_BIN="$fake" \
		bash "$repo_root/scripts/ci/kubeconform.sh" --root "$fail_root"
	assert_eq "$(wc -l <"$fail_attempts" | tr -d ' ')" '4' 'entrypoint failed fetch attempt count'
	forbid_path "$fail_dir/core" 'entrypoint final path absent after failed fetch'
	assert_eq "$(dir_entries "$fail_dir")" '' 'entrypoint exit trap removed private folder'
}

# Runs live kubeconform checks for missing schemas and HISS positive, negative, and gap shapes.
test_shared_schema_live_cases() {
	local unknown_root
	unknown_root="$(new_fixture unknown-schema negative/clean-configmap.yaml)"
	cat >"$unknown_root/deploy/unknown.yaml" <<'EOF'
apiVersion: unknown.example.invalid/v1
kind: Widget
metadata:
  name: unmapped-widget
EOF
	git -C "$unknown_root" add deploy/unknown.yaml
	expect_failure 'could not find schema for Widget' \
		bash "$repo_root/scripts/ci/kubeconform.sh" --root "$unknown_root"

	local positive_root shape hiss_root
	positive_root="$(new_fixture hiss-positive positive/unknown-field.yaml)"
	expect_failure "additional properties 'unknownField' not allowed" \
		bash "$repo_root/scripts/ci/kubeconform.sh" --root "$positive_root"
	for shape in negative/clean-configmap.yaml gap/local-appstack.yaml; do
		hiss_root="$(new_fixture "hiss-${shape%%/*}" "$shape")"
		run_quiet bash "$repo_root/scripts/ci/kubeconform.sh" --root "$hiss_root"
	done
}

init_local_schema_repo
write_fake_validators
write_fake_git
write_call_driver
test_fetch_sparse_and_validation
test_fetch_retries
test_crd_group_extraction
test_schema_preparation
test_schema_tree_cleanliness
test_schema_tree_locks_and_modes
test_schema_tree_invalid_git
test_schema_publish_races
test_schema_interrupted_fill
test_validator_cmd
test_cli_guards
test_cache_key
test_workflow_cache_wiring
test_static_manifest_selection
test_static_manifest_modes
test_shared_schema_contract
test_shared_schema_failed_fetch_cleanup
test_shared_schema_live_cases

printf 'kubeconform pin, schema, selection, failure, and HISS policy tests passed\n'
