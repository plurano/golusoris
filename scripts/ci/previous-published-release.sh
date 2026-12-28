#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

# Prints the newest published v* release tag other than <tag>, or nothing when there is none.
# Breaking entries and API changes are counted from it: a tag can exist without a release (#740).

set -euo pipefail

if (($# != 1)) || [[ -z "$1" ]]; then
	printf 'usage: %s <tag>\n' "${0##*/}" >&2
	exit 2
fi
: "${GITHUB_REPOSITORY:?GITHUB_REPOSITORY names the repository whose releases are listed}"

# The client applies the limit before filtering for root tags. A full
# window without a match is inconclusive, never proof of a first release.
export RELEASE_HISTORY_LIMIT=1000
RELEASE_TAG="$1" gh release list --repo "$GITHUB_REPOSITORY" --exclude-drafts \
	--exclude-pre-releases --limit "$RELEASE_HISTORY_LIMIT" --json tagName \
	--jq '([.[].tagName | select(startswith("v") and . != env.RELEASE_TAG)][0]) //
		(if length >= (env.RELEASE_HISTORY_LIMIT | tonumber)
		 then error("release history truncated before a previous root tag was found")
		 else "" end)'
