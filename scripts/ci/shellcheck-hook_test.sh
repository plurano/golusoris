#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root

# shellcheck source=scripts/ci/lib/policy-test.sh
. "$repo_root/scripts/ci/lib/policy-test.sh"
policy_suite_init "golusoris-shellcheck-hook-policy"

new_repo() {
	local name="$1"
	local root="$suite_root/$name"
	mkdir -p "$root/scripts/ci" "$root/scripts/hooks" "$root/tools"
	install -m 0755 "$repo_root/scripts/ci/shellcheck.sh" \
		"$root/scripts/ci/shellcheck.sh"
	install -m 0755 "$repo_root/scripts/hooks/shellcheck.sh" \
		"$root/scripts/hooks/shellcheck.sh"
	install -m 0644 "$repo_root/scripts/hooks/lib.sh" \
		"$root/scripts/hooks/lib.sh"
	install -m 0644 "$repo_root/tools/tool-versions.env" \
		"$root/tools/tool-versions.env"
	git -C "$root" init -q
	printf '%s\n' '.workingdir/' >"$root/.gitignore"
	printf '%s\n' "$root"
}

write_clean_script() {
	local path="$1"
	cat >"$path" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "${1:-clean}"
EOF
}

# Both absent-tool cases must stage the same unexplained workflow suppression.
write_unexplained_workflow() {
	local root="$1"
	mkdir -p "$root/.github/workflows"
	cat >"$root/.github/workflows/ci.yml" <<'EOF'
name: CI
on: [push]
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
EOF
	printf '%s\n' '      # shellcheck disable=SC2086' '      - run: echo test' \
		>>"$root/.github/workflows/ci.yml"
	git -C "$root" add .github/workflows/ci.yml
}

run_hook() {
	local target_root="$1"
	shift
	(
		cd "$target_root"
		bash scripts/hooks/shellcheck.sh "$@"
	)
}

# Positive: clean ok.sh passed as arg -> exit 0, output names the pass.
positive_root="$(new_repo positive)"
write_clean_script "$positive_root/ok.sh"
git -C "$positive_root" add .
status=0
out="$(run_hook "$positive_root" --staged ok.sh 2>&1)" || status=$?
if (( status != 0 )); then
	printf 'expected exit 0 for positive test, got %d: %s\n' "$status" "$out" >&2
	exit 1
fi
if [[ "$out" != *'passed'* ]]; then
	printf 'positive hook run did not name pass: %s\n' "$out" >&2
	exit 1
fi

# Boundary: a Windows backslash path to an existing script is kept, not skipped.
mkdir -p "$positive_root/sub"
write_clean_script "$positive_root/sub/win.sh"
git -C "$positive_root" add .
status=0
out="$(run_hook "$positive_root" --staged 'sub\win.sh' 2>&1)" || status=$?
if (( status != 0 )) || [[ "$out" != *'1 changed shell script or workflow file(s) passed'* ]]; then
	printf 'backslash path was not kept (exit %d): %s\n' "$status" "$out" >&2
	exit 1
fi

# Planted negative: unsuppressed single-quoted '${COSIGN_VERSION}' literal (SC2016).
planted_root="$(new_repo planted)"
cat >"$planted_root/planted.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' '${COSIGN_VERSION}'
EOF
git -C "$planted_root" add .
expect_failure_matching 'SC2016' run_hook "$planted_root" --staged planted.sh

# Suppressed: same line with inline-why suppression above -> exit 0.
suppressed_root="$(new_repo suppressed)"
cat >"$suppressed_root/suppressed.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
# shellcheck disable=SC2016 # Literal text; never expanded.
printf '%s\n' '${COSIGN_VERSION}'
EOF
git -C "$suppressed_root" add .
status=0
out="$(run_hook "$suppressed_root" --staged suppressed.sh 2>&1)" || status=$?
if (( status != 0 )); then
	printf 'expected exit 0 for suppressed script, got %d: %s\n' "$status" "$out" >&2
	exit 1
fi

# Boundary: only README.md and main.go -> exit 0, skip: no changed shell scripts.
boundary_root="$(new_repo boundary)"
touch "$boundary_root/README.md" "$boundary_root/main.go"
git -C "$boundary_root" add .
status=0
out="$(run_hook "$boundary_root" --staged README.md main.go 2>&1)" || status=$?
if (( status != 0 )); then
	printf 'expected exit 0 for non-shell files, got %d: %s\n' "$status" "$out" >&2
	exit 1
fi
if [[ "$out" != *'skip: no changed shell scripts'* ]]; then
	printf 'expected skip: no changed shell scripts, got: %s\n' "$out" >&2
	exit 1
fi

# Boundary: deleted gone.sh arg (never in index) -> exit 0, skip: no changed shell scripts.
status=0
out="$(run_hook "$boundary_root" --staged gone.sh 2>&1)" || status=$?
if (( status != 0 )); then
	printf 'expected exit 0 for deleted file, got %d: %s\n' "$status" "$out" >&2
	exit 1
fi
if [[ "$out" != *'skip: no changed shell scripts'* ]]; then
	printf 'expected skip: no changed shell scripts for deleted file, got: %s\n' "$out" >&2
	exit 1
fi

# Boundary: .config/hiss/testdata/x.sh only -> exit 0, skip: no changed shell scripts.
mkdir -p "$boundary_root/.config/hiss/testdata"
touch "$boundary_root/.config/hiss/testdata/x.sh"
status=0
out="$(run_hook "$boundary_root" --staged .config/hiss/testdata/x.sh 2>&1)" || status=$?
if (( status != 0 )); then
	printf 'expected exit 0 for testdata script, got %d: %s\n' "$status" "$out" >&2
	exit 1
fi
if [[ "$out" != *'skip: no changed shell scripts'* ]]; then
	printf 'expected skip: no changed shell scripts for testdata, got: %s\n' "$out" >&2
	exit 1
fi

# Tool absent: PATH without shellcheck; runs workflow checks and fails if shell scripts need ShellCheck.
absent_root="$(new_repo tool-absent)"
write_clean_script "$absent_root/clean.sh"
git -C "$absent_root" add .

tool_bin="$suite_root/tool-absent-bin"
mkdir -p "$tool_bin"
for cmd in bash git dirname basename grep sed awk cat tr; do
	ln -s "$(command -v "$cmd")" "$tool_bin/$cmd"
done

run_hook_no_tool() {
	local target_root="$1"
	shift
	(
		unset SHELLCHECK_BIN
		export PATH="$tool_bin"
		run_hook "$target_root" "$@"
	)
}

# A: tool absent + staged script fails because ShellCheck is required.
expect_failure_matching 'is not on PATH' \
	run_hook_no_tool "$absent_root" --staged clean.sh

# B: tool absent + workflow only with unexplained suppression fails suppression check.
write_unexplained_workflow "$absent_root"
expect_failure_matching 'ShellCheck suppression needs an inline WHY: .github/workflows/ci.yml' \
	run_hook_no_tool "$absent_root" --staged .github/workflows/ci.yml

# C: tool absent + workflow only with explained suppression passes.
cat >"$absent_root/.github/workflows/ci.yml" <<'EOF'
name: CI
on: [push]
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      # shellcheck disable=SC2086 # Word splitting is intended.
      - run: echo test
EOF
git -C "$absent_root" add .github/workflows/ci.yml
status=0
out="$(run_hook_no_tool "$absent_root" --staged .github/workflows/ci.yml 2>&1)" || status=$?
if (( status != 0 )); then
	printf 'expected exit 0 for explained workflow suppression with tool absent, got %d: %s\n' "$status" "$out" >&2
	exit 1
fi
if [[ "$out" != *'changed workflow file(s) passed'* ]]; then
	printf 'expected passed workflow message when tool absent, got: %s\n' "$out" >&2
	exit 1
fi

# D: tool absent + mixed: unexplained workflow suppression blocks before tool check.
write_unexplained_workflow "$absent_root"
expect_failure_matching 'ShellCheck suppression needs an inline WHY: .github/workflows/ci.yml' \
	run_hook_no_tool "$absent_root" --staged .github/workflows/ci.yml clean.sh

# E: non-shell symlink staged alone: hook skips without refusal.
non_shell_symlink_root="$(new_repo non-shell-symlink)"
touch "$non_shell_symlink_root/README.md"
ln -s README.md "$non_shell_symlink_root/link.md"
git -C "$non_shell_symlink_root" add README.md link.md
status=0
out="$(run_hook "$non_shell_symlink_root" --staged link.md 2>&1)" || status=$?
if (( status != 0 )); then
	printf 'expected exit 0 for non-shell symlink, got %d: %s\n' "$status" "$out" >&2
	exit 1
fi
if [[ "$out" != *'skip: no changed shell scripts or workflows'* ]]; then
	printf 'expected skip for non-shell symlink, got: %s\n' "$out" >&2
	exit 1
fi

# Unrelated finding: committed bad script other.sh does not block clean staged ok.sh.
unrelated_root="$(new_repo unrelated)"
cat >"$unrelated_root/other.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' '${COSIGN_VERSION}'
EOF
git -C "$unrelated_root" add other.sh
git -C "$unrelated_root" -c user.name=test -c user.email=test@example.com commit -m 'commit bad script' -q
write_clean_script "$unrelated_root/ok.sh"
git -C "$unrelated_root" add ok.sh
status=0
out="$(run_hook "$unrelated_root" --staged ok.sh 2>&1)" || status=$?
if (( status != 0 )); then
	printf 'expected exit 0 for unrelated finding, got %d: %s\n' "$status" "$out" >&2
	exit 1
fi

# Extensionless: staged tool shebang script with SC2016 fails matching SC2016.
extensionless_root="$(new_repo extensionless)"
cat >"$extensionless_root/tool" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' '${COSIGN_VERSION}'
EOF
chmod +x "$extensionless_root/tool"
git -C "$extensionless_root" add tool
expect_failure_matching 'SC2016' run_hook "$extensionless_root" --staged tool

# Staged divergence: staged plant overwritten with clean worktree copy fails matching unstaged.
staged_div_root="$(new_repo staged-divergence)"
cat >"$staged_div_root/planted.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' '${COSIGN_VERSION}'
EOF
git -C "$staged_div_root" add planted.sh
write_clean_script "$staged_div_root/planted.sh"
expect_failure_matching 'unstaged' run_hook "$staged_div_root" --staged planted.sh

# Pushed divergence: committed plant fixed only in worktree copy fails matching uncommitted.
pushed_div_root="$(new_repo pushed-divergence)"
cat >"$pushed_div_root/planted.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' '${COSIGN_VERSION}'
EOF
git -C "$pushed_div_root" add planted.sh
git -C "$pushed_div_root" -c user.name=test -c user.email=test@example.com commit -m 'commit plant' -q
write_clean_script "$pushed_div_root/planted.sh"
expect_failure_matching 'uncommitted' run_hook "$pushed_div_root" --pushed planted.sh

# A newline in a file name stops the hook only when the file is a shell script.
newline_root="$(new_repo newline-name)"
printf 'text\n' >"$newline_root/li"$'\n''ne.txt'
write_clean_script "$newline_root/ok.sh"
git -C "$newline_root" add .
git -C "$newline_root" -c user.name=test -c user.email=test@example.com commit -m 'commit names' -q
run_hook "$newline_root" --pushed ok.sh "li"$'\n''ne.txt'
write_clean_script "$newline_root/li"$'\n''ne.sh'
git -C "$newline_root" add .
git -C "$newline_root" -c user.name=test -c user.email=test@example.com commit -m 'commit script' -q
expect_failure_matching 'ShellCheck path contains newline' run_hook "$newline_root" --pushed ok.sh "li"$'\n''ne.sh'

# Recreated: an untracked script at a path the push deletes is not read.
recreated_root="$(new_repo recreated)"
write_clean_script "$recreated_root/gone.sh"
# Without a commit git cannot list HEAD, and the push stops.
expect_failure_matching 'git ls-tree failed' run_hook "$recreated_root" --pushed gone.sh
git -C "$recreated_root" -c user.name=test -c user.email=test@example.com commit --allow-empty -m base -q
out="$(run_hook "$recreated_root" --pushed gone.sh 2>&1)"
if [[ "$out" != *'skip: no changed shell scripts or workflows'* ]]; then
	printf 'expected skip for an untracked script at a deleted path, got: %s\n' "$out" >&2
	exit 1
fi
ln -s absent "$recreated_root/link.sh"
write_clean_script "$recreated_root/li"$'\n''ne.sh'
run_hook "$recreated_root" --pushed link.sh "li"$'\n''ne.sh'
git -C "$recreated_root" add link.sh
git -C "$recreated_root" -c user.name=test -c user.email=test@example.com commit -m 'commit link' -q
expect_failure_matching 'refuses symlink input' run_hook "$recreated_root" --pushed link.sh

# A leading colon is part of the name, not git path syntax.
colon_root="$(new_repo colon-name)"
write_clean_script "$colon_root/:top.sh"
git -C "$colon_root" add .
git -C "$colon_root" -c user.name=test -c user.email=test@example.com commit -m 'commit colon name' -q
out="$(run_hook "$colon_root" --pushed ':top.sh' 2>&1)"
if [[ "$out" == *'skip: no changed shell scripts or workflows'* ]]; then
	printf 'expected a check of the script with a leading colon, got: %s\n' "$out" >&2
	exit 1
fi

# Staged then removed: staged script deleted from worktree fails naming the file.
removed_root="$(new_repo staged-removed)"
write_clean_script "$removed_root/gone.sh"
git -C "$removed_root" add gone.sh
rm "$removed_root/gone.sh"
expect_failure_matching 'gone.sh' run_hook "$removed_root" --staged gone.sh

# Workflow only: a staged workflow with an unexplained suppression fails the hook.
workflow_root="$(new_repo workflow-only)"
mkdir -p "$workflow_root/.github/workflows"
cat >"$workflow_root/.github/workflows/ci.yml" <<'EOF'
name: CI
on: [push]
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
EOF
printf '%s\n' '      # shellcheck disable=SC2086' '      - run: echo test' \
	>>"$workflow_root/.github/workflows/ci.yml"
git -C "$workflow_root" add .github/workflows/ci.yml
expect_failure_matching 'ShellCheck suppression needs an inline WHY: .github/workflows/ci.yml' \
	run_hook "$workflow_root" --staged .github/workflows/ci.yml

# Workflow only, explained: the same suppression with an inline WHY passes.
cat >"$workflow_root/.github/workflows/ci.yml" <<'EOF'
name: CI
on: [push]
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      # shellcheck disable=SC2086 # Word splitting is intended.
      - run: echo test
EOF
git -C "$workflow_root" add .github/workflows/ci.yml
status=0
out="$(run_hook "$workflow_root" --staged .github/workflows/ci.yml 2>&1)" || status=$?
if (( status != 0 )); then
	printf 'expected exit 0 for explained workflow suppression, got %d: %s\n' "$status" "$out" >&2
	exit 1
fi
if [[ "$out" != *'passed'* ]]; then
	printf 'explained workflow suppression did not pass: %s\n' "$out" >&2
	exit 1
fi

# Lookup error: a corrupt index fails the hook instead of reading as absent.
lookup_root="$(new_repo lookup-error)"
write_clean_script "$lookup_root/gone.sh"
git -C "$lookup_root" add gone.sh
rm "$lookup_root/gone.sh"
mkdir -p "$lookup_root/.workingdir"
printf '%s\n' 'garbage' >"$lookup_root/.workingdir/bad-index"
run_hook_bad_index() {
	local target_root="$1"
	shift
	(
		cd "$target_root"
		env GIT_INDEX_FILE="$target_root/.workingdir/bad-index" \
			bash scripts/hooks/shellcheck.sh "$@"
	)
}
expect_failure_matching 'git lookup failed' \
	run_hook_bad_index "$lookup_root" --staged gone.sh

# Mode validation: missing mode and invalid mode fail with usage.
expect_failure_matching 'usage:' run_hook "$positive_root"
expect_failure_matching 'usage:' run_hook "$positive_root" --invalid ok.sh

# Bound: 4097 path arguments triggers fallback to repository-wide check.
bound_root="$(new_repo bound)"
write_clean_script "$bound_root/clean.sh"
git -C "$bound_root" add clean.sh
declare -a over_paths=()
for ((i = 1; i <= 4097; i++)); do
	over_paths+=("dummy$i.sh")
done
status=0
out="$(run_hook "$bound_root" --staged "${over_paths[@]}" 2>&1)" || status=$?
if (( status != 0 )); then
	printf 'expected exit 0 for bound test, got %d: %s\n' "$status" "$out" >&2
	exit 1
fi
if [[ "$out" != *'repository shell scripts passed'* ]]; then
	printf 'expected repository-wide run in output, got: %s\n' "$out" >&2
	exit 1
fi

# check_lefthook_wiring validates shellcheck hook registration in pre-commit and pre-push.
check_lefthook_wiring() {
	local file="$1"
	awk '
		BEGIN {
			section = ""
			job = ""
			pre_commit_ok = 0
			pre_push_ok = 0
			has_error = 0
		}
		/^[a-zA-Z0-9_-]+:/ {
			section = $1
			job = ""
			next
		}
		section == "pre-commit:" && /^    [a-zA-Z0-9_-]+:/ {
			job = $1
			next
		}
		section == "pre-push:" && /^    [a-zA-Z0-9_-]+:/ {
			job = $1
			next
		}
		section == "pre-commit:" && job == "shellcheck:" {
			if (/^[ ]+glob:/) {
				has_error = 1
			}
			if ($0 ~ /^[ ]+run:[ ]+bash scripts\/hooks\/shellcheck\.sh --staged \{staged_files\}$/) {
				pre_commit_ok = 1
			}
		}
		section == "pre-push:" && job == "shellcheck:" {
			if (/^[ ]+glob:/) {
				has_error = 1
			}
			if ($0 ~ /^[ ]+run:[ ]+\047: \{files\}; bash scripts\/hooks\/pushed-files\.sh shellcheck\047$/) {
				pre_push_ok = 1
			}
		}
		END {
			if (has_error || !pre_commit_ok || !pre_push_ok) {
				exit 1
			}
		}
	' "$file"
}

if ! check_lefthook_wiring "$repo_root/lefthook.yml"; then
	printf 'lefthook.yml must run the shellcheck hook with --staged {staged_files} in pre-commit and through pushed-files.sh in pre-push, without glob\n' >&2
	exit 1
fi

# Negative wiring: job removed
wiring_tmp="$suite_root/lefthook-no-job.yml"
grep -v 'shellcheck:' "$repo_root/lefthook.yml" >"$wiring_tmp"
expect_failure check_lefthook_wiring "$wiring_tmp"

# Negative wiring: glob re-added
wiring_glob_tmp="$suite_root/lefthook-glob.yml"
awk '/bash scripts\/hooks\/pushed-files\.sh shellcheck/ { print "      glob: \"*.sh\"" } { print }' \
	"$repo_root/lefthook.yml" >"$wiring_glob_tmp"
expect_failure check_lefthook_wiring "$wiring_glob_tmp"

# Negative wiring: the pre-push job swapped to --staged
wiring_swap_tmp="$suite_root/lefthook-swap.yml"
sed 's/pushed-files.sh shellcheck/shellcheck.sh --staged {staged_files}/g' \
	"$repo_root/lefthook.yml" >"$wiring_swap_tmp"
expect_failure check_lefthook_wiring "$wiring_swap_tmp"

printf 'ShellCheck hook policy tests passed\n'
