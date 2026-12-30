#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

# The verifier needs executable stand-ins even when a child Bash ignores exported functions.
if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
	tool="${0##*/}"
	{
		printf '%s' "$tool"
		printf '\t%s' "$@"
		printf '\n'
	} >>"${CALL_LOG:?expected a call log}" || exit 1
	[[ "${FAIL_TOOL:-}" != "$tool" ]] || exit 1
	exit 0
fi

# Check the verifier against the file under test independently of its command-line arguments.
check_publish_policy() {
	local workflow="${1:?expected a workflow file}"
	local image="${2:?expected an image}" source_sha="${3:?expected a SHA}" source_ref="${4:?expected a ref}"
	local file="${5:?expected a workflow file}" prefix="${6:?expected a tag prefix}"
	local expected_ref="refs/tags/${prefix}v1.2.3"
	local verifier="${repo_root:?}/scripts/ci/tiny-trainer-verify-image.sh" call_log="${suite_root:?}/calls"
	local -a verifier_env=(env PATH="$suite_root/bin:$PATH" CALL_LOG="$call_log")
	local tool
	check_workflow "$workflow" || return 1
	mkdir -p "$suite_root/bin" || return 1
	for tool in cosign gh; do
		cp "${BASH_SOURCE[0]}" "$suite_root/bin/$tool" || return 1
		chmod +x "$suite_root/bin/$tool" || return 1
	done
	"${verifier_env[@]}" bash "$verifier" "$image" plurano/golusoris "$source_sha" "$source_ref" "$file" "$prefix" || return 1

	require_literal "$call_log" \
		$'cosign\tverify' \
		$'--certificate-identity\t'"https://github.com/plurano/golusoris/.github/workflows/${workflow##*/}@$expected_ref" \
		$'--certificate-github-workflow-sha\tbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb' \
		'--bundle-from-oci' || return 1
	if (($# > 6)); then
		require_literal "$call_log" "${7:?expected a signer workflow}" || return 1
	fi
	require_literal "$call_log" \
		$'--source-ref\t'"$expected_ref" \
		$'--predicate-type\thttps://slsa.dev/provenance/v1' \
		$'--predicate-type\thttps://spdx.dev/Document/v2.3' || return 1
	if (($(grep -c '^gh' "$call_log") != 2)); then
		printf 'expected provenance and SBOM verification calls\n' >&2
		return 1
	fi

	expect_failure "${verifier_env[@]}" bash "$verifier" \
		"$image" plurano/golusoris "$source_sha" refs/heads/main "$file" "$prefix" || return 1
	for tool in cosign gh; do
		expect_failure "${verifier_env[@]}" FAIL_TOOL="$tool" bash "$verifier" \
			"$image" plurano/golusoris "$source_sha" "$source_ref" "$file" "$prefix" || return 1
	done
}

# Both images must use the same release controls.
check_publish_literals() {
	local path="${1:?expected a workflow file}"
	local -a literals=(
		"artifact-metadata: write"
		"ref: \${{ github.sha }}"
		"\"\$REF_TYPE\" != tag"
		"\"\$FULL_REF\" != \"refs/tags/\$expected_tag\""
		"checked_out_sha=\$(git rev-parse HEAD)"
		"push-by-digest=true"
		"docker buildx imagetools create -t \"\$IMAGE:\$VERSION\" \"\$IMAGE@\$digest\""
		"--config \"\$platform\""
		"docker pull --platform linux/amd64 \"\$IMAGE@\$digest\""
		"PUSHED_DIGEST: \${{ steps.push.outputs.digest }}"
		"platforms: linux/amd64,linux/arm64"
		"for platform in linux/amd64 linux/arm64; do"
		"v?\${COSIGN_VERSION//./\\\\.}(\\+dirty)?"
		"Generate SPDX SBOM"
	)
	require_literal "$path" "${literals[@]}"
}

# Step order check so unverified candidates are never tagged or signed before validation.
check_step_order() {
	local path="${1:?expected a workflow file}"
	shift
	local prev_name="workflow" prev_line=0 name line
	if (($# == 0)); then
		printf 'expected publish steps\n' >&2
		return 1
	fi
	for name in "$@"; do
		if [[ -z "$name" ]]; then
			printf 'expected a step name\n' >&2
			return 1
		fi
		line="$(grep -n -F "      - name: $name" "$path" | sed -n '1p' | cut -d: -f1)" || line=""
		if [[ -z "$line" ]] || ((line <= prev_line)); then
			printf '%s must order publish steps: %s before %s\n' \
				"$path" "$prev_name" "$name" >&2
			return 1
		fi
		prev_name="$name"
		prev_line="$line"
	done
}

# Only the publish job forbids loading a candidate before validation.
check_publish_job_shape() {
	local path="${1:?expected a workflow file}"
	local publish_job push_step
	publish_job="$(awk '
		/^  publish:/ { active = 1; next }
		active && /^  [a-z0-9_-]+:/ { exit }
		active { print }
	' "$path")" || return 1
	if (($# > 1)) && ! grep -Fxq "${2:?expected publish dependencies}" <<<"$publish_job"; then
		printf '%s publish must need contracts and publish-policy\n' "$path" >&2
		return 1
	fi
	if grep -Eq '^[[:space:]]+load:[[:space:]]*true' <<<"$publish_job"; then
		printf '%s publish job must not retain load: true\n' "$path" >&2
		return 1
	fi
	push_step="$(awk '
		/^      - name: Build and push multi-arch candidate by digest/ { active = 1; next }
		active && /^      - name:/ { exit }
		active { print }
	' "$path")" || return 1
	if [[ -z "$push_step" ]] || grep -Eq '^[[:space:]]+tags:' <<<"$push_step"; then
		printf '%s push step must not specify tags: before validation\n' "$path" >&2
		return 1
	fi
	check_step_order "$path" \
		"Select candidate digest" "Smoke exact publish candidate" \
		"Verify release identity of every platform" "Tag verified candidate" \
		"Verify immutable published image" "Sign image digest"
}

# Reuse and signing both depend on verified manifest identity.
check_manifest_identity() {
	local path="${1:?expected a workflow file}" step
	if (($(grep -Fc 'bash scripts/ci/tiny-trainer-verify-image.sh' "$path") != 1)); then
		printf '%s must verify trusted supply-chain identity after publication\n' "$path" >&2
		return 1
	fi
	if (($# > 1)) && ! grep -Fq "${2:?expected verifier arguments}" "$path"; then
		printf '%s must pass workflow filename and tag prefix to verifier script\n' "$path" >&2
		return 1
	fi
	if (($(grep -Fc 'tiny-trainer-manifest-identity.py' "$path") != 4)); then
		printf '%s must verify manifest identity before reuse and signing\n' "$path" >&2
		return 1
	fi
	if (($(grep -Fc -- '--index' "$path") < 2)); then
		printf '%s must validate multi-arch manifest list in both reuse and push paths\n' "$path" >&2
		return 1
	fi
	for step in 'Sign image digest' 'Attest build provenance' 'Attest SBOM' \
		'Smoke exact publish candidate' 'Verify release identity of every platform'; do
		require_unconditional_step "$path" "$step" || return 1
	done
}

# Legacy attachments and fixed registry owners break publication from forks.
check_publish_exclusions() {
	local path="${1:?expected a workflow file}" deprecated="${2:?expected a deprecated command}"
	if [[ ! -f "$path" || ! -s "$path" || ! -r "$path" ]]; then
		printf 'expected a nonempty workflow: %s\n' "$path" >&2
		return 1
	fi
	if grep -Fq "$deprecated" "$path"; then
		printf '%s uses deprecated Cosign SBOM attachments\n' "$path" >&2
		return 1
	fi
	if grep -Eq 'ghcr\.io/[A-Za-z0-9]' "$path"; then
		printf '%s must derive repository dynamically instead of hardcoding namespace\n' "$path" >&2
		return 1
	fi
}

# Use the caller's full policy so each mutation also exercises suite-specific constraints.
check_publish_mutations() {
	local workflow="${1:?expected a workflow file}" copy="${suite_root:?}/without-permission.yml"
	sed '/artifact-metadata: write/d' "$workflow" >"$copy" || return 1
	expect_failure check_workflow "$copy" || return 1

	copy="$suite_root/without-config.yml"
	sed '/--config/d' "$workflow" >"$copy" || return 1
	expect_failure_msg "--config \"\$platform\"" check_workflow "$copy" || return 1

	copy="$suite_root/conditional-smoke.yml"
	awk '{ print } /- name: Smoke exact publish candidate/ { print "        if: steps.existing.outputs.exists != \047true\047" }' \
		"$workflow" >"$copy" || return 1
	expect_failure_msg 'must run Smoke exact publish candidate on new and resumed publication' \
		check_workflow "$copy" || return 1

	copy="$suite_root/with-load-true.yml"
	awk '{ print } /name: Build and push multi-arch candidate by digest/ { print "          load: true" }' \
		"$workflow" >"$copy" || return 1
	expect_failure_msg 'publish job must not retain load: true' check_workflow "$copy" || return 1

	copy="$suite_root/without-push-by-digest.yml"
	sed 's/push-by-digest=true/push-by-digest=false/' "$workflow" >"$copy" || return 1
	expect_failure_msg 'push-by-digest=true' check_workflow "$copy" || return 1

	copy="$suite_root/tag-before-identity.yml"
	awk '
		/^      - name: Tag verified candidate/ { in_tag = 1 }
		in_tag && /^      - name:/ && !/^      - name: Tag verified candidate/ { in_tag = 0 }
		in_tag { tag_block = tag_block $0 "\n"; next }
		{ lines[++n] = $0 }
		END {
			for (i = 1; i <= n; i++) {
				if (lines[i] ~ /^      - name: Verify release identity of every platform/) {
					printf "%s", tag_block
				}
				print lines[i]
			}
		}
	' "$workflow" >"$copy" || return 1
	expect_failure_msg 'must order publish steps' check_workflow "$copy" || return 1

	copy="$suite_root/amd64-only-identity.yml"
	sed 's#for platform in linux/amd64 linux/arm64; do#for platform in linux/amd64; do#' \
		"$workflow" >"$copy" || return 1
	expect_failure_msg 'linux/amd64 linux/arm64' check_workflow "$copy"
}
