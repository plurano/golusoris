#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
helper="$repo_root/scripts/ci/tiny-trainer-manifest-identity.py"
readonly repo_root helper

# shellcheck source=scripts/ci/lib/policy-test.sh
. "$repo_root/scripts/ci/lib/policy-test.sh"
# shellcheck source=scripts/ci/lib/publish-policy.sh
. "$repo_root/scripts/ci/lib/publish-policy.sh"
policy_suite_init "tiny-trainer-publish-policy"

# Stdin SHA-256 helper so synthetic test manifests produce exact payload digests.
sha256_digest() {
	python3 -I -c 'import hashlib,sys; print(hashlib.sha256(sys.stdin.buffer.read()).hexdigest())'
}

# Manifest JSON check so malformed, mismatched, or untrusted manifests are rejected.
check_manifest_json() {
	local json="$1"
	shift
	printf '%s' "$json" | python3 -B "$helper" "$@"
}

# Image config check so mismatched platforms, revisions, or release labels are rejected.
check_config_json() {
	local json="$1"
	shift
	python3 -B "$helper" --config "$@" <<<"$json"
}

# Workflow policy check so release pipelines cannot bypass required supply-chain controls.
check_workflow() {
	local path="$1"
	check_publish_literals "$path" || return 1
	check_publish_release "$path" tiny-trainer-publish TINY_TRAINER_PUBLISH_ENABLED tiny-trainers- || return 1
	check_publish_job_shape "$path" || return 1
	check_manifest_identity "$path" 'tiny-trainer-images.yml tiny-trainers-' || return 1
	check_publish_exclusions "$path" 'cosign attach sbom'
}

# Audit toolchain check so vulnerability scanners cannot resolve unpinned tools at runtime.
check_audit_toolchain() {
	local path="$1"
	local lock="$2"
	local audit_version
	local -a literals=(
		'/src/scripts/ci/tiny-trainer-pip-audit.lock'
		'--require-hashes'
		'--no-deps'
		'--no-build'
	)
	require_literal "$path" "${literals[@]}" || return 1
	if grep -Eq '(^|[[:space:]])(uvx|pipx)([[:space:]]|$)' "$path"; then
		printf '%s resolves the vulnerability-audit environment at runtime\n' "$path" >&2
		return 1
	fi
	audit_version="$(sed -n 's/^PIP_AUDIT_VERSION=//p' "$path")"
	if [[ -z "$audit_version" ]] || ! grep -Fq "pip-audit==$audit_version" "$lock"; then
		printf '%s does not lock its declared pip-audit release\n' "$lock" >&2
		return 1
	fi
}

workflow="$repo_root/.github/workflows/tiny-trainer-images.yml"
image="ghcr.io/plurano/tiny-gemma-trainer@sha256:$(printf 'a%.0s' {1..64})"
source_sha="$(printf 'b%.0s' {1..40})"
source_ref='refs/tags/tiny-trainers-v1.2.3'
check_publish_policy "$workflow" "$image" "$source_sha" "$source_ref" tiny-trainer-images.yml tiny-trainers-

# shellcheck source=tools/tool-versions.env
. "$repo_root/tools/tool-versions.env"
cosign_version_pattern="^GitVersion:[[:space:]]+v?${COSIGN_VERSION//./\\.}(\\+dirty)?[[:space:]]*$"
grep -Eq "$cosign_version_pattern" <<<"GitVersion: v${COSIGN_VERSION}+dirty"
if grep -Eq "$cosign_version_pattern" <<<"GitVersion: v99.99.99"; then
	printf 'Cosign version check accepted a foreign release\n' >&2
	exit 1
fi
if grep -Eq "$cosign_version_pattern" <<<"GitVersion: v${COSIGN_VERSION}+dirty.untrusted"; then
	printf 'Cosign version check accepted foreign build metadata\n' >&2
	exit 1
fi

config_digest="sha256:$(printf 'c%.0s' {1..64})"
check_manifest_json \
	"{\"schemaVersion\":2,\"mediaType\":\"application/vnd.oci.image.manifest.v1+json\",\"config\":{\"digest\":\"$config_digest\"}}" \
	"$config_digest" >/dev/null
check_manifest_json \
	"{\"schemaVersion\":2,\"mediaType\":\"application/vnd.docker.distribution.manifest.v2+json\",\"config\":{\"digest\":\"$config_digest\"}}" \
	"$config_digest" >/dev/null
expect_failure check_manifest_json '{"mediaType":"application/vnd.oci.image.index.v1+json","manifests":[]}' "$config_digest"

valid_index='{"mediaType":"application/vnd.oci.image.index.v1+json","manifests":[{"digest":"sha256:'"$(printf 'e%.0s' {1..64})"'","platform":{"architecture":"amd64","os":"linux"}},{"digest":"sha256:'"$(printf 'f%.0s' {1..64})"'","platform":{"architecture":"arm64","os":"linux"}}]}'
valid_index_digest="sha256:$(printf '%s' "$valid_index" | sha256_digest)"
check_manifest_json "$valid_index" "$valid_index_digest" --index >/dev/null
expect_failure check_manifest_json "$valid_index" "$config_digest" --index
amd64_only_index='{"mediaType":"application/vnd.oci.image.index.v1+json","manifests":[{"digest":"sha256:'"$(printf 'e%.0s' {1..64})"'","platform":{"architecture":"amd64","os":"linux"}}]}'
amd64_only_digest="sha256:$(printf '%s' "$amd64_only_index" | sha256_digest)"
expect_failure check_manifest_json "$amd64_only_index" "$amd64_only_digest" --index
empty_index='{"mediaType":"application/vnd.oci.image.index.v1+json","manifests":[]}'
empty_index_digest="sha256:$(printf '%s' "$empty_index" | sha256_digest)"
expect_failure check_manifest_json "$empty_index" "$empty_index_digest" --index
expect_failure python3 -B "$helper" --index
bad_platform_index='{"mediaType":"application/vnd.oci.image.index.v1+json","manifests":[{"digest":"sha256:'"$(printf 'e%.0s' {1..64})"'","platform":"not-a-dict"}]}'
bad_platform_digest="sha256:$(printf '%s' "$bad_platform_index" | sha256_digest)"
expect_failure check_manifest_json "$bad_platform_index" "$bad_platform_digest" --index

wrong_digest="sha256:$(printf 'd%.0s' {1..64})"
expect_failure check_manifest_json "{\"mediaType\":\"application/vnd.oci.image.manifest.v1+json\",\"config\":{\"digest\":\"$wrong_digest\"}}" "$config_digest"
containerd_manifest=$(printf '{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json","config":{"digest":"%s"}}' "$config_digest")
containerd_digest="sha256:$(printf '%s' "$containerd_manifest" | sha256_digest)"
check_manifest_json "$containerd_manifest" "$containerd_digest" >/dev/null
different_digest="sha256:$(printf '%s ' "$containerd_manifest" | sha256_digest)"
expect_failure check_manifest_json "$containerd_manifest" "$different_digest"
index_manifest='{"mediaType":"application/vnd.oci.image.index.v1+json","manifests":[]}'
index_digest="sha256:$(printf '%s' "$index_manifest" | sha256_digest)"
expect_failure check_manifest_json "$index_manifest" "$index_digest"
if head -c 1048577 /dev/zero | \
	python3 -B "$helper" "$config_digest" \
	>/dev/null 2>&1; then
	printf 'oversized remote manifest accepted\n' >&2
	exit 1
fi

check_audit_toolchain "$repo_root/scripts/ci/tiny-trainer-locks.sh" \
	"$repo_root/scripts/ci/tiny-trainer-pip-audit.lock"

mutable_audit="$suite_root/mutable-audit.sh"
cp "$repo_root/scripts/ci/tiny-trainer-locks.sh" "$mutable_audit"
printf '%s\n' 'uvx pip-audit' >>"$mutable_audit"
expect_failure check_audit_toolchain "$mutable_audit" \
	"$repo_root/scripts/ci/tiny-trainer-pip-audit.lock"

unlocked_audit="$suite_root/unlocked-audit.sh"
sed 's/^PIP_AUDIT_VERSION=.*/PIP_AUDIT_VERSION=9.9.9/' \
	"$repo_root/scripts/ci/tiny-trainer-locks.sh" >"$unlocked_audit"
expect_failure check_audit_toolchain "$unlocked_audit" \
	"$repo_root/scripts/ci/tiny-trainer-pip-audit.lock"

test_source="https://github.com/plurano/golusoris"
test_rev="$(printf 'a%.0s' {1..40})"
test_ver="v1.2.3"
valid_amd64_config=$(printf '{"architecture":"amd64","os":"linux","config":{"Labels":{"org.opencontainers.image.source":"%s","org.opencontainers.image.revision":"%s","org.opencontainers.image.version":"%s"}}}' \
	"$test_source" "$test_rev" "$test_ver")
valid_arm64_config=$(printf '{"architecture":"arm64","os":"linux","config":{"Labels":{"org.opencontainers.image.source":"%s","org.opencontainers.image.revision":"%s","org.opencontainers.image.version":"%s"}}}' \
	"$test_source" "$test_rev" "$test_ver")

# Valid amd64 and arm64 configs pass
check_config_json "$valid_amd64_config" linux/amd64 "$test_source" "$test_rev" "$test_ver" >/dev/null
check_config_json "$valid_arm64_config" linux/arm64 "$test_source" "$test_rev" "$test_ver" >/dev/null

# arm64 revision mismatch FAIL
mismatch_rev="$(printf 'b%.0s' {1..40})"
expect_failure_msg "revision label mismatch" \
	check_config_json "$valid_arm64_config" linux/arm64 "$test_source" "$mismatch_rev" "$test_ver"

# missing Labels FAIL
missing_labels_config='{"architecture":"amd64","os":"linux","config":{}}'
expect_failure_msg "Labels is missing or not an object" \
	check_config_json "$missing_labels_config" linux/amd64 "$test_source" "$test_rev" "$test_ver"

# Labels not dict FAIL
labels_not_dict_config='{"architecture":"amd64","os":"linux","config":{"Labels":"not-a-dict"}}'
expect_failure_msg "Labels is missing or not an object" \
	check_config_json "$labels_not_dict_config" linux/amd64 "$test_source" "$test_rev" "$test_ver"

# platform mismatch (amd64 config checked as linux/arm64) FAIL
expect_failure_msg "platform mismatch" \
	check_config_json "$valid_amd64_config" linux/arm64 "$test_source" "$test_rev" "$test_ver"

# unknown platform linux/s390x FAIL
expect_failure_msg "unsupported platform" \
	check_config_json "$valid_amd64_config" linux/s390x "$test_source" "$test_rev" "$test_ver"

# 4 or 6 args -> rc 2
status_4=0
python3 -B "$helper" \
	--config linux/amd64 "$test_source" "$test_rev" >/dev/null 2>&1 || status_4=$?
if (( status_4 != 2 )); then
	printf 'expected rc 2 for 4 args, got %d\n' "$status_4" >&2
	exit 1
fi
status_6=0
python3 -B "$helper" \
	--config linux/amd64 "$test_source" "$test_rev" "$test_ver" "extra" >/dev/null 2>&1 || status_6=$?
if (( status_6 != 2 )); then
	printf 'expected rc 2 for 6 args, got %d\n' "$status_6" >&2
	exit 1
fi

# revision not 40-hex FAIL
expect_failure_msg "revision is not a 40-character hex SHA-1" \
	check_config_json "$valid_amd64_config" linux/amd64 "$test_source" 'not-a-40-hex-revision' "$test_ver"

check_publish_mutations "$workflow"

deprecated_sbom="$suite_root/deprecated-sbom.yml"
cp "$workflow" "$deprecated_sbom"
printf '%s\n' '      # cosign attach sbom' >>"$deprecated_sbom"
expect_failure check_workflow "$deprecated_sbom"

skipped_resume="$suite_root/skipped-resume.yml"
awk '{ print } /- name: Sign image digest/ { print "        if: steps.existing.outputs.exists != \047true\047" }' \
	"$workflow" >"$skipped_resume"
expect_failure check_workflow "$skipped_resume"

with_hardcoded_repo="$suite_root/with-hardcoded-repo.yml"
sed 's/image: tiny-gemma-trainer/image: ghcr.io\/golusoris\/tiny-gemma-trainer/' \
	"$workflow" >"$with_hardcoded_repo"
expect_failure check_workflow "$with_hardcoded_repo"

with_hardcoded_plurano_repo="$suite_root/with-hardcoded-plurano-repo.yml"
sed 's/image: tiny-gemma-trainer/image: ghcr.io\/plurano\/tiny-gemma-trainer/' \
	"$workflow" >"$with_hardcoded_plurano_repo"
expect_failure check_workflow "$with_hardcoded_plurano_repo"

printf 'tiny trainer publication policy tests passed\n'
