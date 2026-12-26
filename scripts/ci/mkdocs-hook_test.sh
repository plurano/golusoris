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
		site_mount=""
		previous=""
		for arg in "$@"; do
			if [[ "$previous" == -v && "$arg" == *:/site ]]; then
				site_mount="${arg%:/site}"
				break
			fi
			previous="$arg"
		done
		[[ -n "$site_mount" ]]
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

# new_repo initializes a clean git repository fixture with MkDocs config, docs, and hook.
new_repo() {
	local name="$1"
	local root="$suite_root/$name"
	mkdir -p "$root/scripts/ci" "$root/scripts/hooks" "$root/tools" "$root/docs"
	install -m 0755 "$repo_root/scripts/ci/mkdocs-build.sh" \
		"$root/scripts/ci/mkdocs-build.sh"
	install -m 0755 "$repo_root/scripts/hooks/mkdocs.sh" \
		"$root/scripts/hooks/mkdocs.sh"
	install -m 0644 "$repo_root/scripts/hooks/lib.sh" \
		"$root/scripts/hooks/lib.sh"
	install -m 0644 "$repo_root/tools/tool-versions.env" \
		"$root/tools/tool-versions.env"
	cat >"$root/mkdocs.yml" <<'EOF'
site_name: Hook fixture
theme:
  name: material
nav:
  - Home: index.md
EOF
	printf '# Home\n' >"$root/docs/index.md"
	printf 'package main\n' >"$root/main.go"
	printf '%s\n' '.workingdir/' '*.ignored' >"$root/.gitignore"
	git -C "$root" init -q --template=
	commit_all "$root" "initial fixture"
	printf '%s\n' "$root"
}

# run_hook invokes scripts/hooks/mkdocs.sh inside a fixture repository.
run_hook() {
	local target_root="$1"
	shift
	(
		cd "$target_root"
		bash scripts/hooks/mkdocs.sh "$@"
	)
}

# assert_single_build checks that fake docker ran info once and mkdocs strict build once.
assert_single_build() {
	local log_file="$1"
	local label="$2"
	if [[ ! -f "$log_file" ]]; then
		printf '%s: expected docker calls in %s, found none\n' "$label" "$log_file" >&2
		exit 1
	fi
	local total_calls run_calls
	total_calls="$(wc -l <"$log_file" | tr -d '[:space:]')"
	run_calls="$(grep -c '^run ' "$log_file")"
	if [[ "$total_calls" != "2" || "$run_calls" != "1" ]]; then
		printf '%s: expected 1 info and 1 run call (got total=%s, run=%s): %s\n' \
			"$label" "$total_calls" "$run_calls" "$(cat "$log_file")" >&2
		exit 1
	fi
	if ! grep -Fq 'build --strict --config-file /docs/mkdocs.yml --site-dir /site' "$log_file"; then
		printf '%s: missing strict MkDocs build command in: %s\n' "$label" "$(cat "$log_file")" >&2
		exit 1
	fi
}

fake_docker="$suite_root/docker"
write_fake_docker "$fake_docker"
fake_log="$suite_root/docker.log"
export FAKE_DOCKER_LOG="$fake_log"
export DOCKER_BIN="$fake_docker"

# 1. No docs path skips without a docker call.
skip_root="$(new_repo no-docs)"
rm -f "$fake_log"
status=0
out="$(run_hook "$skip_root" --pushed main.go README.md docs-other/note.md 2>&1)" || status=$?
if (( status != 0 )) || [[ "$out" != *'skip:'* ]]; then
	printf 'expected skip on non-docs paths (exit %d): %s\n' "$status" "$out" >&2
	exit 1
fi
if [[ -e "$fake_log" ]]; then
	printf 'expected zero docker calls when skipping non-docs paths, got: %s\n' "$(cat "$fake_log")" >&2
	exit 1
fi

status=0
out="$(run_hook "$skip_root" --pushed 2>&1)" || status=$?
if (( status != 0 )) || [[ "$out" != *'skip:'* ]] || [[ -e "$fake_log" ]]; then
	printf 'expected skip with zero paths and zero docker calls (exit %d): %s\n' "$status" "$out" >&2
	exit 1
fi

# 2. Docs path builds (both docs/* and mkdocs.yml).
build_root="$(new_repo docs-build)"
rm -f "$fake_log"
status=0
out="$(run_hook "$build_root" --pushed docs/index.md 2>&1)" || status=$?
if (( status != 0 )) || [[ "$out" != *'strict build passed'* ]]; then
	printf 'expected docs/index.md push to build cleanly (exit %d): %s\n' "$status" "$out" >&2
	exit 1
fi
assert_single_build "$fake_log" "docs/index.md"

rm -f "$fake_log"
status=0
out="$(run_hook "$build_root" --pushed mkdocs.yml 2>&1)" || status=$?
if (( status != 0 )) || [[ "$out" != *'strict build passed'* ]]; then
	printf 'expected mkdocs.yml push to build cleanly (exit %d): %s\n' "$status" "$out" >&2
	exit 1
fi
assert_single_build "$fake_log" "mkdocs.yml"

# 3. Failing build fails.
rm -f "$fake_log"
expect_failure_matching 'synthetic MkDocs build failure' \
	env FAKE_DOCKER_FAIL=true bash "$build_root/scripts/hooks/mkdocs.sh" --pushed docs/index.md

# 4. Uncommitted docs change fails (unstaged docs/, staged docs/, and uncommitted mkdocs.yml).
dirty_docs_root="$(new_repo uncommitted-docs)"
printf '\nextra line\n' >>"$dirty_docs_root/docs/index.md"
rm -f "$fake_log"
expect_failure_matching 'differs from HEAD' \
	run_hook "$dirty_docs_root" --pushed docs/index.md
if [[ -e "$fake_log" ]]; then
	printf 'dirty docs/ should fail before calling docker\n' >&2
	exit 1
fi

git -C "$dirty_docs_root" add docs/index.md
expect_failure_matching 'differs from HEAD' \
	run_hook "$dirty_docs_root" --pushed docs/index.md
if [[ -e "$fake_log" ]]; then
	printf 'staged uncommitted docs/ should fail before calling docker\n' >&2
	exit 1
fi

dirty_cfg_root="$(new_repo uncommitted-mkdocs-yml)"
printf '# uncommitted comment\n' >>"$dirty_cfg_root/mkdocs.yml"
rm -f "$fake_log"
expect_failure_matching 'differs from HEAD' \
	run_hook "$dirty_cfg_root" --pushed docs/index.md
if [[ -e "$fake_log" ]]; then
	printf 'dirty mkdocs.yml should fail before calling docker\n' >&2
	exit 1
fi

# 5. Untracked docs file fails; ignored file under docs/ does not fail.
untracked_root="$(new_repo untracked-docs)"
printf 'ignored\n' >"$untracked_root/docs/scratch.ignored"
rm -f "$fake_log"
status=0
out="$(run_hook "$untracked_root" --pushed docs/index.md 2>&1)" || status=$?
if (( status != 0 )); then
	printf 'ignored file in docs/ should not fail hook (exit %d): %s\n' "$status" "$out" >&2
	exit 1
fi
assert_single_build "$fake_log" "ignored-docs-file"

printf '# Untracked\n' >"$untracked_root/docs/untracked.md"
rm -f "$fake_log"
expect_failure_matching 'untracked' \
	run_hook "$untracked_root" --pushed docs/index.md
if [[ -e "$fake_log" ]]; then
	printf 'untracked docs file should fail before calling docker\n' >&2
	exit 1
fi

# 6. Backslash path is selected.
backslash_root="$(new_repo backslash-path)"
mkdir -p "$backslash_root/docs/sub"
printf '# Subpage\n' >"$backslash_root/docs/sub/page.md"
commit_all "$backslash_root" "add subpage"
rm -f "$fake_log"
status=0
out="$(run_hook "$backslash_root" --pushed 'docs\sub\page.md' 2>&1)" || status=$?
if (( status != 0 )) || [[ "$out" != *'strict build passed'* ]]; then
	printf 'expected backslash docs path to be selected and built (exit %d): %s\n' "$status" "$out" >&2
	exit 1
fi
assert_single_build "$fake_log" "backslash-path"

# 7. Docker missing or docker info failing skips with the authoritative hosted job message.
rm -f "$fake_log"
status=0
out="$(DOCKER_BIN="$suite_root/missing-docker" run_hook "$build_root" --pushed docs/index.md 2>&1)" || status=$?
if (( status != 0 )) || [[ "$out" != *'skip:'* ]] || [[ "$out" != *'hosted MkDocs job stays authoritative'* ]]; then
	printf 'expected skip message when DOCKER_BIN is missing (exit %d): %s\n' "$status" "$out" >&2
	exit 1
fi
if [[ -e "$fake_log" ]]; then
	printf 'missing DOCKER_BIN must not invoke fake docker\n' >&2
	exit 1
fi

tool_bin="$suite_root/no-docker-bin"
mkdir -p "$tool_bin"
for cmd in bash git dirname basename; do
	ln -s "$(command -v "$cmd")" "$tool_bin/$cmd"
done
status=0
out="$(
	unset DOCKER_BIN
	PATH="$tool_bin" run_hook "$build_root" --pushed docs/index.md 2>&1
)" || status=$?
if (( status != 0 )) || [[ "$out" != *'skip:'* ]] || [[ "$out" != *'hosted MkDocs job stays authoritative'* ]]; then
	printf 'expected skip message when docker is absent from PATH (exit %d): %s\n' "$status" "$out" >&2
	exit 1
fi

rm -f "$fake_log"
status=0
out="$(FAKE_DOCKER_INFO_FAIL=true run_hook "$build_root" --pushed docs/index.md 2>&1)" || status=$?
if (( status != 0 )) || [[ "$out" != *'skip:'* ]] || [[ "$out" != *'hosted MkDocs job stays authoritative'* ]]; then
	printf 'expected skip message when docker info fails (exit %d): %s\n' "$status" "$out" >&2
	exit 1
fi
if grep -q '^run ' "$fake_log"; then
	printf 'docker run must not execute when docker info fails: %s\n' "$(cat "$fake_log")" >&2
	exit 1
fi

# Mode validation and >4096 path bound.
expect_failure_matching 'usage:' run_hook "$build_root"
expect_failure_matching 'usage:' run_hook "$build_root" --staged docs/index.md

declare -a over_paths=()
for ((i = 1; i <= 4097; i++)); do
	over_paths+=("dummy$i.go")
done
rm -f "$fake_log"
status=0
out="$(run_hook "$build_root" --pushed "${over_paths[@]}" 2>&1)" || status=$?
if (( status != 0 )) || [[ "$out" != *'strict build passed'* ]]; then
	printf 'expected >4096 paths to build anyway (exit %d): %s\n' "$status" "$out" >&2
	exit 1
fi
assert_single_build "$fake_log" "over-4096-paths"

# check_lefthook_wiring verifies mkdocs pre-push registration after shellcheck without a glob filter.
check_lefthook_wiring() {
	local file="$1"
	awk '
		BEGIN {
			section = ""
			job = ""
			prev_job = ""
			pre_push_ok = 0
			after_shellcheck = 0
			has_error = 0
		}
		/^[a-zA-Z0-9_-]+:/ {
			section = $1
			job = ""
			prev_job = ""
			next
		}
		section == "pre-push:" && /^    [a-zA-Z0-9_-]+:/ {
			prev_job = job
			job = $1
			if (job == "mkdocs:" && prev_job == "shellcheck:") {
				after_shellcheck = 1
			}
			next
		}
		section == "pre-push:" && job == "mkdocs:" {
			if (/^[ ]+glob:/) {
				has_error = 1
			}
			if ($0 ~ /^[ ]+run:[ ]+bash scripts\/hooks\/mkdocs\.sh --pushed \{push_files\}$/) {
				pre_push_ok = 1
			}
		}
		END {
			if (has_error || !pre_push_ok || !after_shellcheck) {
				exit 1
			}
		}
	' "$file"
}

if ! check_lefthook_wiring "$repo_root/lefthook.yml"; then
	printf 'lefthook.yml must run mkdocs after shellcheck in pre-push with --pushed {push_files} and no glob\n' >&2
	exit 1
fi

wiring_no_job="$suite_root/lefthook-no-mkdocs.yml"
grep -v 'mkdocs' "$repo_root/lefthook.yml" >"$wiring_no_job"
expect_failure check_lefthook_wiring "$wiring_no_job"

wiring_glob="$suite_root/lefthook-mkdocs-glob.yml"
awk '/bash scripts\/hooks\/mkdocs\.sh --pushed/ { print "      glob: \"docs/**\"" } { print }' \
	"$repo_root/lefthook.yml" >"$wiring_glob"
expect_failure check_lefthook_wiring "$wiring_glob"

printf 'MkDocs hook policy tests passed\n'
