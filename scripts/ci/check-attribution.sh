#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

# check-attribution.sh fails when a commit message or pull request text credits a
# model or coding tool: a Co-authored-by / Generated-by / Assisted-by trailer, or a
# "Generated with <tool>" footer. People pass; of the bots, only the update and release
# bots that the merge queue names as co-authors do.
#
#   check-attribution.sh BASE HEAD       every commit in BASE..HEAD, bot commits included
#   check-attribution.sh --message FILE  one commit-message file (comment lines dropped)
#   check-attribution.sh --text          text on standard input (a pull request body)

set -euo pipefail
# Bytes, not characters: [^[:graph:]] is then any blank, a Unicode one or a broken byte
# included, on every machine and in every locale.
export LC_ALL=C

# A line is judged only when it opens like a trailer or a footer.
readonly lead='^[^[:graph:]]*((co-authored-by|generated-by|assisted-by)[^[:graph:]]*:|([^[:alnum:][:space:]]+[^[:graph:]]*)?(generated|created|written)[^[:graph:]]+(with|by)([^[:graph:]]|:))'
# Names need a non-alphanumeric character on both sides, so "Claude Coderre" and "Devin Smith" pass.
readonly names='claude([^[:graph:]]|-)*(code|opus|sonnet|haiku|fable|[0-9][0-9.]*)|codex|chatgpt|gpt-[0-9][a-z0-9.]*|gemini|antigravity|copilot|cursor|windsurf|aider|devin([^[:graph:]]|-)+ai|devin-ai-integration|opencode'
readonly domains='anthropic\.com|openai\.com|cursor\.com|aider\.chat'
readonly refused="${lead}((.*[^[:alnum:]])?(${names})([^[:alnum:]]|\$)|.*@([a-z0-9-]+\\.)*(${domains})([^[:alnum:].-]|\$))"

# A co-author line that names any [bot] account must be exactly one of these
# identities: the name and the address of the same bot.
readonly bot_coauthor='^[^[:graph:]]*co-authored-by[^[:graph:]]*:.*\[bot\]'
accepted_bots='renovate\[bot\] <29139614\+renovate'
accepted_bots+='|dependabot\[bot\] <49699333\+dependabot'
accepted_bots+='|github-actions\[bot\] <41898282\+github-actions'
accepted_bots+='|plurano-merge-train\[bot\] <342223998\+plurano-merge-train'
accepted_bots+='|plurano-release\[bot\] <344344284\+plurano-release'
readonly accepted_bots
readonly accepted_bot_line="[[:space:]]*co-authored-by:[[:space:]]*(${accepted_bots})\\[bot\\]@users\\.noreply\\.github\\.com>[[:space:]]*"

usage() {
	printf 'usage: check-attribution.sh BASE HEAD | --message FILE | --text\n' >&2
	exit 2
}

# search ARGS... greps standard input; finding no line is not an error.
search() {
	local status=0
	grep -aiE "$@" || status=$?
	if ((status > 1)); then
		printf 'check-attribution.sh: the pattern search failed with exit %d\n' "$status" >&2
		return 2
	fi
}

# unfold prints its input, and each trailer that goes on in indented lines once more as
# the one line git reads it as.
unfold() {
	awk '
		function flush() {
			if (folded) print held
			held = ""
			folded = 0
		}
		{
			print
			key = tolower($0) ~ /^[^[:graph:]]*(co-authored|generated|assisted)-by[^[:graph:]]*:/
		}
		held != "" && /^[[:space:]]+[^[:space:]]/ {
			held = held $0
			folded = 1
			next
		}
		{ flush() }
		key { held = $0 }
		END { flush() }
	'
}

# report PREFIX reads text on standard input and prints one finding per refused line.
# A carriage return is read both ways, as nothing and as a line end: git keeps it inside
# a trailer, a reader sees two lines. The blank line keeps the two readings apart.
report() {
	local prefix="$1" raw text tools bots
	raw="$(cat)" || exit 2
	text="$(tr -d '\r' <<< "$raw" && echo && tr '\r' '\n' <<< "$raw")" || exit 2
	text="$(unfold <<< "$text")" || exit 2
	tools="$(search -e "$refused" <<< "$text")" || exit 2
	bots="$(search -e "$bot_coauthor" <<< "$text" | search -vxe "$accepted_bot_line")" || exit 2
	[[ -n "$tools$bots" ]] || return 0
	printf '%s\n%s\n' "$tools" "$bots" | awk -v prefix="$prefix" \
		'NF && !seen[$0]++ { print "::error::" prefix "model, coding-tool or unlisted bot attribution is not allowed: " $0 }'
	return 1
}

check_range() {
	local base="$1" head="$2" commits sha found=0
	commits="$(git rev-list --no-merges "$base..$head")"
	for sha in $commits; do
		git show -s --format=%B "$sha" | report "commit $sha: " || found=1
	done
	return "$found"
}

main() {
	case "$#:${1:-}" in
		2:--message)
			[[ -f "$2" ]] || usage
			awk '!/^#/' "$2" | report ''
			;;
		1:--text) report '' ;;
		2:--*) usage ;;
		2:*) check_range "$1" "$2" ;;
		*) usage ;;
	esac
}

main "$@"
