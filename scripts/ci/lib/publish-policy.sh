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

readonly smoke_step='Smoke exact publish candidate'
readonly platform_step='Verify release identity of every platform'
readonly sign_step='Sign image digest'
readonly identity_step='Verify published supply-chain identity'
readonly push_step='Build and push multi-arch candidate by digest'
readonly verifier_command='bash scripts/ci/tiny-trainer-verify-image.sh'

readonly publish_literal_floor=17
# Include image-specific trigger and version bindings alongside common publication controls.
publish_literals() {
	printf '%s\n' \
		"ref: \${{ github.sha }}" \
		"\"\$REF_TYPE\" != tag" \
		"\"\$FULL_REF\" != \"refs/tags/\$expected_tag\"" \
		"checked_out_sha=\$(git rev-parse HEAD)" \
		"push-by-digest=true" \
		"docker buildx imagetools create -t \"\$IMAGE:\$VERSION\" \"\$IMAGE@\$digest\"" \
		"--config \"\$platform\"" \
		"docker pull --platform linux/amd64 \"\$IMAGE@\$digest\"" \
		"PUSHED_DIGEST: \${{ steps.push.outputs.digest }}" \
		"platforms: linux/amd64,linux/arm64" \
		"for platform in linux/amd64 linux/arm64; do" \
		"v?\${COSIGN_VERSION//./\\\\.}(\\+dirty)?" \
		"Generate SPDX SBOM" \
		"PUBLISH_ENABLED: \${{ vars.$enable_variable }}" \
		"- '${tag_prefix}v*.*.*'" \
		"version=\${REF_NAME#$tag_prefix}" \
		"expected_tag=\"$tag_prefix\$version\""
}

readonly call_literal_floor=7
# Match complete argument pairs in the tab-separated records from the stand-ins.
call_literals() {
	local expected_ref="refs/tags/${tag_prefix}v1.2.3"
	printf '%s\n' \
		$'cosign\tverify' \
		$'--certificate-identity\t'"https://github.com/plurano/golusoris/.github/workflows/$workflow_file@$expected_ref" \
		$'--certificate-github-workflow-sha\t'"$source_sha" \
		'--bundle-from-oci' \
		$'--source-ref\t'"$expected_ref" \
		$'--predicate-type\thttps://slsa.dev/provenance/v1' \
		$'--predicate-type\thttps://spdx.dev/Document/v2.3'
}

readonly attestation_literal_floor=2
# Each predicate needs both bindings, even when the other invocation is correct.
attestation_literals() {
	printf '%s\n' \
		$'--source-digest\t'"$source_sha" \
		$'--signer-workflow\tplurano/golusoris/.github/workflows/'"$workflow_file"
}

readonly release_control_floor=7
# Keep indentation so a comment or a control in a different scope cannot satisfy the rule.
release_controls() {
	printf '%s\n' \
		"    environment: $publish_environment" \
		'    needs: [contracts, publish-policy]' \
		'      contents: read' \
		'      packages: write' \
		'      id-token: write' \
		'      attestations: write' \
		'      artifact-metadata: write'
}

readonly ordered_step_floor=6
# Validation must finish before the candidate is tagged and signed.
ordered_steps() {
	printf '%s\n' \
		'Select candidate digest' \
		"$smoke_step" \
		"$platform_step" \
		'Tag verified candidate' \
		'Verify immutable published image' \
		"$sign_step"
}

readonly unconditional_step_floor=6
# Both resumed and new releases need these steps.
unconditional_steps() {
	printf '%s\n' \
		"$sign_step" \
		'Attest build provenance' \
		'Attest SBOM' \
		"$smoke_step" \
		"$platform_step" \
		"$identity_step"
}

readonly required_count_floor=3 exact_rule_floor=2 occurrence_floor=7
# Each row gives the comparison, boundary and literal counted per workflow line.
required_counts() {
	printf '%s\n' \
		"exact|1|$verifier_command" \
		'exact|4|tiny-trainer-manifest-identity.py' \
		'minimum|2|--index'
}

# Read literal rows verbatim, including leading dashes, tabs and shell escapes.
check_literal_table() {
	local path="$1" rows literal
	rows="$("$2")" || return 1
	while IFS= read -r literal; do
		require_literal "$path" "$literal" || return 1
	done <<<"$rows"
}

# Reject missing or commented controls in the publish job even if another job grants them.
check_publish_release() {
	local path="${1:?expected a workflow file}" job line rows
	job="$(publish_job_block "$path")" || return 1
	rows="$(release_controls)" || return 1
	while IFS= read -r line; do
		if ! grep -Fxq -- "$line" <<<"$job"; then
			printf '%s publish job lacks required control: %s\n' "$path" "${line#"${line%%[! ]*}"}" >&2
			return 1
		fi
	done <<<"$rows"
}

# A missing step and an early tag must both identify the broken ordering edge.
check_publish_order() {
	local path="$1" rows step
	rows="$(ordered_steps)" || return 1
	set --
	while IFS= read -r step; do
		set -- "$@" "$step"
	done <<<"$rows"
	check_step_order "$path" "$@"
}

# Only the publish job forbids loading a candidate before validation.
check_publish_job_shape() {
	local path="${1:?expected a workflow file}" job push
	job="$(publish_job_block "$path")" || return 1
	if grep -Eq '^    continue-on-error[[:space:]]*:' <<<"$job"; then
		printf '%s publish job must not set continue-on-error\n' "$path" >&2
		return 1
	fi
	if grep -Eq '^[[:space:]]+load:[[:space:]]*true' <<<"$job"; then
		printf '%s publish job must not retain load: true\n' "$path" >&2
		return 1
	fi
	push="$(policy_step_block - "$push_step" <<<"$job")" || return 1
	if [[ -z "$push" ]] || grep -Eq '^[[:space:]]+tags:' <<<"$push"; then
		printf '%s push step must not specify tags: before validation\n' "$path" >&2
		return 1
	fi
	check_publish_order "$path"
}

# Compare the whole step so no shell, input, wrapper or trailing command can mask verifier failure.
check_identity_run() {
	local path="$1" job actual expected
	job="$(publish_job_block "$path")" || return 1
	actual="$(policy_step_block - "$identity_step" <<<"$job")" || return 1
	expected="$(printf '%s\n' \
		'        shell: bash' \
		'        env:' \
		"          GH_TOKEN: \${{ secrets.GITHUB_TOKEN }}" \
		"          IMAGE: \${{ env.IMAGE_REPO }}@\${{ steps.image.outputs.digest }}" \
		"          SOURCE_REF: \${{ github.ref }}" \
		"          SOURCE_REPOSITORY: \${{ github.repository }}" \
		"          SOURCE_SHA: \${{ github.sha }}" \
		'        run: |' \
		'          set -euo pipefail' \
		"          $verifier_command \\" \
		"            \"\$IMAGE\" \"\$SOURCE_REPOSITORY\" \"\$SOURCE_SHA\" \"\$SOURCE_REF\" \\" \
		"            $workflow_file $tag_prefix")" || return 1
	if [[ "$actual" != "$expected" ]]; then
		printf '%s must run %s exactly with %s %s\n' "$path" "$identity_step" "$workflow_file" "$tag_prefix" >&2
		return 1
	fi
}

# Check exact invocation counts and lower bounds independently of overlapping arguments.
check_required_counts() {
	local path="$1" rows kind limit literal count
	rows="$(required_counts)" || return 1
	while IFS='|' read -r kind limit literal; do
		count="$(grep -Fc -- "$literal" "$path")" || [[ $? == 1 ]] || return 1
		if ((count < limit)) || [[ "$kind" == exact && "$count" != "$limit" ]]; then
			printf '%s requires %s count %s for %s, got %s\n' "$path" "$kind" "$limit" "$literal" "$count" >&2
			return 1
		fi
	done <<<"$rows"
}

# Check each required step separately so a renamed step cannot disappear from the policy.
check_unconditional_steps() {
	local path="$1" rows step
	rows="$(unconditional_steps)" || return 1
	while IFS= read -r step; do
		require_unconditional_step "$path" "$step" || return 1
	done <<<"$rows"
}

# Reuse and signing both depend on verified manifest identity.
check_manifest_identity() {
	local path="${1:?expected a workflow file}"
	check_required_counts "$path" || return 1
	check_unconditional_steps "$path" || return 1
	check_identity_run "$path"
}

# Keep each table large enough to catch a deletion shared by a check and its fault generator.
check_table_floor() {
	local table="$1" floor="$2" rows count
	rows="$("$table")" || return 1
	count="$(awk 'NF && !seen[$0]++ { n++ } END { print n+0 }' <<<"$rows")" || return 1
	if ((count < floor)); then
		printf '%s has %s distinct entries, expected at least %s\n' "$table" "$count" "$floor" >&2
		case "$table" in
			ordered_steps|unconditional_steps|release_controls)
				publish_job_block "$workflow" | awk -v table="$table" -v rows="$rows" '
					BEGIN { n = split(rows, a, "\n"); for (i = 1; i <= n; i++) seen[a[i]] = 1 }
					/^    permissions:/ { permissions = 1; next }
					/^    [^ ]/ { permissions = 0 }
					/^        id: push$/ { after_push = 1 }
					table == "release_controls" && (permissions || /^    (environment|needs):/) && NF && !seen[$0] { print $0 }
					after_push && sub(/^      - name: /, "") { step = $0; skip = 0 }
					table == "ordered_steps" && step && /^        (id|if|shell):/ {
						if (!seen[step]) print step
						step = ""
					}
					table == "ordered_steps" && /run: cosign sign/ { exit }
					/^        (id|if):/ { skip = 1 }
					table == "unconditional_steps" && step && !skip && (/^        uses:/ || /docker pull |for platform in |run: cosign sign|bash scripts\/ci\/.*verify-image/) {
						if (!seen[step]) print step
						step = ""
					}
					table == "unconditional_steps" && /bash scripts\/ci\/.*verify-image/ { exit }
				' >&2 || return 1 ;;
			call_literals|attestation_literals) cat "${suite_root:?}/calls" >&2 || return 1 ;;
		esac
		return 1
	fi
}

# Check the real inputs before editing copies or reusing the verifier log.
check_table_floors() {
	check_table_floor publish_literals "$publish_literal_floor" || return 1
	check_table_floor call_literals "$call_literal_floor" || return 1
	check_table_floor attestation_literals "$attestation_literal_floor" || return 1
	check_table_floor release_controls "$release_control_floor" || return 1
	check_table_floor ordered_steps "$ordered_step_floor" || return 1
	check_table_floor unconditional_steps "$unconditional_step_floor" || return 1
	check_table_floor required_counts "$required_count_floor" || return 1
	# A weaker boundary would otherwise change both the check and its generated faults.
	required_counts | awk -F '[|]' -v exact="$exact_rule_floor" -v total="$occurrence_floor" '
		$1 == "exact" { n++ }
		{ sum += $2 }
		END { exit (n < exact || sum < total) }
	' || {
		printf 'required_counts lost an exact rule or required occurrence\n' >&2
		return 1
	}
}

# Remove only the selected substring, even when arguments share a line or contain backslashes.
check_literal_mutations() {
	local path="$1" table="$2" check="$3" rows literal copy="$suite_root/without-literal"
	rows="$("$table")" || return 1
	while IFS= read -r literal; do
		LITERAL="$literal" awk '
			BEGIN { needle = ENVIRON["LITERAL"] }
			{ while ((pos = index($0, needle))) $0 = substr($0, 1, pos-1) substr($0, pos+length(needle)); print }
		' "$path" >"$copy" || return 1
		expect_failure_msg "lacks required publication control: $literal" "$check" "$copy" || return 1
		printf '%s\n' "$literal" >>"$suite_root/$table.checked" || return 1
	done <<<"$rows"
}

# A commented line still contains the original exact substring, as does a grant in a sibling job.
check_release_mutations() {
	local workflow="${1:?expected a workflow file}" rows line job message copy="$suite_root/control.yml"
	rows="$(release_controls)" || return 1
	while IFS= read -r line; do
		awk -v line="$line" '
			/^  [^ #]/ { on = ($0 ~ /^  publish:/) }
			on && $0 == line { print "#" $0; next }
			{ print }
		' "$workflow" >"$copy" || return 1
		message="publish job lacks required control: ${line#"${line%%[! ]*}"}"
		expect_failure_msg "$message" check_workflow "$copy" || return 1
		for job in extra Extra _extra-2; do
			[[ "$line" == "      "* ]] || break
			cp "$copy" "$suite_root/sibling.yml" || return 1
			printf '%s\n' "  $job:" '    permissions:' "$line" \
				'    runs-on: ubuntu-latest' '    steps:' '      - run: echo extra' >>"$suite_root/sibling.yml" || return 1
			expect_failure_msg "$message" check_workflow "$suite_root/sibling.yml" || return 1
		done
		printf '%s\n' "$line" >>"$suite_root/release_controls.checked" || return 1
	done <<<"$rows"
}

# Drop a whole step or insert its block immediately before its predecessor.
mutate_step() {
	awk -v marker="      - name: $2" -v before="      - name: ${3:-}" '
		/^      - / { moving = ($0 == marker) }
		moving { block = block $0 ORS; next }
		{ lines[++n] = $0 }
		END {
			for (i = 1; i <= n; i++) {
				if (lines[i] == before) printf "%s", block
				print lines[i]
			}
		}
	' "$1"
}

# Check the order rule in isolation because deleting a step can also remove required commands.
check_order_mutations() {
	local path="$1" rows step prev=workflow copy="$suite_root/order.yml" message
	rows="$(ordered_steps)" || return 1
	while IFS= read -r step; do
		message="must order publish steps: $prev before $step"
		mutate_step "$path" "$step" >"$copy" || return 1
		expect_failure_msg "$message" check_publish_job_shape "$copy" || return 1
		if [[ "$prev" != workflow ]]; then
			mutate_step "$path" "$step" "$prev" >"$copy" || return 1
			expect_failure_msg "$message" check_publish_job_shape "$copy" || return 1
		fi
		prev="$step"
		printf '%s\n' "$step" >>"$suite_root/ordered_steps.checked" || return 1
	done <<<"$rows"
}

# A renamed, conditional or error-tolerant step no longer guarantees validation on resume.
check_unconditional_mutations() {
	local path="$1" rows step fault copy="$suite_root/unconditional.yml"
	rows="$(unconditional_steps)" || return 1
	while IFS= read -r step; do
		for fault in rename 'if: always()' "if: steps.existing.outputs.exists != 'true'" 'continue-on-error: true'; do
			awk -v marker="      - name: $step" -v fault="$fault" '
				$0 == marker && fault == "rename" { print $0 " renamed"; next }
				{ print }
				$0 == marker { print "        " fault }
			' "$path" >"$copy" || return 1
			expect_failure_msg "must run $step on new and resumed publication" \
				check_manifest_identity "$copy" || return 1
		done
		printf '%s\n' "$step" >>"$suite_root/unconditional_steps.checked" || return 1
	done <<<"$rows"
}

# Set an absolute count since a minimum can already be exceeded in the workflow.
check_count_mutations() {
	local path="$1" rows kind limit literal target copy="$suite_root/count.yml"
	rows="$(required_counts)" || return 1
	while IFS='|' read -r kind limit literal; do
		for target in "$((limit - 1))" "$limit" "$((limit + 1))"; do
			awk -v needle="$literal" -v target="$target" '
				(pos = index($0, needle)) && ++n > target {
					$0 = substr($0, 1, pos-1) substr($0, pos+length(needle))
				}
				{ print }
				END { for (i = n; i < target; i++) print needle }
			' "$path" >"$copy" || return 1
			if ((target < limit)) || [[ "$kind" == exact && "$target" != "$limit" ]]; then
				expect_failure_msg "requires $kind count $limit for $literal, got $target" \
					check_manifest_identity "$copy" || return 1
			else
				check_manifest_identity "$copy" || return 1
			fi
		done
		printf '%s\n' "$kind|$limit|$literal" >>"$suite_root/required_counts.checked" || return 1
	done <<<"$rows"
}

# Feed each verifier copy fresh calls from the same executable stand-ins.
check_verifier() {
	local verifier="${1:?expected a verifier}" log="$suite_root/calls" tool
	local -a runner=(env PATH="$suite_root/bin:$PATH")
	local -a args=("$image" plurano/golusoris "$source_sha" "$source_ref" "$workflow_file" "$tag_prefix")
	: >"$log" || return 1
	"${runner[@]}" CALL_LOG="$log" bash "$verifier" "${args[@]}" || return 1
	check_call_literals "$log" || return 1
	check_attestation_calls "$log" || return 1
	if "${runner[@]}" CALL_LOG=/dev/null bash "$verifier" "$image" plurano/golusoris "$source_sha" \
		refs/heads/main "$workflow_file" "$tag_prefix" >/dev/null 2>&1; then
		printf '%s accepted refs/heads/main\n' "$verifier" >&2
		return 1
	fi
	if [[ -n "$foreign_ref" ]]; then
		expect_failure "${runner[@]}" CALL_LOG=/dev/null bash "$verifier" "$image" plurano/golusoris \
			"$source_sha" "$foreign_ref" "$workflow_file" "$tag_prefix" || return 1
	fi
	expect_failure "${runner[@]}" CALL_LOG=/dev/null bash "$verifier" "$image" plurano/golusoris \
		"$source_sha" "$source_ref" "$workflow_file" untrusted-prefix- || return 1
	for tool in cosign gh; do
		if "${runner[@]}" CALL_LOG=/dev/null FAIL_TOOL="$tool" bash "$verifier" "${args[@]}" >/dev/null 2>&1; then
			printf '%s ignored failing %s\n' "$verifier" "$tool" >&2
			return 1
		fi
	done
}

# Apply the shared workflow rules before any image-specific checks.
check_publish_workflow() {
	local path="$1"
	check_publish_literals "$path" || return 1
	check_publish_release "$path" || return 1
	check_publish_job_shape "$path" || return 1
	check_manifest_identity "$path" || return 1
	check_publish_exclusions "$path" 'cosign attach sbom'
}

# Use one entry point for the original workflow and a known-bad job.
check_publish_policy() {
	local path="${1:?expected a workflow file}" verifier="${2:?expected a verifier}"
	check_workflow "$path" || return 1
	check_verifier "$verifier"
}

# Use the same literal checks for recorded commands and edited logs.
check_call_literals() {
	check_literal_table "$1" call_literals
}

# Keep the workflow path mandatory even when a caller tests the rule in isolation.
check_publish_literals() {
	check_literal_table "${1:?expected a workflow file}" publish_literals
}

# Change the corresponding command, flag or loop value without disabling either stand-in.
mutate_verifier_literal() {
	awk -v literal="$2" '
		BEGIN { split(literal, part, "\t") }
		$1 == part[1] && !replaced {
			if ($2 == part[2]) $2 = "omitted"
			else if (substr($1, 1, 2) == "--") $1 = "--omitted"
		}
		/^for predicate in / && part[2] != "" && (pos = index($0, part[2])) {
			$0 = substr($0, 1, pos-1) "omitted" substr($0, pos+length(part[2]))
			replaced = 1
		}
		{ print }
	' "$1"
}

# Drop the flag for one predicate while leaving the other invocation intact.
mutate_attestation() {
	local verifier="${1:?expected a verifier}"
	awk -v flag="$2" -v predicate="$3" '
		/^[[:space:]]+gh attestation verify / {
			print "if [[ $predicate == https://" predicate ".dev/* ]]; then"
			active = 1
		}
		active && /^done$/ { print "else"; printf "%s", original; print "fi"; active = 0 }
		active { original = original $0 ORS; if ($1 == flag) next }
		{ print }
	' "$verifier"
}

# A verifier can issue the right calls and still accept the wrong ref or ignore tool failures.
check_verifier_mutations() {
	local verifier="$1" rows literal tool predicate copy="$suite_root/broken-verifier.sh"
	rows="$(call_literals)" || return 1
	while IFS= read -r literal; do
		mutate_verifier_literal "$verifier" "$literal" >"$copy" || return 1
		expect_failure_msg "lacks required publication control: $literal" check_verifier "$copy" || return 1
		printf '%s\n' "$literal" >>"$suite_root/verifier_literals.checked" || return 1
	done <<<"$rows"
	awk '/^if .*source_ref.*refs\/tags/ { $1 = "if [[ \"$source_ref\" != refs/heads/main ]] &&" } { print }' \
		"$verifier" >"$copy" || return 1
	expect_failure_msg 'accepted refs/heads/main' check_verifier "$copy" || return 1
	for tool in cosign gh; do
		awk -v tool="$tool" '
			$1 == tool { active = 1 }
			active && !/\\$/ { $0 = $0 " || true"; active = 0 }
			{ print }
		' "$verifier" >"$copy" || return 1
		expect_failure_msg "ignored failing $tool" check_verifier "$copy" || return 1
	done
	cp "$verifier" "$copy" || return 1
	printf '\ngh attestation verify\n' >>"$copy" || return 1
	expect_failure_msg 'expected provenance and SBOM verification calls' check_verifier "$copy" || return 1
	rows="$(attestation_literals)" || return 1
	while IFS= read -r literal; do
		for predicate in slsa spdx; do
			mutate_attestation "$verifier" "${literal%%$'\t'*}" "$predicate" >"$copy" || return 1
			expect_failure_msg "both attestation checks must pass $literal" check_verifier "$copy" || return 1
		done
		printf '%s\n' "$literal" >>"$suite_root/attestation_literals.checked" || return 1
	done <<<"$rows"
}

# Test the job boundary through the public entry point and isolate push-step shape failures.
check_job_mutations() {
	local path="$1" verifier="$2" copy="$suite_root/job.yml" key message
	awk '{ print } /^  publish:/ { print "    continue-on-error: true" }' "$path" >"$copy" || return 1
	expect_failure_msg 'publish job must not set continue-on-error' check_publish_policy "$copy" "$verifier" || return 1
	message='push step must not specify tags: before validation'
	mutate_step "$path" "$push_step" >"$copy" || return 1
	expect_failure_msg "$message" check_publish_job_shape "$copy" || return 1
	for key in 'tags: early' 'load: true'; do
		awk -v marker="      - name: $push_step" -v key="$key" '
			/^      - / { active = ($0 == marker) }
			{ print }
			active && /^        with:/ { print "          " key }
		' "$path" >"$copy" || return 1
		if [[ "$key" == load:* ]]; then
			message='publish job must not retain load: true'
		fi
		expect_failure_msg "$message" check_publish_job_shape "$copy" || return 1
	done
}

# Check the verifier binding even when its command still occurs exactly once.
check_identity_prefix() {
	local copy="$suite_root/bad-verifier-prefix.yml"
	sed 's/^\( *tiny-[a-z-]*\.yml \)tiny-[a-z-]*-$/\1bad-prefix-/' "$1" >"$copy" || return 1
	expect_failure_msg "must run $identity_step exactly" check_workflow "$copy"
}

# Read the original log before verifier copies can overwrite it.
check_publish_mutations() {
	local path="${1:?expected a workflow file}" verifier="$2"
	check_table_floors || return 1
	check_literal_mutations "$suite_root/calls" call_literals check_call_literals || return 1
	check_literal_mutations "$path" publish_literals check_workflow || return 1
	check_release_mutations "$path" || return 1
	check_job_mutations "$path" "$verifier" || return 1
	check_order_mutations "$path" || return 1
	check_unconditional_mutations "$path" || return 1
	check_count_mutations "$path" || return 1
	cp "$path" "$suite_root/deprecated.yml" || return 1
	printf '%s\n' '      # cosign attach sbom' >>"$suite_root/deprecated.yml" || return 1
	expect_failure_msg 'uses deprecated Cosign SBOM attachments' check_workflow "$suite_root/deprecated.yml" || return 1
	check_identity_prefix "$path" || return 1
	check_identity_mutations "$path" || return 1
	check_verifier_mutations "$verifier"
}

# Count only entries whose fault checks actually ran, so a missing helper call fails the suite.
check_mutation_coverage() {
	local table rows file
	for table in publish_literals call_literals release_controls ordered_steps unconditional_steps \
		required_counts attestation_literals verifier_literals; do
		file="$suite_root/$table.checked"
		if [[ "$table" == verifier_literals ]]; then
			rows="$(call_literals)" || return 1
		else
			rows="$("$table")" || return 1
		fi
		if [[ ! -s "$file" || "$(<"$file")" != "$rows" ]]; then
			printf 'incomplete mutation coverage for %s\n' "$table" >&2
			return 1
		fi
	done
}

# Bind workflow expectations once for all checks and faults in an image suite.
publish_fixture() {
	workflow_file="${1:?expected a workflow file}"
	tag_prefix="${2:?expected a tag prefix}"
	publish_environment="${3:?expected an environment}"
	enable_variable="${4:?expected an enable variable}"
	image="ghcr.io/plurano/${5:?expected an image}@sha256:$(printf 'a%.0s' {1..64})"
	workflow="${repo_root:?}/.github/workflows/$workflow_file"
	source_sha="$(printf 'b%.0s' {1..40})"
	source_ref="refs/tags/${tag_prefix}v1.2.3"
	foreign_ref="${6:-}"
}

# Install executable stand-ins before running either the real verifier or a planted copy.
run_publish_suite() {
	local verifier="${repo_root:?}/scripts/ci/tiny-trainer-verify-image.sh" tool
	mkdir -p "$suite_root/bin" || return 1
	for tool in cosign gh; do
		cp "${BASH_SOURCE[0]}" "$suite_root/bin/$tool" || return 1
		chmod +x "$suite_root/bin/$tool" || return 1
	done
	check_publish_policy "$workflow" "$verifier" || return 1
	check_publish_mutations "$workflow" "$verifier" || return 1
	check_mutation_coverage
}

# Exercise fail-open shell constructs that preserve every expected command and argument.
check_identity_mutations() {
	local workflow="${1:?expected a workflow file}" fault copy
	for fault in shell input group conditional errexit comment suffix; do
		copy="$suite_root/identity-$fault.yml"
		awk -v fault="$fault" -v marker="      - name: $identity_step" '
			/^      - / { active = ($0 == marker) }
			active && /^        shell:/ && fault == "shell" { sub(/bash$/, "true {0}") }
			active && /^          SOURCE_SHA:/ && fault == "input" { sub(/github\.sha/, "github.event.before") }
			active && /set -euo pipefail/ && fault == "errexit" { sub(/set -euo pipefail/, "set +e") }
			active && /bash scripts\/ci\// { call = 1 }
			call && fault == "comment" { sub(/^          /, "          # ") }
			call && /bash scripts\/ci\// && fault == "group" { print "          {" }
			call && /bash scripts\/ci\// && fault == "conditional" { print "          if false; then" }
			call && !/\\$/ {
				if (fault == "suffix") $0 = $0 " || true"
				print
				if (fault == "group") print "          } || true"
				if (fault == "conditional") print "          fi"
				if (fault == "errexit") print "          echo ok"
				call = 0
				next
			}
			{ print }
		' "$workflow" >"$copy" || return 1
		expect_failure_msg "must run $identity_step exactly" check_workflow "$copy" || return 1
	done
}

# One predicate verified without its source or signer would accept a foreign attestation.
check_attestation_calls() {
	local call_log="${1:?expected a call log}" rows literal
	if (($(grep -c '^gh' "$call_log") != 2)); then
		printf 'expected provenance and SBOM verification calls\n' >&2
		return 1
	fi
	rows="$(attestation_literals)" || return 1
	while IFS= read -r literal; do
		if (($(grep '^gh' "$call_log" | grep -Fc -- "$literal") != 2)); then
			printf 'both attestation checks must pass %s\n' "$literal" >&2
			return 1
		fi
	done <<<"$rows"
}

# Print the publish job alone, so a control in another job cannot stand in for a missing one.
publish_job_block() {
	awk '
		/^  publish:/ { active = 1; next }
		active && /^  [^ #]/ { exit }
		active { print }
	' "${1:?expected a workflow file}"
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
		line="$(awk -v marker="      - name: $name" '$0 == marker { print NR; exit }' "$path")" || return 1
		if [[ -z "$line" ]] || ((line <= prev_line)); then
			printf '%s must order publish steps: %s before %s\n' \
				"$path" "$prev_name" "$name" >&2
			return 1
		fi
		prev_name="$name"
		prev_line="$line"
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
