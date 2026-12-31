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
	local path="$1" job candidate_step
	job="$(publish_job_block "$path")" || return 1
	candidate_step="$(policy_step_block - "$smoke_step" <<<"$job")" || return 1
	if ! grep -Fxq "          SIDECAR_SKIP_BUILD: '1'" <<<"$candidate_step"; then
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

readonly publish_title='litert sidecar'
readonly publish_group='tiny-litert-sidecar-publish'
expected_image_settings() {
	printf '%s\n' '    env:' '      IMAGE_NAME: tiny-litert-sidecar'
}

# Only the sidecar has Go and uv steps between the pins and the mirror.
expected_image_setup() {
	expected_pins || return 1
	printf '%s\n' '      - uses: ./.github/actions/setup-go' \
		'      - name: Install uv' '        uses: astral-sh/setup-uv'
	expected_mirror
}

publish_fixture tiny-litert-sidecar-image.yml tiny-litert-sidecar- \
	tiny-litert-sidecar-publish TINY_LITERT_SIDECAR_PUBLISH_ENABLED tiny-litert-sidecar refs/tags/tiny-trainers-v1.2.3
run_publish_suite

# Planted negatives on mutated workflow copies
without_pillow="$suite_root/without-pillow.yml"
pillow_error='contracts must check the Pillow exception unconditionally'
sed '/pillow-vex-exception.sh/d' "$workflow" >"$without_pillow"
expect_failure_msg --exact "$without_pillow $pillow_error" check_workflow "$without_pillow"

for key in 'if: false' 'continue-on-error: true'; do
	conditional_pillow="$suite_root/conditional-pillow.yml"
	awk -v key="        $key" '{ print } /pillow-vex-exception.sh/ { print key }' \
		"$workflow" >"$conditional_pillow"
	expect_failure_msg --exact "$conditional_pillow $pillow_error" check_workflow "$conditional_pillow"
	awk -v key="        $key" '{ print } /pillow-vex-exception.sh/ { print "\n      # A comment."; print key }' \
		"$workflow" >"$conditional_pillow"
	expect_failure_msg --exact "$conditional_pillow $pillow_error" check_workflow "$conditional_pillow"
done

for fault in missing disabled commented moved; do
	skip_copy="$suite_root/skip-$fault.yml"
	awk -v fault="$fault" '
		/SIDECAR_SKIP_BUILD:/ {
			if (fault == "disabled") { sub(/1/, "0"); print }
			if (fault == "commented") print "#" $0
			if (fault == "moved") pending = $0
			next
		}
		{ print }
		pending && /^        env:$/ { print pending; pending = "" }
		END { if (pending) exit 1 }
	' "$workflow" >"$skip_copy"
	expect_failure_msg --exact "$skip_copy must set SIDECAR_SKIP_BUILD=1 when smoking publish candidate" \
		check_workflow "$skip_copy"
done

printf 'tiny litert sidecar publication policy tests passed\n'
