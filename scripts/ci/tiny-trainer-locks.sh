#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

# renovate: datasource=docker depName=ghcr.io/astral-sh/uv
UV_VERSION=0.12.17-debian-slim
UV_DIGEST=sha256:1c97a153d9c2308c89ca4fb19766483db3256a86313806fed99b1c59a9767b6e
UV_IMAGE="ghcr.io/astral-sh/uv:${UV_VERSION}@${UV_DIGEST}"
# renovate: datasource=pypi depName=pip-audit
PIP_AUDIT_VERSION=2.10.1
MAX_LOCK_TARGETS=4
MAX_LOCK_CONTEXTS=5
MAX_DOCKERFILE_LINES=256
AUDIT_PYTHON_VERSION=3.11.16
COPIER_LOCK_TARGET=internal/scaffold/copier
COPIER_PYTHON_VERSION=3.11
# Per-context upload cutoffs keep --check reproducible; scripts/ci/regenerate.py moves one
# to the regen time minus the Renovate minimumReleaseAge when Renovate changes that context's pins.
GEMMA_LOCK_EXCLUDE_NEWER=2026-12-14T17:37:50Z
LITERT_LOCK_EXCLUDE_NEWER=2026-12-14T08:00:55Z
SIDECAR_LOCK_EXCLUDE_NEWER=2026-10-17T00:00:00Z
COPIER_LOCK_EXCLUDE_NEWER=2026-12-27T15:25:02Z
AUDIT_LOCK_EXCLUDE_NEWER=2026-12-03T07:13:06Z
LOCK_TARGETS=(ai/tiny/trainers/gemma ai/tiny/trainers/litert ai/tiny/serve/tflite/sidecar "$COPIER_LOCK_TARGET")
LOCK_CUTOFF_NAMES=(GEMMA_LOCK_EXCLUDE_NEWER LITERT_LOCK_EXCLUDE_NEWER SIDECAR_LOCK_EXCLUDE_NEWER COPIER_LOCK_EXCLUDE_NEWER)
# certifi below 2026.10.19 trusts compromised emSign roots (PYSEC-2026-4320); only certifi moves past a lock's cutoff.
LOCK_CERTIFI_EXCLUDE_NEWER=certifi=2026-10-21T00:00:00Z
tiny_trainer_lock_tmp=
process_locks_versions=()
process_locks_cutoffs=()

cleanup_lock_tmp() {
	if [[ -n "$tiny_trainer_lock_tmp" ]]; then
		find "$tiny_trainer_lock_tmp" -depth -delete
	fi
}

# Compile a hashed requirements.lock in UV_IMAGE so every host resolves identical pins and hashes.
compile_lock() {
	local source="$1" python_version="$2" work="$3" cutoff="$4" uid gid
	shift 4
	uid="$(id -u)" || return 1
	gid="$(id -g)" || return 1
	mkdir -p "$work" || return 1
	install -m 0644 "$source" "$work/requirements.in" || return 1
	docker run --rm \
		--user "$uid:$gid" \
		--env HOME=/src \
		--env UV_CACHE_DIR=/src/.uv-cache \
		--env UV_PYTHON_INSTALL_DIR=/src/.uv-python \
		--mount "type=bind,src=$work,dst=/src" \
		--workdir /src \
		"$UV_IMAGE" uv pip compile --quiet --generate-hashes --no-emit-index-url \
		--exclude-newer "$cutoff" --exclude-newer-package "$LOCK_CERTIFI_EXCLUDE_NEWER" \
		--python-version "$python_version" "$@" --output-file requirements.lock requirements.in
}

# Compile one target lock, adding --universal for the cross-platform copier host tool.
compile_target_lock() {
	local root="$1" target="$2" python_version="$3" work="$4" cutoff="$5"
	if [[ "$target" == "$COPIER_LOCK_TARGET" ]]; then
		compile_lock "$root/$target/requirements.in" "$python_version" "$work" "$cutoff" --universal
		return
	fi
	compile_lock "$root/$target/requirements.in" "$python_version" "$work" "$cutoff"
}

# Chain header writes and lock copy so any read or write failure propagates under || callers.
add_spdx_header() {
	local generated="$1"
	local destination="$2"
	{
		printf '%s\n' '# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>' &&
			printf '# %s-%s: %s\n' SPDX License-Identifier EUPL-1.2 &&
			printf '%s\n' '#' &&
			cat "$generated"
	} >"$destination"
}

# Install or compare a completed SPDX-prefixed candidate.
materialize_lock() {
	local mode="$1"
	local candidate="$2"
	local committed="$3"
	if [[ "$mode" == --write ]]; then
		install -m 0644 "$candidate" "$committed" || return 1
	elif ! cmp -s "$candidate" "$committed"; then
		# diff exits 1 for the difference cmp found and 2 when the committed lock is unreadable;
		# both outcomes mean the lock is stale, so the diff only informs the report below.
		local diff_status=0
		diff -u "$committed" "$candidate" || diff_status=$?
		if ((diff_status > 1)); then
			printf 'cannot diff committed lock (diff exit %d)\n' "$diff_status" >&2
		fi
		printf '%s is stale; run scripts/ci/tiny-trainer-locks.sh --write\n' \
			"${committed#"$PWD"/}" >&2
		return 1
	fi
}

# Scan every lock before reporting tool failures, including exit 1 without a report.
run_audit_container() {
	local root="$1" audit_home="$2" uid gid
	shift 2
	uid="$(id -u)" || return 3
	gid="$(id -g)" || return 3
	mkdir -p "$audit_home" || return 3
	# A reused report could make a fatal scanner exit look like a finding.
	mkdir "$audit_home/reports" || return 3
	docker run --rm \
		--user "$uid:$gid" \
		--env HOME=/audit \
		--env AUDIT_HOME=/audit \
		--env AUDIT_SRC=/src \
		--env UV_CACHE_DIR=/audit/.uv-cache \
		--env UV_PYTHON_INSTALL_DIR=/audit/.uv-python \
		--env "AUDIT_PYTHON_VERSION=$AUDIT_PYTHON_VERSION" \
		--mount "type=bind,src=$audit_home,dst=/audit" \
		--mount "type=bind,src=$root,dst=/src,readonly" \
		"$UV_IMAGE" sh -eu -c '
			uv venv --python "$AUDIT_PYTHON_VERSION" "$AUDIT_HOME/venv" || exit 3
			uv pip install --python "$AUDIT_HOME/venv/bin/python" --require-hashes \
				--no-deps --no-build --requirement /src/scripts/ci/tiny-trainer-pip-audit.lock || exit 3
			index=0
			status=0
			for lock in "$@"; do
				report="$AUDIT_HOME/reports/$index.json"
				rc=0
				"$AUDIT_HOME/venv/bin/pip-audit" --strict --require-hashes --disable-pip \
					--progress-spinner off --format json --output "$report" \
					--requirement "$AUDIT_SRC/$lock" </dev/null || rc=$?
				printf "%s\n" "$rc" >"$AUDIT_HOME/reports/$index.rc" || exit 3
				if [ "$rc" -gt 1 ] || [ ! -s "$report" ]; then
					printf "pip-audit tool error for %s (exit %s, expected %s)\n" "$lock" "$rc" "$report" >&2
					status=3
				fi
				index=$((index + 1))
			done
			exit "$status"
		' audit-locks "$@" || return 3
}

# Validate before Docker, then apply waivers only to individual reported findings.
# A scope drops the locks of other images, but never the lock of pip-audit, which runs in the release job.
audit_locks() {
	local root="$1" scope="${2-}" audit_home="$tiny_trainer_lock_tmp/audit"
	local -a locks=(scripts/ci/tiny-trainer-pip-audit.lock) targets=("${LOCK_TARGETS[@]}")
	local -a lock_args=()
	local target lock ignores scripts status=0
	if [[ -n "$scope" ]]; then
		targets=("$scope")
		lock_args=(--scoped)
	fi
	for target in "${targets[@]}"; do
		locks+=("$target/requirements.lock")
	done
	for lock in "${locks[@]}"; do
		lock_args+=(--lock "$lock")
	done
	scripts="$(dirname "${BASH_SOURCE[0]}")" || return 3
	local -a helper=(python3 -B "$scripts/osv-ignores.py" --root "$root" "${lock_args[@]}")
	ignores="$("${helper[@]}" pip-ignores)" || return 3
	if [[ -n "$ignores" ]]; then
		printf 'pip-audit ignores: %s\n' "${ignores//$'\n'/, }" || return 3
	fi
	run_audit_container "$root" "$audit_home" "${locks[@]}" || return 3
	"${helper[@]}" pip-verdict --reports "$audit_home/reports" || status=$?
	case "$status" in
		0 | 1) return "$status" ;;
		*) return 3 ;;
	esac
}

# Pin lock resolution to the exact three-part Python version declared in the image Dockerfile.
extract_dockerfile_python_version() {
	local path="$1"
	local dockerfile="$path"
	if [[ -d "$dockerfile" ]]; then
		dockerfile="$dockerfile/Dockerfile"
	fi
	if [[ ! -f "$dockerfile" ]]; then
		printf '%s: Dockerfile not found\n' "$dockerfile" >&2
		return 1
	fi
	local line line_count=0
	local -a matches=()
	while IFS= read -r line || [[ -n "$line" ]]; do
		((line_count += 1))
		if ((line_count > MAX_DOCKERFILE_LINES)); then
			printf '%s: exceeds line bound of %d lines\n' "$dockerfile" "$MAX_DOCKERFILE_LINES" >&2
			return 1
		fi
		if [[ "$line" =~ ^[[:space:]]*ARG[[:space:]]+PYTHON_IMAGE= ]]; then
			matches+=("$line")
		fi
	done <"$dockerfile" || return 1

	if ((${#matches[@]} == 0)); then
		printf '%s: missing ARG PYTHON_IMAGE= directive\n' "$dockerfile" >&2
		return 1
	fi
	if ((${#matches[@]} > 1)); then
		printf '%s: multiple ARG PYTHON_IMAGE= directives found (%d)\n' "$dockerfile" "${#matches[@]}" >&2
		return 1
	fi

	local matched="${matches[0]}"
	if [[ ! "$matched" =~ python:([^-]+)- ]]; then
		printf '%s: cannot extract version from ARG PYTHON_IMAGE directive: %s\n' "$dockerfile" "$matched" >&2
		return 1
	fi
	local version="${BASH_REMATCH[1]}"
	if [[ ! "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
		printf '%s: invalid python version "%s"; must match ^[0-9]+\\.[0-9]+\\.[0-9]+$\n' "$dockerfile" "$version" >&2
		return 1
	fi
	printf '%s\n' "$version"
}

# Return 0 when the mode flag names a supported subcommand, or 1 otherwise.
lock_mode_valid() {
	case "$1" in
		--check | --write | --audit | --contexts) return 0 ;;
		*) return 1 ;;
	esac
}

# Only --audit takes a scope, and only one known target.
lock_scope_valid() {
	local target
	if (($# < 2)); then
		return 0
	fi
	if (($# > 2)) || [[ "$1" != --audit ]]; then
		return 1
	fi
	for target in "${LOCK_TARGETS[@]}"; do
		if [[ "$2" == "$target" ]]; then
			return 0
		fi
	done
	return 1
}

# Print tab-separated cutoff variable, lockfile, and input source rows.
print_lock_contexts() {
	local index
	for index in "${!LOCK_TARGETS[@]}"; do
		printf '%s\t%s\t%s\n' \
			"${LOCK_CUTOFF_NAMES[$index]}" \
			"${LOCK_TARGETS[$index]}/requirements.lock" \
			"file:${LOCK_TARGETS[$index]}/requirements.in"
	done
	printf '%s\t%s\t%s\n' \
		AUDIT_LOCK_EXCLUDE_NEWER \
		scripts/ci/tiny-trainer-pip-audit.lock \
		"pin:pip-audit==$PIP_AUDIT_VERSION"
}

# Validate the CLI mode and check, write, audit, or list lock contexts.
main() {
	local mode="${1:---check}" scope="${2-}"
	if ! lock_mode_valid "$mode" || ! lock_scope_valid "$@"; then
		printf 'usage: %s [--check|--write|--audit [target]|--contexts]\n' "${0##*/}" >&2
		return 2
	fi
	if [[ "$mode" == --contexts ]]; then
		print_lock_contexts
		return
	fi
	local root scripts failure=1
	if [[ "$mode" == --audit ]]; then
		failure=3
	fi
	scripts="$(dirname "${BASH_SOURCE[0]}")" || return "$failure"
	root="$(cd "$scripts/../.." && pwd)" || return "$failure"
	tiny_trainer_lock_tmp="$(mktemp -d "${TMPDIR:-/tmp}/tiny-trainer-locks.XXXXXX")" || return "$failure"
	process_locks "$mode" "$root" "$failure" "$scope"
}

# Use the ADR minimum Python version for copier, which builds no container image.
target_python_version() {
	local root="$1" target="$2"
	if [[ "$target" == "$COPIER_LOCK_TARGET" ]]; then
		printf '%s\n' "$COPIER_PYTHON_VERSION"
		return
	fi
	extract_dockerfile_python_version "$root/$target/Dockerfile"
}

# Resolve every target Python version before compiling or running an unscoped audit.
collect_target_versions() {
	local root="$1" failure="$2" target version
	process_locks_versions=()
	for target in "${LOCK_TARGETS[@]}"; do
		version="$(target_python_version "$root" "$target")" || return "$failure"
		process_locks_versions+=("$version")
	done
}

# Require equal target, version, and cutoff counts so no context is silently skipped.
validate_lock_authority() {
	local failure="$1" name
	process_locks_cutoffs=()
	: "$GEMMA_LOCK_EXCLUDE_NEWER" "$LITERT_LOCK_EXCLUDE_NEWER" "$SIDECAR_LOCK_EXCLUDE_NEWER" "$COPIER_LOCK_EXCLUDE_NEWER"
	for name in "${LOCK_CUTOFF_NAMES[@]}"; do
		process_locks_cutoffs+=("${!name}")
	done
	if ((${#LOCK_TARGETS[@]} == MAX_LOCK_TARGETS && ${#process_locks_versions[@]} == MAX_LOCK_TARGETS && ${#process_locks_cutoffs[@]} == MAX_LOCK_TARGETS)); then
		return 0
	fi
	printf 'lock authority must contain exactly %d target entries\n' "$MAX_LOCK_TARGETS" >&2
	return "$failure"
}

# Finish every candidate before a late compile or header failure can leave a partial update.
compile_all_locks() {
	local mode="$1" root="$2" failure="$3" index target work
	local -a work_dirs=() destinations=()
	for index in "${!LOCK_TARGETS[@]}"; do
		target="${LOCK_TARGETS[$index]}"
		work="$tiny_trainer_lock_tmp/target-$index"
		compile_target_lock "$root" "$target" "${process_locks_versions[$index]}" \
			"$work" "${process_locks_cutoffs[$index]}" || return "$failure"
		work_dirs+=("$work")
		destinations+=("$root/$target/requirements.lock")
	done
	printf 'pip-audit==%s\n' "$PIP_AUDIT_VERSION" >"$tiny_trainer_lock_tmp/pip-audit.in" || return "$failure"
	work="$tiny_trainer_lock_tmp/pip-audit"
	compile_lock "$tiny_trainer_lock_tmp/pip-audit.in" "$AUDIT_PYTHON_VERSION" "$work" \
		"$AUDIT_LOCK_EXCLUDE_NEWER" || return "$failure"
	work_dirs+=("$work")
	destinations+=("$root/scripts/ci/tiny-trainer-pip-audit.lock")

	for work in "${work_dirs[@]}"; do
		add_spdx_header "$work/requirements.lock" "$work/requirements.with-spdx.lock" || return "$failure"
	done
	for index in "${!work_dirs[@]}"; do
		materialize_lock "$mode" "${work_dirs[$index]}/requirements.with-spdx.lock" \
			"${destinations[$index]}" || return "$failure"
	done
	printf 'tiny trainer locks: %s (%d contexts)\n' "${mode#--}" "$MAX_LOCK_CONTEXTS" || return "$failure"
}

# Validate targets and Dockerfiles before running --check, --write, or --audit.
process_locks() {
	local mode="$1" root="$2" failure="$3" scope="$4"
	if [[ -n "$scope" ]]; then
		audit_locks "$root" "$scope" || return $?
		printf 'tiny trainer locks: audit (%s and pip-audit)\n' "$scope" || return 3
		return 0
	fi
	collect_target_versions "$root" "$failure" || return "$failure"
	validate_lock_authority "$failure" || return "$failure"
	if [[ "$mode" == --audit ]]; then
		audit_locks "$root" || return $?
		printf 'tiny trainer locks: audit (%d contexts)\n' "$MAX_LOCK_CONTEXTS" || return 3
		return 0
	fi
	compile_all_locks "$mode" "$root" "$failure"
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
	trap cleanup_lock_tmp EXIT
	main "$@"
fi
