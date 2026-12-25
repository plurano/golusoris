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
# Bytes, not characters: [^[:graph:]] is then any blank or broken byte, on every machine
# and in every locale.
export LC_ALL=C

# A line is judged only when it opens like a trailer or a footer.
readonly lead='^[^[:graph:]]*((co-authored-by|generated-by|assisted-by)[^[:graph:]]*:|([^[:alnum:][:space:]]+[^[:graph:]]*)?(generated|created|written)[^[:graph:]]+(with|by)([^[:graph:]]|:))'
# Names need a non-alphanumeric character on both sides, so "Claude Coderre" and "Devin Smith" pass.
readonly names='claude\[bot\]|claude([^[:graph:]]|-)*(code|opus|sonnet|haiku|fable|[0-9][0-9.]*)|codex|chatgpt|gpt-[0-9][a-z0-9.]*|gemini|antigravity|copilot|cursor|windsurf|aider|devin([^[:graph:]]|-)+ai|opencode'
readonly domains='anthropic\.com|openai\.com|cursor\.com|aider\.chat'
readonly refused="${lead}((.*[^[:alnum:]])?(${names})([^[:alnum:]]|\$)|.*@([a-z0-9-]+\\.)*(${domains})([^[:alnum:].-]|\$))"

# A trailer that names any [bot] account must be exactly one of these
# co-authors: the name and the address of the same bot.
readonly bot_trailer='^[^[:graph:]]*(co-authored|generated|assisted)-by[^[:graph:]]*:.*\[bot\]'
accepted_bots='renovate\[bot\] <29139614\+renovate'
accepted_bots+='|dependabot\[bot\] <49699333\+dependabot'
accepted_bots+='|github-actions\[bot\] <41898282\+github-actions'
accepted_bots+='|plurano-merge-train\[bot\] <342223998\+plurano-merge-train'
accepted_bots+='|plurano-release\[bot\] <344344284\+plurano-release'
readonly accepted_bots
readonly accepted_bot_line="[[:space:]]*co-authored-by:[[:space:]]*(${accepted_bots})\\[bot\\]@users\\.noreply\\.github\\.com>[[:space:]]*"

# usage prints the three ways to call the script and exits 2.
usage() {
	printf 'usage: check-attribution.sh BASE HEAD | --message FILE | --text\n' >&2 || exit 2
	exit 2
}

# broken STEP ends the check with 3, also when the message cannot be written: a step that
# fails is neither a pass nor a finding.
broken() {
	printf 'check-attribution.sh: %s failed\n' "$1" >&2 || exit 3
	exit 3
}

# search ARGS... greps standard input; finding no line is not an error.
search() {
	grep -aiE "$@" || (($? == 1))
}

# plain drops carriage returns at a line end, and spells a Unicode blank as a space and an
# accented Latin, Greek or Cyrillic letter as "x". So "Claude Écode" does not read as "Claude
# Code". Only letters are listed: a sign or an invisible mark such as U+00D7 ends a name.
plain() {
	sed -e $'s/\r*$//' \
		-e $'s/\302[\240\255]/ /g' -e $'s/\341\232\200/ /g' -e $'s/\342\200[\200-\217\250-\257]/ /g' \
		-e $'s/\342\201[\237\240]/ /g' -e $'s/\343\200\200/ /g' -e $'s/\357\273\277/ /g' \
		-e $'s/\303[\200-\226\230-\266\270-\277]/x/g' -e $'s/[\304-\310][\200-\277]/x/g' \
		-e $'s/\311[\200-\217]/x/g' -e $'s/\316[\206\210-\212\214\216-\241\243-\277]/x/g' \
		-e $'s/\317[\200-\265\267-\277]/x/g' -e $'s/[\320\321\323][\200-\277]/x/g' \
		-e $'s/\322[\200\201\212-\277]/x/g' -e $'s/\324[\200-\257]/x/g'
}

# unfold prints its input with each trailer that goes on in indented lines joined into one
# line, anywhere in the text.
unfold() {
	awk '
		function flush() {
			if (held != "") print held
			held = ""
		}
		held != "" && /^[ \t\r]/ && /[^ \t\r]/ {
			sub(/^[ \t\r]+/, " ")
			held = held $0
			next
		}
		{ flush() }
		tolower($0) ~ /^[^[:graph:]]*(co-authored|generated|assisted)-by[^[:graph:]]*:/ {
			held = $0
			next
		}
		{ print }
		END { flush() }
	'
}

# git_trailers prints the trailers git itself reads in a message with body $1, one per line.
git_trailers() {
	printf 'subject\n\n%s\n' "$1" | git interpret-trailers --parse --no-divider
}

# found is 1 once a finding is printed. The status of report itself only tells of failures.
found=0

# report PREFIX reads text on standard input, prints one finding per refused line and sets
# found to 1 if there is one. Any other status than 0 is a failure, never a finding.
# A carriage return is read as nothing, as a blank and as a line end: git keeps it inside
# a trailer, a reader sees two words or lines. The blank line keeps the readings apart.
report() {
	local prefix="$1" raw text trailers tools bots findings
	raw="$(cat)" || broken 'reading the text'
	raw="$(plain <<< "$raw")" || broken 'reading the blanks'
	trailers="$(git_trailers "$raw")" || broken 'reading the trailers with git'
	text="$(printf '%s\n\n' "$raw" && tr '\r' '\n' <<< "$raw")" || broken 'splitting at carriage returns'
	text="$(unfold <<< "$text")"$'\n'"$trailers" || broken 'unfolding the trailers'
	text="$(tr -d '\r' <<< "$text" && tr '\r' ' ' <<< "$text")" || broken 'removing carriage returns'
	tools="$(search -e "$refused" <<< "$text")" || broken 'the tool search'
	bots="$(search -e "$bot_trailer" <<< "$text" | search -vxe "$accepted_bot_line")" || broken 'the bot search'
	[[ -n "$tools$bots" ]] || return 0
	findings="$(printf '%s\n%s\n' "$tools" "$bots" | awk -v prefix="$prefix" \
		'NF && !seen[$0]++ { print "::error::" prefix "model, coding-tool or unlisted bot attribution is not allowed: " $0 }')" || \
		broken 'wording the findings'
	# Bash prints them: some awks do not notice a failed write.
	printf '%s\n' "$findings" || broken 'printing the findings'
	found=1
}

# check_range BASE HEAD reports every commit in BASE..HEAD.
check_range() {
	local base="$1" head="$2" commits sha message
	commits="$(git rev-list --no-merges "$base..$head")" || broken 'listing the commits'
	for sha in $commits; do
		message="$(git show -s --format=%B "$sha")" || broken "reading commit $sha"
		report "commit $sha: " <<< "$message" || broken "judging commit $sha"
	done
}

# main picks the mode from the arguments; an unknown form exits 2.
main() {
	local message
	case "$#:${1:-}" in
		2:--message)
			[[ -f "$2" ]] || usage
			message="$(awk '!/^#/' "$2")" || broken 'reading the message file'
			report '' <<< "$message" || broken 'judging the message'
			;;
		1:--text) report '' || broken 'judging the text' ;;
		2:--*) usage ;;
		2:*) check_range "$1" "$2" ;;
		*) usage ;;
	esac
	return "$found"
}

main "$@"
