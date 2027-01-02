#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

touch "$work/sqlc.yaml"
if make -s -C "$work" -f "$repo_root/tools/Makefile.shared" gen \
	SQLC=false OGEN=true MOCKERY=true MOCKERY_CONFIG="$repo_root/tools/mockery.yaml"; then
	printf 'gen ignored a sqlc failure\n' >&2
	exit 1
fi
rm "$work/sqlc.yaml"

touch "$work/openapi.yaml"
if make -s -C "$work" -f "$repo_root/tools/Makefile.shared" gen \
	SQLC=true OGEN=false MOCKERY=true MOCKERY_CONFIG="$repo_root/tools/mockery.yaml"; then
	printf 'gen ignored an ogen failure\n' >&2
	exit 1
fi
rm "$work/openapi.yaml"

if make -s -C "$work" -f "$repo_root/tools/Makefile.shared" gen \
	SQLC=true OGEN=true MOCKERY=false MOCKERY_CONFIG="$repo_root/tools/mockery.yaml"; then
	printf 'gen ignored a Mockery failure\n' >&2
	exit 1
fi

make -s -C "$work" -f "$repo_root/tools/Makefile.shared" gen \
	SQLC=true OGEN=true MOCKERY=true MOCKERY_CONFIG="$repo_root/tools/mockery.yaml"

mkdir -p "$work/.config/lefthook"
cat >"$work/.config/lefthook/engine.sh" <<'EOF'
#!/bin/sh
if [ "${1:-}" = "--print-path" ]; then
	printf '/bin/false\n'
	exit 0
fi
printf '%s\n' "$*" >needs-args.txt
exit "${STUB_ENGINE_RC:-1}"
EOF

needs_err="$work/needs.err"
needs_rc=0
STUB_ENGINE_RC=1 make -s -I "$repo_root" -C "$work" -f "$repo_root/Makefile" needs-check \
	2>"$needs_err" || needs_rc=$?
if ((needs_rc == 0)); then
	printf 'needs-check ignored an engine failure\n' >&2
	exit 1
fi
if ! grep -Fxq 'repair .needs.yaml with: make needs-write' "$needs_err"; then
	printf 'needs-check did not print the repair line: %s\n' "$(cat "$needs_err")" >&2
	exit 1
fi
if [[ "$(cat "$work/needs-args.txt")" != 'needs scan --path=. --workstation-config=.config/needs/framework.yaml --check' ]]; then
	printf 'needs-check passed unexpected engine arguments: %s\n' "$(cat "$work/needs-args.txt")" >&2
	exit 1
fi

: >"$needs_err"
STUB_ENGINE_RC=0 make -s -I "$repo_root" -C "$work" -f "$repo_root/Makefile" needs-check \
	2>"$needs_err"
if [[ -s "$needs_err" ]]; then
	printf 'needs-check printed unexpected stderr on success: %s\n' "$(cat "$needs_err")" >&2
	exit 1
fi

printf 'generation fail-closed policy tests passed\n'
