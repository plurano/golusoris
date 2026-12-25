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

# A line is judged only when it opens like a trailer or a footer.
readonly lead='^[[:space:]]*((co-authored-by|generated-by|assisted-by):|([^[:alnum:][:space:]]+[[:space:]]*)?(generated|created|written)[[:space:]]+(with|by)[[:space:]:])'
# Names need a non-alphanumeric character on both sides, so "Claude Coderre" and "Devin Smith" pass.
readonly names='claude[[:space:]-]*(code|opus|sonnet|haiku|fable|[0-9][0-9.]*)|codex|chatgpt|gpt-[0-9][a-z0-9.]*|gemini|antigravity|copilot|cursor|windsurf|aider|devin[[:space:]-]ai|devin-ai-integration|opencode'
readonly domains='anthropic\.com|openai\.com|cursor\.com|aider\.chat'
readonly refused="${lead}((.*[^[:alnum:]])?(${names})([^[:alnum:]]|\$)|.*@([a-z0-9-]+\\.)*(${domains})([^[:alnum:].-]|\$))"

# A co-author line that names any [bot] account must be exactly one of these
# identities: the name and the address of the same bot.
readonly bot_coauthor='^[[:space:]]*co-authored-by:.*\[bot\]'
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

# report PREFIX reads text on standard input and prints one finding per refused line.
# The C locale finds lines that hold an invalid UTF-8 byte, the caller's locale those
# with Unicode blanks.
report() {
	local prefix="$1" text tools bots
	text="$(tr -d '\r')" || exit 2
	tools="$(search -e "$refused" <<< "$text" && LC_ALL=C search -e "$refused" <<< "$text")" || exit 2
	bots="$(LC_ALL=C search -e "$bot_coauthor" <<< "$text" | LC_ALL=C search -vxe "$accepted_bot_line")" || exit 2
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
