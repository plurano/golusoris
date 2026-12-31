#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

# Resolve the pinned apk packages of every stage in the media template without installing them.
set -euo pipefail

# Print one line per stage: base image, then its pinned packages.
# Allow-list reader: a line outside the forms below stops the check, so no stage is skipped in silence.
stage_packages() {
	LC_ALL=C awk '
		function reject(message) {
			print FILENAME ":" FNR ": " message > "/dev/stderr"
			failed = 1
			exit 1
		}
		# Comments too: Docker reads a directive after any Unicode space.
		/[^\t -~]/ { reject("unsupported character") }
		tolower($0) ~ /^[[:space:]]*#[[:space:]]*(escape|syntax)[[:space:]]*=/ { reject("unsupported parser directive") }
		/^[[:space:]]*(#|$)/ { next }
		/<</ { reject("unsupported heredoc") }
		/[^[:space:]]\\[[:space:]]*$/ { reject("line continuation attached to a word") }
		!reading && !continued && /^RUN apk add / {
			if (image == "") reject("apk before FROM")
			sub(/^RUN apk add /, "")
			reading = 1
			pinned = 0
		}
		reading {
			reading = sub(/\\[[:space:]]*$/, "")
			for (i = 1; i <= NF; i++) {
				if ($i ~ /^(--no-cache|--update-cache|-U)$/) continue
				if ($i ~ /^-/) reject("unsupported apk option: " $i)
				if ($i !~ /^[[:alnum:]_+][[:alnum:]_.+-]*[=~][[:alnum:]][[:alnum:]_.+-]*$/)
					reject("invalid apk entry: " $i)
				packages = packages " " $i
				pinned = 1
			}
			if (!reading && !pinned) reject("empty apk list")
			next
		}
		/(^|[^[:alnum:]_])apk([^[:alnum:]_]|$)/ { reject("unsupported apk instruction") }
		!continued && tolower($0) ~ /^[[:space:]]*from([[:space:]]|$)/ {
			if (!/^FROM +[[:alnum:]][[:alnum:]_.\/:@-]*( +AS +[[:alnum:]_.-]+)? *$/) reject("unsupported FROM instruction")
			# Docker matches stage names without regard to case.
			if (tolower($2) in stages) reject("unsupported FROM of an earlier stage: " $2)
			if (NF == 4) stages[tolower($4)] = 1
			if (image != "") print image packages
			image = $2
			packages = ""
			next
		}
		!continued && !/^(ARG|CMD|COPY|ENTRYPOINT|ENV|EXPOSE|LABEL|RUN|USER|WORKDIR) / { reject("unsupported instruction") }
		{ continued = /\\[[:space:]]*$/ }
		END {
			if (failed) exit 1
			if (reading) reject("unfinished apk list")
			if (image != "") print image packages
		}
	' "$1"
}

# Ask the stage's own base image to resolve its pins; fail when any stage does not resolve.
main() {
	if (($# != 2)); then
		printf 'usage: %s <platform> <dockerfile>\n' "${0##*/}" >&2
		return 2
	fi
	local platform="$1" template="$2" stages=0 failed=0 image line output
	local -a fields packages
	output="$(stage_packages "$template")" || return $?
	if [[ -z "$output" ]]; then
		printf 'media-template-packages: no stage found in %s\n' "$template" >&2
		return 1
	fi
	while IFS= read -r line; do
		read -r -a fields <<<"$line"
		image="${fields[0]}"
		if ((${#fields[@]} < 2)); then
			printf 'media-template-packages: stage %s pins no package\n' "$image" >&2
			return 1
		fi
		packages=("${fields[@]:1}")
		stages=$((stages + 1))
		if docker run --rm --platform "$platform" --user 0 --entrypoint apk "$image" \
			add --no-cache --simulate "${packages[@]}" </dev/null; then
			printf 'media-template-packages: stage %d resolves %d packages (%s)\n' "$stages" "${#packages[@]}" "$platform"
		else
			printf 'media-template-packages: stage %d of %s does not resolve on %s\n' "$stages" "$template" "$platform" >&2
			failed=1
		fi
	done <<<"$output"
	return "$failed"
}

main "$@"
