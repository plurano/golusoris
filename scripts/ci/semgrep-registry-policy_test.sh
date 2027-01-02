#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root
# shellcheck source=scripts/ci/lib/policy-test.sh
. "$repo_root/scripts/ci/lib/policy-test.sh"
policy_suite_init golusoris-semgrep-registry

# Fixtures cannot inherit hook repository variables or user Git configuration.
for git_var in "${!GIT_@}"; do unset "$git_var"; done
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1

# Separate version variable keeps tool-versions_test.sh literal grep off this test.
readonly fake_version='9.9.9'
readonly fake_digest='sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
readonly fake_image="semgrep/semgrep:${fake_version}@${fake_digest}"
# Split literal prevents git grep in S1 from matching this test file itself.
readonly sec_audit_ruleset='p/security-''audit'
readonly rules_archive='.semgrep-registry-rules'
readonly first_rule='go/lang/security/audit/first.yaml'
readonly mixed_rule='javascript/lang/security/detect-pseudoRandomBytes.yaml'
readonly first_staged='go/lang/security/audit/first/first.yaml'
readonly mixed_staged='javascript/lang/security/detect-pseudorandombytes/detect-pseudoRandomBytes.yaml'

fail_case() {
	local case_id="$1"
	shift
	printf '%s: %s\n' "$case_id" "$*" >&2
	exit 1
}

stream_listing() {
	if [[ -f "$FAKE_DOCKER_TAR" ]]; then
		cat -- "$FAKE_DOCKER_TAR"
	else
		printf '<no stream recorded>\n'
	fi
}

write_fake_docker() {
	local path="$1"
	cat >"$path" <<'SH'
#!/usr/bin/env bash
set -euo pipefail
: >"$FAKE_DOCKER_CALLED"
case "${1:-}" in
	info)
		exit "${FAKE_DOCKER_INFO_STATUS:-0}"
		;;
	run)
		printf '%s\n' "$@" >"$FAKE_DOCKER_ARGS"
		archive="$(mktemp "${TMPDIR:-/tmp}/fake-docker.XXXXXX")"
		trap 'rm -f -- "$archive"' EXIT
		cat >"$archive"
		tar -tf "$archive" >"$FAKE_DOCKER_TAR"
		if [[ -n "${FAKE_DOCKER_EXTRACT:-}" ]]; then
			mkdir -p "$FAKE_DOCKER_EXTRACT"
			tar -xf "$archive" -C "$FAKE_DOCKER_EXTRACT"
		fi
		exit "${FAKE_DOCKER_STATUS:-0}"
		;;
	*)
		printf 'unexpected fake docker command: %s\n' "${1:-}" >&2
		exit 97
		;;
esac
SH
	chmod +x "$path"
}

reset_fake_docker() {
	rm -f -- "$FAKE_DOCKER_CALLED" "$FAKE_DOCKER_ARGS" "$FAKE_DOCKER_TAR"
}

commit_fixture() {
	local root="$1" message="$2"
	git -C "$root" -c user.name=policy -c user.email=policy@example.invalid -c commit.gpgsign=false \
		commit -q -m "$message"
}

init_stub_rules() {
	local root="$1"
	mkdir -p "$root/${first_rule%/*}" "$root/${mixed_rule%/*}"
	git -C "$root" init -q --template= -b develop
	git -C "$root" config uploadpack.allowAnySHA1InWant true
	printf 'rules:\n- id: first\n  message: version A\n' >"$root/$first_rule"
	printf 'rules:\n- id: detect-pseudoRandomBytes\n' >"$root/$mixed_rule"
	printf 'rules:\n- id: unlisted\n' >"$root/${first_rule%/*}/unlisted.yaml"
	git -C "$root" add .
	commit_fixture "$root" 'rules A'
}

set_rule_pin() {
	local root="$1" commit="$2"
	printf 'SEMGREP_VERSION=%s\nSEMGREP_IMAGE_DIGEST=%s\nSEMGREP_RULES_COMMIT=%s\n' \
		"$fake_version" "$fake_digest" "$commit" >"$root/tools/tool-versions.env"
}

# new_fixture creates an isolated git repository with the Semgrep runner, hook, and lib.sh.
new_fixture() (
	set -e
	local name="$1"
	local root="$suite_root/$name"
	mkdir -p "$root/scripts/ci" "$root/scripts/hooks" "$root/tools" "$root/sub" \
		"$root/.config/hiss/testdata" "$root/.config/semgrep"
	cp "$repo_root/scripts/ci/semgrep-registry.sh" "$root/scripts/ci/semgrep-registry.sh"
	cp "$repo_root/scripts/hooks/semgrep.sh" "$root/scripts/hooks/semgrep.sh"
	cp "$repo_root/scripts/hooks/lib.sh" "$root/scripts/hooks/lib.sh"
	chmod +x "$root/scripts/ci/semgrep-registry.sh" "$root/scripts/hooks/semgrep.sh"
	set_rule_pin "$root" "$stub_commit"
	printf '# fixture rule paths\n\n%s\n%s\n' "$first_rule" "$mixed_rule" \
		>"$root/.config/semgrep/registry-packs.txt"
	printf 'x = 1\n' >"$root/a.py"
	printf 'package sub\n' >"$root/sub/b.go"
	printf 'package testdata\n' >"$root/.config/hiss/testdata/x.go"
	git -C "$root" init -q --template=
	git -C "$root" add .
	commit_fixture "$root" fixture
	printf '%s\n' "$root"
)

has_arg() {
	local want="$1"
	shift
	local arg idx=0
	for arg in "$@"; do
		((idx += 1))
		if (( idx > 256 )); then
			break
		fi
		if [[ "$arg" == "$want" ]]; then
			return 0
		fi
	done
	return 1
}

has_arg_pair() {
	local flag="$1" value="$2"
	shift 2
	local idx=0
	while (( $# >= 2 )); do
		((idx += 1))
		if (( idx > 256 )); then
			break
		fi
		if [[ "$1" == "$flag" && "$2" == "$value" ]]; then
			return 0
		fi
		shift
	done
	return 1
}

# R1: docker got the local rule config, no floating pack, and the /rules to /src container program.
assert_r1_flags() {
	(( $# > 0 )) || fail_case R1 'no docker arguments recorded'
	has_arg_pair --config . "$@" || fail_case R1 'missing --config .'
	if grep -Eq '(^|=)p/' "$FAKE_DOCKER_ARGS"; then
		fail_case R1 'docker received a floating pack argument'
	fi
	# shellcheck disable=SC2016 # Verify the positional parameters in the container program.
	grep -Fq 'mv /src/.semgrep-registry-rules /rules && cd /rules && semgrep scan "$@" /src' "$FAKE_DOCKER_ARGS" || \
		fail_case R1 'container must run from /rules and target /src'
	local item idx=0
	for item in "$fake_image" --error --metrics=off --quiet; do
		((idx += 1))
		if (( idx > 8 )); then
			break
		fi
		has_arg "$item" "$@" || fail_case R1 "missing argument $item"
	done
}

# R1: docker got one --exclude for each HISS fixture tree.
assert_r1_pairs() {
	local item idx=0
	for item in .config/hiss/testdata .config/hiss/semgrep/testdata; do
		((idx += 1))
		if (( idx > 8 )); then
			break
		fi
		has_arg_pair --exclude "$item" "$@" || fail_case R1 "missing --exclude $item"
	done
}

expected_rule_stream() {
	printf '%s\n' "$rules_archive/" \
		"$rules_archive/go/" "$rules_archive/go/lang/" "$rules_archive/go/lang/security/" \
		"$rules_archive/go/lang/security/audit/" "$rules_archive/${first_staged%/*}/" "$rules_archive/$first_staged" \
		"$rules_archive/javascript/" "$rules_archive/javascript/lang/" "$rules_archive/javascript/lang/security/" \
		"$rules_archive/${mixed_staged%/*}/" "$rules_archive/$mixed_staged"
}

# Assert the tar stream holds exactly the given sources plus the staged rules.
assert_registry_stream() {
	local case_id="$1" expected actual
	shift
	[[ -f "$FAKE_DOCKER_TAR" ]] || fail_case "$case_id" 'tar stream not recorded'
	expected="$({ printf '%s\n' "$@"; expected_rule_stream; } | LC_ALL=C sort)"
	actual="$(LC_ALL=C sort "$FAKE_DOCKER_TAR")"
	[[ "$actual" == "$expected" ]] || fail_case "$case_id" "unexpected tar stream: $(stream_listing)"
}

# R1: a --files scan exits 0 and passes the expected docker arguments.
test_r1() {
	local root="$1"
	reset_fake_docker
	local rc=0
	bash "$root/scripts/ci/semgrep-registry.sh" --files a.py sub/b.go || rc=$?
	(( rc == 0 )) || fail_case R1 "expected exit 0, got $rc"
	[[ -f "$FAKE_DOCKER_ARGS" ]] || fail_case R1 'docker run arguments not recorded'
	local -a args=()
	local line idx=0
	while IFS= read -r line || [[ -n "$line" ]]; do
		((idx += 1))
		if (( idx > 256 )); then
			break
		fi
		args+=("$line")
	done <"$FAKE_DOCKER_ARGS"
	assert_r1_flags "${args[@]}"
	assert_r1_pairs "${args[@]}"
	assert_registry_stream R1 a.py sub/b.go
}

assert_scan_exit() {
	local case_id="$1" root="$2" want_rc="$3"
	reset_fake_docker
	local err='' rc=0
	err="$(FAKE_DOCKER_STATUS="$want_rc" bash "$root/scripts/ci/semgrep-registry.sh" --files a.py 2>&1 >/dev/null)" || rc=$?
	(( rc == want_rc )) || fail_case "$case_id" "expected exit $want_rc, got $rc ($err)"
	[[ "$err" == *"registry scan failed with exit status $want_rc"* ]] || \
		fail_case "$case_id" "missing expected stderr message in: $err"
}

# R4: a repository scan streams tracked and untracked files, never ignored files or .git.
test_r4() {
	local root
	root="$(new_fixture r4)"
	printf 'ignored.py\n' >"$root/.gitignore"
	printf 'tracked = 1\n' >"$root/tracked.py"
	git -C "$root" add .gitignore tracked.py
	commit_fixture "$root" 'add tracked and gitignore'
	printf 'untracked = 1\n' >"$root/untracked.py"
	printf 'ignored = 1\n' >"$root/ignored.py"
	reset_fake_docker
	local rc=0
	bash "$root/scripts/ci/semgrep-registry.sh" || rc=$?
	(( rc == 0 )) || fail_case R4 "expected exit 0, got $rc"
	grep -Fxq 'tracked.py' "$FAKE_DOCKER_TAR" || fail_case R4 'stream missing tracked.py'
	grep -Fxq 'untracked.py' "$FAKE_DOCKER_TAR" || fail_case R4 'stream missing untracked.py'
	if grep -Fxq 'ignored.py' "$FAKE_DOCKER_TAR"; then
		fail_case R4 'stream included ignored.py'
	fi
	if grep -Eq '^\.git(/|$)' "$FAKE_DOCKER_TAR"; then
		fail_case R4 'stream included .git entry'
	fi
}

assert_r5_usage() {
	local label="$1" root="$2"
	shift 2
	reset_fake_docker
	local err='' rc=0
	err="$(bash "$root/scripts/ci/semgrep-registry.sh" "$@" 2>&1 >/dev/null)" || rc=$?
	(( rc == 2 )) || fail_case R5 "$label: expected exit 2, got $rc ($err)"
	[[ "$err" == *'usage:'* ]] || fail_case R5 "$label: missing usage on stderr ($err)"
	[[ ! -e "$FAKE_DOCKER_CALLED" ]] || fail_case R5 "$label: docker must not run"
}

test_r5() {
	local root="$1"
	shift
	assert_r5_usage 'empty --files' "$root" --files
	assert_r5_usage 'unknown option' "$root" --unknown
	assert_r5_usage '4097 paths' "$root" --files "$@"
}

# R6: a source path that starts with a dash is streamed as a file, not read as an option.
test_r6() {
	local root
	root="$(new_fixture r6)"
	printf 'x = 1\n' >"$root/-dash.py"
	reset_fake_docker
	local rc=0
	bash "$root/scripts/ci/semgrep-registry.sh" --files -dash.py || rc=$?
	(( rc == 0 )) || fail_case R6 "expected exit 0, got $rc"
	assert_registry_stream R6 -dash.py
}

# R7: a tracked file deleted from the work tree is left out of the stream.
test_r7() {
	local root
	root="$(new_fixture r7)"
	printf 'kept = 1\n' >"$root/kept.py"
	printf 'removed = 1\n' >"$root/removed.py"
	git -C "$root" add kept.py removed.py
	commit_fixture "$root" 'add kept and removed'
	rm -- "$root/removed.py"
	reset_fake_docker
	local rc=0
	bash "$root/scripts/ci/semgrep-registry.sh" || rc=$?
	(( rc == 0 )) || fail_case R7 "expected exit 0, got $rc"
	[[ -f "$FAKE_DOCKER_TAR" ]] || fail_case R7 'tar stream not recorded'
	grep -Fxq 'kept.py' "$FAKE_DOCKER_TAR" || \
		fail_case R7 "stream missing kept.py: $(stream_listing)"
	if grep -Fxq 'removed.py' "$FAKE_DOCKER_TAR"; then
		fail_case R7 "stream included removed.py: $(stream_listing)"
	fi
}

# R8: a missing source file fails the scan with exit 3, apart from Semgrep's finding status 1.
test_r8() {
	local root="$1" error='' rc=0
	reset_fake_docker
	error="$(bash "$root/scripts/ci/semgrep-registry.sh" --files absent.py 2>&1)" || rc=$?
	(( rc == 3 )) || fail_case R8 "expected exit 3, got $rc: $error"
	[[ "$error" == *'source stream failed (tar exit '* ]] || fail_case R8 "missing tar failure: $error"
}

# H1: the pre-push hook scans pushed files and fails when the scan fails.
test_h1() {
	local root="$1"
	reset_fake_docker
	local rc=0
	bash "$root/scripts/hooks/semgrep.sh" --pushed a.py || rc=$?
	(( rc == 0 )) || fail_case H1 "expected exit 0, got $rc"
	assert_registry_stream H1 a.py
	reset_fake_docker
	rc=0
	FAKE_DOCKER_STATUS=1 bash "$root/scripts/hooks/semgrep.sh" --pushed a.py >/dev/null 2>&1 || rc=$?
	(( rc == 1 )) || fail_case H1 "expected exit 1 on failed scan, got $rc"
}

# A deleted path and an excluded path leave nothing to scan, so Docker is never called.
test_h2() {
	local root="$1"
	reset_fake_docker
	local out='' rc=0
	# deleted.py stands untracked at a path the push deletes.
	printf '# untracked\n' >"$root/deleted.py"
	out="$(bash "$root/scripts/hooks/semgrep.sh" --pushed deleted.py .config/hiss/testdata/x.go 2>&1)" || rc=$?
	rm "$root/deleted.py"
	(( rc == 0 )) || fail_case H2 "expected exit 0, got $rc ($out)"
	[[ "$out" == *'semgrep: no pushed files to scan, skipping'* ]] || \
		fail_case H2 "missing skip line in: $out"
	[[ ! -e "$FAKE_DOCKER_ARGS" && ! -e "$FAKE_DOCKER_TAR" ]] || \
		fail_case H2 'docker run must not be called'
}

test_h3() {
	local root
	root="$(new_fixture h3)"
	printf '# uncommitted\n' >>"$root/sub/b.go"
	reset_fake_docker
	local out='' rc=0
	out="$(bash "$root/scripts/hooks/semgrep.sh" --pushed sub/b.go 2>&1)" || rc=$?
	(( rc == 1 )) || fail_case H3 "expected exit 1, got $rc ($out)"
	[[ "$out" == *'sub/b.go'* ]] || fail_case H3 "refusal did not name sub/b.go: $out"
	[[ ! -e "$FAKE_DOCKER_ARGS" && ! -e "$FAKE_DOCKER_TAR" ]] || \
		fail_case H3 'docker run must not be called'
}

assert_h4_skip() {
	local label="$1" docker_bin="$2" info_status="$3" root="$4"
	reset_fake_docker
	local err='' rc=0
	err="$(DOCKER_BIN="$docker_bin" FAKE_DOCKER_INFO_STATUS="$info_status" \
		bash "$root/scripts/hooks/semgrep.sh" --pushed a.py 2>&1 >/dev/null)" || rc=$?
	(( rc == 0 )) || fail_case H4 "$label: expected exit 0, got $rc ($err)"
	[[ "$err" == *'semgrep: docker is not available, skipping; CI security-scan Semgrep remains authoritative'* ]] || \
		fail_case H4 "$label: missing docker skip line on stderr ($err)"
	[[ ! -e "$FAKE_DOCKER_ARGS" && ! -e "$FAKE_DOCKER_TAR" ]] || \
		fail_case H4 "$label: docker run must not be called"
}

test_h4() {
	local root="$1" fake_docker="$2"
	assert_h4_skip 'missing DOCKER_BIN' "$suite_root/missing-docker" 0 "$root"
	assert_h4_skip 'docker info status 1' "$fake_docker" 1 "$root"
}

# H5: the hook turns a backslash path into its forward-slash file.
test_h5() {
	local root="$1"
	shift
	reset_fake_docker
	local rc=0
	bash "$root/scripts/hooks/semgrep.sh" --pushed 'sub\b.go' || rc=$?
	(( rc == 0 )) || fail_case H5 "expected exit 0 on backslash path, got $rc"
	assert_registry_stream H5 sub/b.go
	reset_fake_docker
	rc=0
	bash "$root/scripts/hooks/semgrep.sh" --pushed "$@" >/dev/null 2>&1 || rc=$?
	(( rc == 2 )) || fail_case H5 "expected exit 2 on 4097 paths, got $rc"
	[[ ! -e "$FAKE_DOCKER_ARGS" ]] || fail_case H5 'docker run must not be called on 4097 paths'
}

# H6: the pre-push hook keeps the runner's setup-error status 3 for an invalid pin and never starts docker.
test_h6() {
	local root out='' rc=0
	root="$(new_fixture h6)"
	set_rule_pin "$root" 'NOT-A-COMMIT'
	reset_fake_docker
	out="$(bash "$root/scripts/hooks/semgrep.sh" --pushed a.py 2>&1)" || rc=$?
	(( rc == 3 )) || fail_case H6 "expected exit 3, got $rc ($out)"
	[[ "$out" == *'invalid SEMGREP_RULES_COMMIT: NOT-A-COMMIT'* ]] || \
		fail_case H6 "refusal did not name the invalid pin: $out"
	# The hook's docker info probe runs first; only a docker run records arguments or a stream.
	[[ ! -e "$FAKE_DOCKER_ARGS" && ! -e "$FAKE_DOCKER_TAR" ]] || \
		fail_case H6 'docker run must not be called'
}

# Assert the runner exits 3 (setup error, apart from Semgrep's status) naming the message and never starts docker.
assert_registry_refusal() {
	local case_id="$1" root="$2" message="$3" error='' rc=0
	reset_fake_docker
	error="$(bash "$root/scripts/ci/semgrep-registry.sh" --files a.py 2>&1)" || rc=$?
	(( rc == 3 )) || fail_case "$case_id" "expected exit 3, got $rc: $error"
	[[ "$error" == *"$message"* ]] || fail_case "$case_id" "refusal did not name $message: $error"
	[[ ! -e "$FAKE_DOCKER_CALLED" ]] || fail_case "$case_id" 'docker must not run'
}

# Run a scan whose fake docker extracts the staged rules into target.
extract_rules() {
	local case_id="$1" root="$2" target="$3"
	reset_fake_docker
	FAKE_DOCKER_EXTRACT="$target" bash "$root/scripts/ci/semgrep-registry.sh" --files a.py || \
		fail_case "$case_id" 'scan failed'
	[[ -f "$target/$rules_archive/$first_staged" && -f "$target/$rules_archive/$mixed_staged" ]] || \
		fail_case "$case_id" 'extracted rule files missing'
}

# P1: a registry move leaves the scanned rules unchanged under the old pin and changes them under the new pin.
test_p1() {
	local root before after updated new_commit cmp_rc=0
	root="$(new_fixture p1)"
	before="$suite_root/rules-before"
	after="$suite_root/rules-after"
	updated="$suite_root/rules-updated"
	extract_rules P1 "$root" "$before"

	printf 'rules:\n- id: first\n  message: version B\n' >"$SEMGREP_RULES_URL/$first_rule"
	git -C "$SEMGREP_RULES_URL" add "$first_rule"
	commit_fixture "$SEMGREP_RULES_URL" 'rules B'
	new_commit="$(git -C "$SEMGREP_RULES_URL" rev-parse develop)"
	SEMGREP_RULES_CACHE="$suite_root/p1-cold-cache" extract_rules P1 "$root" "$after"
	diff -r "$before/$rules_archive" "$after/$rules_archive" || \
		fail_case P1 'advancing develop changed the bytes fetched at the original pin'

	set_rule_pin "$root" "$new_commit"
	extract_rules P1 "$root" "$updated"
	cmp -s "$before/$rules_archive/$first_staged" "$updated/$rules_archive/$first_staged" || cmp_rc=$?
	(( cmp_rc == 1 )) || fail_case P1 "new pin did not change the listed file (cmp exit $cmp_rc)"
}

# P2: a rule file missing from the pinned list is never staged.
test_p2() {
	local root="$1"
	reset_fake_docker
	bash "$root/scripts/ci/semgrep-registry.sh" --files a.py || fail_case P2 'scan failed'
	[[ -f "$FAKE_DOCKER_TAR" ]] || fail_case P2 'tar stream not recorded'
	if grep -Eq '(^|/)unlisted\.yaml$' "$FAKE_DOCKER_TAR"; then
		fail_case P2 'stream included unlisted.yaml'
	fi
}

test_p3() {
	local root
	root="$(new_fixture p3)"
	printf '%s\n' 'go/missing.yaml' >>"$root/.config/semgrep/registry-packs.txt"
	assert_registry_refusal P3 "$root" 'go/missing.yaml'
}

test_p4() {
	local root symlink="${first_rule%/*}/linked.yaml" commit target
	root="$(new_fixture p4)"
	# Plant a Git symlink even on filesystems that cannot create one.
	target="$(printf 'first.yaml' | git -C "$SEMGREP_RULES_URL" hash-object -w --stdin)"
	git -C "$SEMGREP_RULES_URL" update-index --add --cacheinfo "120000,$target,$symlink"
	commit_fixture "$SEMGREP_RULES_URL" 'rules with a symlink'
	commit="$(git -C "$SEMGREP_RULES_URL" rev-parse HEAD)"
	set_rule_pin "$root" "$commit"
	printf '%s\n' "$symlink" >>"$root/.config/semgrep/registry-packs.txt"
	assert_registry_refusal P4 "$root" "$symlink"
}

test_p5() {
	local root missing_commit=ffffffffffffffffffffffffffffffffffffffff
	root="$(new_fixture p5)"
	set_rule_pin "$root" "$missing_commit"
	assert_registry_refusal P5 "$root" "could not fetch and check out rules commit $missing_commit"
}

# P6: a malformed pin is refused before the cache or fetch step.
test_p6() {
	local root
	root="$(new_fixture p6)"
	set_rule_pin "$root" 'NOT-A-COMMIT'
	SEMGREP_RULES_CACHE="$suite_root/p6-cache" assert_registry_refusal P6 "$root" \
		'invalid SEMGREP_RULES_COMMIT: NOT-A-COMMIT'
	[[ ! -e "$suite_root/p6-cache" ]] || fail_case P6 'invalid pin reached the cache or fetch step'
}

# P7: a rule path leaving the checkout is refused before the cache or fetch step.
test_p7() {
	local root
	root="$(new_fixture p7)"
	printf '%s\n' 'go/../escape.yaml' >>"$root/.config/semgrep/registry-packs.txt"
	SEMGREP_RULES_CACHE="$suite_root/p7-cache" assert_registry_refusal P7 "$root" \
		'invalid rule path on line 5: go/../escape.yaml'
	[[ ! -e "$suite_root/p7-cache" ]] || fail_case P7 'invalid list reached the cache or fetch step'
}

# P8: a clean cached pin scans without the remote; a wrong-HEAD or dirty cache is refused offline and rebuilt online.
test_p8() {
	local root="$1" cache="$SEMGREP_RULES_CACHE" unavailable="$suite_root/unavailable-rules"
	local checkout="$cache/$stub_commit"
	reset_fake_docker
	SEMGREP_RULES_URL="$unavailable" bash "$root/scripts/ci/semgrep-registry.sh" --files a.py || \
		fail_case P8 'clean cached pin should survive an unavailable remote'
	assert_registry_stream P8 a.py

	mv "$checkout" "$suite_root/original-checkout"
	git clone -q -- "$SEMGREP_RULES_URL" "$checkout"
	[[ "$(git -C "$checkout" rev-parse HEAD)" != "$stub_commit" ]] || \
		fail_case P8 'wrong-HEAD fixture still matches the pin'
	SEMGREP_RULES_URL="$unavailable" assert_registry_refusal P8 "$root" "$stub_commit"
	bash "$root/scripts/ci/semgrep-registry.sh" --files a.py || fail_case P8 'could not rebuild a wrong-HEAD cache'
	[[ "$(git -C "$checkout" rev-parse HEAD)" == "$stub_commit" ]] || fail_case P8 'wrong cache HEAD after rebuild'

	printf '# dirty checkout\n' >>"$checkout/$first_rule"
	SEMGREP_RULES_URL="$unavailable" assert_registry_refusal P8 "$root" "$stub_commit"
	bash "$root/scripts/ci/semgrep-registry.sh" --files a.py || fail_case P8 'could not rebuild a dirty cache'
	cmp -s "$checkout/$first_rule" "$suite_root/original-checkout/$first_rule" || \
		fail_case P8 'dirty cache contents survived the rebuild'
}

# P9: a mixed-case rule file name is staged under its lower-case stem.
test_p9() {
	local root="$1"
	reset_fake_docker
	bash "$root/scripts/ci/semgrep-registry.sh" --files a.py || fail_case P9 'scan failed'
	grep -Fxq "$rules_archive/$mixed_staged" "$FAKE_DOCKER_TAR" || \
		fail_case P9 "missing mixed-case basename under lower-case stem: $(stream_listing)"
}

test_p10() {
	local root
	root="$(new_fixture p10)"
	mkdir "$root/$rules_archive"
	assert_registry_refusal P10 "$root" "reserved repository path exists: $rules_archive"
}

# P11: a rule list longer than 4096 paths is refused.
test_p11() {
	local root list i
	root="$(new_fixture p11)"
	list="$root/.config/semgrep/registry-packs.txt"
	for ((i = 1; i <= 4097; i += 1)); do
		printf '%s\n' "$first_rule"
	done >"$list"
	assert_registry_refusal P11 "$root" 'more than 4096 rule paths (line 4097:'
}

test_p12() {
	local root list
	root="$(new_fixture p12)"
	list="$root/.config/semgrep/registry-packs.txt"
	printf '# no rule paths\n' >"$list"
	assert_registry_refusal P12 "$root" "no rule paths in $list"
}

# P14: a stalled fetch hits the bound and fails before starting docker.
test_p14() {
	local root="$1" shim_dir="$suite_root/stalled-fetch" real_git
	real_git="$(command -v git)" || fail_case P14 'cannot resolve real git'
	mkdir -p "$shim_dir"
	cat >"$shim_dir/git" <<'SH'
#!/usr/bin/env bash
set -euo pipefail
for arg in "${@:1:256}"; do
	if [[ "$arg" == fetch ]]; then
		: >"$FAKE_GIT_FETCH_CALLED"
		exec sleep 30
	fi
done
exec "$REAL_GIT" "$@"
SH
	chmod +x "$shim_dir/git"
	local start="$SECONDS"
	PATH="$shim_dir:$PATH" REAL_GIT="$real_git" FAKE_GIT_FETCH_CALLED="$shim_dir/called" \
		SEMGREP_RULES_CACHE="$suite_root/p14-empty-cache" SEMGREP_RULES_FETCH_TIMEOUT=2 \
		assert_registry_refusal P14 "$root" "could not fetch and check out rules commit $stub_commit"
	[[ -f "$shim_dir/called" ]] || fail_case P14 'git shim did not intercept fetch'
	local elapsed=$((SECONDS - start))
	(( elapsed <= 15 )) || fail_case P14 "stalled fetch exceeded 15 seconds (took ${elapsed}s)"
}

# P13: invalid fetch limits are refused before cache or fetch setup.
test_p13() {
	local root="$1" cache="$suite_root/p13-cache" value
	for value in 0 abc 3601; do
		SEMGREP_RULES_CACHE="$cache" SEMGREP_RULES_FETCH_TIMEOUT="$value" \
			assert_registry_refusal P13 "$root" "invalid SEMGREP_RULES_FETCH_TIMEOUT: $value"
		[[ ! -e "$cache" ]] || fail_case P13 "invalid limit $value reached the cache or fetch step"
	done
}

# P15: a stalled Git read of a warm cache hits the bound, then the pin is fetched again and scanned.
test_p15() {
	local root="$1" shim_dir="$suite_root/stalled-cache-status" real_git rc=0
	real_git="$(command -v git)" || fail_case P15 'cannot resolve real git'
	mkdir -p "$shim_dir"
	cat >"$shim_dir/git" <<'SH'
#!/usr/bin/env bash
set -euo pipefail
for arg in "${@:1:256}"; do
	if [[ "$arg" == status ]]; then
		: >"$FAKE_GIT_STATUS_CALLED"
		exec sleep 30
	fi
done
exec "$REAL_GIT" "$@"
SH
	chmod +x "$shim_dir/git"
	reset_fake_docker
	local start="$SECONDS"
	PATH="$shim_dir:$PATH" REAL_GIT="$real_git" FAKE_GIT_STATUS_CALLED="$shim_dir/called" \
		SEMGREP_RULES_FETCH_TIMEOUT=2 bash "$root/scripts/ci/semgrep-registry.sh" --files a.py || rc=$?
	local elapsed=$((SECONDS - start))
	(( rc == 0 )) || fail_case P15 "expected exit 0 after the stalled cache check, got $rc"
	[[ -f "$shim_dir/called" ]] || fail_case P15 'git shim did not intercept the cache status read'
	(( elapsed <= 20 )) || fail_case P15 "stalled cache check exceeded 20 seconds (took ${elapsed}s)"
	assert_registry_stream P15 a.py
}

# S1: only the refresh script names the security-audit pack outside comments.
test_s1() {
	local matches='' rc=0
	matches="$(git -C "$repo_root" grep --untracked -n -F "$sec_audit_ruleset" -- ':!*.md' | awk -F: '
		($1 == ".github/workflows/security-scan.yml" || $1 == ".config/semgrep/registry-packs.txt") && $3 ~ /^#/ { next }
		!seen[$1]++ { print $1 }
	')" || rc=$?
	if (( rc != 0 )) || [[ "$matches" != 'scripts/ci/semgrep-registry-refresh.py' ]]; then
		fail_case S1 "expected only the refresh script to use $sec_audit_ruleset, got (rc=$rc): $matches"
	fi
	local step_block
	step_block="$(awk '
		$0 == "      - name: Run Semgrep" { active = 1; next }
		active && /^      - / { exit }
		active && NF > 0 { print }
	' "$repo_root/.github/workflows/security-scan.yml")"
	local want_step=$'        shell: bash\n        run: bash scripts/ci/semgrep-registry.sh'
	[[ "$step_block" == "$want_step" ]] || \
		fail_case S1 "unexpected Run Semgrep step in security-scan.yml: $step_block"
	grep -Fq "run: ': {files}; bash scripts/hooks/pushed-files.sh semgrep'" "$repo_root/lefthook.yml" || \
		fail_case S1 'lefthook.yml missing pre-push semgrep command'
}

# S2: report Bash 4+ constructs and GNU-only commands in the hook and runner.
test_s2() {
	local findings
	findings="$(cd "$repo_root" && awk '
		/^[[:space:]]*#/ { next }
		match($0, /(^|[^[:alnum:]_.-])(timeout|mapfile|readarray|coproc|(declare|local)[[:blank:]]+-[An])([^[:alnum:]_.-]|$)/) {
			construct = substr($0, RSTART, RLENGTH)
			sub(/^[^[:alnum:]_]/, "", construct)
			sub(/[^[:alnum:]_]$/, "", construct)
			print FILENAME ":" FNR ": " construct
		}
		match($0, /\$\{[[:alpha:]_][[:alnum:]_]*(,,?|\^\^?)\}|\|&/) {
			print FILENAME ":" FNR ": " substr($0, RSTART, RLENGTH)
		}
	' scripts/ci/semgrep-registry.sh scripts/hooks/semgrep.sh)" || fail_case S2 'could not inspect shell scripts'
	[[ -z "$findings" ]] || fail_case S2 "$findings"
}

# Build the fake docker and stub rules repository, then run every case.
main() {
	test_s2
	local fake_docker="$suite_root/fake-docker"
	write_fake_docker "$fake_docker"
	export DOCKER_BIN="$fake_docker"
	export FAKE_DOCKER_CALLED="$suite_root/docker.called"
	export FAKE_DOCKER_ARGS="$suite_root/docker.args"
	export FAKE_DOCKER_TAR="$suite_root/docker.tar"
	export FAKE_DOCKER_EXTRACT=''
	export SEMGREP_RULES_URL="$suite_root/semgrep-rules"
	export SEMGREP_RULES_CACHE="$suite_root/cache"
	init_stub_rules "$SEMGREP_RULES_URL"
	local stub_commit
	stub_commit="$(git -C "$SEMGREP_RULES_URL" rev-parse HEAD)"

	local root
	root="$(new_fixture base)"

	local -a over_paths=()
	local i
	for ((i = 1; i <= 4097; i += 1)); do
		over_paths+=("p${i}.py")
	done

	test_r1 "$root"
	assert_scan_exit R2 "$root" 1
	assert_scan_exit R3 "$root" 2
	test_r4
	test_r5 "$root" "${over_paths[@]}"
	test_r6
	test_r7
	test_r8 "$root"
	test_h1 "$root"
	test_h2 "$root"
	test_h3
	test_h4 "$root" "$fake_docker"
	test_h5 "$root" "${over_paths[@]}"
	test_h6
	test_p1
	test_p2 "$root"
	test_p3
	test_p4
	test_p5
	test_p6
	test_p7
	test_p8 "$root"
	test_p9 "$root"
	test_p10
	test_p11
	test_p12
	test_p14 "$root"
	test_p13 "$root"
	test_p15 "$root"
	test_s1

	printf 'Registry Semgrep runner and pre-push hook policy tests passed\n'
}

main "$@"
