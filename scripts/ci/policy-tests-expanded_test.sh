#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

# Runs policy-tests-expanded.sh on a small repository whose one policy test
# reads its workflow line by line and allows a single `id-token: write`.
set -euo pipefail

# A git hook exports GIT_DIR; inherited, it points the fixture at the real repository.
names="$(git rev-parse --local-env-vars)"
# shellcheck disable=SC2086 # One variable name per line.
unset $names

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/ci/lib/policy-test.sh
. "$script_dir/lib/policy-test.sh"
fixture="$(mktemp -d)"
outside="$(mktemp -d)"
trap 'rm -rf "$fixture" "$outside"' EXIT
workflow="$fixture/.github/workflows/a.yml"
mkdir -p "$fixture/.github/workflows"
git -C "$fixture" init -q
# shellcheck disable=SC2016 # Make expands these, not this shell.
printf 'ci-policy-test:\n\t@echo "policy ran, expanded=$(WORKFLOWS_EXPANDED)"\n\t@test "$$(grep -c "id-token: write" .github/workflows/a.yml)" = 1\n' >"$fixture/Makefile"

# expect STATUS TEXT NAME: run on the workflow given on stdin and compare.
expect() {
	local want="$1" text="$2" name="$3" output status=0
	cat >"$workflow"
	cp "$workflow" "$fixture/before"
	output="$(bash "$script_dir/policy-tests-expanded.sh" "$fixture" 2>&1)" || status=$?
	if ! cmp -s "$workflow" "$fixture/before"; then
		printf 'policy-tests-expanded %s: changed the repository it was given\n' "$name" >&2
		exit 1
	fi
	if [[ "$((status != 0))" -ne "$want" ]] || ! grep -Fq "$text" <<<"$output"; then
		printf 'policy-tests-expanded %s: exit %s, want %s with "%s":\n%s\n' "$name" "$status" "$want" "$text" "$output" >&2
		exit 1
	fi
}

expect 0 'policy ran, expanded=1' 'harmless alias' <<'YAML'
a:
  id-token: write
  contents: &level read
b:
  contents: *level
YAML

planted='a:
  id-token: write
  contents: &level write
b:
  id-token: *level'
# The second permission stands behind an alias: the raw text hides it.
printf '%s\n' "$planted" >"$workflow"
if ! make -s -C "$fixture" ci-policy-test >/dev/null; then
	printf 'the raw reader must miss the aliased permission, or this test proves nothing\n' >&2
	exit 1
fi
expect 1 'policy ran, expanded=1' 'permission behind an alias' <<<"$planted"
expect 1 'has no earlier value anchor' 'unknown alias' <<<$'a: *missing'
expect 0 'nothing to run again' 'no alias' <<<$'a:\n  id-token: write\n  id-token: write'

# A caller that exports GIT_DIR, as git hooks do, keeps its index.
printf 'a: &level read\nb:\n  id-token: write\n  contents: *level\n' >"$workflow"
git -C "$fixture" add .github Makefile
before="$(git -C "$fixture" write-tree)"
GIT_DIR="$fixture/.git" expect_success bash "$script_dir/policy-tests-expanded.sh" "$fixture"
if [[ "$(git -C "$fixture" write-tree)" != "$before" ]]; then
	printf 'policy-tests-expanded: changed the index of the repository it was given\n' >&2
	exit 1
fi

# A tracked file deleted without staging does not stop the run.
printf 'gone\n' >"$fixture/gone"
git -C "$fixture" add gone
rm "$fixture/gone"
expect_success bash "$script_dir/policy-tests-expanded.sh" "$fixture"

# A workflow that links to a file outside the repository: expect writes and
# compares through the link, so it reports a target that the run rewrote.
rm "$workflow"
ln -s "$outside/linked.yml" "$workflow"
expect 0 'policy ran, expanded=1' 'link to a file outside the repository' <<'YAML'
a: &level read
b:
  id-token: write
  contents: *level
YAML
if [[ ! -L "$workflow" ]]; then
	printf 'policy-tests-expanded: replaced a linked workflow in the repository it was given\n' >&2
	exit 1
fi

# A linked folder is refused, and the files behind it keep their content.
printf 'a: &level read\nb: *level\n' >"$outside/a.yml"
cp "$outside/a.yml" "$fixture/before"
rm -r "$fixture/.github"
for folder in .github .github/workflows; do
	mkdir -p "$fixture/$(dirname "$folder")" "$outside/workflows"
	cp "$outside/a.yml" "$outside/workflows/a.yml"
	target="$outside"
	[[ "$folder" == .github ]] || target="$outside/workflows"
	ln -s "$target" "$fixture/$folder"
	status=0
	output="$(bash "$script_dir/policy-tests-expanded.sh" "$fixture" 2>&1)" || status=$?
	if [[ "$status" -ne 1 || "$output" != "policy-tests-expanded: $folder is a link; a real folder is needed" ]]; then
		printf 'policy-tests-expanded link at %s: exit %s: %s\n' "$folder" "$status" "$output" >&2
		exit 1
	fi
	if ! cmp -s "$outside/workflows/a.yml" "$fixture/before"; then
		printf 'policy-tests-expanded: changed a file behind the link %s\n' "$folder" >&2
		exit 1
	fi
	rm "$fixture/$folder"
done
