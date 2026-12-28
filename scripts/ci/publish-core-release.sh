#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

# The remote reads detect a wrong tag but cannot lock it during publication.
# Apply .github/rulesets/core-release-tags.json before enabling this workflow.
# Creation stays open to the release job. Updates and deletions are forbidden.

# usage prints command-line syntax to standard error.
usage() {
	printf 'usage: %s <core/vMAJOR.MINOR.PATCH> <commit-sha>\n' "${0##*/}" >&2
}

# validate_release_args ensures tag is core/vMAJOR.MINOR.PATCH and expected_sha is a canonical Git object ID.
validate_release_args() {
	local tag="$1"
	local expected_sha="$2"
	local tag_pattern='^core/v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
	local sha_pattern='^([0-9a-f]{40}|[0-9a-f]{64})$'
	if [[ "$tag" == *[$'\r\n']* || ! "$tag" =~ $tag_pattern ]]; then
		printf '::error::refusing non-canonical core tag: %s\n' "$tag" >&2
		return 1
	fi
	if [[ "$expected_sha" == *[$'\r\n']* || ! "$expected_sha" =~ $sha_pattern ]]; then
		printf '::error::expected commit SHA is invalid: %s\n' "$expected_sha" >&2
		return 1
	fi
}

# validate_poll_env verifies canonical decimal polling bounds and GITHUB_REPOSITORY presence.
validate_poll_env() {
	local poll_attempts="$1"
	local poll_interval="$2"
	local attempts_pattern='^([1-9]|10)$'
	local interval_pattern='^([0-9]|[1-5][0-9]|60)$'
	if [[ "$poll_attempts" == *[$'\r\n']* || ! "$poll_attempts" =~ $attempts_pattern ]]; then
		printf '::error::POLL_ATTEMPTS must be an integer between 1 and 10; got %s\n' \
			"$poll_attempts" >&2
		return 1
	fi
	if [[ "$poll_interval" == *[$'\r\n']* || ! "$poll_interval" =~ $interval_pattern ]]; then
		printf '::error::POLL_INTERVAL_SECONDS must be an integer between 0 and 60; got %s\n' \
			"$poll_interval" >&2
		return 1
	fi
	if [[ -z "${GITHUB_REPOSITORY:-}" ]]; then
		printf '::error::GITHUB_REPOSITORY is required.\n' >&2
		return 1
	fi
}

# verify_remote_tag ensures the remote tag exists, is unambiguous, and resolves to expected_sha.
verify_remote_tag() {
	local tag="$1"
	local expected_sha="$2"
	local remote_refs remote_sha
	local sha_pattern='^([0-9a-f]{40}|[0-9a-f]{64})$'
	if ! remote_refs="$(git ls-remote --exit-code origin \
		"refs/tags/${tag}" "refs/tags/${tag}^{}")"; then
		printf '::error::release tag %s no longer exists on the remote.\n' "$tag" >&2
		return 1
	fi
	if ! remote_sha="$(awk \
		-v direct="refs/tags/${tag}" \
		-v peeled="refs/tags/${tag}^{}" '
			{ sub(/\r$/, "") }
			$2 == direct { direct_sha = $1; direct_count++ }
			$2 == peeled { peeled_sha = $1; peeled_count++ }
			END {
				if (direct_count != 1 || peeled_count > 1) exit 1
				print (peeled_count == 1 ? peeled_sha : direct_sha)
			}
		' <<<"$remote_refs")"; then
		printf '::error::release tag %s remote identity is ambiguous.\n' "$tag" >&2
		return 1
	fi
	remote_sha="${remote_sha%$'\r'}"
	if [[ ! "$remote_sha" =~ $sha_pattern || "$remote_sha" != "$expected_sha" ]]; then
		printf '::error::release tag %s no longer resolves to the event commit (got %s, want %s).\n' \
			"$tag" "$remote_sha" "$expected_sha" >&2
		return 1
	fi
}

# wait_for_release_state polls GitHub up to max_attempts for the release page and prints draft or public.
wait_for_release_state() {
	local tag="$1"
	local max_attempts="$2"
	local interval="$3"
	local attempt state="" status=0
	for ((attempt = 1; attempt <= max_attempts; attempt++)); do
		status=0
		state="$(gh release view "$tag" --repo "$GITHUB_REPOSITORY" \
			--json tagName,isDraft \
			--jq '[.tagName, .isDraft] | @tsv')" || status=$?
		state="${state%$'\r'}"
		if ((status == 0)); then
			if [[ "$state" == "${tag}"$'\ttrue' ]]; then
				printf 'draft\n'
				return 0
			fi
			if [[ "$state" == "${tag}"$'\tfalse' ]]; then
				printf 'public\n'
				return 0
			fi
			printf '::error::unexpected release state for %s: %s\n' "$tag" "$state" >&2
			return 1
		fi
		if ((attempt < max_attempts)); then
			printf 'attempt %d/%d: release page for %s not ready yet; waiting %ss\n' \
				"$attempt" "$max_attempts" "$tag" "$interval" >&2
			if ((interval > 0)); then
				sleep "$interval"
			fi
		fi
	done
	printf '::error::release page for %s did not appear after %d attempts.\n' \
		"$tag" "$max_attempts" >&2
	return 1
}

# publish_if_draft publishes a draft core release with --latest=false, or notes that it is already public.
publish_if_draft() {
	local tag="$1"
	local page_state="$2"
	if [[ "$page_state" == "public" ]]; then
		printf 'release %s is already public; skipping edit.\n' "$tag"
		return 0
	fi
	if ! gh release edit "$tag" --repo "$GITHUB_REPOSITORY" \
		--verify-tag --draft=false --latest=false; then
		printf '::error::failed to publish draft release %s.\n' "$tag" >&2
		return 1
	fi
}

# verify_release_readback confirms the release is bound to tag, public, and immutable.
verify_release_readback() {
	local tag="$1"
	local state
	if ! state="$(gh release view "$tag" --repo "$GITHUB_REPOSITORY" \
		--json tagName,isDraft,isImmutable \
		--jq '[.tagName, .isDraft, .isImmutable] | @tsv')"; then
		printf '::error::failed to read back release %s.\n' "$tag" >&2
		return 1
	fi
	state="${state%$'\r'}"
	if [[ "$state" != "${tag}"$'\tfalse\ttrue' ]]; then
		printf "::error::release %s read-back mismatch: got '%s' (want tagName=%s, isDraft=false, isImmutable=true).\n" \
			"$tag" "$state" "$tag" >&2
		return 1
	fi
}

# verify_latest_is_root ensures releases/latest exists and names a canonical root release tag.
verify_latest_is_root() {
	local latest_out
	local root_tag_pattern='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
	if ! latest_out="$(gh api "repos/${GITHUB_REPOSITORY}/releases/latest" \
		--jq '.tag_name')"; then
		printf '::error::failed to read releases/latest for %s.\n' "$GITHUB_REPOSITORY" >&2
		return 1
	fi
	latest_out="${latest_out%$'\r'}"
	if [[ -z "$latest_out" || "$latest_out" == "null" ]]; then
		printf '::error::releases/latest returned an empty tag_name for %s.\n' \
			"$GITHUB_REPOSITORY" >&2
		return 1
	fi
	if [[ "$latest_out" == *[$'\r\n']* || ! "$latest_out" =~ $root_tag_pattern ]]; then
		printf '::error::releases/latest names %s; expected a root release tag vMAJOR.MINOR.PATCH.\n' \
			"$latest_out" >&2
		return 1
	fi
}

# main validates arguments, binds the remote tag, publishes the core draft page, and checks read-backs.
main() {
	if (($# != 2)); then
		usage
		return 1
	fi
	local tag="$1"
	local expected_sha="$2"
	local poll_attempts="${POLL_ATTEMPTS:-10}"
	local poll_interval="${POLL_INTERVAL_SECONDS:-15}"
	local page_state

	validate_release_args "$tag" "$expected_sha"
	validate_poll_env "$poll_attempts" "$poll_interval"
	verify_remote_tag "$tag" "$expected_sha"
	page_state="$(wait_for_release_state "$tag" "$poll_attempts" "$poll_interval")"
	verify_remote_tag "$tag" "$expected_sha"
	publish_if_draft "$tag" "$page_state"
	# Publication is irreversible. Report every independent postcondition
	# even when an earlier read fails, and retain any failure on exit.
	local failed=0
	verify_release_readback "$tag" || failed=1
	verify_remote_tag "$tag" "$expected_sha" || failed=1
	verify_latest_is_root || failed=1
	return "$failed"
}

main "$@"
