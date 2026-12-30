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
	if ! { candidate_step="$(grep -A 10 'name: Smoke exact publish candidate' "$path")" && grep -Fq 'SIDECAR_SKIP_BUILD: '"'1'" <<<"$candidate_step"; }; then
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

# Workflow policy check so release pipelines cannot bypass required supply-chain controls.
check_workflow_literals() {
	local path="$1"
	local -a literals=(
		"environment: tiny-litert-sidecar-publish"
		"vars.TINY_LITERT_SIDECAR_PUBLISH_ENABLED"
		"attestations: write"
		"contents: read"
		"id-token: write"
		"packages: write"
		"- 'tiny-litert-sidecar-v*.*.*'"
		"version=\${REF_NAME#tiny-litert-sidecar-}"
		"expected_tag=\"tiny-litert-sidecar-\$version\""
	)
	require_literal "$path" "${literals[@]}" || return 1
	check_publish_literals "$path" || return 1
	check_publish_exclusions "$path" 'cosign attach sbom'
}

# Refuse a sidecar workflow that drops, reorders or conditions an audit, verification or signing step.
check_workflow() {
	local path="$1"
	check_workflow_literals "$path" || return 1
	check_publish_job_shape "$path" '    needs: [contracts, publish-policy]' || return 1
	check_contracts_pillow "$path" || return 1
	check_smoke_skips_build "$path" || return 1
	check_manifest_identity "$path" 'tiny-litert-sidecar-image.yml tiny-litert-sidecar-' || return 1
	require_unconditional_step "$path" 'Verify published supply-chain identity'
}

workflow="$repo_root/.github/workflows/tiny-litert-sidecar-image.yml"
image="ghcr.io/plurano/tiny-litert-sidecar@sha256:$(printf 'a%.0s' {1..64})"
source_sha="$(printf 'b%.0s' {1..40})"
source_ref='refs/tags/tiny-litert-sidecar-v1.2.3'
call_log="$suite_root/calls"
check_publish_policy "$workflow" "$image" "$source_sha" "$source_ref" tiny-litert-sidecar-image.yml tiny-litert-sidecar- \
	$'--signer-workflow\tplurano/golusoris/.github/workflows/tiny-litert-sidecar-image.yml'

expect_failure env PATH="$suite_root/bin:$PATH" CALL_LOG="$call_log" \
	bash "$repo_root/scripts/ci/tiny-trainer-verify-image.sh" \
	"$image" plurano/golusoris "$source_sha" refs/tags/tiny-trainers-v1.2.3 \
	tiny-litert-sidecar-image.yml tiny-litert-sidecar-
expect_failure env PATH="$suite_root/bin:$PATH" CALL_LOG="$call_log" \
	bash "$repo_root/scripts/ci/tiny-trainer-verify-image.sh" \
	"$image" plurano/golusoris "$source_sha" "$source_ref" \
	tiny-litert-sidecar-image.yml untrusted-prefix-

# Planted negatives on mutated workflow copies
without_contracts="$suite_root/without-contracts.yml"
sed 's/needs: \[contracts, publish-policy\]/needs: [publish-policy]/' "$workflow" >"$without_contracts"
expect_failure_msg 'publish must need contracts' check_workflow "$without_contracts"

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

without_environment="$suite_root/without-environment.yml"
sed '/environment: tiny-litert-sidecar-publish/d' "$workflow" >"$without_environment"
expect_failure check_workflow "$without_environment"

conditional_sign="$suite_root/conditional-sign.yml"
awk '{ print } /name: Sign image digest/ { print "        if: always()" }' "$workflow" >"$conditional_sign"
expect_failure check_workflow "$conditional_sign"

bad_verifier_prefix="$suite_root/bad-verifier-prefix.yml"
sed 's/tiny-litert-sidecar-image.yml tiny-litert-sidecar-/tiny-litert-sidecar-image.yml bad-prefix-/' \
	"$workflow" >"$bad_verifier_prefix"
expect_failure check_workflow "$bad_verifier_prefix"

check_publish_mutations "$workflow"

without_smoke="$suite_root/without-smoke.yml"
awk '/name: Smoke exact publish candidate/ { skip = NR + 4 } NR > skip' "$workflow" >"$without_smoke"
expect_failure check_workflow "$without_smoke"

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
