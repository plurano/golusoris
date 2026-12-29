#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

readonly core_schema_repo='https://github.com/yannh/kubernetes-json-schema'
readonly crd_schema_repo='https://github.com/datreeio/CRDs-catalog'
work_root=""
schema_stage=""

# Removes per-run temporary directories and any unpublished private schema staging tree on exit.
cleanup_work_dirs() {
	rm -rf -- ${work_root:+"$work_root"} ${schema_stage:+"$schema_stage"}
}

# Parses optional --root PATH so policy tests can run against isolated fixture repositories.
resolve_scan_root() {
	local default_root="$1"
	shift
	if (($# == 0)); then
		printf '%s\n' "$default_root"
		return 0
	fi
	if (($# != 2)) || [[ "$1" != --root ]]; then
		printf 'usage: %s [--root PATH | --cache-key]\n' "$0" >&2
		return 2
	fi
	(cd "$2" && pwd)
}

# Prints the immutable schema cache key from tools/tool-versions.env without invoking Git or Helm.
print_cache_key() {
	local repo_root="$1"
	unset KUBERNETES_SCHEMA_VERSION KUBERNETES_SCHEMA_COMMIT CRD_SCHEMA_COMMIT KUBECONFORM_VERSION
	# shellcheck source=/dev/null
	. "$repo_root/tools/tool-versions.env"
	local name
	for name in KUBERNETES_SCHEMA_VERSION KUBERNETES_SCHEMA_COMMIT CRD_SCHEMA_COMMIT KUBECONFORM_VERSION; do
		if [[ -z "${!name:-}" ]]; then
			printf 'missing required schema cache pin: %s\n' "$name" >&2
			return 1
		fi
	done
	printf 'kubeconform-schemas-%s-%s-%s-%s\n' \
		"$KUBERNETES_SCHEMA_VERSION" "$KUBERNETES_SCHEMA_COMMIT" \
		"$CRD_SCHEMA_COMMIT" "$KUBECONFORM_VERSION"
}

# Excludes non-Kubernetes YAML and deleted paths (1) while letting grep surface read errors (2).
has_resource_headers() {
	local path="$1"
	[[ -f "$path" ]] &&
		grep -Eq '^apiVersion:[[:space:]]*[^[:space:]]+' "$path" &&
		grep -Eq '^kind:[[:space:]]*[^[:space:]]+' "$path"
}

# Stages NUL-delimited Git file listings to files so process substitution cannot mask Git or sort errors.
list_static_candidates() {
	local root="$1"
	if [[ -z "$work_root" ]]; then
		trap cleanup_work_dirs EXIT
		work_root="$(mktemp -d "${TMPDIR:-/tmp}/golusoris-kubeconform.XXXXXX")"
	fi
	local raw_list="$work_root/static-raw.nul"
	local ls_err="$work_root/static-ls.err"
	sorted_candidates="$work_root/static-sorted.nul"
	if ! git -C "$root" ls-files -z --cached --others --exclude-standard -- \
		'deploy/*.yaml' 'deploy/*.yml' 'deploy/**/*.yaml' 'deploy/**/*.yml' \
		>"$raw_list" 2>"$ls_err" || [[ -s "$ls_err" ]]; then
		printf 'failed to list static manifests under %s: %s\n' "$root" "$(<"$ls_err")" >&2
		return 1
	fi
	if ! sort -z -u <"$raw_list" >"$sorted_candidates"; then
		printf 'failed to sort static manifests under %s\n' "$root" >&2
		return 1
	fi
}

# Appends one readable non-Helm Kubernetes manifest while refusing symlinks and header-probe read errors.
append_static_manifest() {
	local root="$1"
	local relative="$2"
	case "$relative" in
	deploy/helm/*) return 0 ;;
	esac
	if [[ -L "$root/$relative" ]]; then
		printf 'kubeconform refuses symlink input: %s\n' "$relative" >&2
		return 1
	fi
	local header_rc=0
	has_resource_headers "$root/$relative" || header_rc=$?
	if ((header_rc == 0)); then
		static_files+=("$relative")
	elif ((header_rc != 1)); then
		printf 'kubeconform cannot read manifest: %s\n' "$relative" >&2
		return 1
	fi
}

# Selects tracked and non-ignored untracked static manifests while refusing symlinks and unreadable paths.
collect_static_manifests() {
	local root="$1"
	if [[ ! -d "$root/deploy" || ! -d "$root/deploy/helm" ]]; then
		printf 'Kubernetes validation requires deploy/ and deploy/helm/: %s\n' "$root" >&2
		return 1
	fi
	local sorted_candidates=""
	list_static_candidates "$root"
	local -a candidates=()
	mapfile -d '' candidates <"$sorted_candidates"
	static_files=()
	local relative
	for relative in ${candidates[@]+"${candidates[@]}"}; do
		append_static_manifest "$root" "$relative"
	done
	if ((${#static_files[@]} == 0 || ${#static_files[@]} > 1024)); then
		printf 'static Kubernetes manifest count outside bound 1..1024: %d\n' \
			"${#static_files[@]}" >&2
		return 1
	fi
}

# Stages static manifests and default plus feature-complete Helm renders into one tree.
stage_manifests() {
	local root="$1"
	local stage="$2"
	mkdir -p "$stage/static" "$stage/rendered"
	staged_files=()
	local relative destination
	for relative in "${static_files[@]}"; do
		destination="$stage/static/$relative"
		mkdir -p "$(dirname "$destination")"
		install -m 0644 "$root/$relative" "$destination"
		staged_files+=("$destination")
	done
	local helm_bin chart digest
	helm_bin="$(resolve_pinned_helm "$HELM_VERSION")"
	chart="$root/deploy/helm"
	digest='sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
	local -a common_args=(
		template golusoris "$chart"
		--set-string "image.digest=$digest"
	)
	"$helm_bin" "${common_args[@]}" >"$stage/rendered/default.yaml"
	"$helm_bin" "${common_args[@]}" \
		--set ingress.enabled=true \
		--set autoscaling.enabled=true \
		--set serviceMonitor.enabled=true \
		--set backup.enabled=true \
		--set-string backup.image.repository=registry.example.test/platform/postgres-backup \
		--set-string "backup.image.digest=$digest" \
		--set-string backup.s3.bucket=golusoris-backups \
		>"$stage/rendered/features.yaml"
	staged_files+=("$stage/rendered/default.yaml" "$stage/rendered/features.yaml")
}

# Extracts validated [a-z0-9.-] API groups from staged manifests so CRD checkout stays minimal.
collect_crd_groups() {
	local LC_ALL=C
	local -a groups=()
	mapfile -t groups < <(
		awk '
			/^[[:blank:]]*apiVersion:[[:blank:]]*/ {
				val = $0
				sub(/^[[:blank:]]*apiVersion:[[:blank:]]*/, "", val)
				if (match(val, /^"[^"]*"/) || match(val, /^'\''[^'\'']*'\''/)) {
					val = substr(val, 2, RLENGTH - 2)
				}
				slash = index(val, "/")
				if (slash > 0) {
					print substr(val, 1, slash - 1)
				}
			}
		' "$@" | sort -u
	)
	if ((${#groups[@]} == 0 || ${#groups[@]} > 64)); then
		printf 'CRD API group count outside bound 1..64: %d\n' "${#groups[@]}" >&2
		return 1
	fi
	crd_patterns=()
	local group
	for group in "${groups[@]}"; do
		if [[ ! "$group" =~ ^[a-z0-9.-]+$ ]]; then
			printf 'invalid CRD API group: %s\n' "$group" >&2
			return 1
		fi
		crd_patterns+=("/$group/")
	done
}

# Rejects a reused schema tree whose commit, index, or working tree drifted from the repository pin.
verify_schema_tree() {
	local tree="$1"
	local commit="$2"
	local -a git_cmd=(git --no-optional-locks -C "$tree" --git-dir="$tree/.git" --work-tree="$tree")
	local head others
	if ! head="$(GIT_ALLOW_PROTOCOL=none "${git_cmd[@]}" rev-parse --verify HEAD 2>/dev/null)"; then
		head=none
	fi
	if [[ "$head" != "$commit" ]] ||
		! GIT_ALLOW_PROTOCOL=none "${git_cmd[@]}" diff --quiet --no-ext-diff --no-textconv --ignore-submodules=none >/dev/null 2>&1 ||
		! GIT_ALLOW_PROTOCOL=none "${git_cmd[@]}" diff-index --cached --quiet HEAD >/dev/null 2>&1 ||
		! others="$(GIT_ALLOW_PROTOCOL=none "${git_cmd[@]}" ls-files -o 2>&1)" ||
		[[ -n "$others" ]]; then
		printf 'cached schema tree %s must be clean at %s (HEAD=%s)\n' \
			"$tree" "$commit" "$head" >&2
		return 1
	fi
}

# Reuses a verified tree in KUBECONFORM_SCHEMA_DIR or atomically publishes a private checkout.
ensure_schema_tree() {
	local tree="$1"
	local url="$2"
	local commit="$3"
	shift 3
	if [[ -e "$tree" ]]; then
		verify_schema_tree "$tree" "$commit"
		return
	fi
	mkdir -p -- "$(dirname "$tree")"
	trap cleanup_work_dirs EXIT
	schema_stage="$(mktemp -d "${tree%/}.tmp.XXXXXX")"
	fetch_pinned_tree "$url" "$commit" "$schema_stage" "$@"
	local rename_err=""
	if ! rename_err="$(
		python3 -c 'import os, sys
try:
	os.rename(sys.argv[1], sys.argv[2])
except OSError as err:
	sys.exit(str(err))' "$schema_stage" "$tree" 2>&1
	)"; then
		rm -rf -- "$schema_stage"
		schema_stage=""
		if [[ -e "$tree" ]]; then
			verify_schema_tree "$tree" "$commit"
			return
		fi
		printf 'failed to publish schema tree %s: %s\n' "$tree" "$rename_err" >&2
		return 1
	fi
	schema_stage=""
}

# Populates schema_dir from KUBECONFORM_SCHEMA_DIR or per-run sparse checkouts.
prepare_schemas() {
	local core_url="$1"
	local crd_url="$2"
	if [[ -n "${KUBECONFORM_SCHEMA_DIR:-}" ]]; then
		mkdir -p -- "$KUBECONFORM_SCHEMA_DIR"
		schema_dir="$(cd "$KUBECONFORM_SCHEMA_DIR" && pwd)"
		ensure_schema_tree "$schema_dir/core" "$core_url" "$KUBERNETES_SCHEMA_COMMIT" \
			"/${KUBERNETES_SCHEMA_VERSION}-standalone-strict/"
		ensure_schema_tree "$schema_dir/crds" "$crd_url" "$CRD_SCHEMA_COMMIT" '/*'
		return 0
	fi
	schema_dir="$work_root/schemas"
	collect_crd_groups "${staged_files[@]}"
	fetch_pinned_tree "$core_url" "$KUBERNETES_SCHEMA_COMMIT" "$schema_dir/core" \
		"/${KUBERNETES_SCHEMA_VERSION}-standalone-strict/"
	fetch_pinned_tree "$crd_url" "$CRD_SCHEMA_COMMIT" "$schema_dir/crds" \
		"${crd_patterns[@]}"
}

# Extracts the first token of kubeconform -v; returns non-zero when probing fails.
kubeconform_version() {
	local probe
	probe="$("$1" -v 2>&1)" || return
	awk 'NR == 1 { print $1; exit }' <<<"$probe"
}

# Validates an explicit KUBECONFORM_BIN or adopts an ambient binary only at the pinned version.
resolve_kubeconform_bin() {
	kubeconform_bin="${KUBECONFORM_BIN:-}"
	local actual_version ambient_bin ambient_version
	if [[ -n "$kubeconform_bin" ]]; then
		if [[ ! -x "$kubeconform_bin" ]]; then
			printf 'KUBECONFORM_BIN is not executable: %s\n' "$kubeconform_bin" >&2
			return 1
		fi
		if ! actual_version="$(kubeconform_version "$kubeconform_bin")" ||
			[[ "$actual_version" != "$KUBECONFORM_VERSION" ]]; then
			printf 'kubeconform version is %s, want %s\n' \
				"${actual_version:-unknown}" "$KUBECONFORM_VERSION" >&2
			return 1
		fi
	elif ambient_bin="$(command -v kubeconform)" &&
		ambient_version="$(kubeconform_version "$ambient_bin")" &&
		[[ "$ambient_version" == "$KUBECONFORM_VERSION" ]]; then
		kubeconform_bin="$ambient_bin"
	fi
}

# Builds strict kubeconform flags pointing strictly at local core and CRD schema file templates.
build_kubeconform_args() {
	local schema_root="$1"
	local manifest_root="$2"
	local core_schema="${schema_root}/core/{{.NormalizedKubernetesVersion}}-standalone{{.StrictSuffix}}/{{.ResourceKind}}{{.KindSuffix}}.json"
	local crd_schema="${schema_root}/crds/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json"
	kubeconform_args=(
		-strict
		-summary
		-exit-on-error
		-n 4
		-kubernetes-version "${KUBERNETES_SCHEMA_VERSION#v}"
		-schema-location "$core_schema"
		-schema-location "$crd_schema"
		-skip AppStack
		"$manifest_root"
	)
}

# Selects native host-path execution or a networkless read-only Docker container mounting /schemas.
build_validator_cmd() {
	local selected_kubeconform="$1"
	local host_schemas="$2"
	local host_manifests="$3"
	if [[ -n "$selected_kubeconform" ]]; then
		build_kubeconform_args "$host_schemas" "$host_manifests"
		validator_cmd=("$selected_kubeconform" "${kubeconform_args[@]}")
		return 0
	fi
	local docker_bin="${DOCKER_BIN:-}"
	if [[ -z "$docker_bin" ]] && command -v docker >/dev/null; then
		docker_bin="$(command -v docker)"
	fi
	if [[ -z "$docker_bin" || ! -x "$docker_bin" ]]; then
		printf 'kubeconform %s or Docker is required\n' "$KUBECONFORM_VERSION" >&2
		return 1
	fi
	build_kubeconform_args /schemas /manifests
	local image="ghcr.io/yannh/kubeconform:${KUBECONFORM_VERSION}@${KUBECONFORM_IMAGE_DIGEST}"
	validator_cmd=(
		"$docker_bin"
		run --rm
		--network none
		--read-only
		--cap-drop ALL
		--security-opt no-new-privileges
		-u "$(id -u):$(id -g)"
		--tmpfs '/tmp:rw,noexec,nosuid,size=32m'
		-v "$host_manifests:/manifests:ro"
		-v "$host_schemas:/schemas:ro"
		"$image"
		"${kubeconform_args[@]}"
	)
}

# Drops the repository variables a Git hook exports, else init and checkout would hit the caller's repository.
drop_git_hook_env() {
	local vars
	vars="$(git rev-parse --local-env-vars)"
	local -a names=()
	mapfile -t names <<<"$vars"
	unset "${names[@]}"
}

# Orchestrates manifest discovery, offline schema staging, and strict kubeconform validation.
main() {
	local repo_root scan_root
	repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
	if (($# == 1)) && [[ "$1" == --cache-key ]]; then
		print_cache_key "$repo_root"
		return 0
	fi
	drop_git_hook_env
	scan_root="$(resolve_scan_root "$repo_root" "$@")"
	# shellcheck source=/dev/null
	. "$repo_root/tools/tool-versions.env"
	# shellcheck source=scripts/ci/lib/helm.sh
	. "$repo_root/scripts/ci/lib/helm.sh"
	# shellcheck source=scripts/ci/lib/schemas.sh
	. "$repo_root/scripts/ci/lib/schemas.sh"

	local -a static_files=() staged_files=() crd_patterns=() kubeconform_args=() validator_cmd=()
	local kubeconform_bin="" schema_dir=""
	collect_static_manifests "$scan_root"
	resolve_kubeconform_bin

	local stage="$work_root/manifests"
	stage_manifests "$scan_root" "$stage"
	prepare_schemas "$core_schema_repo" "$crd_schema_repo"
	build_validator_cmd "$kubeconform_bin" "$schema_dir" "$stage"
	"${validator_cmd[@]}"

	printf 'kubeconform %s: %d static files plus 2 Helm renders passed Kubernetes %s schemas\n' \
		"$KUBECONFORM_VERSION" "${#static_files[@]}" "$KUBERNETES_SCHEMA_VERSION"
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
	main "$@"
fi
