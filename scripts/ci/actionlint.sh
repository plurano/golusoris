#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

readonly max_workflow_files=512

collect_files() {
	local root="$1"
	local path
	while IFS= read -r -d '' path; do
		if [[ -L "$root/$path" ]]; then
			printf 'actionlint refuses symlink input: %s\n' "$path" >&2
			return 1
		fi
		[[ -f "$root/$path" ]] || continue
		files+=("$path")
		if (( ${#files[@]} > max_workflow_files )); then
			printf 'actionlint file bound exceeded: %d > %d\n' \
				"${#files[@]}" "$max_workflow_files" >&2
			return 1
		fi
	done < <(git -C "$root" ls-files -z --cached --others --exclude-standard -- \
		'.github/workflows/*.yml' '.github/workflows/*.yaml' \
		'.gitea/workflows/*.yml' '.gitea/workflows/*.yaml')
}

# main lints every GitHub and Gitea workflow with the pinned tools; no workflows is a failure.
main() {
	local script_root
	script_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
	# shellcheck source=scripts/ci/lib/lint-tools.sh
	. "$script_root/scripts/ci/lib/lint-tools.sh"
	local root
	root="$(resolve_root "$script_root" "$@")"
	readonly root
	local actionlint_bin shellcheck_bin
	require_actionlint "$root"

	local -a files=()
	collect_files "$root"
	if (( ${#files[@]} == 0 )); then
		printf 'actionlint selected no GitHub or Gitea workflows\n' >&2
		return 1
	fi
	(
		cd "$root"
		"$actionlint_bin" \
			-no-color \
			-config-file .github/actionlint.yaml \
			-shellcheck "$shellcheck_bin" \
			-pyflakes= \
			"${files[@]}"
	)
	printf 'actionlint: %d GitHub and Gitea workflows passed\n' "${#files[@]}"
}

main "$@"
