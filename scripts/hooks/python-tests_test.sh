#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root
# shellcheck source=scripts/ci/lib/policy-test.sh
. "$repo_root/scripts/ci/lib/policy-test.sh"
policy_suite_init golusoris-python-hook

assert_python_failure() {
	local hook="$1" path="$2" output rc=0
	output="$(bash "$hook" --pushed "$path" 2>&1)" || rc=$?
	if (( rc != 23 )); then
		printf 'Python failure swallowed: expected exit 23, got %s (%s)\n' "$rc" "$output" >&2
		return 1
	fi
	[[ "$output" == *'planted Python policy failure'* ]]
}

# Fixtures cannot inherit hook repository variables or user Git configuration.
for git_var in "${!GIT_@}"; do unset "$git_var"; done
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1

write_fixture() {
	local root="$1"
	mkdir -p "$root/scripts/hooks" "$root/scripts/ci" "$root/.config/lefthook/scripts"
	cp "$repo_root/scripts/hooks/python-tests.sh" "$root/scripts/hooks/python-tests.sh"
	cat >"$root/scripts/ci/python-tests.sh" <<'SH'
#!/usr/bin/env bash
set -euo pipefail
[[ "$#" -ge 2 && "$1" == --root ]] || exit 97
[[ ! -v CI_SCOPE_BASE ]] || { printf 'runner inherited CI_SCOPE_BASE\n' >&2; exit 98; }
root="$2"
printf '%s\n' "$@" >"$root/runner.args"
printf 'runner invoked\n' >"$root/runner.called"
shift 2
(( $# <= 128 )) || exit 97
while (( $# > 0 )); do
	[[ "$#" -ge 2 && "$1" == --suite ]] || exit 97
	shift 2
done
[[ ! -f "$root/runner.pass" ]] || exit 0
python3 -B "$root/scripts/ci/failing_test.py"
SH
	cat >"$root/scripts/ci/python-symlink-tmpdir.sh" <<'SH'
#!/usr/bin/env bash
set -euo pipefail
[[ "$#" == 2 && "$1" == --root ]] || exit 97
[[ ! -v CI_SCOPE_BASE ]] || { printf 'replay inherited CI_SCOPE_BASE\n' >&2; exit 98; }
root="$2"
printf '%s\n' "$@" >"$root/replay.args"
printf 'replay invoked\n' >"$root/replay.called"
[[ ! -f "$root/replay.fail" ]] || exit 29
SH
	cat >"$root/scripts/ci/failing_test.py" <<'PYF'
import sys
print("planted Python policy failure", file=sys.stderr)
raise SystemExit(23)
PYF
	printf '# fixture\n' >"$root/scripts/ci/new_thing_test.py"
	printf '# fixture\n' >"$root/scripts/ci/helper.py"
	printf '# fixture\n' >"$root/.config/lefthook/scripts/test_added.py"
	git -C "$root" init -q
	git -C "$root" add .
	git -C "$root" -c user.name=policy -c user.email=policy@example.invalid -c commit.gpgsign=false \
		commit -q -m fixture
}

assert_suite_arguments() {
	local hook="$1" root="$2" path="$3" expected="$4"
	assert_python_failure "$hook" "$path" || return 1
	if [[ "$(cat "$root/runner.args")" != "$expected" ]]; then
		printf 'pushed suite arguments mismatch\n' >&2
		return 1
	fi
}

assert_dirty_refused() {
	local hook="$1" root="$2" output rc=0
	rm -f "$root/runner.called"
	output="$(bash "$hook" --pushed scripts/ci/helper.py scripts/ci/new_thing_test.py 2>&1)" || rc=$?
	if [[ "$rc" != 1 || "$output" != *'python-tests: scripts/ci/new_thing_test.py has uncommitted changes; commit them before pushing'* || -e "$root/runner.called" ]]; then
		printf 'dirty pushed Python file was not refused (rc %s): %s\n' "$rc" "$output" >&2
		return 1
	fi
}

# Each mutation removes one defence while leaving the others in place.
write_mutants() {
	python3 - "$1/scripts/hooks/python-tests.sh" "$1/scripts/hooks" <<'PYM'
from pathlib import Path
import sys

source = Path(sys.argv[1]).read_text()
mutations = {
    "bypass": ('env -u CI_SCOPE_BASE bash "$root/scripts/ci/python-tests.sh" --root "$root" ${suites[@]+"${suites[@]}"} || return $?', 'true'),
    "scope": ('env -u CI_SCOPE_BASE bash "$root/scripts/ci/python-tests.sh"', 'bash "$root/scripts/ci/python-tests.sh"'),
    "suites": ('${suites[@]+"${suites[@]}"} || return $?', '|| return $?'),
    "deleted": ('if [[ -f "$root/$path" ]]; then suites+=(--suite "$path"); fi', 'suites+=(--suite "$path")'),
    "leftover": ('if ! git -C "$root" cat-file -e "HEAD:$path" 2>/dev/null && ', 'if false && '),
    "dirty": ('if ! git -C "$root" diff --quiet HEAD -- "$path"; then', 'if ! true; then'),
}
for name, (marker, replacement) in mutations.items():
    if source.count(marker) != 1:
        raise SystemExit(f"{name} mutation requires exactly one marker")
    (Path(sys.argv[2]) / f"{name}.sh").write_text(source.replace(marker, replacement))
PYM
	sed '\|env -u CI_SCOPE_BASE bash .*scripts/ci/python-symlink-tmpdir[.]sh|d' \
		"$1/scripts/hooks/python-tests.sh" >"$1/scripts/hooks/replay.sh"
}

# A passing plain runner must reach the replay with its repository and clean scope.
assert_replay_called() {
	local hook="$1" root="$2" expected
	rm -f "$root/replay.called" "$root/replay.args"
	bash "$hook" --pushed scripts/ci/helper.py || return $?
	expected="$(printf '%s\n' --root "$root")"
	if [[ ! -f "$root/replay.called" || "$(cat "$root/replay.args")" != "$expected" ]]; then
		printf 'symlink TMPDIR replay missing or arguments mismatch\n' >&2
		return 1
	fi
}

# Replay failures and plain failures must retain their separate exit paths.
assert_replay_contract() {
	local root="$1" hook="$1/scripts/hooks/python-tests.sh" rc=0
	assert_python_failure "$hook" scripts/ci/helper.py
	[[ ! -e "$root/replay.called" ]]
	touch "$root/runner.pass"
	assert_replay_called "$hook" "$root"
	expect_failure_matching 'symlink TMPDIR replay missing or arguments mismatch' \
		assert_replay_called "$root/scripts/hooks/replay.sh" "$root"
	touch "$root/replay.fail"
	bash "$hook" --pushed scripts/ci/helper.py || rc=$?
	if (( rc != 29 )); then
		printf 'replay failure swallowed: expected exit 29, got %s\n' "$rc" >&2
		return 1
	fi
	[[ -e "$root/replay.called" ]]
	rm "$root/runner.pass" "$root/replay.fail" "$root/replay.called"
}

# A file the push deletes but the worktree keeps would still run, so it stops the push.
assert_leftover_refused() {
	local hook="$1" root="$2" path="$3" output rc=0
	rm -f "$root/runner.called"
	output="$(bash "$hook" --pushed "$path" 2>&1)" || rc=$?
	if [[ "$rc" != 1 || "$output" != *"python-tests: $path is deleted in the pushed commit but still in the worktree"* || -e "$root/runner.called" ]]; then
		printf 'leftover Python file was not refused (rc %s): %s\n' "$rc" "$output" >&2
		return 1
	fi
}

# Suite, helper and dangling symlink, each untracked at a path HEAD no longer has.
assert_leftover_cases() {
	local root="$1" path
	mkdir -p "$root/.config/lefthook/scripts"
	for path in .config/lefthook/scripts/test_added.py scripts/ci/gone_helper.py; do
		printf '# untracked\n' >"$root/$path"
		assert_leftover_refused "$root/scripts/hooks/python-tests.sh" "$root" "$path"
		expect_failure_matching 'leftover Python file was not refused' \
			assert_leftover_refused "$root/scripts/hooks/leftover.sh" "$root" "$path"
		rm "$root/$path"
	done
	ln -s absent "$root/scripts/ci/gone_helper.py"
	assert_leftover_refused "$root/scripts/hooks/python-tests.sh" "$root" scripts/ci/gone_helper.py
	rm "$root/scripts/ci/gone_helper.py"
}

# Exactly 64 suites run; one more is refused before the runner starts.
assert_suite_bound() {
	local root="$1" output i rc=0
	local -a many=()
	for ((i = 0; i < 65; i++)); do
		many+=("scripts/ci/bound_${i}_test.py")
		printf '# fixture\n' >"$root/${many[i]}"
	done
	git -C "$root" add scripts/ci
	git -C "$root" -c user.name=policy -c user.email=policy@example.invalid -c commit.gpgsign=false \
		commit -q -m 'add 65 suites'
	rm -f "$root/runner.called"
	touch "$root/runner.pass"
	output="$(bash "$root/scripts/hooks/python-tests.sh" --pushed ${many[@]+"${many[@]}"} 2>&1)" || rc=$?
	if [[ "$rc" != 2 || "$output" != *'more than 64 changed suites'* || -e "$root/runner.called" ]]; then
		printf '65 suites were not refused (rc %s): %s\n' "$rc" "$output" >&2
		return 1
	fi
	unset 'many[64]'
	bash "$root/scripts/hooks/python-tests.sh" --pushed ${many[@]+"${many[@]}"}
	rm "$root/runner.called" "$root/runner.pass"
}

# main checks the hook on failing, passing, deleted and dirty suites, then each mutant.
main() {
	local root="$suite_root/repo" output path expected
	write_fixture "$root"
	export CI_SCOPE_BASE=deadbeef
	for path in scripts/ci/failing_test.py .config/lefthook/scripts/failing_test.py 'scripts\ci\failing_test.py'; do
		assert_python_failure "$root/scripts/hooks/python-tests.sh" "$path"
	done
	expected="$(printf '%s\n' --root "$root" --suite scripts/ci/new_thing_test.py)"
	assert_suite_arguments "$root/scripts/hooks/python-tests.sh" "$root" 'scripts\ci\new_thing_test.py' "$expected"
	expected="$(printf '%s\n' --root "$root" --suite .config/lefthook/scripts/test_added.py)"
	assert_suite_arguments "$root/scripts/hooks/python-tests.sh" "$root" .config/lefthook/scripts/test_added.py "$expected"
	expected="$(printf '%s\n' --root "$root")"
	assert_suite_arguments "$root/scripts/hooks/python-tests.sh" "$root" scripts/ci/helper.py "$expected"
	rm "$root/runner.called"
	for path in README.md scripts/hooks/tool.py; do
		output="$(bash "$root/scripts/hooks/python-tests.sh" --pushed "$path")"
		[[ "$output" == 'python-tests: no Python policy files pushed, skipping' ]]
		[[ ! -e "$root/runner.called" ]]
		[[ ! -e "$root/replay.called" ]]
	done
	output="$(bash "$root/scripts/hooks/python-tests.sh" --pushed)"
	[[ "$output" == 'python-tests: no Python policy files pushed, skipping' ]]
	[[ ! -e "$root/runner.called" ]]
	grep -Fq "      run: ': {files}; bash scripts/hooks/pushed-files.sh python-tests'" "$repo_root/lefthook.yml"
	write_mutants "$root"
	assert_replay_contract "$root"
	expect_failure_matching 'Python failure swallowed: expected exit 23, got 0' \
		assert_python_failure "$root/scripts/hooks/bypass.sh" scripts/ci/failing_test.py
	expect_failure_matching 'runner inherited CI_SCOPE_BASE' \
		assert_python_failure "$root/scripts/hooks/scope.sh" scripts/ci/failing_test.py
	expected="$(printf '%s\n' --root "$root" --suite scripts/ci/new_thing_test.py)"
	expect_failure_matching 'pushed suite arguments mismatch' \
		assert_suite_arguments "$root/scripts/hooks/suites.sh" "$root" scripts/ci/new_thing_test.py "$expected"
	git -C "$root" rm -q .config/lefthook/scripts/test_added.py
	git -C "$root" -c user.name=policy -c user.email=policy@example.invalid -c commit.gpgsign=false \
		commit -q -m 'delete a suite'
	expected="$(printf '%s\n' --root "$root")"
	assert_suite_arguments "$root/scripts/hooks/python-tests.sh" "$root" .config/lefthook/scripts/test_added.py "$expected"
	expect_failure_matching 'pushed suite arguments mismatch' \
		assert_suite_arguments "$root/scripts/hooks/deleted.sh" "$root" .config/lefthook/scripts/test_added.py "$expected"
	assert_leftover_cases "$root"
	assert_suite_bound "$root"
	printf '# dirty\n' >>"$root/scripts/ci/new_thing_test.py"
	assert_dirty_refused "$root/scripts/hooks/python-tests.sh" "$root"
	expect_failure_matching 'dirty pushed Python file was not refused' \
		assert_dirty_refused "$root/scripts/hooks/dirty.sh" "$root"
	git -C "$root" add scripts/ci/new_thing_test.py
	assert_dirty_refused "$root/scripts/hooks/python-tests.sh" "$root"
	assert_python_failure "$root/scripts/hooks/python-tests.sh" scripts/ci/helper.py
	printf 'Python hook: scope isolation, suites, dirty files, failure propagation, skip, mutations passed\n'
}

main "$@"
