#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

# Resolve the pinned apk packages of every stage in the media template without installing them.
set -euo pipefail

# Print one line per stage: base image, then its pinned packages.
stage_packages() {
	awk '
		/^FROM / { if (image != "") print image packages; image = $2; packages = ""; next }
		/^RUN apk add / { reading = 1; sub(/^RUN apk add/, "") }
		reading {
			more = sub(/\\[[:space:]]*$/, "")
			for (i = 1; i <= NF; i++) if ($i !~ /^-/) packages = packages " " $i
			reading = more
		}
		END { if (image != "") print image packages }
	' "$1"
}

# Ask the stage's own base image to resolve its pins; fail when any stage does not resolve.
main() {
	if (($# != 2)); then
		printf 'usage: %s <platform> <dockerfile>\n' "${0##*/}" >&2
		return 2
	fi
	local platform="$1" template="$2" stages=0 failed=0 image line
	local -a fields packages
	while IFS= read -r line; do
		read -r -a fields <<<"$line"
		image="${fields[0]}"
		packages=("${fields[@]:1}")
		if ((${#packages[@]} == 0)); then
			printf 'media-template-packages: stage %s pins no package\n' "$image" >&2
			return 1
		fi
		stages=$((stages + 1))
		if docker run --rm --platform "$platform" --user 0 --entrypoint apk "$image" \
			add --no-cache --simulate "${packages[@]}" </dev/null; then
			printf 'media-template-packages: stage %d resolves %d packages (%s)\n' "$stages" "${#packages[@]}" "$platform"
		else
			printf 'media-template-packages: stage %d of %s does not resolve on %s\n' "$stages" "$template" "$platform" >&2
			failed=1
		fi
	done < <(stage_packages "$template")
	if ((stages == 0)); then
		printf 'media-template-packages: no stage found in %s\n' "$template" >&2
		return 1
	fi
	return "$failed"
}

main "$@"
