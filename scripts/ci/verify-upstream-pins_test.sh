#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root
script="$repo_root/scripts/verify-upstream-pins.sh"
readonly script
# shellcheck source=scripts/ci/lib/policy-test.sh
. "$repo_root/scripts/ci/lib/policy-test.sh"
policy_suite_init "golusoris-upstream-pins"

fail() {
	printf 'upstream-pins policy: %s\n' "$*" >&2
	exit 1
}

# A go command that stalls must fail the gate and name the command that ran out of time.
mkdir -p "$suite_root/bin"
printf '#!/usr/bin/env bash\nsleep 10\n' >"$suite_root/bin/go"
chmod +x "$suite_root/bin/go"
rc=0
PATH="$suite_root/bin:$PATH" UPSTREAM_PINS_COMMAND_TIMEOUT=1s \
	bash "$script" >"$suite_root/out" 2>"$suite_root/err" || rc=$?
((rc != 0)) || fail "a stalled go command passed the gate"
grep -Fq 'timed out after 1s: go -C' "$suite_root/err" ||
	fail "timeout did not name the command: $(<"$suite_root/err")"

# Links tags must match the pin; tags outside Links or after the next section stay curated prose.
snapshot_head=(
	'# Example — v1.1.0 snapshot'
	''
	'Pinned: **v1.1.0**'
	''
	'Changes since [v1.0.0](https://github.com/example/c/tree/v1.0.0) stay as written.'
	''
	'## Links'
	''
)
links_check() {
	bash "$script" --check-snapshot-links "$suite_root/$1" v1.1.0 >"$suite_root/out" 2>"$suite_root/err"
}

printf '%s\n' "${snapshot_head[@]}" \
	'- [Changelog](https://github.com/example/c/blob/v1.0.0/CHANGELOG.md)' \
	'- [Package documentation](https://pkg.go.dev/example.com/c@v1.0.0)' \
	'- [Tagged source](https://github.com/example/c/tree/v1.0.0)' >"$suite_root/stale.md"
rc=0
links_check stale.md || rc=$?
((rc == 1)) || fail "stale Links tags passed (rc $rc)"
for line_number in 9 10 11; do
	grep -Fq "stale.md:$line_number: Links tag v1.0.0, want v1.1.0" "$suite_root/err" ||
		fail "stale Links tag on line $line_number not named: $(<"$suite_root/err")"
done
(($(wc -l <"$suite_root/err") == 3)) || fail "stale Links check named a line outside Links: $(<"$suite_root/err")"

printf '%s\n' "${snapshot_head[@]}" \
	'- [Changelog](https://github.com/example/c/blob/v1.1.0/CHANGELOG.md)' \
	'- [Package documentation](https://pkg.go.dev/example.com/c@v1.1.0)' \
	'- [Tagged source](https://github.com/example/c/tree/v1.1.0)' \
	'' \
	'## Notes' \
	'' \
	'- [Old changelog](https://github.com/example/c/blob/v1.0.0/CHANGELOG.md)' >"$suite_root/current.md"
links_check current.md || fail "current Links tags failed: $(<"$suite_root/err")"

printf '%s\n' "${snapshot_head[@]:0:6}" >"$suite_root/nolinks.md"
links_check nolinks.md || fail "snapshot without Links failed: $(<"$suite_root/err")"

# A trailing blank or CR on the Links heading must not hide a stale tag.
printf '%s\n' "${snapshot_head[@]:0:6}" '## Links ' '' \
	'- [Tagged source](https://github.com/example/c/tree/v1.0.0)' >"$suite_root/trailing.md"
rc=0
links_check trailing.md || rc=$?
((rc == 1)) || fail "stale tag under a Links heading with a trailing blank passed (rc $rc)"
printf '%s\r\n' "${snapshot_head[@]}" \
	'- [Tagged source](https://github.com/example/c/tree/v1.0.0)' >"$suite_root/crlf.md"
rc=0
links_check crlf.md || rc=$?
((rc == 1)) || fail "stale tag in a CRLF snapshot passed (rc $rc)"

# Exactly 16 version links on one Links line pass; a stale 17th link fails and is named.
sixteen="$(printf ' [s](https://github.com/example/c/tree/v1.1.0)%.0s' {1..16})"
printf '%s\n' "${snapshot_head[@]}" "-$sixteen" >"$suite_root/sixteen.md"
links_check sixteen.md || fail "16 current Links tags on one line failed: $(<"$suite_root/err")"
printf '%s\n' "${snapshot_head[@]}" "-$sixteen [x](https://github.com/example/c/tree/v1.0.0)" >"$suite_root/overflow.md"
rc=0
links_check overflow.md || rc=$?
((rc == 1)) || fail "a stale tag after 16 current Links tags passed (rc $rc)"
grep -Fq 'overflow.md:9: more than 16 version links on one Links line' "$suite_root/err" ||
	fail "Links line over the limit not named: $(<"$suite_root/err")"

rc=0
links_check missing.md || rc=$?
((rc == 2)) || fail "missing snapshot did not refuse with usage (rc $rc)"

echo "upstream pin verification policy tests passed"
