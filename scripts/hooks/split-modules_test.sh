#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root
# shellcheck source=scripts/ci/lib/policy-test.sh
. "$repo_root/scripts/ci/lib/policy-test.sh"
policy_suite_init golusoris-split-modules-hook

# Fixtures cannot inherit hook repository variables, user Git configuration or a module proxy.
for git_var in "${!GIT_@}"; do unset "$git_var"; done
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GOPROXY=off GOFLAGS=

readonly planted_fix='func Box(v interface{}) []interface{} { return []interface{}{v} }'
readonly stale_sum='example.com/stale v1.0.0 h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA='

commit_all() {
	git -C "$1" add -A
	git -C "$1" -c user.name=fixture -c user.email=fixture@example.invalid commit -q -m "$2"
}

write_module() {
	local dir="$1" path="$2" name="$3"
	mkdir -p "$dir"
	printf 'module %s\n\ngo 1.26\n' "$path" >"$dir/go.mod"
	printf '// Package %s is a fixture module.\npackage %s\n\n// One returns one.\nfunc One() int { return 1 }\n' "$name" "$name" >"$dir/$name.go"
}

# write_fixture builds a repository whose origin/main is its first commit.
write_fixture() {
	local root="$1"
	mkdir -p "$root/scripts/hooks" "$root/scripts/ci"
	cp "$repo_root/scripts/hooks/split-modules.sh" "$repo_root/scripts/hooks/lib.sh" "$root/scripts/hooks/"
	cp "$repo_root/scripts/ci/go-modules.sh" "$repo_root/scripts/ci/ci_scope.py" "$repo_root/scripts/ci/gomod.py" "$root/scripts/ci/"
	write_module "$root" example.com/fixture fixture
	write_module "$root/core" example.com/fixture/core core
	write_module "$root/split/a" example.com/fixture/split/a a
	write_module "$root/split/b" example.com/fixture/split/b b
	git -C "$root" init -q -b main
	commit_all "$root" base
	git -C "$root" update-ref refs/remotes/origin/main HEAD
}

# run_hook runs the fixture's copy of the hook from its root, as lefthook runs it from the checkout root.
run_hook() {
	(cd "$1" && bash scripts/hooks/split-modules.sh)
}

clean_change_passes() {
	local root="$suite_root/clean" output
	write_fixture "$root"
	printf '\n// Two returns two.\nfunc Two() int { return 2 }\n' >>"$root/split/a/a.go"
	commit_all "$root" clean
	output="$(run_hook "$root" 2>&1)"
	[[ "$output" == *'split modules changed since'* ]]
}

planted_fix_fails() {
	local root="$suite_root/fix"
	write_fixture "$root"
	printf '\n// Box wraps v.\n%s\n' "$planted_fix" >>"$root/split/a/a.go"
	commit_all "$root" planted-fix
	expect_failure_matching 'split go fix check failed' run_hook "$root"
	[[ "$policy_failure_output" == *'split/a/a.go'* ]]
}

planted_tidy_fails() {
	local root="$suite_root/tidy"
	write_fixture "$root"
	printf '%s\n' "$stale_sum" >"$root/split/a/go.sum"
	commit_all "$root" planted-tidy
	expect_failure_matching 'split go mod tidy check failed' run_hook "$root"
}

unchanged_module_is_out_of_scope() {
	local root="$suite_root/scope"
	write_fixture "$root"
	printf '\n// Box wraps v.\n%s\n' "$planted_fix" >>"$root/split/b/b.go"
	commit_all "$root" planted-before-base
	git -C "$root" update-ref refs/remotes/origin/main HEAD
	printf '\n// Two returns two.\nfunc Two() int { return 2 }\n' >>"$root/split/a/a.go"
	commit_all "$root" clean
	run_hook "$root" >/dev/null 2>&1
}

missing_base_skips() {
	local root="$suite_root/nobase" output
	write_fixture "$root"
	printf '\n// Box wraps v.\n%s\n' "$planted_fix" >>"$root/split/a/a.go"
	commit_all "$root" planted-fix
	git -C "$root" update-ref -d refs/remotes/origin/main
	output="$(run_hook "$root" 2>&1)"
	[[ "$output" == *'skip: no merge base with origin/main'* ]]
}

# cgo_ready is true when go would run cgo here, so a missing header reaches the C compiler.
cgo_ready() {
	[[ "$(go env CGO_ENABLED)" == 1 ]] && command -v "$(go env CC)" >/dev/null 2>&1
}

# missing_cgo_library_is_named plants a cgo include of an absent header and expects the library hint, not the go fix advice.
missing_cgo_library_is_named() {
	local root="$suite_root/cgo"
	if ! cgo_ready; then
		printf 'split-modules hook: missing-library case skipped: cgo or its C compiler is unavailable\n'
		cases_skipped=1
		return 0
	fi
	write_fixture "$root"
	printf '//go:build cgo\n\npackage a\n\n// #include <golusoris_missing_header.h>\nimport "C"\n' >"$root/split/a/c.go"
	commit_all "$root" planted-cgo
	expect_failure_matching 'could not compile a cgo package' run_hook "$root"
}

cases_skipped=0
clean_change_passes
planted_fix_fails
planted_tidy_fails
unchanged_module_is_out_of_scope
missing_base_skips
missing_cgo_library_is_named
printf 'split-modules hook: %d cases passed, %d skipped\n' "$((6 - cases_skipped))" "$cases_skipped"
