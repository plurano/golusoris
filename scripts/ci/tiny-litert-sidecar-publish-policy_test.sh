#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

# Sidecar releases must retain the Pillow waiver check even when publication resumes.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root

# shellcheck source=scripts/ci/lib/policy-test.sh
. "$repo_root/scripts/ci/lib/policy-test.sh"
# shellcheck source=scripts/ci/lib/publish-policy.sh
. "$repo_root/scripts/ci/lib/publish-policy.sh"
policy_suite_init "tiny-litert-sidecar-publish-policy"

# Smoke skip-build check so tests validate the exact pulled candidate without rebuilding.
check_smoke_skips_build() {
	local path="$1"
	local candidate_step
	if ! { candidate_step="$(grep -A 10 "name: $smoke_step" "$path")" && grep -Fq 'SIDECAR_SKIP_BUILD: '"'1'" <<<"$candidate_step"; }; then
		printf '%s must set SIDECAR_SKIP_BUILD=1 when smoking publish candidate\n' "$path" >&2
		return 1
	fi
}

# The Pillow waiver holds only while tracked Python avoids ImageMath, so the released revision is checked.
# tiny-trainer-locks-policy_test.sh covers the audit steps and the job-level conditions.
check_contracts_pillow() {
	local path="$1" contracts
	local step=$'      - name: Check the Pillow exception against tracked Python code\n        shell: bash\n        run: bash scripts/ci/pillow-vex-exception.sh\n      - '
	# Blank lines and comments do not end a step, so they go before matching up to the next step.
	contracts="$(awk '/^  [^ #]/ { on = ($0 == "  contracts:") } on && !/^[[:space:]]*(#|$)/' "$path")"
	if [[ "$contracts" != *"$step"* ]]; then
		printf '%s contracts must check the Pillow exception unconditionally\n' "$path" >&2
		return 1
	fi
}

# Refuse a sidecar workflow that drops, reorders or conditions an audit, verification or signing step.
check_workflow() {
	local path="$1"
	check_publish_workflow "$path" || return 1
	check_contracts_pillow "$path" || return 1
	check_smoke_skips_build "$path"
}

publish_fixture tiny-litert-sidecar-image.yml tiny-litert-sidecar- \
	tiny-litert-sidecar-publish TINY_LITERT_SIDECAR_PUBLISH_ENABLED tiny-litert-sidecar refs/tags/tiny-trainers-v1.2.3
run_publish_suite

# Planted negatives on mutated workflow copies
without_pillow="$suite_root/without-pillow.yml"
sed '/pillow-vex-exception.sh/d' "$workflow" >"$without_pillow"
expect_failure_msg 'contracts must check the Pillow exception' check_workflow "$without_pillow"

for key in 'if: false' 'continue-on-error: true'; do
	conditional_pillow="$suite_root/conditional-pillow.yml"
	awk -v key="        $key" '{ print } /pillow-vex-exception.sh/ { print key }' \
		"$workflow" >"$conditional_pillow"
	expect_failure_msg 'contracts must check the Pillow exception' check_workflow "$conditional_pillow"
	awk -v key="        $key" '{ print } /pillow-vex-exception.sh/ { print "\n      # A comment."; print key }' \
		"$workflow" >"$conditional_pillow"
	expect_failure_msg 'contracts must check the Pillow exception' check_workflow "$conditional_pillow"
done

without_skip="$suite_root/without-skip.yml"
sed '/SIDECAR_SKIP_BUILD:/d' "$workflow" >"$without_skip"
expect_failure_msg 'must set SIDECAR_SKIP_BUILD=1' check_workflow "$without_skip"

with_hardcoded_repo="$suite_root/with-hardcoded-repo.yml"
# shellcheck disable=SC2016 # The planted line keeps $GITHUB_ENV literal.
sed 's/echo "IMAGE_REPO=.*/echo "IMAGE_REPO=ghcr.io\/golusoris\/tiny-litert-sidecar" >> "$GITHUB_ENV"/' \
	"$workflow" >"$with_hardcoded_repo"
expect_failure check_workflow "$with_hardcoded_repo"

with_hardcoded_plurano_repo="$suite_root/with-hardcoded-plurano-repo.yml"
# shellcheck disable=SC2016 # The planted line keeps $GITHUB_ENV literal.
sed 's/echo "IMAGE_REPO=.*/echo "IMAGE_REPO=ghcr.io\/plurano\/tiny-litert-sidecar" >> "$GITHUB_ENV"/' \
	"$workflow" >"$with_hardcoded_plurano_repo"
expect_failure check_workflow "$with_hardcoded_plurano_repo"

printf 'tiny litert sidecar publication policy tests passed\n'
