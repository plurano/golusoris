#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

# The Pillow exception relies on tracked Python code never referencing ImageMath.
# Return 1 when code refers to it, and 3 when the check cannot run.
check_pillow_exception() {
	local vex="$1" root="$2" ids files status=0
	ids="$(jq -er '
		[.statements[] | select(.status == "not_affected" and
			any(.products[]; .["@id"] | test("^pkg:pypi/pillow(@|$)"; "i")))
			| .vulnerability.name
			| if type == "string" and test("\\S") then . else error("OpenVEX Pillow statement has no advisory ID") end]
		| join(", ")
	' "$vex")" || return 3
	if [[ -z "$ids" ]]; then
		return 0
	fi
	files="$(git -C "$root" grep -l -w -F -e ImageMath -e _imagingmath -- '*.py' '*.pyi')" || status=$?
	case "$status" in
		0) printf 'OpenVEX %s exception is stale: %s references ImageMath or _imagingmath\n' "$ids" "$files" >&2; return 1 ;;
		1) return 0 ;;
		*) printf 'OpenVEX %s git grep failed (exit %d)\n' "$ids" "$status" >&2; return 3 ;;
	esac
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
	repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
	check_pillow_exception "$repo_root/.trivy/openvex.json" "$repo_root"
	printf 'Pillow exception check passed\n'
fi
