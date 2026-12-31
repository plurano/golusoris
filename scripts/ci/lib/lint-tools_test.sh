#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
readonly repo_root

# shellcheck source=scripts/ci/lib/policy-test.sh
. "$repo_root/scripts/ci/lib/policy-test.sh"
# shellcheck source=scripts/ci/lib/lint-tools.sh
. "$repo_root/scripts/ci/lib/lint-tools.sh"
policy_suite_init "golusoris-lint-tools"

fail() {
	printf '%s\n' "$1" >&2
	exit 1
}

# A conditional call must propagate failures even when Bash ignores errexit.
expect_status() {
	local want="$1" status=0
	shift
	"$@" || status=$?
	((status == want)) || fail "$* returned $status, want $want"
}

write_tool() {
	cat >"$1" <<EOF
#!/bin/sh
printf '%s' '$2'
exit $3
EOF
	chmod +x "$1"
}

# A fresh shell keeps the assertion's || out of the strict caller.
strict_require() {
	"$BASH" -euo pipefail -s -- "$repo_root" "$1" <<'EOF'
. "$1/scripts/ci/lib/lint-tools.sh"
require_actionlint "$2"
EOF
}

# Runs append_source_files on the given paths with a limit of two and prints what it kept.
collect() {
	local -a files=()
	printf '%s\n' "$@" >"$suite_root/listing"
	append_source_files Sample "$tree" 2 <"$suite_root/listing" || return
	printf '%s\n' ${files[@]+"${files[@]}"}
}

tree="$suite_root/tree"
mkdir -p "$tree/sub" "$tree/vendor" "$tree/third_party" "$tree/.config/hiss/testdata"
touch "$tree/a.c" "$tree/b.c" "$tree/c.c" "$tree/vendor/v.c" "$tree/third_party/t.c" "$tree/.config/hiss/testdata/f.c"
ln -s a.c "$tree/link.c"
ln -s missing.c "$tree/dangling.c"

# Fixtures cannot inherit the caller's repository or Git configuration.
for git_var in "${!GIT_@}"; do unset "$git_var"; done
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1

export ACTIONLINT_BIN="$suite_root/actionlint" SHELLCHECK_BIN="$suite_root/shellcheck"
ACTIONLINT_VERSION=v1.2.3
SHELLCHECK_VERSION=4.5.6
write_tool "$ACTIONLINT_BIN" "$ACTIONLINT_VERSION" 0
write_tool "$SHELLCHECK_BIN" "version: $SHELLCHECK_VERSION" 0
[[ "$(PATH="$suite_root" locate_tool "$SHELLCHECK_BIN" actionlint)" == "$SHELLCHECK_BIN" ]] ||
	fail 'locate_tool ignored the override'
[[ "$(PATH="$suite_root" locate_tool '' actionlint)" == "$ACTIONLINT_BIN" ]] ||
	fail 'locate_tool missed the PATH match'
PATH="$suite_root" locate_tool '' missing >"$suite_root/absent"
[[ ! -s "$suite_root/absent" ]] || fail 'locate_tool printed an absent tool'

expect_failure_matching 'executable is unavailable' check_actionlint "$suite_root/missing"
expect_failure_matching 'executable is unavailable' check_shellcheck "$suite_root/missing"
write_tool "$suite_root/wrong" 'v0.0.0' 0
expect_failure_matching 'actionlint version is v0.0.0' check_actionlint "$suite_root/wrong"
write_tool "$suite_root/wrong" 'version: 0.0.0' 0
expect_failure_matching 'ShellCheck version is 0.0.0' check_shellcheck "$suite_root/wrong"

mkdir -p "$tree/.github" "$tree/tools"
config="$tree/.github/actionlint.yaml"
pins="$tree/tools/tool-versions.env"
touch "$config"
printf 'ACTIONLINT_VERSION=%s\nSHELLCHECK_VERSION=%s\n' "$ACTIONLINT_VERSION" "$SHELLCHECK_VERSION" >"$pins"
# Stop Git discovery even when TMPDIR is inside another checkout.
printf 'gitdir: missing\n' >"$suite_root/.git"
expect_failure require_actionlint "$tree"
git -C "$tree" init -q --template= -b main
mv "$config" "$config.saved"
expect_failure_matching 'missing actionlint configuration' require_actionlint "$tree"
mv "$config.saved" "$config"
mv "$pins" "$pins.saved"
expect_failure_matching "$pins" require_actionlint "$tree"
printf 'ACTIONLINT_VERSION=%s\nsh -c "exit 7"\nSHELLCHECK_VERSION=%s\n' \
	"$ACTIONLINT_VERSION" "$SHELLCHECK_VERSION" >"$pins"
expect_status 7 strict_require "$tree"
expect_status 7 require_actionlint "$tree"
mv "$pins.saved" "$pins"
SHELLCHECK_BIN="$suite_root/wrong" expect_failure_matching 'ShellCheck version is 0.0.0' require_actionlint "$tree"

write_tool "$ACTIONLINT_BIN" "$ACTIONLINT_VERSION" 3
expect_status 3 check_actionlint "$ACTIONLINT_BIN"
expect_status 3 require_actionlint "$tree"
expect_status 3 strict_require "$tree"
write_tool "$ACTIONLINT_BIN" '' 5
expect_status 5 check_actionlint "$ACTIONLINT_BIN"
expect_status 5 require_actionlint "$tree"
expect_status 5 strict_require "$tree"
write_tool "$ACTIONLINT_BIN" "$ACTIONLINT_VERSION" 0
write_tool "$SHELLCHECK_BIN" "version: $SHELLCHECK_VERSION" 4
expect_status 4 check_shellcheck "$SHELLCHECK_BIN"
expect_status 4 require_actionlint "$tree"
expect_status 4 strict_require "$tree"
write_tool "$SHELLCHECK_BIN" "version: $SHELLCHECK_VERSION" 0

actionlint_bin='' shellcheck_bin=''
ACTIONLINT_VERSION=stale SHELLCHECK_VERSION=stale
require_actionlint "$tree"
[[ "$actionlint_bin" == "$ACTIONLINT_BIN" ]] || fail 'require_actionlint lost actionlint_bin'
[[ "$shellcheck_bin" == "$SHELLCHECK_BIN" ]] || fail 'require_actionlint lost shellcheck_bin'

[[ "$(resolve_root "$tree")" == "$tree" ]] || fail 'resolve_root ignored its default'
[[ "$(resolve_root "$tree" --root "$tree/sub")" == "$tree/sub" ]] || fail 'resolve_root ignored --root'
expect_failure resolve_root "$tree" --root "$tree/missing"
for arguments in '--root' '--root a b' '--other a' 'a'; do
	status=0
	# shellcheck disable=SC2086 # Each word is one argument of the bad command line.
	message="$(resolve_root "$tree" $arguments 2>&1 >"$suite_root/stdout")" || status=$?
	((status == 2)) || fail "resolve_root returned $status for: $arguments"
	[[ ! -s "$suite_root/stdout" ]] || fail "resolve_root wrote to stdout for: $arguments"
	[[ "$message" == 'usage: lint-tools_test.sh [--root PATH]' ]] || fail "wrong usage text: $message"
done

[[ "$(collect a.c b.c)" == $'a.c\nb.c' ]] || fail 'append_source_files dropped a file at the limit'
[[ "$(collect a.c '' gone.c vendor/v.c third_party/t.c .config/hiss/testdata/f.c)" == a.c ]] ||
	fail 'append_source_files kept a path outside the scan'
expect_failure_matching 'Sample file bound exceeded: 3 > 2' collect a.c b.c c.c
expect_failure_matching 'Sample refuses symlink input: link.c' collect a.c link.c
expect_failure_matching 'Sample refuses symlink input: dangling.c' collect a.c dangling.c

expected="run --rm --security-opt no-new-privileges -u $(id -u):$(id -g)"
expected+=' --tmpfs /tmp:rw,noexec,nosuid,size=8m --network none image lint'
[[ "$(run_unprivileged_container echo 8m --network none image lint)" == "$expected" ]] ||
	fail 'run_unprivileged_container changed its arguments'
expect_failure run_unprivileged_container false 8m image

printf 'lint-tools library tests passed\n'
