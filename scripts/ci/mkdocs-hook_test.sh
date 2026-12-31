#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root

# shellcheck source=scripts/ci/lib/policy-test.sh
. "$repo_root/scripts/ci/lib/policy-test.sh"
policy_suite_init "golusoris-mkdocs-hook-policy"

# Fixtures cannot inherit hook repository variables or user Git configuration.
for git_var in "${!GIT_@}"; do unset "$git_var"; done
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1

# write_fake_docker writes a stub docker binary that logs calls and writes index.html.
write_fake_docker() {
	local path="$1"
	cat >"$path" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >>"${FAKE_DOCKER_LOG:?}"
case "${1:-}" in
	info)
		if [[ "${FAKE_DOCKER_INFO_FAIL:-false}" == true ]]; then
			printf 'synthetic docker info failure\n' >&2
			exit 1
		fi
		exit 0
		;;
	run)
		if [[ "${FAKE_DOCKER_FAIL:-false}" == true ]]; then
			printf 'synthetic MkDocs build failure\n' >&2
			exit 9
		fi
		site_mount="" docs_mount=""
		previous=""
		for arg in "$@"; do
			if [[ "$previous" == -v && "$arg" == *:/site ]]; then
				site_mount="${arg%:/site}"
			elif [[ "$previous" == -v && "$arg" == *:/docs:ro ]]; then
				docs_mount="${arg%:/docs:ro}"
			fi
			previous="$arg"
		done
		[[ -n "$site_mount" && -n "$docs_mount" ]]
		if [[ -n "${FAKE_DOCKER_COPY:-}" ]]; then
			cp -R "$docs_mount/docs" "$FAKE_DOCKER_COPY"
		fi
		printf '<html></html>\n' >"$site_mount/index.html"
		exit 0
		;;
	*)
		printf 'unexpected docker subcommand: %s\n' "${1:-}" >&2
		exit 97
		;;
esac
EOF
	chmod +x "$path"
}

# commit_all stages and commits the current fixture tree without GPG signing.
commit_all() {
	local root="$1"
	local message="$2"
	git -C "$root" add -A
	git -C "$root" -c user.name=policy -c user.email=policy@example.invalid -c commit.gpgsign=false \
		commit -q -m "$message"
}

# new_repo initializes a fixture repository with the hook, its build script and a known origin/main.
new_repo() {
	local root="$suite_root/$1"
	mkdir -p "$root/scripts/ci/lib" "$root/scripts/hooks" "$root/tools" "$root/docs"
	install -m 0755 "$repo_root/scripts/ci/mkdocs-build.sh" "$root/scripts/ci/mkdocs-build.sh"
	install -m 0644 "$repo_root/scripts/ci/lib/lint-tools.sh" \
		"$root/scripts/ci/lib/lint-tools.sh"
	install -m 0755 "$repo_root/scripts/hooks/mkdocs.sh" "$root/scripts/hooks/mkdocs.sh"
	install -m 0644 "$repo_root/scripts/hooks/lib.sh" "$root/scripts/hooks/lib.sh"
	install -m 0644 "$repo_root/tools/tool-versions.env" "$root/tools/tool-versions.env"
	printf 'site_name: Hook fixture\nnav:\n  - Home: index.md\n' >"$root/mkdocs.yml"
	printf '# Home\n' >"$root/docs/index.md"
	printf '# Guide\n\nA page long enough for Git to see a move as a rename.\n' >"$root/docs/guide.md"
	printf 'package main\n' >"$root/main.go"
	git -C "$root" init -q --template= -b main
	commit_all "$root" "initial fixture"
	git -C "$root" update-ref refs/remotes/origin/main HEAD
	printf '%s\n' "$root"
}

readonly zero_oid=0000000000000000000000000000000000000000

# ref_line prints the line Git gives a pre-push hook for one pushed branch.
ref_line() {
	printf 'refs/heads/%s %s refs/heads/%s %s\n' "$1" "$(git -C "$work" rev-parse "$1")" "$1" "$zero_oid"
}

# run_hook feeds text as the pre-push ref lines to the hook inside the fixture.
run_hook() {
	local input="$1"
	shift
	(cd "$work" && printf '%s' "$input" | bash scripts/hooks/mkdocs.sh "$@")
}

# hook_expecting runs the hook on ref lines and checks its status, its output and the number of docs builds.
hook_expecting() {
	local label="$1" want_status="$2" want_text="$3" want_builds="$4" input="$5"
	local status=0 out builds=0
	rm -f "$fake_log"
	out="$(run_hook "$input" 2>&1)" || status=$?
	if [[ -f "$fake_log" ]]; then
		builds="$(awk '/^run / { n++ } END { print n + 0 }' "$fake_log")"
	fi
	if [[ "$status" != "$want_status" || "$builds" != "$want_builds" || "$out" != *"$want_text"* ]]; then
		printf '%s: want status %s, %s build(s) and %q; got status %s, %s build(s): %s\n' \
			"$label" "$want_status" "$want_builds" "$want_text" "$status" "$builds" "$out" >&2
		exit 1
	fi
	if ((builds > 0)) &&
		! grep -Fq 'build --strict --config-file /docs/mkdocs.yml --site-dir /site' "$fake_log"; then
		printf '%s: missing strict MkDocs build command in: %s\n' "$label" "$(cat "$fake_log")" >&2
		exit 1
	fi
}

fake_docker="$suite_root/docker"
write_fake_docker "$fake_docker"
fake_log="$suite_root/docker.log"
export FAKE_DOCKER_LOG="$fake_log"
export DOCKER_BIN="$fake_docker"
readonly passed='strict build passed' failed='strict MkDocs build failed'
work="$(new_repo work)"

# 1. A push without a docs change skips.
git -C "$work" checkout -q -b code origin/main
printf '// more\n' >>"$work/main.go"
commit_all "$work" "code"
hook_expecting "code only" 0 'skip: no pushed commit changes the docs' 0 "$(ref_line code)"

# 2. Every kind of docs change builds, and a failing build stops the push.
for change in edit config rename rename-in rename-with-code delete blank earlier-commit; do
	git -C "$work" checkout -q -b "$change" origin/main
	case "$change" in
		edit) printf 'more\n' >>"$work/docs/index.md" ;;
		config) printf '# comment\n' >>"$work/mkdocs.yml" ;;
		rename) git -C "$work" mv docs/guide.md docs/guide-new.md ;;
		rename-in) git -C "$work" mv main.go docs/main.md ;;
		rename-with-code)
			git -C "$work" mv docs/guide.md docs/guide-new.md
			printf '// code\n' >>"$work/main.go"
			;;
		delete) git -C "$work" rm -q docs/guide.md ;;
		blank) printf '# Blank\n' >"$work/docs/a page.md" ;;
		earlier-commit)
			printf 'more\n' >>"$work/docs/index.md"
			commit_all "$work" "docs"
			printf '// later\n' >>"$work/main.go"
			;;
	esac
	commit_all "$work" "$change"
	FAKE_DOCKER_FAIL=true hook_expecting "$change, failing build" 1 "$failed" 1 "$(ref_line "$change")"
	hook_expecting "$change" 0 "$passed" 1 "$(ref_line "$change")"
done

# 3. Several refs: one build per commit, a deleted ref adds none, CRLF line ends are accepted.
two_refs="$(ref_line edit)"$'\n'"$(ref_line config)"
hook_expecting "two commits" 0 "$passed" 2 "$two_refs"
hook_expecting "one commit twice" 0 "$passed" 1 "$(ref_line edit)"$'\n'"$(ref_line edit)"
hook_expecting "docs commit after a code commit" 0 "$passed" 1 "$(ref_line code)"$'\n'"$(ref_line edit)"
hook_expecting "deleted ref" 0 'skip:' 0 "(delete) $zero_oid refs/heads/edit $zero_oid"
hook_expecting "CRLF" 0 "$passed" 1 "$(ref_line edit)"$'\r\n'
hook_expecting "no refs" 0 'skip:' 0 ''

# 4. The build reads the pushed commit, not the working tree.
git -C "$work" checkout -q -b pushed-content origin/main
printf 'PUSHED CONTENT\n' >>"$work/docs/index.md"
commit_all "$work" "docs"
printf 'NOT COMMITTED\n' >>"$work/docs/index.md"
printf '# Untracked\n' >"$work/docs/untracked.md"
FAKE_DOCKER_COPY="$suite_root/seen" \
	hook_expecting "pushed content" 0 "$passed" 1 "$(ref_line pushed-content)"
if ! grep -q 'PUSHED CONTENT' "$suite_root/seen/index.md" ||
	grep -q 'NOT COMMITTED' "$suite_root/seen/index.md" || [[ -e "$suite_root/seen/untracked.md" ]]; then
	printf 'the build must see the pushed commit, not the working tree\n' >&2
	exit 1
fi

# 5. The exported copy is deleted after a passing and a failing build.
mkdir "$suite_root/tmp"
TMPDIR="$suite_root/tmp" hook_expecting "cleanup" 0 "$passed" 1 "$(ref_line edit)"
FAKE_DOCKER_FAIL=true TMPDIR="$suite_root/tmp" \
	hook_expecting "cleanup, failing build" 1 "$failed" 1 "$(ref_line edit)"
if [[ -n "$(ls -A "$suite_root/tmp")" ]]; then
	printf 'the hook left files behind: %s\n' "$(ls -A "$suite_root/tmp")" >&2
	exit 1
fi

# 6. Without a usable Docker the hook skips with a reason; a bare command name works like a path.
readonly hosted='hosted MkDocs job stays authoritative'
DOCKER_BIN="$suite_root/missing-docker" hook_expecting "missing docker" 0 "$hosted" 0 "$(ref_line edit)"
FAKE_DOCKER_INFO_FAIL=true hook_expecting "docker info fails" 0 "$hosted" 0 "$(ref_line edit)"
PATH="$suite_root:$PATH" DOCKER_BIN=docker \
	hook_expecting "bare docker name" 0 "$passed" 1 "$(ref_line edit)"

# 7. Malformed input fails; without origin/main the hook skips.
expect_failure_matching 'usage:' run_hook '' --pushed docs/index.md
expect_failure_matching 'malformed pre-push line' run_hook 'refs/heads/x abc'
expect_failure_matching 'invalid local oid' run_hook 'refs/heads/x abc refs/heads/x def'
missing_oid="$(printf '1%.0s' {1..40})"
expect_failure_matching 'git merge-base failed' \
	run_hook "refs/heads/x $missing_oid refs/heads/x $zero_oid"
edit_line="$(ref_line edit)"
git -C "$work" update-ref -d refs/remotes/origin/main
hook_expecting "no origin/main" 0 'origin/main not found' 0 "$edit_line"

# check_lefthook_wiring verifies that the pre-push job mkdocs always runs and gets Git's ref lines.
check_lefthook_wiring() {
	local block
	block="$(awk '
		/^[a-zA-Z0-9_-]+:/ { section = $1; job = "" }
		section == "pre-push:" && /^    [a-zA-Z0-9_-]+:/ { job = $1; next }
		section == "pre-push:" && job == "mkdocs:" && !/^ *#/ { print }
	' "$1")"
	# lefthook skips a job when its own push list is empty, unless {files} names a file.
	[[ "$block" == "      files: git ls-files mkdocs.yml
      run: ': {files}; bash scripts/hooks/mkdocs.sh'
      use_stdin: true" ]]
}

if ! check_lefthook_wiring "$repo_root/lefthook.yml"; then
	printf 'lefthook.yml must run mkdocs.sh on every push and hand it the ref lines\n' >&2
	exit 1
fi
wiring_bad="$suite_root/lefthook-bad.yml"
for edit in '/hooks\/mkdocs.sh/d' "s|: {files}; bash scripts/hooks/mkdocs.sh|bash scripts/hooks/mkdocs.sh|" \
	's|hooks/mkdocs.sh|hooks/mkdocs.sh {push_files}|' '/files: git ls-files mkdocs.yml/d'; do
	sed "$edit" "$repo_root/lefthook.yml" >"$wiring_bad"
	expect_failure check_lefthook_wiring "$wiring_bad"
done

printf 'MkDocs hook policy tests passed\n'
