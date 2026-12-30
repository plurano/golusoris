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

[[ "$(resolve_root "$tree")" == "$tree" ]] || fail 'resolve_root ignored its default'
[[ "$(resolve_root "$tree" --root "$tree/sub")" == "$tree/sub" ]] || fail 'resolve_root ignored --root'
expect_failure resolve_root "$tree" --root "$tree/missing"
for arguments in '--root' '--root a b' '--other a' 'a'; do
	status=0
	# shellcheck disable=SC2086 # Each word is one argument of the bad command line.
	message="$(resolve_root "$tree" $arguments 2>&1)" || status=$?
	((status == 2)) || fail "resolve_root returned $status for: $arguments"
	[[ "$message" == 'usage: lint-tools_test.sh [--root PATH]' ]] || fail "wrong usage text: $message"
done

[[ "$(collect a.c b.c)" == $'a.c\nb.c' ]] || fail 'append_source_files dropped a file at the limit'
[[ "$(collect a.c '' gone.c vendor/v.c third_party/t.c .config/hiss/testdata/f.c)" == a.c ]] ||
	fail 'append_source_files kept a path outside the scan'
expect_failure_matching 'Sample file bound exceeded: 3 > 2' collect a.c b.c c.c
expect_failure_matching 'Sample refuses symlink input: link.c' collect a.c link.c

expected="run --rm --security-opt no-new-privileges -u $(id -u):$(id -g)"
expected+=' --tmpfs /tmp:rw,noexec,nosuid,size=8m --network none image lint'
[[ "$(run_unprivileged_container echo 8m --network none image lint)" == "$expected" ]] ||
	fail 'run_unprivileged_container changed its arguments'
expect_failure run_unprivileged_container false 8m image

printf 'lint-tools library tests passed\n'
