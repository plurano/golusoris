#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

# Tests which paths pushed-files.sh hands to a hook, and that lefthook.yml runs every pre-push job on any push.

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root
# shellcheck source=scripts/ci/lib/policy-test.sh
. "$repo_root/scripts/ci/lib/policy-test.sh"
policy_suite_init golusoris-pushed-files
work="$suite_root/work"

# Fixtures cannot inherit hook repository variables or user Git configuration.
for git_var in "${!GIT_@}"; do unset "$git_var"; done
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1

die() {
	printf 'pushed-files test: %s\n' "$*" >&2
	exit 1
}

git_work() {
	git -C "$work" -c user.name=t -c user.email=t@example.invalid "$@"
}

start_topic() {
	git_work checkout -q --no-track -B topic refs/remotes/origin/main
}

# refs holds the ref lines git would write; empty, as in a run by hand.
refs=''
# expect_run compares the exit code and the whole output of pushed-files.sh.
expect_run() {
	local label="$1" want_rc="$2" want="$3" output rc=0
	shift 3
	output="$(cd "$work" && bash scripts/hooks/pushed-files.sh "$@" 2>&1 < <(printf '%s' "$refs"))" || rc=$?
	[[ "$rc" == "$want_rc" ]] || die "$label: exit $rc, want $want_rc: $output"
	[[ "$output" == "$want" ]] || die "$label: got '$output', want '$want'"
}

make_fixture() {
	mkdir -p "$work/scripts/hooks"
	git_work init -q -b main
	cp "$repo_root/scripts/hooks/pushed-files.sh" "$repo_root/scripts/hooks/lib.sh" "$work/scripts/hooks/"
	printf '%s\n' 'printf "<%s>" "$@"' '[[ ! -e fail ]] || exit 23' >"$work/scripts/hooks/record.sh"
	printf 'one\ntwo\nthree\n' >"$work/old name.py"
	printf 'gone\n' >"$work/gone.py"
	printf 'kept\n' >"$work/kept.py"
	cp "$repo_root/lefthook.yml" "$work/lefthook.yml"
	printf 'site_name: t\n' >"$work/mkdocs.yml"
	git_work add .
	git_work commit -qm base
	git_work update-ref refs/remotes/origin/main HEAD
	# A clone has origin/HEAD; without it lefthook takes every file as pushed and skips nothing.
	git_work symbolic-ref refs/remotes/origin/HEAD refs/remotes/origin/main
}

# A failing git diff must stop the push before the hook runs.
expect_failed_diff() {
	local output rc=0
	output="$(cd "$work" && bash scripts/hooks/pushed-files.sh record 2>&1 </dev/null)" || rc=$?
	[[ "$rc" == 1 && "$output" == *'[pushed-files] FAIL: record: git diff failed' && "$output" != *'<--pushed>'* ]] ||
		die "failing git diff: exit $rc: $output"
}

check_paths() {
	local tree tree_file
	tree="$(git_work rev-parse 'refs/remotes/origin/main^{tree}')"
	tree_file="${tree:0:2}/${tree:2}"
	start_topic
	expect_run "no change" 0 '[pushed-files] skip: record: HEAD changes nothing against origin/main' record
	printf 'more\n' >>"$work/kept.py"
	git_work commit -qam edit
	expect_run "edit" 0 '<--pushed><kept.py>' record

	start_topic
	git_work mv "old name.py" "new näme.py"
	git_work commit -qm rename
	expect_run "rename only" 0 '<--pushed><new näme.py><old name.py>' record

	# git quotes these names unless it separates them with NUL.
	start_topic
	printf 'x\n' >"$work/dq\"uote.py"
	printf 'x\n' >"$work/ta"$'\t'"b.py"
	printf 'x\n' >"$work/li"$'\n'"ne.py"
	git_work add .
	git_work commit -qm names
	expect_run "quoted names" 0 '<--pushed><dq"uote.py><li'$'\n''ne.py><ta'$'\t''b.py>' record

	start_topic
	git_work rm -q gone.py
	git_work commit -qm delete
	expect_run "delete only" 0 '<--pushed><gone.py>' record
	: >"$work/fail"
	expect_run "failing hook" 23 '<--pushed><gone.py>' record
	rm "$work/fail"

	# The base commit is found, but git cannot read its tree.
	mv "$work/.git/objects/$tree_file" "$suite_root/tree"
	expect_failed_diff
	mv "$suite_root/tree" "$work/.git/objects/$tree_file"

	expect_run "no hook named" 1 '[pushed-files] FAIL: usage: pushed-files.sh HOOK'
	expect_run "unknown hook" 1 '[pushed-files] FAIL: no hook script scripts/hooks/absent.sh' absent
	expect_run "path as hook" 1 '[pushed-files] FAIL: no hook script scripts/hooks/../hooks/record.sh' ../hooks/record
	git_work update-ref -d refs/remotes/origin/main
	expect_run "no origin/main" 0 \
		'[pushed-files] skip: record: no merge base with origin/main; hosted checks stay authoritative' record
	git_work update-ref refs/remotes/origin/main main
}

# ref_line prints git's pre-push line for a revision of the fixture.
ref_line() {
	printf 'refs/heads/%s %s refs/heads/%s %040d\n' "$1" "$(git_work rev-parse "$2")" "$1" 0
}

# deleted_refs prints git's pre-push lines for a number of deleted refs.
deleted_refs() {
	local i
	for ((i = 0; i < $1; i++)); do printf '(delete) %040d refs/heads/old%d %040d\n' 0 "$i" 1; done
}

check_refs() {
	local zero orphan
	zero="$(printf '%040d' 0)"
	start_topic
	git_work rm -q gone.py
	git_work commit -qm delete
	git_work tag -a -m note note
	git_work branch -f other
	start_topic
	printf 'more\n' >>"$work/kept.py"
	git_work commit -qam edit

	refs="$(ref_line topic topic)"
	expect_run "HEAD pushed" 0 '<--pushed><kept.py>' record
	refs="$(ref_line topic topic)"$'\n'"$(ref_line main main)"$'\n'"(delete) $zero refs/heads/old $(git_work rev-parse main)"
	expect_run "HEAD with an unchanged and a deleted ref" 0 '<--pushed><kept.py>' record
	refs="$(ref_line main main)"
	expect_run "unchanged ref only" 0 '[pushed-files] skip: record: no pushed ref changes anything against origin/main' record
	refs="$(ref_line topic topic)"$'\n'"$(ref_line other other)"
	expect_run "other branch" 1 \
		'[pushed-files] FAIL: record: refs/heads/other is not the checked-out commit; push it from a worktree that has it checked out' record
	refs="$(ref_line note note)"
	expect_run "tag on another commit" 1 \
		'[pushed-files] FAIL: record: refs/heads/note is not the checked-out commit; push it from a worktree that has it checked out' record
	refs='refs/heads/x abc'
	expect_run "malformed line" 1 '[pushed-files] FAIL: record: malformed pre-push line (expected 4 fields, got 2)' record
	refs="refs/heads/x ${zero/%0/1} refs/heads/x $zero"
	expect_run "unknown object" 1 "[pushed-files] FAIL: record: refs/heads/x names no commit: ${zero/%0/1}" record
	orphan="$(git_work commit-tree -m orphan 'topic^{tree}')"
	refs="$(ref_line orphan "$orphan")"
	expect_run "no merge base" 1 '[pushed-files] FAIL: record: refs/heads/orphan has no merge base with origin/main' record
	refs="$(deleted_refs 4095)"$'\n'"$(ref_line topic topic)"
	expect_run "4096 refs" 0 '<--pushed><kept.py>' record
	refs="$(deleted_refs 4096)"$'\n'"$(ref_line topic topic)"
	expect_run "4097 refs" 1 '[pushed-files] FAIL: record: pre-push ref count exceeds 4096' record
	refs=''
}

# One blob under many names keeps the 4097 paths cheap.
check_path_bound() {
	local blob i count
	blob="$(git_work rev-parse main:kept.py)"
	start_topic
	for ((i = 0; i < 4096; i++)); do printf '100644 %s\tmany/%04d\n' "$blob" "$i"; done | git_work update-index --index-info
	git_work commit -qm many
	count="$(cd "$work" && bash scripts/hooks/pushed-files.sh record </dev/null | grep -o '<many/' | wc -l)"
	((count == 4096)) || die "4096 paths: the hook got $count"
	git_work update-index --add --cacheinfo "100644,$blob,many/4096"
	git_work commit -qm 'one more'
	expect_run "4097 paths" 1 \
		'[pushed-files] FAIL: record: more than 4096 changed paths against origin/main; split the change into smaller pull requests' record
	git_work reset -q --hard refs/remotes/origin/main
}

pre_push_jobs() {
	awk '/^[a-zA-Z0-9_-]+:/ { section = $1 }
		section == "pre-push:" && /^    [a-zA-Z0-9_-]+:$/ { sub(/:$/, "", $1); print $1 }' "$1"
}

# The real jobs take minutes, so each command becomes an echo of its job's name.
# With refs set, a job is listed only when the ref lines reach it.
jobs_that_ran() {
	local config="$suite_root/echo.yml" output need_refs=''
	[[ -z "$refs" ]] || need_refs='! grep -q refs/heads/ || '
	awk -v need_refs="$need_refs" '/^[a-zA-Z0-9_-]+:/ { section = $1; job = "" }
		section == "pre-push:" && /^    [a-zA-Z0-9_-]+:$/ { job = $1; sub(/:$/, "", job) }
		job != "" && /^      run: / {
			guard = index($0, ": {files}; ") ? ": {files}; " : ""
			print "      run: \047" guard need_refs "echo RAN " job "\047"
			next
		}
		{ print }' "$1" >"$config"
	output="$(cd "$work" && LEFTHOOK_CONFIG="$config" lefthook run pre-push --no-auto-install --no-tty 2>&1 < <(printf '%s' "$refs"))" ||
		die "lefthook run failed: $output"
	sed -n 's/^.*RAN \([a-z0-9-]*\).*$/\1/p' <<<"$output" | LC_ALL=C sort
}

# Each job that runs pushed-files.sh has to get the ref lines, or a push of another branch passes unchecked.
check_refs_reach_jobs() {
	local users ran job without unwired="$suite_root/unwired.yml"
	users="$(sed -n 's/^.*pushed-files\.sh \([a-z0-9-]*\).*$/\1/p' "$repo_root/lefthook.yml" | LC_ALL=C sort)"
	[[ "$users" == $'python-tests\nsemgrep\nshellcheck' ]] || die "jobs with pushed-files.sh: $users"
	start_topic
	printf 'more\n' >>"$work/kept.py"
	git_work commit -qam edit
	refs="$(ref_line topic topic)"$'\n'
	ran="$(jobs_that_ran "$repo_root/lefthook.yml")"
	for job in $users; do
		grep -qx "$job" <<<"$ran" || die "the ref lines do not reach $job"
		# Planted fault: the same job without its use_stdin line.
		awk -v job="    $job:" '/^    [a-zA-Z0-9_-]+:$/ { here = $0 == job }
			!(here && /^      use_stdin: true$/)' "$repo_root/lefthook.yml" >"$unwired"
		without="$(jobs_that_ran "$unwired")"
		! grep -qx "$job" <<<"$without" || die "$job got the ref lines without use_stdin"
	done
	refs=''
}

# lefthook must run the jobs for pushes that only delete or rename files.
check_jobs_run() {
	local jobs ran unguarded="$suite_root/unguarded.yml"
	jobs="$(pre_push_jobs "$repo_root/lefthook.yml" | LC_ALL=C sort)"
	[[ "$jobs" == *python-tests* && "$jobs" == *shellcheck* ]] || die "cannot read the pre-push jobs: $jobs"

	start_topic
	git_work rm -q gone.py
	git_work commit -qm delete
	ran="$(jobs_that_ran "$repo_root/lefthook.yml")"
	[[ "$ran" == "$jobs" ]] || die "delete-only push ran: $ran; want: $jobs"
	# Planted fault: without the guard lefthook runs none of the jobs.
	sed 's/: {files}; //' "$repo_root/lefthook.yml" >"$unguarded"
	ran="$(jobs_that_ran "$unguarded")"
	[[ -z "$ran" ]] || die "the unguarded jobs ran on a delete-only push: $ran"

	# The worktree copies stay, so lefthook still finds its configuration.
	start_topic
	git_work rm -q --cached lefthook.yml mkdocs.yml
	git_work commit -qm 'delete the configuration'
	ran="$(jobs_that_ran "$repo_root/lefthook.yml")"
	[[ "$ran" == "$jobs" ]] || die "push without lefthook.yml and mkdocs.yml ran: $ran; want: $jobs"
	rm "$work/lefthook.yml" "$work/mkdocs.yml"

	start_topic
	git_work mv gone.py moved.py
	git_work commit -qm rename
	# lefthook skips a rename only when the branch has an upstream to compare with.
	git_work config remote.origin.url "$work"
	git_work config remote.origin.fetch '+refs/heads/*:refs/remotes/origin/*'
	git_work config branch.topic.remote origin
	git_work config branch.topic.merge refs/heads/topic
	git_work update-ref refs/remotes/origin/topic refs/remotes/origin/main
	ran="$(jobs_that_ran "$repo_root/lefthook.yml")"
	[[ "$ran" == "$jobs" ]] || die "rename-only push ran: $ran; want: $jobs"
	ran="$(jobs_that_ran "$unguarded")"
	[[ -z "$ran" ]] || die "the unguarded jobs ran on a rename-only push: $ran"

	# A local branch named origin/main must not stand in for the remote branch.
	git_work branch origin/main HEAD
	ran="$(jobs_that_ran "$repo_root/lefthook.yml")"
	git_work branch -D origin/main >/dev/null
	[[ "$ran" == "$jobs" ]] || die "push with a local branch origin/main ran: $ran; want: $jobs"

	# A push that changes nothing against main, such as a tag, leaves out the two slow jobs.
	start_topic
	ran="$(jobs_that_ran "$repo_root/lefthook.yml")"
	jobs="$(grep -Evx 'build-test|security' <<<"$jobs")"
	[[ "$ran" == "$jobs" ]] || die "push without a change ran: $ran; want: $jobs"
}

make_fixture
check_paths
check_refs
check_path_bound
if command -v lefthook >/dev/null 2>&1; then
	check_refs_reach_jobs
	check_jobs_run
	printf 'pushed-files tests passed\n'
elif [[ "${CI:-}" == true ]]; then
	die "lefthook is not on PATH"
else
	printf 'pushed-files path tests passed; job tests skipped, lefthook is not on PATH\n'
fi
