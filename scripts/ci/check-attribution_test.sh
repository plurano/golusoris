#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly SCRIPT_DIR
# CHECK may name a mutated copy, to prove that these cases notice a weakened check.
readonly CHECK="${CHECK:-$SCRIPT_DIR/check-attribution.sh}"
repo="$(mktemp -d "${TMPDIR:-/tmp}/golusoris-attribution.XXXXXX")"
readonly repo
trap 'rm -rf "$repo"' EXIT

git_in() {
	git -C "$repo" -c commit.gpgSign=false "$@"
}

commit_as() {
	local name="$1" email="$2" message="$3"
	git_in -c user.name="$name" -c user.email="$email" commit -q --allow-empty -m "$message"
	git_in rev-parse HEAD
}

# expect_status WANT ARGS... runs the check with standard input passed through.
expect_status() {
	local want="$1" status=0
	shift
	(cd "$repo" && bash "$CHECK" "$@") >/dev/null 2>&1 || status=$?
	if [[ "$status" -ne "$want" ]]; then
		printf 'check-attribution.sh %s: expected exit %d, got %d\n' "$*" "$want" "$status" >&2
		exit 1
	fi
}

# message_status WANT LINE checks one signed commit message that ends with LINE.
message_status() {
	local want="$1" line="$2" status=0
	printf 'feat: x\n\nBody text.\n\nSigned-off-by: Dev <dev@example.invalid>\n%s\n' "$line" > "$repo/message"
	(cd "$repo" && bash "$CHECK" --message message) >/dev/null 2>&1 || status=$?
	if [[ "$status" -ne "$want" ]]; then
		printf 'message ending in "%s": expected exit %d, got %d\n' "$line" "$want" "$status" >&2
		exit 1
	fi
}

git_in init -q

# Refused: one case per identity group, so a group that stops matching is noticed alone.
refused_lines=(
	'Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>'
	'Co-authored-by: Claude <assistant@example.invalid>, Claude Code'
	'Co-authored-by: Assistant <noreply@anthropic.com>'
	'Co-authored-by: Codex <codex@example.invalid>'
	'Co-authored-by: Assistant <noreply@mail.openai.com>'
	'Co-authored-by: ChatGPT <assistant@example.invalid>'
	'Assisted-by: GPT-5 <assistant@example.invalid>'
	'Co-authored-by: Gemini <assistant@example.invalid>'
	'Generated-by: Antigravity'
	'Co-authored-by: Copilot <175728472+Copilot@users.noreply.github.com>'
	'Co-authored-by: Cursor Agent <cursoragent@cursor.com>'
	'Co-authored-by: Agent <agent@cursor.com>'
	'Co-authored-by: Windsurf <assistant@example.invalid>'
	'Co-authored-by: aider (some-model) <noreply@aider.chat>'
	'Co-authored-by: Devin AI <158243242+devin-ai-integration[bot]@users.noreply.github.com>'
	'Co-authored-by: opencode <assistant@example.invalid>'
	'CO-AUTHORED-BY: COPILOT <175728472+Copilot@users.noreply.github.com>'
	'  co-authored-by: gemini <assistant@example.invalid>'
	'🤖 Generated with [Claude Code](https://claude.com/claude-code)'
	'Generated with Claude Code'
	'Co-authored-by: claude[bot] <209825114+claude[bot]@users.noreply.github.com>'
	'Co-authored-by: coderabbitai[bot] <136622811+coderabbitai[bot]@users.noreply.github.com>'
	'Co-authored-by: renovate[bot] <136622811+coderabbitai[bot]@users.noreply.github.com>'
	'Co-authored-by: coderabbitai[bot] <29139614+renovate[bot]@users.noreply.github.com>'
	'Co-authored-by: renovate[bot] <49699333+dependabot[bot]@users.noreply.github.com>'
	'Co-authored-by: coderabbitai[bot] <41898282+github-actions[bot]@users.noreply.github.com>'
	'Co-authored-by: coderabbitai[bot] <342223998+plurano-merge-train[bot]@users.noreply.github.com>'
	'Co-authored-by: coderabbitai[bot] <344344284+plurano-release[bot]@users.noreply.github.com>'
	'Co-authored-by: renovate[bot] <1+renovate[bot]@users.noreply.github.com>'
	'Co-authored-by: dependabot[bot] <1+dependabot[bot]@users.noreply.github.com>'
	'Co-authored-by: github-actions[bot] <1+github-actions[bot]@users.noreply.github.com>'
	'Co-authored-by: plurano-merge-train[bot] <1+plurano-merge-train[bot]@users.noreply.github.com>'
	'Co-authored-by: plurano-release[bot] <1+plurano-release[bot]@users.noreply.github.com>'
	'Co-authored-by: renovate[bot] <29139614+renovate[bot]@example.invalid>'
	'Co-authored-by: Assistant <136622811+coderabbitai[bot]@users.noreply.github.com>'
	'Co-authored-by: coderabbitai[bot], renovate[bot] <29139614+renovate[bot]@users.noreply.github.com>'
	'Co-authored-by: coderabbitai[bot] <a@example.invalid>, renovate[bot] <29139614+renovate[bot]@users.noreply.github.com>'
	'Co-authored-by: renovate[bot] <29139614+renovate[bot]@users.noreply.github.com>, coderabbitai[bot]'
	'Co-authored-by : coderabbitai[bot] <a@example.invalid>'
	$'Co-authored-by:\n coderabbitai[bot] <a@example.invalid>'
	$'Co-authored-by: Assistant\n <136622811+coderabbitai[bot]@users.noreply.github.com>'
	$'Co-authored-by: Assistant\n\t<136622811+coderabbitai\n [bot]@users.noreply.github.com>'
	$'Co-authored-by: Dev <dev@example.invalid>\nCo-authored-by: Assistant\n <a@example.invalid>, coderabbitai[bot]\nFixes: x'
	$'Co-authored-by: Assistant\r <136622811+coderabbitai[bot]@users.noreply.github.com>'
	$'A change.\rCo-authored-by: Assistant\n <136622811+coderabbitai[bot]@users.noreply.github.com>'
	$'Co-authored-by:\n Generated-by: coderabbitai[bot] <a@example.invalid>'
	$'Generated-by: ogen\n \n Co-authored-by:\n coderabbitai[bot] <a@example.invalid>'
	$'Assisted-by:\n Claude Code'
	$'Co-authored-by: Assistant\n\r<136622811+coderabbitai[bot]@users.noreply.github.com>'
	$'Co-authored-by: Assistant\n\rClaude Code <a@example.invalid>'
	$'Co-authored-by: Assistant\n \v\n <136622811+coderabbitai[bot]@users.noreply.github.com>'
	$'Co-authored-by: Assistant\n \f\n Claude Code <a@example.invalid>'
	$'Co-authored-by: Cod\rex <a@example.invalid>'
	'Generated-by: claude[bot] <209825114+claude[bot]@users.noreply.github.com>'
	'Generated-by: coderabbitai[bot]'
	'Assisted-by: coderabbitai[bot]'
	'Generated by claude[bot]'
	'Co-authored-by: devin-ai-integration <a@example.invalid>'
	'Co-authored-by: renovate[bot] <29139614xrenovate[bot]@users.noreply.github.com>'
	'Co-authored-by: dependabot[bot] <49699333xdependabot[bot]@users.noreply.github.com>'
	'Co-authored-by: github-actions[bot] <41898282xgithub-actions[bot]@users.noreply.github.com>'
	'Co-authored-by: plurano-merge-train[bot] <342223998xplurano-merge-train[bot]@users.noreply.github.com>'
	'Co-authored-by: plurano-release[bot] <344344284xplurano-release[bot]@users.noreply.github.com>'
	'Co-authored-by: Aider <assistant@example.invalid>'
	'Co-authored-by: Assistant <assistant@aider.chat>'
	'Co-authored-by: Assistant <assistant@cursor.com>'
	$'Generated-by:\n Codex'
	'Co-authored-by: renovate[bot] <29139614+renovate[bot]@users-noreply.github.com>'
	$'A change.\rCo-authored-by: coderabbitai[bot] <a@example.invalid>'
	$'Co-authored-by: x\r<noreply@anthropic.com>'
	'Co-authored-by: coderabbitai[bot] Co-authored-by: renovate[bot] <29139614+renovate[bot]@users.noreply.github.com>'
	'Generated by: Codex'
	'Created with Cursor'
	'Written by Gemini.'
	$'Co-authored-by: x\rCodex'
	$'Co-authored-by: Assistant\n\r\rCodex'
	'Co-authored-by: Dev×Codex <a@example.invalid>'
	'Co-authored-by: Codex× <a@example.invalid>'
	'Co-authored-by: ÷Codex <a@example.invalid>'
	$'Co-authored-by: Codex\315\217 <a@example.invalid>'
	$'Co-authored-by: \330\234Codex <a@example.invalid>'
	'Generated-by: renovate[bot] <29139614+renovate[bot]@users.noreply.github.com>'
	$'Co-authored-by: coderabbitai[bot] <a@example.invalid>\r\r'
)
# Each line is judged at the end, where git reads trailers, and before more text, where it does not.
for line in "${refused_lines[@]}"; do
	message_status 1 "$line"
	message_status 1 "$line"$'\n\nMore text.'
done

# Accepted: people, the listed update and release bots, generators, and prose that names a tool.
accepted_lines=(
	''
	'Co-authored-by: renovate[bot] <29139614+renovate[bot]@users.noreply.github.com>'
	'Co-authored-by: dependabot[bot] <49699333+dependabot[bot]@users.noreply.github.com>'
	'Co-authored-by: github-actions[bot] <41898282+github-actions[bot]@users.noreply.github.com>'
	'Co-authored-by: plurano-merge-train[bot] <342223998+plurano-merge-train[bot]@users.noreply.github.com>'
	'Co-authored-by: plurano-release[bot] <344344284+plurano-release[bot]@users.noreply.github.com>'
	'Co-authored-by: Claude Dupont <claude.dupont@example.org>'
	'Co-authored-by: Claude Coderre <claude.coderre@example.org>'
	'Co-authored-by: Devin Smith <devin.smith@example.org>'
	'Co-authored-by: Dev <dev@notanthropic.com.example.org>'
	'Generated by ogen v1.24.0.'
	'Regenerated with make gen.'
	'This describes the .claude skills, the Codex client and Copilot.'
	'# Co-authored-by: Gemini <assistant@example.invalid>'
	'- Co-authored-by: claude[bot] is refused.'
	$'Co-authored-by:\n Claude Dupont <claude.dupont@example.org>'
	$'Co-authored-by: Claude Dupont\n <claude.dupont@example.org>'
	$'Co-authored-by: Dev <dev@example.org>\nCodex and claude[bot] stay out.'
	$'Co-authored-by: Dev <dev@example.org>\n\n Codex and claude[bot] stay out.'
	$'Co-authored-by: Dev <dev@example.org>\n \n Codex and claude[bot] stay out.'
	$'Co-authored-by: Dev <dev@example.org>\n Co-authored-by: Jo <jo@example.org>'
	$'Co-authored-by: renovate[bot]\n <29139614+renovate[bot]@users.noreply.github.com>'
	$'Co-authored-by: renovate[bot]\r\n  <29139614+renovate[bot]@users.noreply.github.com>\r'
	$'Co-authored-by: Claude\n Écode <claude.ecode@example.org>'
	'Co-authored-by: Andrécursor <andre@example.org>'
	'Co-authored-by: Ωcursor <omega@example.org>'
	'Co-authored-by: Жcursor <zhe@example.org>'
	$'Co-authored-by: renovate[bot] <29139614+renovate[bot]@users.noreply.github.com>\r\r'
)
for line in "${accepted_lines[@]}"; do
	message_status 0 "$line"
done

# A CRLF message is judged like an LF one.
printf 'feat: x\r\n\r\nCo-authored-by: Gemini <assistant@example.invalid>\r\n' > "$repo/crlf"
expect_status 1 --message crlf

# Neither an invalid UTF-8 byte nor a Unicode blank hides a line.
for line in 'Co-authored-by: x\0377[bot] <a@example.invalid>' 'Co-authored-by: x\0377 Claude Code <a@example.invalid>' \
	'\0377Co-authored-by: Claude\0377Code' '\0377Co-authored-by: x[bot]' 'Generated\0377with\0377Codex'; do
	printf 'feat: x\n\n%b\n' "$line" > "$repo/bytes"
	expect_status 1 --message bytes
done
for blank in '\0302\0240' '\0302\0255' '\0341\0232\0200' '\0342\0200\0203' '\0342\0200\0257' \
	'\0342\0201\0240' '\0343\0200\0200' '\0357\0273\0277'; do
	for line in "Co-authored-by${blank}: coderabbitai[bot] <a@example.invalid>" "Co-authored-by${blank}: Gemini <a@example.invalid>" \
		"Generated${blank}with${blank}Claude${blank}Code" \
		"Co-authored-by:${blank}\n coderabbitai[bot] <a@example.invalid>" \
		"Co-authored-by:\n${blank}coderabbitai[bot] <a@example.invalid>" \
		"Co-authored-by${blank}: x\n <coderabbitai[bot]@example.invalid>" "Assisted-by: Devin${blank}AI"; do
		printf 'feat: x\n\n%b\n' "$blank$line" > "$repo/bytes"
		expect_status 1 --message bytes
	done
done

# Of the 1,920 two-byte characters, exactly the 811 listed Latin, Greek and Cyrillic letters
# belong to a name; every other one leaves the tool beside it in sight.
for ((code = 128; code < 2048; code++)); do
	printf -v char '\\%03o\\%03o' "$((192 + code / 64))" "$((128 + code % 64))"
	printf 'Co-authored-by: Dev%bCodex <%d@example.invalid>\n' "$char" "$code"
done > "$repo/chars"
status=0
bash "$CHECK" --message "$repo/chars" > "$repo/found" || status=$?
refused="$(grep -c '^::error::' "$repo/found")"
[[ "$status/$refused" == 1/1109 ]] || {
	printf 'two-byte characters: expected exit 1 and 1109 findings, got %s\n' "$status/$refused" >&2
	exit 1
}

# stub_tool NAME PATTERN ACTION puts a NAME first in PATH that runs ACTION when its arguments match.
stub_tool() {
	mkdir -p "$repo/bin"
	rm -f "$repo/bin/"*
	printf '#!/bin/sh\ncase "$*" in %s) %s ;; esac\nexec %s "$@"\n' "$2" "$3" "$(command -v "$1")" > "$repo/bin/$1"
	chmod +x "$repo/bin/$1"
}

# Range mode reads every commit of the range, a bot-authored one included.
base="$(commit_as base base@example.invalid 'base')"
clean="$(commit_as Dev dev@example.invalid "$(printf 'feat: x\n\nSigned-off-by: Dev <dev@example.invalid>')")"
expect_status 0 "$base" "$clean"
bad="$(commit_as Dev dev@example.invalid "$(printf 'feat: y\n\nCo-authored-by: Codex <codex@example.invalid>')")"
later="$(commit_as Dev dev@example.invalid 'feat: z')"
expect_status 1 "$base" "$later"
expect_status 1 "$clean" "$bad"
expect_status 0 "$bad" "$later"
bot="$(commit_as 'renovate[bot]' '29139614+renovate[bot]@users.noreply.github.com' \
	"$(printf 'chore: w\n\nCo-authored-by: Copilot <175728472+Copilot@users.noreply.github.com>')")"
expect_status 1 "$later" "$bot"

# A merge commit is not judged: pulls are squashed, so its message does not reach main.
merge="$(git_in -c user.name=Dev -c user.email=dev@example.invalid commit-tree -p "$later" -p "$clean" \
	-m "$(printf 'Merge x\n\nCo-authored-by: Codex <codex@example.invalid>')" "$later^{tree}")"
expect_status 0 "$later" "$merge"

# Text mode reads a pull request body from standard input.
printf '## Summary\n\n- A change.\n' | expect_status 0 --text
printf '## Summary\n\n🤖 Generated with [Claude Code](https://claude.com/claude-code)\n' | expect_status 1 --text
expect_status 0 --text < /dev/null
# The end of a text never runs on into its start.
printf ' Codex and claude[bot] stay out.\nCo-authored-by: Dev <dev@example.org>' | expect_status 0 --text

# A step that fails is never a pass: the bot search, the bot filter, the tool search,
# the carriage returns, the blanks, the unfolding, git's own reading, the reads.
for step in "grep *'(co-authored|'*" 'grep *-vxe*' 'grep *written*' 'tr -d*' 'tr *n*' "tr *' '" 'sed *' \
	'awk *flush*' 'git *interpret-trailers*' 'cat *'; do
	stub_tool "${step%% *}" "${step#* }" "exit 1"
	[[ "$step" != grep* ]] || stub_tool grep "${step#* }" "exit 2"
	printf 'A change.\n' | PATH="$repo/bin:$PATH" expect_status 3 --text
	PATH="$repo/bin:$PATH" expect_status 3 "$base" "$clean"
done
for step in 'rev-list*' 'show*'; do
	stub_tool git "$step" "exit 1"
	PATH="$repo/bin:$PATH" expect_status 3 "$base" "$clean"
done
stub_tool awk '*#*' "exit 1"
PATH="$repo/bin:$PATH" expect_status 3 --message message
# Wording and printing a finding count too: refused input, in every mode.
stub_tool awk '*::error::*' "exit 1"
printf 'Co-authored-by: Codex <codex@example.invalid>\n' > "$repo/refused"
PATH="$repo/bin:$PATH" expect_status 3 --text < "$repo/refused"
PATH="$repo/bin:$PATH" expect_status 3 --message "$repo/refused"
PATH="$repo/bin:$PATH" expect_status 3 "$clean" "$bad"

# closed_status WANT ARGS... runs the check with standard output and standard error closed.
closed_status() {
	local want="$1" status=0
	shift
	(cd "$repo" && bash "$CHECK" "$@" >&- 2>&-) || status=$?
	[[ "$status" -eq "$want" ]] || {
		printf 'closed output, %s: expected exit %d, got %d\n' "$*" "$want" "$status" >&2
		exit 1
	}
}
closed_status 3 --text < "$repo/refused"
closed_status 3 --message "$repo/refused"
closed_status 3 "$clean" "$bad"
closed_status 3 missing-ref "$clean"
closed_status 2 --unknown

# Bash keeps a long text in a temporary file. A file size limit of 0 makes that write fail.
{ cat "$repo/refused"; awk 'BEGIN { for (i = 0; i < 2000; i++) printf "%080d\n", 0 }'; } > "$repo/long"
long="$(commit_as Dev dev@example.invalid "$(printf 'feat: l\n\n'; head -c 100000 "$repo/long")")"
expect_status 1 --message "$repo/long"
(trap '' XFSZ; ulimit -f 0; expect_status 3 --message "$repo/long")
(trap '' XFSZ; ulimit -f 0; expect_status 3 "$long^" "$long")
(trap '' XFSZ; ulimit -f 0; expect_status 3 --text < "$repo/long")

# git's own reading finds a folded credit without the unfolding, below a divider line too.
stub_tool awk '*flush*' 'exec cat'
for line in $'Co-authored-by: Assistant\n Claude Code' $'---\n\nCo-authored-by: Assistant\n Claude Code'; do
	PATH="$repo/bin:$PATH" message_status 1 "$line"
done

# One credit is reported once, however many readings find it.
printf 'feat: x\n\nCo-authored-by: Codex\r\n' > "$repo/crlf"
[[ "$(bash "$CHECK" --message "$repo/crlf" | grep -c '^::error::')" -eq 1 ]] || {
	printf 'one credit was not reported exactly once\n' >&2
	exit 1
}

# Every other argument shape is a usage error, never a pass.
expect_status 2
expect_status 2 --unknown
expect_status 2 --message
expect_status 2 --message missing-file
expect_status 2 --text extra
expect_status 2 a b c

printf 'attribution check tests passed\n'
