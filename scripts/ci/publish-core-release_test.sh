#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root
readonly script="$repo_root/scripts/ci/publish-core-release.sh"
# shellcheck source=scripts/ci/lib/policy-test.sh
. "$repo_root/scripts/ci/lib/policy-test.sh"
policy_suite_init "golusoris-publish-core"

readonly stub_bin="$suite_root/bin"
readonly call_log="$suite_root/calls.log"
readonly view_counter="$suite_root/view.count"
readonly good_sha='0123456789abcdef0123456789abcdef01234567'
readonly tag_obj_sha='fedcba9876543210fedcba9876543210fedcba98'
readonly other_sha='aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
readonly repo_slug='owner/repo'

mkdir -p "$stub_bin"

cat >"$stub_bin/git" <<'STUB'
#!/usr/bin/env bash
set -euo pipefail
{
	printf 'git'
	for arg in "$@"; do
		printf ' [%s]' "$arg"
	done
	printf '\n'
} >>"$STUB_CALL_LOG"

STUB_REMOTE_SHA="$(<"$STUB_REMOTE_SHA_FILE")"
case "${STUB_GIT_MODE:-peeled}" in
peeled)
	printf '%s\t%s\n%s\t%s\n' \
		"$STUB_TAG_OBJ_SHA" "$4" \
		"$STUB_REMOTE_SHA" "$5"
	;;
lightweight)
	printf '%s\t%s\n' "$STUB_REMOTE_SHA" "$4"
	;;
missing)
	exit 2
	;;
ambiguous)
	printf '%s\t%s\n%s\t%s\n' \
		"$STUB_REMOTE_SHA" "$4" \
		"$STUB_TAG_OBJ_SHA" "$4"
	;;
duplicate-peeled)
	printf '%s\t%s\n%s\t%s\n%s\t%s\n' \
		"$STUB_TAG_OBJ_SHA" "$4" \
		"$STUB_REMOTE_SHA" "$5" \
		"$STUB_REMOTE_SHA" "$5"
	;;
*)
	printf 'unknown STUB_GIT_MODE: %s\n' "${STUB_GIT_MODE:-}" >&2
	exit 64
	;;
esac
STUB
chmod +x "$stub_bin/git"

cat >"$stub_bin/gh" <<'STUB'
#!/usr/bin/env bash
set -euo pipefail
{
	printf 'gh'
	for arg in "$@"; do
		printf ' [%s]' "$arg"
	done
	printf '\n'
} >>"$STUB_CALL_LOG"
# gh may print a notice on standard error and still succeed.
printf 'hint: unrelated notice\n' >&2

if [[ "${1:-}" == "release" && "${2:-}" == "view" ]]; then
	if [[ "$*" == *"tagName,isDraft,isImmutable"* ]]; then
		if [[ -n "${STUB_READBACK_SHA:-}" ]]; then
			printf '%s\n' "$STUB_READBACK_SHA" >"$STUB_REMOTE_SHA_FILE"
		fi
		printf '%s\n' "$STUB_READBACK"
		exit "${STUB_READBACK_RC:-0}"
	fi
	count=0
	if [[ -f "$STUB_VIEW_COUNTER" ]]; then
		count="$(cat "$STUB_VIEW_COUNTER")"
	fi
	count=$((count + 1))
	printf '%d\n' "$count" >"$STUB_VIEW_COUNTER"
	if ((count <= ${STUB_MISSING_TRIES:-0})); then
		if [[ -n "${STUB_POLL_SHA:-}" ]]; then
			printf '%s\n' "$STUB_POLL_SHA" >"$STUB_REMOTE_SHA_FILE"
		fi
		printf 'release not found\n' >&2
		exit 1
	fi
	printf '%s\n' "$STUB_INITIAL_STATE"
	exit 0
fi

if [[ "${1:-}" == "release" && "${2:-}" == "edit" ]]; then
	exit "${STUB_EDIT_RC:-0}"
fi

if [[ "${1:-}" == "api" ]]; then
	if [[ "${STUB_LATEST_RC:-0}" != "0" ]]; then
		printf '%s\n' "${STUB_LATEST_ERR:-gh: error}" >&2
		exit "$STUB_LATEST_RC"
	fi
	printf '%s\n' "$STUB_LATEST_TAG"
	exit 0
fi

printf 'unexpected gh call: %s\n' "$*" >&2
exit 64
STUB
chmod +x "$stub_bin/gh"

# reset_case clears the call log and view attempt counter before one test run.
reset_case() {
	: >"$call_log"
	rm -f "$view_counter"
}

# run_publisher invokes publish-core-release.sh with stubbed git and gh first on PATH.
run_publisher() (
	export PATH="$stub_bin:$PATH"
	export STUB_CALL_LOG="$call_log"
	export STUB_VIEW_COUNTER="$view_counter"
	export STUB_TAG_OBJ_SHA="$tag_obj_sha"
	export STUB_REMOTE_SHA_FILE="$suite_root/remote.sha"
	printf '%s\n' "${STUB_REMOTE_SHA:-$good_sha}" >"$STUB_REMOTE_SHA_FILE"
	export STUB_GIT_MODE="${STUB_GIT_MODE:-peeled}"
	export STUB_MISSING_TRIES="${STUB_MISSING_TRIES:-0}"
	export STUB_INITIAL_STATE="${STUB_INITIAL_STATE:-$'core/v0.14.1\ttrue'}"
	export STUB_READBACK="${STUB_READBACK:-$'core/v0.14.1\tfalse\ttrue'}"
	export STUB_READBACK_RC="${STUB_READBACK_RC:-0}"
	export STUB_LATEST_TAG="${STUB_LATEST_TAG-v0.22.2}"
	export STUB_LATEST_RC="${STUB_LATEST_RC:-0}"
	export STUB_LATEST_ERR="${STUB_LATEST_ERR:-}"
	export POLL_INTERVAL_SECONDS="${POLL_INTERVAL_SECONDS:-0}"
	if [[ "${STUB_UNSET_REPO:-0}" == "1" ]]; then
		unset GITHUB_REPOSITORY
	else
		export GITHUB_REPOSITORY="$repo_slug"
	fi
	bash "$script" "$@"
)

# assert_calls compares recorded git and gh invocations against stdin line for line.
assert_calls() {
	local label="$1"
	local expected_file="$suite_root/expected.calls"
	cat >"$expected_file"
	if ! diff -u "$expected_file" "$call_log" >&2; then
		printf 'FAIL %s: recorded calls differed\n' "$label" >&2
		exit 1
	fi
}

# expect_run executes a command and checks both exit code and output substring.
expect_run() {
	local label="$1"
	local want_rc="$2"
	local want_substr="$3"
	shift 3
	local out rc=0
	out="$("$@" 2>&1)" || rc=$?
	if ((rc != want_rc)); then
		printf 'FAIL %s: got exit %d, want %d\n%s\n' "$label" "$rc" "$want_rc" "$out" >&2
		exit 1
	fi
	if [[ -n "$want_substr" && "$out" != *"$want_substr"* ]]; then
		printf 'FAIL %s: missing %q in output:\n%s\n' "$label" "$want_substr" "$out" >&2
		exit 1
	fi
}

# expected_ls_remote prints the expected git ls-remote log line for tag $1.
expected_ls_remote() {
	printf 'git [ls-remote] [--exit-code] [origin] [refs/tags/%s] [refs/tags/%s^{}]\n' "$1" "$1"
}

# expected_initial_view prints the expected initial gh release view log line for tag $1.
expected_initial_view() {
	printf 'gh [release] [view] [%s] [--repo] [%s] [--json] [tagName,isDraft] [--jq] [[.tagName, .isDraft] | @tsv]\n' \
		"$1" "$repo_slug"
}

# expected_edit prints the expected gh release edit log line for tag $1.
expected_edit() {
	printf 'gh [release] [edit] [%s] [--repo] [%s] [--verify-tag] [--draft=false] [--latest=false]\n' \
		"$1" "$repo_slug"
}

# expected_readback_view prints the expected post-publish gh release view log line for tag $1.
expected_readback_view() {
	printf 'gh [release] [view] [%s] [--repo] [%s] [--json] [tagName,isDraft,isImmutable] [--jq] [[.tagName, .isDraft, .isImmutable] | @tsv]\n' \
		"$1" "$repo_slug"
}

# expected_latest_api prints the expected gh api releases/latest log line.
expected_latest_api() {
	printf 'gh [api] [repos/%s/releases/latest] [--jq] [.tag_name]\n' "$repo_slug"
}

# 1. Draft gets published with --latest=false.
reset_case
expect_run 'draft published' 0 '' run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_edit 'core/v0.14.1'
	expected_readback_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_latest_api
} | assert_calls 'draft published'

reset_case
STUB_GIT_MODE=lightweight \
	expect_run 'lightweight tag published' 0 '' run_publisher 'core/v0.14.1' "$good_sha"

# 2. Already public: succeeds without an edit and prints that.
reset_case
STUB_INITIAL_STATE=$'core/v0.14.1\tfalse' \
	expect_run 'already public' 0 'already public' run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_readback_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_latest_api
} | assert_calls 'already public'

# 3. Page appears on the third try.
reset_case
STUB_MISSING_TRIES=2 \
	expect_run 'third try' 0 'attempt 2/10' run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_edit 'core/v0.14.1'
	expected_readback_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_latest_api
} | assert_calls 'third try'

reset_case
STUB_MISSING_TRIES=1 STUB_POLL_SHA="$other_sha" \
	expect_run 'tag moved during poll' 1 'no longer resolves to the event commit' \
	run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
} | assert_calls 'tag moved during poll'

# 4. Page never appears (default 10 tries).
reset_case
STUB_MISSING_TRIES=99 \
	expect_run 'never appears' 1 'did not appear after 10 attempts' \
	run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	for ((i = 1; i <= 10; i++)); do
		expected_initial_view 'core/v0.14.1'
	done
} | assert_calls 'never appears'

# Boundary: custom POLL_ATTEMPTS=3 stops after 3 tries.
reset_case
POLL_ATTEMPTS=3 STUB_MISSING_TRIES=99 \
	expect_run 'never appears 3 tries' 1 'did not appear after 3 attempts' \
	run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
} | assert_calls 'never appears 3 tries'

# 5. Wrong commit.
reset_case
STUB_REMOTE_SHA="$other_sha" \
	expect_run 'wrong commit' 1 'no longer resolves to the event commit' \
	run_publisher 'core/v0.14.1' "$good_sha"
expected_ls_remote 'core/v0.14.1' | assert_calls 'wrong commit'

# 6. Missing tag.
reset_case
STUB_GIT_MODE=missing \
	expect_run 'missing tag' 1 'no longer exists on the remote' \
	run_publisher 'core/v0.14.1' "$good_sha"
expected_ls_remote 'core/v0.14.1' | assert_calls 'missing tag'

# Boundary: ambiguous remote tag (duplicate direct ref and duplicate peeled ref).
reset_case
STUB_GIT_MODE=ambiguous \
	expect_run 'ambiguous tag' 1 'remote identity is ambiguous' \
	run_publisher 'core/v0.14.1' "$good_sha"
expected_ls_remote 'core/v0.14.1' | assert_calls 'ambiguous tag'

reset_case
STUB_GIT_MODE=duplicate-peeled \
	expect_run 'duplicate peeled tag' 1 'remote identity is ambiguous' \
	run_publisher 'core/v0.14.1' "$good_sha"
expected_ls_remote 'core/v0.14.1' | assert_calls 'duplicate peeled tag'

# 7. Root tag refused.
reset_case
expect_run 'root tag refused' 1 'refusing non-canonical core tag' \
	run_publisher 'v0.22.2' "$good_sha"
assert_calls 'root tag refused' </dev/null

# 8. Malformed tag refused (and bad commit SHA / bad poll ceiling / bad arity).
for bad_tag in \
	'core/0.14.1' \
	'core/v01.2.3' \
	'core/v1.02.3' \
	'core/v1.2.03' \
	'core/v1.2' \
	'core/v1.2.3.4' \
	'core/v1.2.3-rc.1' \
	'core/v1.2.3+build.1' \
	'other/v1.2.3' \
	'main'; do
	reset_case
	expect_run "malformed tag $bad_tag" 1 'refusing non-canonical core tag' \
		run_publisher "$bad_tag" "$good_sha"
	assert_calls "malformed tag $bad_tag" </dev/null
done

reset_case
expect_run 'bad commit sha' 1 'expected commit SHA is invalid' \
	run_publisher 'core/v0.14.1' 'not-a-sha'
assert_calls 'bad commit sha' </dev/null

reset_case
POLL_ATTEMPTS=0 expect_run 'poll attempts under bound' 1 'POLL_ATTEMPTS must be an integer between 1 and 10' \
	run_publisher 'core/v0.14.1' "$good_sha"
assert_calls 'poll attempts under bound' </dev/null

reset_case
POLL_ATTEMPTS='1+1' expect_run 'poll attempts non-integer' 1 'POLL_ATTEMPTS must be an integer between 1 and 10' \
	run_publisher 'core/v0.14.1' "$good_sha"
assert_calls 'poll attempts non-integer' </dev/null

reset_case
POLL_ATTEMPTS=11 expect_run 'poll attempts over bound' 1 'POLL_ATTEMPTS must be an integer between 1 and 10' \
	run_publisher 'core/v0.14.1' "$good_sha"
assert_calls 'poll attempts over bound' </dev/null

reset_case
POLL_ATTEMPTS=08 expect_run 'poll attempts invalid octal 08' 1 'POLL_ATTEMPTS must be an integer between 1 and 10' \
	run_publisher 'core/v0.14.1' "$good_sha"
assert_calls 'poll attempts invalid octal 08' </dev/null

reset_case
POLL_ATTEMPTS=010 expect_run 'poll attempts octal 010' 1 'POLL_ATTEMPTS must be an integer between 1 and 10' \
	run_publisher 'core/v0.14.1' "$good_sha"
assert_calls 'poll attempts octal 010' </dev/null

reset_case
POLL_ATTEMPTS=18446744073709551617 expect_run 'poll attempts 64-bit wrap' 1 'POLL_ATTEMPTS must be an integer between 1 and 10' \
	run_publisher 'core/v0.14.1' "$good_sha"
assert_calls 'poll attempts 64-bit wrap' </dev/null

reset_case
POLL_ATTEMPTS=1 expect_run 'poll attempts lower bound' 0 '' \
	run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_edit 'core/v0.14.1'
	expected_readback_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_latest_api
} | assert_calls 'poll attempts lower bound'

reset_case
POLL_ATTEMPTS=10 expect_run 'poll attempts upper bound' 0 '' \
	run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_edit 'core/v0.14.1'
	expected_readback_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_latest_api
} | assert_calls 'poll attempts upper bound'

reset_case
POLL_INTERVAL_SECONDS=-1 expect_run 'poll interval negative' 1 'POLL_INTERVAL_SECONDS must be an integer between 0 and 60' \
	run_publisher 'core/v0.14.1' "$good_sha"
assert_calls 'poll interval negative' </dev/null

reset_case
POLL_INTERVAL_SECONDS='1+1' expect_run 'poll interval non-integer' 1 'POLL_INTERVAL_SECONDS must be an integer between 0 and 60' \
	run_publisher 'core/v0.14.1' "$good_sha"
assert_calls 'poll interval non-integer' </dev/null

reset_case
POLL_INTERVAL_SECONDS=61 expect_run 'poll interval over bound' 1 'POLL_INTERVAL_SECONDS must be an integer between 0 and 60' \
	run_publisher 'core/v0.14.1' "$good_sha"
assert_calls 'poll interval over bound' </dev/null

reset_case
POLL_INTERVAL_SECONDS=09 expect_run 'poll interval invalid octal 09' 1 'POLL_INTERVAL_SECONDS must be an integer between 0 and 60' \
	run_publisher 'core/v0.14.1' "$good_sha"
assert_calls 'poll interval invalid octal 09' </dev/null

reset_case
POLL_INTERVAL_SECONDS=060 expect_run 'poll interval octal 060' 1 'POLL_INTERVAL_SECONDS must be an integer between 0 and 60' \
	run_publisher 'core/v0.14.1' "$good_sha"
assert_calls 'poll interval octal 060' </dev/null

reset_case
POLL_INTERVAL_SECONDS=18446744073709551617 expect_run 'poll interval 64-bit wrap' 1 'POLL_INTERVAL_SECONDS must be an integer between 0 and 60' \
	run_publisher 'core/v0.14.1' "$good_sha"
assert_calls 'poll interval 64-bit wrap' </dev/null

reset_case
POLL_INTERVAL_SECONDS=60 expect_run 'poll interval upper bound' 0 '' \
	run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_edit 'core/v0.14.1'
	expected_readback_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_latest_api
} | assert_calls 'poll interval upper bound'

reset_case
STUB_UNSET_REPO=1 expect_run 'unset GITHUB_REPOSITORY' 1 'GITHUB_REPOSITORY is required' \
	run_publisher 'core/v0.14.1' "$good_sha"
assert_calls 'unset GITHUB_REPOSITORY' </dev/null

reset_case
expect_run 'missing arguments' 1 'usage:' run_publisher 'core/v0.14.1'
assert_calls 'missing arguments' </dev/null

# 9. Read-back command fails, wrong tagName, still draft, or not immutable.
reset_case
STUB_READBACK_RC=1 \
	expect_run 'read-back command failure' 1 'failed to read back release' \
	run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_edit 'core/v0.14.1'
	expected_readback_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_latest_api
} | assert_calls 'read-back command failure'

reset_case
STUB_READBACK=$'core/v0.14.0\tfalse\ttrue' \
	expect_run 'read-back wrong tag' 1 'read-back mismatch' \
	run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_edit 'core/v0.14.1'
	expected_readback_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_latest_api
} | assert_calls 'read-back wrong tag'
reset_case
STUB_READBACK=$'core/v0.14.1\ttrue\ttrue' \
	expect_run 'read-back still draft' 1 'read-back mismatch' \
	run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_edit 'core/v0.14.1'
	expected_readback_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_latest_api
} | assert_calls 'read-back still draft'

reset_case
STUB_READBACK=$'core/v0.14.1\tfalse\tfalse' \
	expect_run 'read-back not immutable' 1 'read-back mismatch' \
	run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_edit 'core/v0.14.1'
	expected_readback_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_latest_api
} | assert_calls 'read-back not immutable'

reset_case
STUB_GIT_MODE=lightweight STUB_READBACK_SHA="$other_sha" \
	expect_run 'tag moved during read-back' 1 'no longer resolves to the event commit' \
	run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_edit 'core/v0.14.1'
	expected_readback_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_latest_api
} | assert_calls 'tag moved during read-back'

# 10. releases/latest names a non-root tag (and a failed or empty read).
reset_case
STUB_LATEST_TAG='' \
	expect_run 'latest empty tag_name' 1 'returned an empty tag_name' \
	run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_edit 'core/v0.14.1'
	expected_readback_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_latest_api
} | assert_calls 'latest empty tag_name'

reset_case
STUB_LATEST_TAG='null' \
	expect_run 'latest null tag_name' 1 'returned an empty tag_name' \
	run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_edit 'core/v0.14.1'
	expected_readback_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_latest_api
} | assert_calls 'latest null tag_name'

reset_case
STUB_LATEST_TAG='tools/v1.0.0' \
	expect_run 'latest is tools/v1.0.0' 1 'releases/latest names tools/v1.0.0; expected a root release tag vMAJOR.MINOR.PATCH.' \
	run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_edit 'core/v0.14.1'
	expected_readback_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_latest_api
} | assert_calls 'latest is tools/v1.0.0'

reset_case
STUB_LATEST_TAG='v1.0' \
	expect_run 'latest is v1.0' 1 'releases/latest names v1.0; expected a root release tag vMAJOR.MINOR.PATCH.' \
	run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_edit 'core/v0.14.1'
	expected_readback_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_latest_api
} | assert_calls 'latest is v1.0'

reset_case
STUB_LATEST_TAG='v01.0.0' \
	expect_run 'latest is v01.0.0' 1 'releases/latest names v01.0.0; expected a root release tag vMAJOR.MINOR.PATCH.' \
	run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_edit 'core/v0.14.1'
	expected_readback_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_latest_api
} | assert_calls 'latest is v01.0.0'

reset_case
STUB_LATEST_TAG='core/v0.14.1' \
	expect_run 'latest is core tag' 1 'releases/latest names core/v0.14.1; expected a root release tag vMAJOR.MINOR.PATCH.' \
	run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_edit 'core/v0.14.1'
	expected_readback_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_latest_api
} | assert_calls 'latest is core tag'

reset_case
STUB_LATEST_RC=1 STUB_LATEST_ERR='gh: Internal Server Error (HTTP 500)' \
	expect_run 'latest 500 fails closed' 1 'failed to read releases/latest' \
	run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_edit 'core/v0.14.1'
	expected_readback_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_latest_api
} | assert_calls 'latest 500 fails closed'

reset_case
STUB_GIT_MODE=lightweight STUB_LATEST_RC=1 STUB_LATEST_ERR='gh: Not Found (HTTP 404)' \
	expect_run 'lightweight tag and 404 latest' 1 'failed to read releases/latest' \
	run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_edit 'core/v0.14.1'
	expected_readback_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_latest_api
} | assert_calls 'lightweight tag and 404 latest'

# Boundary: unexpected initial tagName and gh release edit failure fail closed.
reset_case
STUB_INITIAL_STATE=$'v0.14.1\ttrue' \
	expect_run 'unexpected initial tagName' 1 'unexpected release state' \
	run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
} | assert_calls 'unexpected initial tagName'

reset_case
STUB_EDIT_RC=1 \
	expect_run 'edit failure' 1 'failed to publish draft release' \
	run_publisher 'core/v0.14.1' "$good_sha"
{
	expected_ls_remote 'core/v0.14.1'
	expected_initial_view 'core/v0.14.1'
	expected_ls_remote 'core/v0.14.1'
	expected_edit 'core/v0.14.1'
} | assert_calls 'edit failure'

printf 'publish-core-release_test: ok\n'
