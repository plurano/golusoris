#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

# The verifier needs executable stand-ins even when a child Bash ignores exported functions.
if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
	tool="${0##*/}"
	{
		printf '%s' "$tool"
		printf '\t%q' "$@"
		printf '\n'
	} >>"${CALL_LOG:?expected a call log}" || exit 1
	[[ "${FAIL_TOOL:-}" != "$tool" ]] || exit 1
	exit 0
fi

readonly smoke_step='Smoke exact publish candidate'
readonly identity_step='Verify published supply-chain identity'
readonly push_step='Build and push multi-arch candidate by digest'
readonly verifier_command='bash scripts/ci/tiny-trainer-verify-image.sh'

expected_mirror() {
	printf '%s\n' '      - name: Configure Docker Hub mirror' '        uses: plurano/horistes/actions/docker-hub-mirror'
}

expected_pins() {
	printf '%s\n' '      - name: Read release tool pins' '        shell: bash'
}

# Keep the release inputs outside the step outline as complete, executable lines.
publish_literals() {
	cat <<-'LINES'
	ref: ${{ github.sha }}
	version=${REF_NAME#"$TAG_PREFIX"}
	expected_tag="$TAG_PREFIX$version"
	if [[ "$REF_TYPE" != tag || "$REF_NAME" != "$expected_tag" || \
	"$FULL_REF" != "refs/tags/$expected_tag" ]]; then
	checked_out_sha=$(git rev-parse HEAD)
	outputs: type=image,name=${{ env.IMAGE_REPO }},push-by-digest=true,name-canonical=true,push=true
	docker buildx imagetools create -t "$IMAGE:$VERSION" "$IMAGE@$digest"
	--config "$platform" "$SOURCE_URL" "$SOURCE_SHA" "$VERSION"
	docker pull --platform linux/amd64 "$IMAGE@$digest"
	PUSHED_DIGEST: ${{ steps.push.outputs.digest }}
	platforms: linux/amd64,linux/arm64
	for platform in linux/amd64 linux/arm64; do
	cosign_version="$(cosign version)"; grep -Eq "^GitVersion:[[:space:]]+v?${COSIGN_VERSION//./\\.}(\+dirty)?[[:space:]]*$" <<<"$cosign_version"
	LINES
	printf '%s\n' \
		"PUBLISH_ENABLED: \${{ vars.$enable_variable }}" \
		"- '${tag_prefix}v*.*.*'"
}

# A build-only step must not supply a missing publication command.
check_publish_literals() {
	local path="${1:?expected a workflow file}" rows
	rows="$(publish_literals)" || return 1
	awk '
		NR == FNR { required[$0] = 1; next }
		/^jobs:/ { jobs = 1 }
		jobs && /^  [^ #]/ { publish = ($0 == "  publish:" || $0 == "  publish-policy:") }
		!jobs || publish { sub(/^[[:space:]]+/, ""); sub(/[[:space:]]+$/, ""); found[$0] = 1 }
		END {
			for (line in required) {
				n++
				if (!(line in found)) {
					print FILENAME " lacks required publication control: " line
					exit 1
				}
			}
			if (n != 16) { print "expected 16 distinct publication lines"; exit 1 }
		}
	' - "$path" <<<"$rows" >&2
}

# Job indentation binds grants to permissions and distinguishes step controls from inputs.
publish_outline() {
	awk '
		!steps { print; if ($0 == "    steps:") steps = 1; next }
		/^[[:space:]]*(#|$)/ { next }
		/^        (run|env|with):/ { next }
		/^      - uses: |^        uses: / { sub(/@.*/, "") }
		/^    [^ ]|^      [^ ]|^        [^ ]/ { print }
	'
}

# Only the image-specific setup order, matrix and bindings differ between the jobs.
expected_publish_outline() {
	cat <<-EOF
	  publish:
	    name: Publish (${publish_title:?})
	    if: github.event_name != 'pull_request' && (github.event_name == 'push' || (github.event_name == 'workflow_dispatch' && inputs.publish))
	    needs: [contracts, publish-policy]
	    runs-on: ubuntu-26.04
	    timeout-minutes: 90
	    environment: $publish_environment
	    concurrency:
	      group: ${publish_group:?}
	      cancel-in-progress: false
	    permissions:
	      contents: read
	      packages: write
	      id-token: write
	      attestations: write
	      artifact-metadata: write
	EOF
	expected_image_settings || return 1
	cat <<-'EOF'
	      IMAGE_REGISTRY: ghcr.io
	    steps:
	      - uses: actions/checkout
	EOF
	expected_image_setup || return 1
	printf '%s\n' '      - name: Compute image repository' '        shell: bash'
	expected_pins || return 1
	expected_release_steps
}

# Pin action names and control flow independently of bot-managed revisions.
expected_release_steps() {
	cat <<-'EOF'
	      - name: Resolve and validate immutable version
	        id: version
	        shell: bash
	      - name: Set up QEMU
	        uses: docker/setup-qemu-action
	      - name: Set up Docker Buildx
	        uses: docker/setup-buildx-action
	      - name: Log in to GHCR
	        uses: docker/login-action
	      - name: Install pinned cosign
	        uses: sigstore/cosign-installer
	      - name: Install pinned Syft
	        uses: anchore/sbom-action/download-syft
	      - name: Verify supply-chain tools
	        shell: bash
	      - name: Resolve trusted resumable immutable tag
	        id: existing
	        shell: bash
	      - name: Audit hash-locked dependencies before publishing
	        if: steps.existing.outputs.exists != 'true'
	        shell: bash
	      - name: Build and push multi-arch candidate by digest
	        id: push
	        if: steps.existing.outputs.exists != 'true'
	        uses: docker/build-push-action
	      - name: Select candidate digest
	        id: candidate
	        shell: bash
	      - name: Smoke exact publish candidate
	        shell: bash
	      - name: Verify release identity of every platform
	        shell: bash
	      - name: Tag verified candidate
	        if: steps.existing.outputs.exists != 'true'
	        shell: bash
	      - name: Verify immutable published image
	        id: image
	        shell: bash
	      - name: Sign image digest
	        shell: bash
	      - name: Attest build provenance
	        uses: actions/attest-build-provenance
	      - name: Generate SPDX SBOM
	        shell: bash
	      - name: Attest SBOM
	        uses: actions/attest
	      - name: Verify published supply-chain identity
	        shell: bash
	      - name: Record immutable digest
	        shell: bash
	      - name: Upload digest and SBOM
	        uses: actions/upload-artifact
	EOF
}

# Compare a single outline so moving a grant or adding a quoted condition also fails.
check_publish_outline() {
	local path="${1:?expected a workflow file}" actual expected
	actual="$(publish_job_block "$path" | publish_outline)" || return 1
	expected="$(expected_publish_outline)" || return 1
	if [[ "$actual" != "$expected" ]]; then
		printf '%s publish job outline differs\n' "$path" >&2
		return 1
	fi
}

# Only the publish job forbids loading a candidate before validation.
check_publish_job_shape() {
	local path="${1:?expected a workflow file}" job push
	job="$(publish_job_block "$path")" || return 1
	if grep -Eq '^[[:space:]]+load:[[:space:]]*true' <<<"$job"; then
		printf '%s publish job must not retain load: true\n' "$path" >&2
		return 1
	fi
	push="$(policy_step_block - "$push_step" <<<"$job")" || return 1
	if [[ -z "$push" ]] || grep -Eq '^[[:space:]]+tags:' <<<"$push"; then
		printf '%s push step must not specify tags: before validation\n' "$path" >&2
		return 1
	fi
}

# Compare the whole step so no shell, input, wrapper or trailing command can mask verifier failure.
check_identity_run() {
	local path="$1" job actual expected
	job="$(publish_job_block "$path")" || return 1
	actual="$(policy_step_block - "$identity_step" <<<"$job")" || return 1
	expected="$(printf '%s\n' \
		'        shell: bash' \
		'        env:' \
		"          WORKFLOW_FILE: $workflow_file" \
		"          TAG_PREFIX: $tag_prefix" \
		"          GH_TOKEN: \${{ secrets.GITHUB_TOKEN }}" \
		"          IMAGE: \${{ env.IMAGE_REPO }}@\${{ steps.image.outputs.digest }}" \
		"          SOURCE_REF: \${{ github.ref }}" \
		"          SOURCE_REPOSITORY: \${{ github.repository }}" \
		"          SOURCE_SHA: \${{ github.sha }}" \
		'        run: |' \
		'          set -euo pipefail' \
		"          $verifier_command \\" \
		"            \"\$IMAGE\" \"\$SOURCE_REPOSITORY\" \"\$SOURCE_SHA\" \"\$SOURCE_REF\" \\" \
		"            \"\$WORKFLOW_FILE\" \"\$TAG_PREFIX\"")" || return 1
	if [[ "$actual" != "$expected" ]]; then
		printf '%s must run %s exactly with %s %s\n' "$path" "$identity_step" "$workflow_file" "$tag_prefix" >&2
		return 1
	fi
}

# The identity step cannot detect extra invocations elsewhere in the workflow.
required_counts() {
	local path="${1:?expected a workflow file}"
	require_count "$path" exact 1 "$verifier_command" || return 1
	require_count "$path" exact 4 tiny-trainer-manifest-identity.py || return 1
	require_count "$path" minimum 2 --index
}

# A grep without a match exits 1, which counts as 0 here; any other failure ends the check.
require_count() {
	local path="$1" kind="$2" limit="$3" literal="$4" count
	count="$(grep -Fc -- "$literal" "$path")" || [[ $? == 1 ]] || return 1
	if ((count < limit)) || [[ "$kind" == exact && "$count" != "$limit" ]]; then
		printf '%s requires %s count %s for %s, got %s\n' "$path" "$kind" "$limit" "$literal" "$count" >&2
		return 1
	fi
}

# One missing argument, repeated call or swapped predicate changes the complete transcript.
expected_calls() {
	local signer="plurano/golusoris/.github/workflows/$workflow_file" predicate
	printf 'cosign\tverify'
	printf '\t%s' --certificate-oidc-issuer https://token.actions.githubusercontent.com \
		--certificate-identity "https://github.com/$signer@$source_ref" \
		--certificate-github-workflow-repository plurano/golusoris \
		--certificate-github-workflow-ref "$source_ref" \
		--certificate-github-workflow-sha "$source_sha" "$image"
	printf '\n'
	for predicate in https://slsa.dev/provenance/v1 https://spdx.dev/Document/v2.3; do
		printf 'gh\tattestation\tverify'
		printf '\t%s' "oci://$image" --repo plurano/golusoris --bundle-from-oci \
			--signer-workflow "$signer" --source-digest "$source_sha" \
			--source-ref "$source_ref" --predicate-type "$predicate"
		printf '\n'
	done
}

# Compare byte for byte, so an extra or reordered call is refused too.
check_calls() {
	local log="${1:?expected a call log}"
	if ! expected_calls | cmp -s "$log" -; then
		printf 'verifier call log differs\n' >&2
		return 1
	fi
}

# Write a copy with one line missing, repeated or swapped with the next one.
plant_line_fault() {
	awk -v fault="$1" -v line="$2" '
		NR == line && fault == "missing" { next }
		NR == line && fault == "swapped" { held = $0; next }
		{ print }
		NR == line && fault == "repeated" { print }
		NR == line + 1 && fault == "swapped" { print held }
	' "$3" >"$4"
}

# Derive the plants from the expected transcript, so a call added later is covered too.
check_call_mutations() {
	local whole="${suite_root:?}/expected-calls" copy="$suite_root/planted-calls" total line fault
	expected_calls >"$whole" || return 1
	check_calls "$whole" || return 1
	total="$(wc -l <"$whole")" || return 1
	for fault in missing repeated swapped; do
		for ((line = 1; line <= total; line++)); do
			if [[ "$fault" == swapped ]] && ((line == total)); then
				continue
			fi
			plant_line_fault "$fault" "$line" "$whole" "$copy" || return 1
			expect_failure_msg --exact 'verifier call log differs' check_calls "$copy" || return 1
		done
	done
	: >"$copy" || return 1
	expect_failure_msg --exact 'verifier call log differs' check_calls "$copy" || return 1
	{ cat "$whole" && printf 'gh\tversion\n'; } >"$copy" || return 1
	expect_failure_msg --exact 'verifier call log differs' check_calls "$copy"
}

# Every verifier copy runs with the same executable stand-ins and isolated transcript.
run_verifier() {
	PATH="${suite_root:?}/bin:$PATH" CALL_LOG="$2" FAIL_TOOL="${5:-}" \
		bash "$1" "$image" plurano/golusoris "$source_sha" "$3" "$workflow_file" "$4"
}

# The call log is discarded because only the exit status decides whether the verifier refused.
require_refusal() {
	local verifier="$1" reason="$2"
	if run_verifier "$verifier" /dev/null "$3" "$4" "${5:-}" >/dev/null 2>&1; then
		printf '%s %s\n' "$verifier" "$reason" >&2
		return 1
	fi
}

# Test the mismatched prefix first because an unrestricted prefix also accepts foreign refs.
check_verifier() {
	local verifier="${1:?expected a verifier}" log="$suite_root/calls"
	: >"$log" || return 1
	run_verifier "$verifier" "$log" "$source_ref" "$tag_prefix" || return 1
	check_calls "$log" || return 1
	require_refusal "$verifier" 'accepted refs/heads/main' refs/heads/main "$tag_prefix" || return 1
	require_refusal "$verifier" 'accepted untrusted prefix' "$source_ref" untrusted-prefix- || return 1
	require_refusal "$verifier" "accepted $foreign_ref" "$foreign_ref" "$tag_prefix" || return 1
	require_refusal "$verifier" 'accepted refs/tags/other-v1.2.3' refs/tags/other-v1.2.3 "$tag_prefix" || return 1
	require_refusal "$verifier" 'ignored failing cosign' "$source_ref" "$tag_prefix" cosign || return 1
	require_refusal "$verifier" 'ignored failing gh' "$source_ref" "$tag_prefix" gh || return 1
}

# Read-only checks shared by the real workflow and every planted copy.
check_publish_workflow() {
	local path="${1:?expected a workflow file}"
	check_publish_outline "$path" || return 1
	check_publish_literals "$path" || return 1
	check_publish_job_shape "$path" || return 1
	required_counts "$path" || return 1
	check_identity_run "$path" || return 1
	check_publish_exclusions "$path" 'cosign attach sbom' || return 1
}

# Use one entry point for the original workflow and a known-bad job.
check_publish_policy() {
	local path="${1:?expected a workflow file}" verifier="${2:?expected a verifier}"
	check_workflow "$path" || return 1
	check_verifier "$verifier"
}

# Exercise each refusal independently of the expected transcript.
check_verifier_mutations() {
	local verifier="${1:?expected a verifier}" copy="$suite_root/verifier.sh" tool fault
	for fault in '/--certificate-oidc-issuer/d' '/--repo /d' 's|oci://[$]image|oci://other|' 's/"[$]image" >/"other" >/' \
		's|v1 https://spdx.dev/Document/v2.3;|v1;|' '/^cosign verify/,/>/d'; do
		sed "$fault" "$verifier" >"$copy" || return 1
		expect_failure_msg --exact 'verifier call log differs' check_publish_policy "$workflow" "$copy" || return 1
	done
	awk '/^if .*source_ref.*refs\/tags/ { $1 = "if [[ \"$source_ref\" != refs/heads/main ]] &&" } { print }' \
		"$verifier" >"$copy" || return 1
	expect_failure_msg --exact "$copy accepted refs/heads/main" check_publish_policy "$workflow" "$copy" || return 1
	# Widen the prefix only for the expected ref so this plant still rejects both foreign tags.
	awk -v ref="$source_ref" '
		/^if .*source_ref.*refs\/tags/ {
			print "[[ \"$source_ref\" == \"" ref "\" ]] || exit 1"
			sub(/[$]{tag_prefix}v/, "[a-z-]+v")
		}
		{ print }
	' "$verifier" >"$copy" || return 1
	expect_failure_msg --exact "$copy accepted untrusted prefix" check_publish_policy "$workflow" "$copy" || return 1
	sed "s/[$]{tag_prefix}v/(\${tag_prefix}|other-)v/" "$verifier" >"$copy" || return 1
	expect_failure_msg --exact "$copy accepted refs/tags/other-v1.2.3" check_publish_policy "$workflow" "$copy" || return 1
	local sibling="${foreign_ref##*/}"
	sed "s/[$]{tag_prefix}v/(\${tag_prefix}|${sibling%v1.2.3})v/" "$verifier" >"$copy" || return 1
	expect_failure_msg --exact "$copy accepted $foreign_ref" check_publish_policy "$workflow" "$copy" || return 1
	for tool in cosign gh; do
		awk -v tool="$tool" '
			$1 == tool { active = 1 }
			active && !/\\$/ { $0 = $0 " || true"; active = 0 }
			{ print }
		' "$verifier" >"$copy" || return 1
		expect_failure_msg --exact "$copy ignored failing $tool" check_publish_policy "$workflow" "$copy" || return 1
	done
}

# Preserve the old substrings so only whole-line matching rejects the comments.
check_literal_mutations() {
	local path="$1" rows line replacement copy="$suite_root/literal.yml"
	rows="$(publish_literals)" || return 1
	while IFS= read -r line; do
		# Test both comment positions independently. In awk, & expands to the indentation.
		for replacement in '&# ' '# &'; do
			LINE="$line" awk -v replacement="$replacement" '
				/^  [^ #]/ { build = ($0 ~ /^  build-/) }
				build { print; next }
				{ text = $0; sub(/^[[:space:]]+/, "", text); sub(/[[:space:]]+$/, "", text) }
				text == ENVIRON["LINE"] { sub(/^[[:space:]]*/, replacement) }
				{ print }
			' "$path" >"$copy" || return 1
			expect_failure_msg --exact "$copy lacks required publication control: $line" check_workflow "$copy" || return 1
		done
	done <<<"$rows"
}

# Check the entire publish job, including keys and steps after the expected outline.
check_outline_mutations() {
	local path="$1" verifier="$2" fault copy="$suite_root/outline.yml"
	for fault in move extra smoke tolerance env retag job_key; do
		awk -v fault="$fault" -v smoke="      - name: $smoke_step" '
			# Append inside the job whether another job follows or the file ends.
			function append_fault() {
				if (fault == "retag") {
					print "      - name: Retag latest"
					print "        run: echo retag"
				}
				if (fault == "job_key") print "    continue-on-error: true"
			}
			/^  [^ #]/ {
				if (job) append_fault()
				job = ($0 == "  publish:")
			}
			job && fault == "move" && /^      packages: write$/ { next }
			{ print }
			job && fault == "move" && /^    env:$/ { print "      packages: write" }
			job && fault == "extra" && /^    permissions:$/ { print "      actions: write" }
			job && fault == "smoke" && $0 == smoke { print "        \"if\": false" }
			job && fault == "tolerance" && /^  publish:/ { print "    \"continue-on-error\": true" }
			job && fault == "env" && /^    env:$/ { print "      BASH_ENV: injected" }
			END { if (job) append_fault() }
		' "$path" >"$copy" || return 1
		expect_failure_msg --exact "$copy publish job outline differs" check_publish_policy "$copy" "$verifier" || return 1
	done
}

# Drop each line of the publish job in turn. A line that leaves the outline as it was, such as script text, is no plant.
check_outline_gaps() {
	local path="$1" copy="$suite_root/gap.yml" whole reduced first length line planted=0
	whole="$(publish_job_block "$path" | publish_outline)" || return 1
	first="$(awk '/^  publish:/ { print NR; exit }' "$path")" || return 1
	length="$(publish_job_block "$path" | wc -l)" || return 1
	for ((line = first; line < first + length; line++)); do
		plant_line_fault missing "$line" "$path" "$copy" || return 1
		reduced="$(publish_job_block "$copy" | publish_outline)" || return 1
		if [[ "$reduced" == "$whole" ]]; then
			continue
		fi
		expect_failure_msg --exact "$copy publish job outline differs" check_publish_outline "$copy" || return 1
		planted=$((planted + 1))
	done
	if ((planted != $(wc -l <<<"$whole"))); then
		printf 'planted %s missing outline lines in %s, expected one per line\n' "$planted" "$path" >&2
		return 1
	fi
}

# These action inputs sit below the outline and could publish an unverified tag.
check_push_mutations() {
	local path="$1" copy="$suite_root/push.yml" key message
	for key in 'tags: early' 'load: true'; do
		awk -v marker="      - name: $push_step" -v key="$key" '
			/^      - / { active = ($0 == marker) }
			{ print }
			active && /^        with:/ { print "          " key }
		' "$path" >"$copy" || return 1
		message='push step must not specify tags: before validation'
		if [[ "$key" == load:* ]]; then
			message='publish job must not retain load: true'
		fi
		expect_failure_msg --exact "$copy $message" check_workflow "$copy" || return 1
	done
}

# Keep boundaries independent of the production counts so a weaker limit fails its plant.
check_count_boundary() {
	local path="$1" kind="$2" limit="$3" literal="$4" target copy="$suite_root/count.yml"
	for target in "$((limit + 1))" "$limit" "$((limit - 1))"; do
		awk -v needle="$literal" -v target="$target" '
			(pos = index($0, needle)) && ++n > target {
				$0 = substr($0, 1, pos-1) substr($0, pos+length(needle))
			}
			{ print }
			END { for (i = n; i < target; i++) print needle }
		' "$path" >"$copy" || return 1
		if ((target < limit)) || [[ "$kind" == exact && "$target" != "$limit" ]]; then
			expect_failure_msg --exact "$copy requires $kind count $limit for $literal, got $target" \
				check_workflow "$copy" || return 1
		else
			check_workflow "$copy" || return 1
		fi
	done
}

# Each plant names the exact message it expects, so another check cannot refuse it by accident.
check_publish_mutations() {
	local path="${1:?expected a workflow file}" verifier="$2" copy="$suite_root/excluded.yml" owner
	# Only the unmodified pair can have produced a transcript before the first plant.
	if [[ ! -s "$suite_root/calls" ]]; then
		printf 'missing verifier transcript for the unmodified publish policy\n' >&2
		return 1
	fi
	check_call_mutations || return 1
	check_outline_mutations "$path" "$verifier" || return 1
	check_outline_gaps "$path" || return 1
	check_literal_mutations "$path" || return 1
	check_push_mutations "$path" || return 1
	check_count_boundary "$path" exact 1 "$verifier_command" || return 1
	check_count_boundary "$path" exact 4 tiny-trainer-manifest-identity.py || return 1
	check_count_boundary "$path" minimum 2 --index || return 1
	cp "$path" "$copy" || return 1
	printf '%s\n' '      # cosign attach sbom' >>"$copy" || return 1
	expect_failure_msg --exact "$copy uses deprecated Cosign SBOM attachments" check_workflow "$copy" || return 1
	for owner in golusoris plurano; do
		sed "s|image_repo=.*|image_repo=ghcr.io/$owner/fixture|" "$path" >"$copy" || return 1
		expect_failure_msg --exact "$copy must derive repository dynamically instead of hardcoding namespace" \
			check_workflow "$copy" || return 1
	done
	check_identity_prefix "$path" || return 1
	check_identity_lines "$path" || return 1
	check_verifier_mutations "$verifier"
}

# Check the verifier binding even when its command still occurs exactly once.
check_identity_prefix() {
	local copy="$suite_root/bad-verifier-prefix.yml"
	sed "/Verify published supply-chain identity/,\$s/TAG_PREFIX: .*/TAG_PREFIX: bad-prefix-/" "$1" >"$copy" || return 1
	expect_failure_msg --exact "$copy must run $identity_step exactly with $workflow_file $tag_prefix" check_workflow "$copy"
}

# Plant a missing, repeated and swapped line at every line of the identity step.
check_identity_lines() {
	local path="$1" copy="$suite_root/identity.yml" step first length line fault
	local message="must run $identity_step exactly with $workflow_file $tag_prefix"
	first="$(awk -v marker="      - name: $identity_step" '$0 == marker { print NR + 1; exit }' "$path")" || return 1
	# The substitution drops blank lines after the step, which the check ignores too.
	step="$(policy_step_block "$path" "$identity_step")" || return 1
	length="$(wc -l <<<"$step")" || return 1
	if [[ -z "$first" || -z "$step" ]]; then
		printf '%s has no step %s\n' "$path" "$identity_step" >&2
		return 1
	fi
	for fault in missing repeated swapped; do
		for ((line = first; line < first + length; line++)); do
			if [[ "$fault" == swapped ]] && ((line == first + length - 1)); then
				continue
			fi
			plant_line_fault "$fault" "$line" "$path" "$copy" || return 1
			expect_failure_msg --exact "$copy $message" check_identity_run "$copy" || return 1
		done
	done
}

# Bind each guard and file to its step so a similar command in a sibling step cannot mask a gap.
publish_step_controls() {
	local context script errors sbom trainer common digest_file artifact
	if [[ "$workflow_file" == tiny-trainer-images.yml ]]; then
		trainer="\${{ matrix.trainer }}"
		context="ai/tiny/trainers/$trainer"
		common='common=ai/tiny/trainers/common'
		script=scripts/ci/tiny-trainer-smoke.sh
		errors="$trainer"
		sbom="$trainer.spdx.json"
		digest_file="\"\$TRAINER.digest.txt\""
		artifact="tiny-$trainer"
	else
		trainer="''"
		context=ai/tiny/serve/tflite/sidecar
		common="''"
		script=scripts/ci/tiny-litert-sidecar-smoke.sh
		errors=sidecar
		sbom=tiny-litert-sidecar.spdx.json
		digest_file=tiny-litert-sidecar.digest.txt
		artifact=tiny-litert-sidecar
	fi
	publish_validation_controls || return 1
	publish_candidate_controls || return 1
	publish_digest_controls
}

publish_validation_controls() {
	cat <<-EOF
	@Resolve and validate immutable version
	TAG_PREFIX: $tag_prefix
	DISPATCH_VERSION: \${{ inputs.version }}
	SOURCE_SHA: \${{ github.sha }}
	EOF
	cat <<-'EOF'
	version=${REF_NAME#"$TAG_PREFIX"}
	if [[ ! "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
	exit 1
	expected_tag="$TAG_PREFIX$version"
	if [[ "$REF_TYPE" != tag || "$REF_NAME" != "$expected_tag" || \
	"$FULL_REF" != "refs/tags/$expected_tag" ]]; then
	exit 1
	checked_out_sha=$(git rev-parse HEAD)
	if [[ "$checked_out_sha" != "$SOURCE_SHA" ]]; then
	exit 1
	@Log in to GHCR
	password: ${{ secrets.GITHUB_TOKEN }}
	@Resolve trusted resumable immutable tag
	EOF
	printf '%s\n' "ERROR_PREFIX: $errors"
	cat <<-'EOF'
	error_file="$RUNNER_TEMP/$ERROR_PREFIX-inspect-error"
	if [[ ! "$digest" =~ ^sha256:[a-f0-9]{64}$ ]]; then
	exit 1
	python3 -B scripts/ci/tiny-trainer-manifest-identity.py "$digest" --index
	echo 'exists=true' >> "$GITHUB_OUTPUT"
	echo "digest=$digest" >> "$GITHUB_OUTPUT"
	elif grep -Eqi '404 Not Found|manifest unknown|not found' "$error_file"; then
	echo 'exists=false' >> "$GITHUB_OUTPUT"
	exit 1
	@Audit hash-locked dependencies before publishing
	EOF
	printf '%s\n' "AUDIT_FOLDER: $context"
	cat <<-'EOF'
	case "$AUDIT_FOLDER" in
	ai/tiny/serve/tflite/sidecar|ai/tiny/trainers/gemma|ai/tiny/trainers/litert) ;;
	*) printf 'unsupported audit folder: %q\n' "$AUDIT_FOLDER" >&2; exit 1 ;;
	esac
	bash scripts/ci/tiny-trainer-locks.sh --audit "$AUDIT_FOLDER"
	EOF
}

publish_candidate_controls() {
	printf '%s\n' "@$push_step" "context: $context" "file: $context/Dockerfile" "build-contexts: $common"
	cat <<-'EOF'
	platforms: linux/amd64,linux/arm64
	outputs: type=image,name=${{ env.IMAGE_REPO }},push-by-digest=true,name-canonical=true,push=true
	@Select candidate digest
	EXISTING_DIGEST: ${{ steps.existing.outputs.digest }}
	PUSHED_DIGEST: ${{ steps.push.outputs.digest }}
	candidate=${EXISTING_DIGEST:-$PUSHED_DIGEST}
	if [[ ! "$candidate" =~ ^sha256:[a-f0-9]{64}$ ]]; then
	exit 1
	python3 -B scripts/ci/tiny-trainer-manifest-identity.py "$candidate" --index
	echo "digest=$candidate" >> "$GITHUB_OUTPUT"
	@Smoke exact publish candidate
	DIGEST: ${{ steps.candidate.outputs.digest }}
	EOF
	printf '%s\n' "TRAINER: $trainer" "SMOKE_SCRIPT: $script"
	cat <<-'EOF'
	docker pull --platform linux/amd64 "$IMAGE@$digest"
	case "$SMOKE_SCRIPT" in
	scripts/ci/tiny-litert-sidecar-smoke.sh|scripts/ci/tiny-trainer-smoke.sh) ;;
	*) printf 'unsupported smoke script: %q\n' "$SMOKE_SCRIPT" >&2; exit 1 ;;
	esac
	TMPDIR="$RUNNER_TEMP" bash "$SMOKE_SCRIPT" ${TRAINER:+"$TRAINER"} "$IMAGE@$digest"
	@Verify release identity of every platform
	DIGEST: ${{ steps.candidate.outputs.digest }}
	for platform in linux/amd64 linux/arm64; do
	docker buildx imagetools inspect "$IMAGE@$digest" \
	--format "{{json (index .Image \"$platform\")}}" | \
	python3 -B scripts/ci/tiny-trainer-manifest-identity.py \
	--config "$platform" "$SOURCE_URL" "$SOURCE_SHA" "$VERSION"
	done
	@Tag verified candidate
	EOF
	printf '%s\n' "ERROR_PREFIX: $errors"
	cat <<-'EOF'
	DIGEST: ${{ steps.candidate.outputs.digest }}
	error_file="$RUNNER_TEMP/$ERROR_PREFIX-tag-check-error"
	if docker buildx imagetools inspect "$IMAGE:$VERSION" \
	printf 'tag appeared concurrently: %s:%s\n' "$IMAGE" "$VERSION" >&2
	exit 1
	elif ! grep -Eqi '404 Not Found|manifest unknown|not found' "$error_file"; then
	exit 1
	docker buildx imagetools create -t "$IMAGE:$VERSION" "$IMAGE@$digest"
	EOF
}

publish_digest_controls() {
	cat <<-'EOF'
	@Verify immutable published image
	CANDIDATE_DIGEST: ${{ steps.candidate.outputs.digest }}
	expected_digest="$CANDIDATE_DIGEST"
	if [[ ! "$expected_digest" =~ ^sha256:[a-f0-9]{64}$ ]]; then
	exit 1
	digest=$(docker buildx imagetools inspect "$IMAGE:$VERSION" --format '{{json .Manifest.Digest}}' | tr -d '"')
	if [[ ! "$digest" =~ ^sha256:[a-f0-9]{64}$ ]]; then
	exit 1
	if [[ "$digest" != "$expected_digest" ]]; then
	exit 1
	python3 -B scripts/ci/tiny-trainer-manifest-identity.py "$digest" --index
	echo "digest=$digest" >> "$GITHUB_OUTPUT"
	@Sign image digest
	IMAGE: ${{ env.IMAGE_REPO }}@${{ steps.image.outputs.digest }}
	run: cosign sign --yes "$IMAGE"
	@Attest build provenance
	subject-name: ${{ env.IMAGE_REPO }}
	subject-digest: ${{ steps.image.outputs.digest }}
	push-to-registry: true
	@Generate SPDX SBOM
	EOF
	printf '%s\n' "SBOM_PATH: $sbom"
	cat <<-'EOF'
	syft packages "$IMAGE" -o spdx-json > "$SBOM_PATH"
	@Attest SBOM
	subject-name: ${{ env.IMAGE_REPO }}
	subject-digest: ${{ steps.image.outputs.digest }}
	EOF
	printf '%s\n' "sbom-path: $sbom" 'push-to-registry: true' '@Record immutable digest'
	printf '%s\n' "DIGEST: \${{ steps.image.outputs.digest }}" "VERSION: \${{ steps.version.outputs.value }}" \
		"printf '%s@%s\\n' \"\$IMAGE\" \"\$DIGEST\" > $digest_file" '@Upload digest and SBOM' \
		"name: $artifact-\${{ steps.version.outputs.value }}" 'path: |' "${sbom%.spdx.json}.digest.txt" "$sbom" \
		'if-no-files-found: error' 'retention-days: 90'
}

# Require the controls in execution order, including each failure exit.
check_step_controls() {
	local path="$1" rows
	rows="$(publish_step_controls)" || return 1
	awk -v plants="${2:-}" '
		NR == FNR {
			if (/^@/) { step = substr($0, 2); next }
			owner[++total] = step; want[total] = $0; next
		}
		/^  [^ #]/ { active = ($0 == "  publish:") }
		!active { next }
		/^      - / { step = substr($0, 15); start = FNR; next }
		{ sub(/^[[:space:]]+/, "") }
		step == owner[n+1] && $0 == want[n+1] {
			n++
			if (plants && $0 != "exit 1" && !/^password:/) print step "\t" (FNR-start) "\t" $0 > plants
		}
		END {
			if (n != total || !total) {
				print FILENAME " missing or moved control in " owner[n+1] ": " want[n+1]
				exit 1
			}
		}
	' - "$path" <<<"$rows" >&2
}

# Isolate one 8-column mapping so sibling blocks and comments cannot satisfy field checks.
step_block_lines() {
	awk -v header="        ${1:?expected a block name}:" '
		/^[[:space:]]*(#|$)/ { next }
		match($0, /[^ ]/) && RSTART - 1 <= 8 {
			active = ($0 == header || $0 ~ "^" header "[[:space:]]+#")
			if (active && ++seen > 1) exit 1
			next
		}
		active && RSTART - 1 == 10 { print }
	'
}

# Only the caller can see the published outputs under the composite id.
check_caller_outputs() {
	local job record upload line digests=0 versions=0 names=0 ok=true
	local digest_key='^          [[:space:]]*["'\'']?DIGEST["'\'']?[[:space:]]*:'
	local version_key='^          [[:space:]]*["'\'']?VERSION["'\'']?[[:space:]]*:'
	local name_key='^          [[:space:]]*["'\'']?name["'\'']?[[:space:]]*:'
	job="$(publish_job_block "$1")" || return 1
	record="$(policy_step_block - 'Record immutable digest' <<<"$job" | step_block_lines env)" || ok=false
	upload="$(policy_step_block - 'Upload digest and SBOM' <<<"$job" | step_block_lines with)" || ok=false
	while IFS= read -r line; do
		if [[ "$line" =~ $digest_key ]]; then
			digests=$((digests + 1))
			[[ "$line" == "          DIGEST: \${{ steps.publish.outputs.digest }}" ]] || ok=false
		elif [[ "$line" =~ $version_key ]]; then
			versions=$((versions + 1))
			[[ "$line" == "          VERSION: \${{ steps.publish.outputs.version }}" ]] || ok=false
		fi
	done <<<"$record"
	while IFS= read -r line; do
		if [[ "$line" =~ $name_key ]]; then
			names=$((names + 1))
			[[ "$line" == '          name: '?*"-\${{ steps.publish.outputs.version }}" && "$line" != *'#'* ]] || ok=false
		fi
	done <<<"$upload"
	if [[ "$ok" != true ]] || ((digests != 1 || versions != 1 || names != 1)); then
		printf 'publish summary and artifact must use composite outputs\n' >&2
		return 1
	fi
}

# Re-expand each planted source so input substitution and nested steps are under test too.
check_publish_source() {
	local caller="$1" expanded="$2"
	python3 -B "${repo_root:?}/scripts/ci/composite_expand.py" "$caller" >"$expanded" || return 1
	check_caller_outputs "$caller" || return 1
	check_workflow "$expanded" || return 1
	check_step_controls "$expanded"
}

# Missing or moved controls must fail for their own reason, never an unrelated parse error.
plant_publish_change() {
	local source="$1" edit="$2" message="$3"
	sed "$edit" "$repo_root/.github/$source" >"$fixture/$source" || return 1
	expect_failure_msg --exact "$message" check_publish_source "$fixture/workflows/$workflow_file" "$copy" || return 1
	cp "$repo_root/.github/$source" "$fixture/$source"
}

# Dropping one release step, or one line of the audit step, must change the job outline.
check_publication_order() {
	local marker
	for marker in 'Audit hash-locked dependencies before publishing' "$smoke_step" 'Tag verified candidate' \
		'Sign image digest' 'Attest build provenance' 'Attest SBOM'; do
		plant_publish_change "$action" "/^    - name: $marker\$/,/^    - /{ /^    - name: $marker\$/d; /^    - /!d; }" "$copy publish job outline differs" || return 1
	done
	plant_publish_change "$action" '/Audit hash-locked dependencies before publishing/{n;d;}' \
		"$copy publish job outline differs"
}

# A caller must call the action unconditionally, use its outputs and pass its own file name and tag prefix.
check_caller_bindings() {
	local key sibling="${foreign_ref##*/}" caller="workflows/$workflow_file"
	local output_msg='publish summary and artifact must use composite outputs'
	local message="$copy must run $identity_step exactly with $workflow_file $tag_prefix"
	for key in if continue-on-error; do
		plant_publish_change "$caller" "/^        id: publish\$/a\\
        $key: true" \
			"composite expansion failed: conditional composite call: $key" || return 1
	done
	plant_publish_change "$caller" 's/steps\.publish\.outputs\.digest/steps.image.outputs.digest/' \
		"$output_msg" || return 1
	plant_publish_change "$caller" '/^          VERSION:/s/steps\.publish\.outputs\.version/steps.version.outputs.value/' \
		"$output_msg" || return 1
	plant_publish_change "$caller" '/^          name: tiny-/s/steps\.publish\.outputs\.version/steps.version.outputs.value/' \
		"$output_msg" || return 1
	plant_publish_change "$caller" \
		'/^          DIGEST: /{h;s/^          /          # /;p;g;s/steps\.publish\.outputs\.digest/steps.image.outputs.digest/;}' \
		"$output_msg" || return 1
	plant_publish_change "$caller" \
		'/^          VERSION: /{h;s/^          /          # /;p;g;s/steps\.publish\.outputs\.version/steps.version.outputs.value/;}' \
		"$output_msg" || return 1
	plant_publish_change "$caller" \
		'/^          name: tiny-/{h;s/^          /          # /;p;g;s/steps\.publish\.outputs\.version/steps.version.outputs.value/;}' \
		"$output_msg" || return 1
	plant_publish_change "$caller" \
		'/^          DIGEST: /{h;s/steps\.publish\.outputs\.digest/steps.image.outputs.digest/;G;s/\n          / # /;}' \
		"$output_msg" || return 1
	plant_publish_change "$caller" \
		"/^          name: tiny-/{s/steps\\.publish\\.outputs\\.version/steps.version.outputs.value/;s/\$/ # -\${{ steps.publish.outputs.version }}/;}" \
		"$output_msg" || return 1
	plant_publish_change "$caller" "/^      - name: Record immutable digest\$/,/^      - /{
		s/steps\\.publish\\.outputs\\.digest/steps.image.outputs.digest/
		/^          set -euo pipefail\$/a\\
          DIGEST: \${{ steps.publish.outputs.digest }}
	}" "$output_msg" || return 1
	plant_publish_change "$caller" "/^      - name: Record immutable digest\$/,/^      - /{
		s/^          DIGEST:/          WRONG_DIGEST:/
		/^          set -euo pipefail\$/a\\
          DIGEST: \${{ steps.publish.outputs.digest }}
	}" "$output_msg" || return 1
	plant_publish_change "$caller" 's/workflow-file: .*/workflow-file: other.yml/' "$message" || return 1
	plant_publish_change "$caller" "s/tag-prefix: .*/tag-prefix: ${sibling%v1.2.3}/" "$message" || return 1
	plant_publish_change "$action" '/WORKFLOW_FILE:/d' "$message" || return 1
	plant_publish_change "$action" "/Verify published supply-chain identity/,\$s/^        TAG_PREFIX: .*/        TAG_PREFIX: other-/" "$message"
}

# The shipped caller and action pass first, then each planted change must be refused.
check_composite_mutations() {
	local fixture="$suite_root/fixture/.github" copy="$suite_root/expanded.yml" action=actions/publish-tiny-image/action.yml
	local caller="workflows/$workflow_file" plan="$suite_root/plan"
	mkdir -p "$fixture/workflows" "$fixture/actions" || return 1
	cp -R "$repo_root/.github/actions/"{publish-tiny-image,setup-image-signing} "$fixture/actions/" || return 1
	cp "$repo_root/.github/$caller" "$fixture/$caller" || return 1
	check_publish_source "$fixture/$caller" "$copy" || return 1
	check_caller_bindings || return 1
	check_publication_order || return 1
	check_step_controls "$workflow" "$plan" || return 1
	check_control_gaps || return 1
	if [[ "$workflow_file" == tiny-trainer-images.yml ]]; then
		plant_publish_change "$caller" '/^          - trainer: litert/d' "$copy publish job outline differs"
	else
		plant_publish_change "$action" '/SIDECAR_SKIP_BUILD:/d' \
			"$copy must set SIDECAR_SKIP_BUILD=1 when smoking publish candidate"
	fi
}

# Step-relative offsets survive both input substitution and expansion of the nested installer.
check_control_gaps() {
	local step offset line source
	while IFS=$'\t' read -r step offset line; do
		source="$action"
		if [[ "$step" == 'Record immutable digest' || "$step" == 'Upload digest and SBOM' ]]; then
			source="$caller"
		fi
		awk -v step="$step" -v offset="$offset" '
			/^ +- name: / { title = $0; sub(/^ +- name: /, "", title); start = NR }
			title == step && NR == start + offset { removed++; next }
			{ print }
			END { if (removed != 1) exit 1 }
		' "$repo_root/.github/$source" >"$fixture/$source" || return 1
		python3 -B "$repo_root/scripts/ci/composite_expand.py" "$fixture/$caller" >"$copy" || return 1
		expect_failure_msg --exact "$copy missing or moved control in $step: $line" check_step_controls "$copy" || return 1
		cp "$repo_root/.github/$source" "$fixture/$source" || return 1
	done <"$plan"
}

# Bind workflow expectations once for all checks and faults in an image suite.
publish_fixture() {
	workflow_file="${1:?expected a workflow file}"
	tag_prefix="${2:?expected a tag prefix}"
	publish_environment="${3:?expected an environment}"
	enable_variable="${4:?expected an enable variable}"
	image="ghcr.io/plurano/${5:?expected an image}@sha256:$(printf 'a%.0s' {1..64})"
	workflow="$suite_root/$workflow_file"
	python3 -B "${repo_root:?}/scripts/ci/composite_expand.py" "$repo_root/.github/workflows/$workflow_file" >"$workflow"
	source_sha="$(printf 'b%.0s' {1..40})"
	source_ref="refs/tags/${tag_prefix}v1.2.3"
	foreign_ref="${6:?expected a foreign tag}"
}

# Install executable stand-ins before running either the real verifier or a planted copy.
run_publish_suite() {
	local verifier="${repo_root:?}/scripts/ci/tiny-trainer-verify-image.sh" tool
	mkdir -p "$suite_root/bin" || return 1
	for tool in cosign gh; do
		cp "${BASH_SOURCE[0]}" "$suite_root/bin/$tool" || return 1
		chmod +x "$suite_root/bin/$tool" || return 1
	done
	# No transcript exists yet, and an empty one proves nothing either.
	expect_failure_msg --exact 'missing verifier transcript for the unmodified publish policy' \
		check_publish_mutations "$workflow" "$verifier" || return 1
	: >"$suite_root/calls" || return 1
	expect_failure_msg --exact 'missing verifier transcript for the unmodified publish policy' \
		check_publish_mutations "$workflow" "$verifier" || return 1
	check_publish_policy "$workflow" "$verifier" || return 1
	check_composite_mutations || return 1
	check_publish_mutations "$workflow" "$verifier"
}

# Print the publish job alone, so a control in another job cannot stand in for a missing one.
publish_job_block() {
	awk '
		/^  publish:/ { active = 1; print; next }
		active && /^  [^ #]/ { exit }
		active { print }
	' "${1:?expected a workflow file}"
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
