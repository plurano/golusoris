#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root
tmp_root="$(cd -- "${TMPDIR:-/tmp}" && pwd)"
suite_root="$(mktemp -d "$tmp_root/golusoris-reuse-policy.XXXXXX")"
readonly suite_root
trap 'rm -rf "$suite_root"' EXIT

# Hook variables and host config must not redirect the scratch repositories.
for git_var in "${!GIT_@}"; do unset "$git_var"; done
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1

# Require an exit code and a message from a command. With code 3, no container may have been started.
expect_failure() {
	local code="$1" expected="$2" output status=0
	shift 2
	: >"$fake_log"
	output="$("$@" 2>&1)" || status=$?
	if [[ "$status" -ne "$code" ]]; then
		printf 'expected exit %s for %s, got %s: %s\n' "$code" "$expected" "$status" "$output" >&2
		exit 1
	fi
	if [[ "$code" == 3 && -s "$fake_log" ]]; then
		printf 'container called on setup error: %s\n' "$expected" >&2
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
printf '%s\n' "$@" >"${FAKE_LOG:?}"
printf 'call\n' >>"$FAKE_LOG.calls"
if [[ "${FAKE_FAIL:-false}" == true ]]; then
	printf 'synthetic REUSE failure\n' >&2
	exit 9
fi
data="$(python3 - "$@" <<'PY'
import csv
import io
import os
import sys
from itertools import zip_longest

args = sys.argv[1:]
mount = args[args.index("--mount") + 1]
fields = next(csv.reader([mount], strict=True))
if (len(fields) != 4 or fields[0] != "type=bind" or not fields[1].startswith("src=")
	or fields[2:] != ["dst=/data", "readonly"]):
	raise SystemExit(f"invalid mount fields: {fields!r}")
# Round-trip to catch bare quotes accepted by Python and unnecessary quoting of plain paths.
encoded = io.StringIO()
csv.writer(encoded, lineterminator="").writerow(fields)
if encoded.getvalue() != mount:
	raise SystemExit(f"incorrect mount quoting: {mount}")
expected = [
	"run", "--rm", "--security-opt", "no-new-privileges", "-u", f"{os.geteuid()}:{os.getegid()}",
	"--tmpfs", "/tmp:rw,noexec,nosuid,size=32m",
	"--network", "none", "--read-only", "--cap-drop", "ALL", "--mount", encoded.getvalue(),
	"-w", "/data",
	"fsfe/reuse:6.2.0@sha256:85462a75c0f8efda09ddd190b92816b70e7662577c8427429e11e1b9f25a992e",
	"lint",
]
for index, (want, got) in enumerate(zip_longest(expected, args)):
	if want != got:
		raise SystemExit(f"REUSE argument {index}: expected {want!r}, got {got!r}")
print(fields[1][4:])
PY
)"
if [[ "$data" != /* || ! -d "$data" ]]; then
	printf 'expected absolute, existing mount source: %s\n' "$data" >&2
	exit 1
fi
if [[ -n "${STAGE_PARENT:-}" ]]; then
	expected=("$STAGE_PARENT"/golusoris-reuse.*/data)
	[[ ${#expected[@]} -eq 1 && "$data" == "${expected[0]}" ]] || {
		printf 'wrong staging source under %s: %s\n' "$STAGE_PARENT" "$data" >&2
		exit 1
	}
fi
printf '%s\n' "$data" >"$FAKE_LOG.mount"
if [[ "${CHECK_SOURCES:-false}" == true ]]; then
	# Bash 3.2 ignores set -e for a failed [[ ... ]] test.
	if [[ ! -L "$data/src/dangling" || ! -f "$data/src/covered file.txt" || ! -f "$data/LICENSES/MIT.txt" ]]; then
		printf 'missing staged source\n' >&2
		exit 1
	fi
	if [[ -e "$data/nested" || -e "$data/submodule" ]]; then
		printf 'skipped directory reached the staged copy\n' >&2
		exit 1
	fi
	if [[ -n "${SWAP_PATH:-}" && ( ! -d "$data/swap" || -e "$data/swap/ignored.txt" ) ]]; then
		printf 'expected staged directory without swap/ignored.txt\n' >&2
		exit 1
	fi
	if [[ "${EXPECT_REPLACED:-false}" == true && ( ! -f "$data/now-folder/child" || ! -L "$data/now-link" ) ]]; then
		printf 'expected staged now-folder/child and symlink now-link\n' >&2
		exit 1
	fi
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
export FAKE_LOG="$fake_log" DOCKER_BIN="$fake"
lint=(bash "$repo_root/scripts/ci/reuse-lint.sh" --root)

# Lint a folder outside Git and require that this folder itself is mounted.
check_direct() {
	: >"$fake_log.mount"
	"${lint[@]}" "$1"
	if [[ "$(<"$fake_log.mount")" != "$1" ]]; then
		printf 'expected direct mount of %s, got %s\n' "$1" "$(<"$fake_log.mount")" >&2
		exit 1
	fi
}

check_direct "$fixture"

FAKE_FAIL=true expect_failure 9 'synthetic REUSE failure' "${lint[@]}" "$fixture"
expect_failure 2 'usage:' "${lint[@]}"
expect_failure 2 'usage:' "${lint[@]}" ''
expect_failure 2 'usage:' "${lint[@]}" "$fixture" extra
expect_failure 2 'usage:' bash "$repo_root/scripts/ci/reuse-lint.sh" --unknown
expect_failure 3 'nonexistent' "${lint[@]}" "$suite_root/nonexistent"
DOCKER_BIN="$suite_root/no-docker" expect_failure 3 'Docker is required' "${lint[@]}" "$fixture"
DOCKER_BIN="$suite_root" expect_failure 3 'Docker is required' "${lint[@]}" "$fixture"
DOCKER_BIN="$fixture/REUSE.toml" expect_failure 3 'Docker is required' "${lint[@]}" "$fixture"

scratch="$suite_root/scratch"
mkdir -p "$scratch/scripts/ci/lib" "$scratch/tools"
cp "$repo_root/scripts/ci/reuse-lint.sh" "$scratch/scripts/ci/"
expect_failure 3 "REUSE lint cannot load $scratch/scripts/ci/lib/lint-tools.sh" bash "$scratch/scripts/ci/reuse-lint.sh" --root "$fixture"
printf 'return 0\n' >"$scratch/scripts/ci/lib/lint-tools.sh"
expect_failure 3 "REUSE lint cannot load $scratch/scripts/ci/lib/lint-tools.sh" bash "$scratch/scripts/ci/reuse-lint.sh" --root "$fixture"
cp "$repo_root/scripts/ci/lib/lint-tools.sh" "$scratch/scripts/ci/lib/"
expect_failure 3 "REUSE lint cannot load $scratch/tools/tool-versions.env" bash "$scratch/scripts/ci/reuse-lint.sh" --root "$fixture"
cp "$repo_root/tools/tool-versions.env" "$scratch/tools/"
for sourced in scripts/ci/lib/lint-tools.sh tools/tool-versions.env; do
	# Each fault ends a shell with another code; exit 0 would pass as a clean lint.
	for fault in 'if' 'false' 'exit' 'exit 0' 'exit 7' 'return 7' ": \"\$REUSE_POLICY_UNSET\""; do
		printf '%s\n' "$fault" | cat "$repo_root/$sourced" - >"$scratch/$sourced"
		expect_failure 3 "REUSE lint cannot load $scratch/$sourced" bash "$scratch/scripts/ci/reuse-lint.sh" --root "$fixture"
		# The first fault must count, not only the status of the last command.
		printf '%s\n' "$fault" | cat - "$repo_root/$sourced" >"$scratch/$sourced"
		expect_failure 3 "REUSE lint cannot load $scratch/$sourced" bash "$scratch/scripts/ci/reuse-lint.sh" --root "$fixture"
	done
	cp "$repo_root/$sourced" "$scratch/$sourced"
	chmod 000 "$scratch/$sourced"
	if [[ -r "$scratch/$sourced" ]]; then
		printf 'skipped unreadable %s: this user reads every file\n' "$sourced"
	else
		expect_failure 3 "REUSE lint cannot load $scratch/$sourced" bash "$scratch/scripts/ci/reuse-lint.sh" --root "$fixture"
	fi
	chmod 644 "$scratch/$sourced"
	# The writer sends the intact file, so a script that reads the pipe would go on to the container call.
	rm "$scratch/$sourced"
	mkfifo "$scratch/$sourced"
	cat "$repo_root/$sourced" >"$scratch/$sourced" &
	writer=$!
	expect_failure 3 "REUSE lint cannot load $scratch/$sourced" bash "$scratch/scripts/ci/reuse-lint.sh" --root "$fixture"
	kill "$writer"
	if wait "$writer"; then
		printf 'named pipe %s was read\n' "$sourced" >&2
		exit 1
	fi
	rm "$scratch/$sourced"
	cp "$repo_root/$sourced" "$scratch/$sourced"
done
for pin in REUSE_VERSION REUSE_IMAGE_DIGEST; do
	printf 'REUSE_VERSION=test\nREUSE_IMAGE_DIGEST=test\n%s=\n' "$pin" >"$scratch/tools/tool-versions.env"
	expect_failure 3 'image version and digest' bash "$scratch/scripts/ci/reuse-lint.sh" --root "$fixture"
done

missing="$suite_root/missing"
mkdir -p "$missing/LICENSES"
expect_failure 3 'REUSE lint requires REUSE.toml and LICENSES/' "${lint[@]}" "$missing"
rmdir "$missing/LICENSES"
: >"$missing/REUSE.toml"
expect_failure 3 'REUSE lint requires REUSE.toml and LICENSES/' "${lint[@]}" "$missing"

special=('comma,path' 'quote"path' 'both,"path' 'trailing space ')
for name in "${special[@]}"; do
	root="$suite_root/$name"
	git init -q "$root"
	mkdir -p "$root/LICENSES"
	: >"$root/REUSE.toml"
	check_direct "$root"
done
for name in $'trailing\n' $'carriage\rreturn'; do
	root="$suite_root/$name"
	mkdir -p "$root/LICENSES"
	: >"$root/REUSE.toml"
	expect_failure 3 'line break' "${lint[@]}" "$root"
done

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

cp "$repo_root/tools/tool-versions.env" "$scratch/tools/"
cat >>"$scratch/tools/tool-versions.env" <<'EOF'
# Fail one list write before later successful writes can mask its status.
printf() {
	if [[ "${2:-}" == REUSE.toml ]]; then return 7; fi
	builtin printf "$@"
}
EOF
expect_failure 3 'failed to list' bash "$scratch/scripts/ci/reuse-lint.sh" --root "$linked"
bad_root="$suite_root/"$'bad\nroot'
mv "$scratch" "$bad_root"
expect_failure 3 'line break' bash "$bad_root/scripts/ci/reuse-lint.sh" --root "$fixture"

export CHECK_SOURCES=true
printf 'unlicensed\n' >"$linked/src/ignored.txt"
"${lint[@]}" "$linked"
if [[ -e "$(<"$fake_log.mount")" ]]; then
	printf 'REUSE staging directory survived lint\n' >&2
	exit 1
fi
unlicensed=$'new file\nwith newline.txt'
printf 'unlicensed\n' >"$linked/src/$unlicensed"
expect_failure 1 "missing licence: $unlicensed" "${lint[@]}" "$linked"
git -C "$linked" add src
printf '*.txt\n' >>"$linked/.gitignore"
expect_failure 1 "missing licence: $unlicensed" "${lint[@]}" "$linked"
rm "$linked/src/$unlicensed"
"${lint[@]}" "$linked"

# Lint the linked worktree with the given TMPDIR and require that the staging folder is gone afterwards.
check_stage() {
	local parent="$1" temp="$2" data
	STAGE_PARENT="$parent" TMPDIR="$temp" "${lint[@]}" "$linked"
	data="$(<"$fake_log.mount")"
	if [[ -e "${data%/data}" ]]; then
		printf 'staging folder survived lint: %s\n' "${data%/data}" >&2
		exit 1
	fi
}
mkdir "$suite_root/relative" "$suite_root/-"
(
	cd "$suite_root"
	check_stage "$suite_root/relative" relative
	check_stage "$suite_root/-" -
)
for name in "${special[@]}"; do
	check_stage "$suite_root/$name" "$suite_root/$name"
done
TMPDIR="$suite_root/"$'trailing\n' expect_failure 3 'line break' "${lint[@]}" "$linked"
TMPDIR="$suite_root/nonexistent" expect_failure 3 'nonexistent' "${lint[@]}" "$linked"

mkdir "$suite_root/bin"
for tool in dirname mktemp mkdir; do
	printf '#!/usr/bin/env bash\necho "failed %s" >&2\nexit 7\n' "$tool" >"$suite_root/bin/$tool"
	chmod +x "$suite_root/bin/$tool"
	PATH="$suite_root/bin:$PATH" expect_failure 3 "failed $tool" "${lint[@]}" "$linked"
	rm "$suite_root/bin/$tool"
done
cat >"$suite_root/bin/id" <<'EOF'
#!/usr/bin/env bash
if [[ "$1" == "$FAIL_ID" ]]; then
	printf 'failed id %s\n' "$1" >&2
	exit 7
fi
printf '1000\n'
EOF
chmod +x "$suite_root/bin/id"
for flag in -u -g; do
	FAIL_ID="$flag" PATH="$suite_root/bin:$PATH" expect_failure 3 "failed id $flag" "${lint[@]}" "$linked"
done
rm "$suite_root/bin/id"

# A conflicted file has several index entries; bsdtar refuses a hard-linked file named twice.
cat >"$suite_root/bin/tar" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
if [[ "$1" == -cf ]]; then
	last="${*: -1}"
	duplicates="$(tr '\0\n' '\n ' <"$last" | sort | uniq -d)"
	if [[ -n "$duplicates" ]]; then exit 1; fi
	# A listed file can become a directory before tar reads it.
	rm "$SWAP_PATH"
	mkdir "$SWAP_PATH"
	: >"$SWAP_PATH/ignored.txt"
fi
exec "$REAL_TAR" "$@"
EOF
chmod +x "$suite_root/bin/tar"
blob="$(git -C "$linked" rev-parse 'HEAD:src/covered file.txt')"
git -C "$linked" rm -q --cached 'src/covered file.txt'
printf '100644 %s %s\tsrc/covered file.txt\n' "$blob" 2 "$blob" 3 | git -C "$linked" update-index --index-info
: >"$linked/swap"
SWAP_PATH="$linked/swap" REAL_TAR="$(command -v tar)" PATH="$suite_root/bin:$PATH" "${lint[@]}" "$linked"

printf '#!/usr/bin/env bash\nexit 1\n' >"$suite_root/bin/tar"
chmod +x "$suite_root/bin/tar"
PATH="$suite_root/bin:$PATH" expect_failure 3 'failed to copy' "${lint[@]}" "$linked"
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
	expect_failure 3 'failed to list' "${lint[@]}" "$linked"
REAL_GIT=false PATH="$suite_root/bin:$PATH" \
	expect_failure 3 'failed to read the Git worktree' "${lint[@]}" "$linked"

# Only entries that are directories should warn, even with a deleted file and an in-tree stage.
git init -q "$linked/nested"
: >"$linked/nested/child"
head="$(git -C "$linked" rev-parse HEAD)"
git -C "$linked" update-index --add --cacheinfo "160000,$head,submodule"
mkdir "$linked/submodule"
: >"$linked/submodule/child"
# Two tracked paths change their kind: a file becomes a folder, and a folder becomes a symlink out of the worktree.
git -C "$linked" update-index --add --cacheinfo "100644,$blob,now-folder" --cacheinfo "100644,$blob,now-link/old/file"
# Read as a pattern, the name [0]dir also matches the submodule entry 0dir, which sorts first.
git -C "$linked" update-index --add --cacheinfo "160000,$head,0dir" --cacheinfo "100644,$blob,[0]dir"
mkdir -p "$linked/now-folder" "$linked/[0]dir" "$suite_root/outside/old"
: >"$linked/now-folder/child"
: >"$suite_root/outside/old/file"
ln -s "$suite_root/outside" "$linked/now-link"
EXPECT_REPLACED=true TMPDIR="$linked" "${lint[@]}" "$linked" 2>"$suite_root/skips" || {
	cat "$suite_root/skips" >&2
	exit 1
}
sort "$suite_root/skips" >"$suite_root/sorted"
diff -u - "$suite_root/sorted" <<'EOF'
REUSE lint found a directory in place of a tracked file: \[0\]dir
REUSE lint found a directory in place of a tracked file: now-folder
REUSE lint skipped directory: nested
REUSE lint skipped directory: submodule
EOF
cat >"$suite_root/bin/git" <<'EOF'
#!/usr/bin/env bash
if [[ " $* " == *' --stage '* ]]; then exit 1; fi
exec "$REAL_GIT" "$@"
EOF
REAL_GIT="$(command -v git)" PATH="$suite_root/bin:$PATH" \
	expect_failure 3 'failed to list' "${lint[@]}" "$linked"
rm "$suite_root/bin/git"
rm "$linked/src/dangling"
expect_failure 1 'missing staged source' "${lint[@]}" "$linked"

# Keep the required metadata on disk while leaving the Git file list empty.
empty="$suite_root/empty tree"
git -C "$primary" worktree add -q --detach "$empty"
git -C "$empty" rm -rq --cached .
printf '/*\n!/golusoris-reuse.*\n' >"$primary/.git/info/exclude"
expect_failure 3 'no files to scan' "${lint[@]}" "$empty"
TMPDIR="$empty" expect_failure 3 'no files to scan' "${lint[@]}" "$empty"

# A checkout with its own .git folder is mounted as it is: a runner's container engine may not see TMPDIR.
check_direct "$primary"

if [[ "$(wc -l <"$fake_log.calls")" -ne 20 ]]; then
	printf 'expected one container call per scan and none on setup errors\n' >&2
	exit 1
fi

printf 'REUSE immutable-image and failure policy tests passed\n'
