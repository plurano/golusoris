#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root
suite_root="$(mktemp -d "${TMPDIR:-/tmp}/golusoris-reuse-policy.XXXXXX")"
readonly suite_root
trap 'rm -rf "$suite_root"' EXIT

# Hook variables and host config must not redirect the scratch repositories.
for git_var in "${!GIT_@}"; do unset "$git_var"; done
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1

expect_failure() {
	local expected="$1"
	shift
	local output
	if output="$("$@" 2>&1)"; then
		printf 'expected failure: %s\n' "$*" >&2
		exit 1
	fi
	if [[ "$output" != *"$expected"* ]]; then
		printf 'missing diagnostic %q in: %s\n' "$expected" "$output" >&2
		exit 1
	fi
}

fixture="$suite_root/fixture"
mkdir -p "$fixture/LICENSES"
: >"$fixture/REUSE.toml"

fake="$suite_root/docker"
cat >"$fake" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >"${FAKE_LOG:?}"
if [[ "${FAKE_FAIL:-false}" == true ]]; then
	printf 'synthetic REUSE failure\n' >&2
	exit 9
fi
while [[ $# -gt 0 && "$1" != --mount ]]; do shift; done
data="${2#type=bind,src=}"
data="${data%,dst=/data,readonly}"
if [[ "${CHECK_SOURCES:-false}" == true ]]; then
	printf '%s\n' "$data" >>"$FAKE_LOG.mount"
	[[ -L "$data/src/dangling" && -f "$data/src/covered file.txt" && -f "$data/LICENSES/MIT.txt" ]]
	for file in "$data"/src/*.txt; do
		if ! grep -Fq 'SPDX-License-''Identifier:' "$file"; then
			printf 'missing licence: %s\n' "${file##*/}" >&2
			exit 1
		fi
	done
fi
EOF
chmod +x "$fake"

fake_log="$suite_root/fake.log"
FAKE_LOG="$fake_log" DOCKER_BIN="$fake" \
	bash "$repo_root/scripts/ci/reuse-lint.sh" --root "$fixture"
for required in \
	"--mount type=bind,src=$fixture,dst=/data,readonly" \
	'--network none' \
	'--read-only' \
	'fsfe/reuse:6.2.0@sha256:85462a75c0f8efda09ddd190b92816b70e7662577c8427429e11e1b9f25a992e' \
	'lint'; do
	if ! grep -Fq -- "$required" "$fake_log"; then
		printf 'REUSE container contract lacks: %s\n' "$required" >&2
		exit 1
	fi
done

expect_failure 'synthetic REUSE failure' \
	env FAKE_LOG="$fake_log" FAKE_FAIL=true DOCKER_BIN="$fake" \
	bash "$repo_root/scripts/ci/reuse-lint.sh" --root "$fixture"

missing="$suite_root/missing"
mkdir -p "$missing"
expect_failure 'REUSE lint requires REUSE.toml and LICENSES/' \
	env FAKE_LOG="$fake_log" DOCKER_BIN="$fake" \
	bash "$repo_root/scripts/ci/reuse-lint.sh" --root "$missing"

export FAKE_LOG="$fake_log" DOCKER_BIN="$fake"
lint=(bash "$repo_root/scripts/ci/reuse-lint.sh" --root)

primary="$suite_root/primary"
linked="$suite_root/linked tree"
git init -q "$primary"
mkdir -p "$primary/LICENSES" "$primary/src"
: >"$primary/REUSE.toml"
: >"$primary/LICENSES/MIT.txt"
printf 'ignored.txt\n' >"$primary/.gitignore"
printf 'SPDX-License-%s: MIT\n' Identifier >"$primary/src/covered file.txt"
ln -s absent "$primary/src/dangling"
git -C "$primary" add .
git -C "$primary" -c user.name=policy -c user.email=policy@example.invalid commit -q -m fixture
git -C "$primary" worktree add -q --detach "$linked"

export CHECK_SOURCES=true
printf 'unlicensed\n' >"$linked/src/ignored.txt"
"${lint[@]}" "$linked"
if [[ -e "$(<"$fake_log.mount")" ]]; then
	printf 'REUSE staging directory survived lint\n' >&2
	exit 1
fi
unlicensed=$'new file\nwith newline.txt'
printf 'unlicensed\n' >"$linked/src/$unlicensed"
expect_failure "missing licence: $unlicensed" "${lint[@]}" "$linked"
git -C "$linked" add src
printf '*.txt\n' >>"$linked/.gitignore"
expect_failure "missing licence: $unlicensed" "${lint[@]}" "$linked"
rm "$linked/src/$unlicensed"
"${lint[@]}" "$linked"

# A conflicted file has several index entries; bsdtar refuses a hard-linked file named twice.
mkdir "$suite_root/bin"
cat >"$suite_root/bin/tar" <<'EOF'
#!/usr/bin/env bash
if [[ "$1" == -cf ]]; then
	last="${*: -1}"
	if [[ -n "$(tr '\0\n' '\n ' <"$last" | sort | uniq -d)" ]]; then exit 1; fi
fi
exec "$REAL_TAR" "$@"
EOF
chmod +x "$suite_root/bin/tar"
blob="$(git -C "$linked" rev-parse 'HEAD:src/covered file.txt')"
git -C "$linked" rm -q --cached 'src/covered file.txt'
printf '100644 %s %s\tsrc/covered file.txt\n' "$blob" 2 "$blob" 3 | git -C "$linked" update-index --index-info
REAL_TAR="$(command -v tar)" PATH="$suite_root/bin:$PATH" "${lint[@]}" "$linked"

printf '#!/usr/bin/env bash\nexit 1\n' >"$suite_root/bin/tar"
chmod +x "$suite_root/bin/tar"
PATH="$suite_root/bin:$PATH" expect_failure 'failed to copy' "${lint[@]}" "$linked"
rm "$suite_root/bin/tar"

cat >"$suite_root/bin/git" <<'EOF'
#!/usr/bin/env bash
if [[ "$3" == ls-files ]]; then
	printf 'REUSE.toml\0'
	exit 1
fi
exec "$REAL_GIT" "$@"
EOF
chmod +x "$suite_root/bin/git"
REAL_GIT="$(command -v git)" PATH="$suite_root/bin:$PATH" \
	expect_failure 'failed to list' "${lint[@]}" "$linked"
REAL_GIT=false PATH="$suite_root/bin:$PATH" \
	expect_failure 'failed to read the Git worktree' "${lint[@]}" "$linked"

# Keep the required metadata on disk while leaving the Git file list empty.
empty="$suite_root/empty tree"
git -C "$primary" worktree add -q --detach "$empty"
git -C "$empty" rm -rq --cached .
printf '/*\n!/golusoris-reuse.*\n' >"$primary/.git/info/exclude"
expect_failure 'no files to scan' "${lint[@]}" "$empty"
TMPDIR="$empty" expect_failure 'no files to scan' "${lint[@]}" "$empty"

# A checkout with its own .git folder is mounted as it is: a runner's container engine may not see TMPDIR.
"${lint[@]}" "$primary"
grep -Fq -- "--mount type=bind,src=$primary,dst=/data,readonly" "$fake_log"

if [[ "$(wc -l <"$fake_log.mount")" -ne 6 ]]; then
	printf 'expected one container call per scan and none on setup errors\n' >&2
	exit 1
fi

printf 'REUSE immutable-image and failure policy tests passed\n'
