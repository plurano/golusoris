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
	require_literal "$call_log" \
		$'--source-ref\t'"$expected_ref" \
		$'--predicate-type\thttps://slsa.dev/provenance/v1' \
		$'--predicate-type\thttps://spdx.dev/Document/v2.3' || return 1
	check_attestation_calls "$call_log" "$source_sha" "$file" || return 1
	cp "$call_log" "$suite_root/extra-call" || return 1
	printf 'gh\tattestation\tverify\n' >>"$suite_root/extra-call" || return 1
	expect_failure_msg 'expected provenance and SBOM verification calls' \
		check_attestation_calls "$suite_root/extra-call" "$source_sha" "$file" || return 1
	check_attestation_mutations "$verifier" "$image" "$source_sha" "$source_ref" "$file" "$prefix" || return 1

	expect_failure "${verifier_env[@]}" bash "$verifier" \
		"$image" plurano/golusoris "$source_sha" refs/heads/main "$file" "$prefix" || return 1
	for tool in cosign gh; do
		expect_failure "${verifier_env[@]}" FAIL_TOOL="$tool" bash "$verifier" \
			"$image" plurano/golusoris "$source_sha" "$source_ref" "$file" "$prefix" || return 1
	done
}

# One predicate verified without its source or signer would accept a foreign attestation.
check_attestation_calls() {
	local call_log="${1:?expected a call log}" source_sha="${2:?expected a SHA}"
	local file="${3:?expected a workflow file}" literal
	if (($(grep -c '^gh' "$call_log") != 2)); then
		printf 'expected provenance and SBOM verification calls\n' >&2
		return 1
	fi
	for literal in $'--source-digest\t'"$source_sha" \
		$'--signer-workflow\tplurano/golusoris/.github/workflows/'"$file"; do
		if (($(grep '^gh' "$call_log" | grep -Fc -- "$literal") != 2)); then
			printf 'both attestation checks must pass %s\n' "$literal" >&2
			return 1
		fi
	done
}

# Both predicates share one command, so only the targeted iteration may lose the flag.
check_attestation_mutations() {
	local verifier="${1:?expected a verifier}" image="$2" source_sha="$3" source_ref="$4" file="$5" prefix="$6"
	local flag predicate copy log
	for flag in --source-digest --signer-workflow; do
		for predicate in slsa spdx; do
			copy="$suite_root/$predicate-without-${flag#--}.sh"
			log="$copy.calls"
			awk -v flag="$flag" -v predicate="$predicate" '
				/^[[:space:]]+gh attestation verify / {
					print "if [[ $predicate == https://" predicate ".dev/* ]]; then"
					active = 1
				}
				active && /^done$/ { print "else"; printf "%s", original; print "fi"; active = 0 }
				active { original = original $0 ORS; if ($1 == flag) next }
				{ print }
			' "$verifier" >"$copy" || return 1
			env PATH="$suite_root/bin:$PATH" CALL_LOG="$log" bash "$copy" \
				"$image" plurano/golusoris "$source_sha" "$source_ref" "$file" "$prefix" || return 1
			expect_failure_msg "both attestation checks must pass $flag" \
				check_attestation_calls "$log" "$source_sha" "$file" || return 1
		done
	done
}

# Both images must use the same release controls.
check_publish_literals() {
	local path="${1:?expected a workflow file}"
	local -a literals=(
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

# Print the publish job alone, so a control in another job cannot stand in for a missing one.
publish_job_block() {
	awk '
		/^  publish:/ { active = 1; next }
		active && /^  [^ #]/ { exit }
		active { print }
	' "${1:?expected a workflow file}"
}

# The environment, the enable switch and the tag prefix bind a release to its own protected settings.
check_publish_release() {
	local path="${1:?expected a workflow file}" environment="${2:?expected an environment}"
	local variable="${3:?expected an enable variable}" prefix="${4:?expected a tag prefix}"
	local job line
	job="$(publish_job_block "$path")" || return 1
	for line in "    environment: $environment" \
		'    needs: [contracts, publish-policy]' \
		'      contents: read' \
		'      packages: write' \
		'      id-token: write' \
		'      attestations: write' \
		'      artifact-metadata: write'; do
		if ! grep -Fxq -- "$line" <<<"$job"; then
			printf '%s publish job lacks required control: %s\n' "$path" "${line#"${line%%[! ]*}"}" >&2
			return 1
		fi
	done
	require_literal "$path" \
		"PUBLISH_ENABLED: \${{ vars.$variable }}" \
		"- '${prefix}v*.*.*'" \
		"version=\${REF_NAME#$prefix}" \
		"expected_tag=\"$prefix\$version\"" || return 1
	require_unconditional_step "$path" 'Verify published supply-chain identity'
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
	publish_job="$(publish_job_block "$path")" || return 1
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
	local path="${1:?expected a workflow file}" arguments="${2:?expected verifier arguments}" step
	if (($(grep -Fc 'bash scripts/ci/tiny-trainer-verify-image.sh' "$path") != 1)); then
		printf '%s must verify trusted supply-chain identity after publication\n' "$path" >&2
		return 1
	fi
	if ! grep -Fq -- "$arguments" "$path"; then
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

# A release bound to another environment, switch, tag or caller must be refused.
check_release_mutations() {
	local workflow="${1:?expected a workflow file}" copy permission job key
	# A permission granted to another job cannot authorize publication.
	for permission in 'contents: read' 'packages: write' 'id-token: write' \
		'attestations: write' 'artifact-metadata: write'; do
		copy="${suite_root:?}/without-${permission%%:*}.yml"
		awk -v line="      $permission" '
			/^  [^ #]/ { on = ($0 ~ /^  publish:/) }
			!(on && $0 == line)
		' "$workflow" >"$copy" || return 1
		expect_failure_msg "publish job lacks required control: $permission" check_workflow "$copy" || return 1
	done

	for job in extra Extra _extra-2; do
		copy="$suite_root/permission-in-$job.yml"
		cp "$suite_root/without-packages.yml" "$copy" || return 1
		printf '%s\n' "  $job:" '    permissions:' '      packages: write' \
			'    runs-on: ubuntu-latest' '    steps:' '      - run: echo extra' >>"$copy" || return 1
		expect_failure_msg 'publish job lacks required control: packages: write' check_workflow "$copy" || return 1
	done

	copy="$suite_root/without-contracts.yml"
	sed 's/needs: \[contracts, publish-policy\]/needs: [publish-policy]/' "$workflow" >"$copy" || return 1
	expect_failure_msg 'needs: [contracts, publish-policy]' check_workflow "$copy" || return 1

	copy="$suite_root/without-environment.yml"
	sed '/^    environment: /d' "$workflow" >"$copy" || return 1
	expect_failure_msg 'environment: ' check_workflow "$copy" || return 1

	copy="$suite_root/foreign-switch.yml"
	sed 's/vars\.TINY_[A-Z_]*_ENABLED/vars.OTHER_ENABLED/' "$workflow" >"$copy" || return 1
	expect_failure_msg 'PUBLISH_ENABLED: ' check_workflow "$copy" || return 1

	copy="$suite_root/foreign-tag.yml"
	sed 's/^\( *expected_tag="\)tiny-/\1other-/' "$workflow" >"$copy" || return 1
	expect_failure_msg 'expected_tag=' check_workflow "$copy" || return 1

	copy="$suite_root/foreign-trigger.yml"
	sed "s/^\( *- '\)tiny-\([a-z-]*v\*\)/\1other-\2/" "$workflow" >"$copy" || return 1
	expect_failure_msg "v*.*.*'" check_workflow "$copy" || return 1

	copy="$suite_root/foreign-version.yml"
	sed 's/REF_NAME#tiny-/REF_NAME#other-/' "$workflow" >"$copy" || return 1
	expect_failure_msg 'version=' check_workflow "$copy" || return 1

	copy="$suite_root/bad-verifier-prefix.yml"
	sed 's/^\( *tiny-[a-z-]*\.yml \)tiny-[a-z-]*-$/\1bad-prefix-/' "$workflow" >"$copy" || return 1
	expect_failure_msg 'must pass workflow filename and tag prefix' check_workflow "$copy" || return 1

	for key in 'if: always()' 'continue-on-error: true'; do
		copy="$suite_root/identity-${key%%:*}.yml"
		awk -v key="        $key" '{ print } /- name: Verify published supply-chain identity/ { print key }' \
			"$workflow" >"$copy" || return 1
		expect_failure_msg 'must run Verify published supply-chain identity on new and resumed publication' \
			check_workflow "$copy" || return 1
	done
}

# Use the caller's full policy so each mutation also exercises suite-specific constraints.
check_publish_mutations() {
	local workflow="${1:?expected a workflow file}" copy
	check_release_mutations "$workflow" || return 1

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
