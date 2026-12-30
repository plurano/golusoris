#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

readonly max_c_files=1024
work=''

cleanup() {
	if [[ -n "$work" && -d "$work" ]]; then
		find "$work" -depth -delete
	fi
}

trap cleanup EXIT

usage() {
	printf 'usage: %s [--root PATH] [--write]\n' "${0##*/}" >&2
}

parse_args() {
	root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
	write=false
	while (( $# > 0 )); do
		case "$1" in
			--root)
				[[ $# -ge 2 ]] || { usage; return 2; }
				root="$(cd "$2" && pwd)"
				shift 2
			;;
			--write)
				write=true
				shift
			;;
			*)
				usage
				return 2
			;;
		esac
	done
}

# collect_files appends the C sources in CI scope to files; a changed header selects every source.
collect_files() {
	local listing rc=0
	if [[ -f "$root/scripts/ci/ci_scope.py" ]]; then
		python3 "$root/scripts/ci/ci_scope.py" --root "$root" any '*.h' || rc=$?
		case "$rc" in
			# A changed header can affect any translation unit: check them all.
			0) listing="$(env CI_SCOPE_BASE= python3 "$root/scripts/ci/ci_scope.py" --root "$root" files '*.c')" || return 1 ;;
			1) listing="$(python3 "$root/scripts/ci/ci_scope.py" --root "$root" files '*.c')" || return 1 ;;
			*) return 1 ;;
		esac
	else
		listing="$(git -C "$root" ls-files --cached --others --exclude-standard -- '*.c')" || return 1
	fi

	append_source_files Clang "$root" "$max_c_files" <<<"$listing"
}

resolve_headers() {
	if [[ -n "${CILIUM_EBPF_HEADERS:-}" ]]; then
		(cd "$CILIUM_EBPF_HEADERS" && pwd)
		return
	fi
	local module_dir replacement
	replacement="$(GOFLAGS=-mod=readonly go -C "$root" list -m -f '{{if .Replace}}{{.Replace.Path}}{{end}}' github.com/cilium/ebpf)"
	if [[ -n "$replacement" ]]; then
		printf 'c-quality refuses a replaced github.com/cilium/ebpf module\n' >&2
		return 1
	fi
	# go list reports an empty Dir until the module is in the module cache.
	GOFLAGS=-mod=readonly go -C "$root" mod download github.com/cilium/ebpf || return
	module_dir="$(GOFLAGS=-mod=readonly go -C "$root" list -m -f '{{.Dir}}' github.com/cilium/ebpf)"
	if [[ -z "$module_dir" ]]; then
		printf 'c-quality could not locate the github.com/cilium/ebpf module directory\n' >&2
		return 1
	fi
	(cd "$module_dir/examples/headers" && pwd)
}

# Compile and clang-tidy one C or BPF source in a networkless, read-only container pinned to CLANG_VERSION.
run_clang() {
	local source="$1"
	local output="$2"
	# The child Bash expands the quoted script after Docker starts it.
	# shellcheck disable=SC2016 # Child shell expands the quoted script after Docker starts it.
	run_unprivileged_container "$docker_bin" 64m \
		--network none --read-only --cap-drop ALL \
		--platform linux/amd64 \
		-e TMPDIR=/tmp \
		-e EXPECTED_CLANG_VERSION="$CLANG_VERSION" \
		-v "$root:/repo:ro" \
		-v "$headers:/tool/include/bpf:ro" \
		-v "$work:/out:rw" \
		-w /repo \
		--entrypoint bash \
		"$image" -euo pipefail -c '
			source=$1
			output=$2
			clang_version="$(clang --version)"; grep -Fq "clang version ${EXPECTED_CLANG_VERSION}" <<<"$clang_version"
			common=(-Wall -Wextra -Werror -isystem /tool/include -isystem /usr/include/x86_64-linux-gnu)
			if [[ $source == *.bpf.c ]]; then
				compile=(-O2 -g -target bpf -D__TARGET_ARCH_x86 -ffile-prefix-map=/repo=. -fdebug-prefix-map=/repo=. "${common[@]}")
				clang "${compile[@]}" -c "/repo/$source" -o "/out/$output"
				clang-tidy --quiet -warnings-as-errors="*" "/repo/$source" -- "${compile[@]}"
				llvm-strip -g "/out/$output"
			else
				compile=(-std=c17 "${common[@]}")
				clang "${compile[@]}" -fsyntax-only "/repo/$source"
				clang-tidy --quiet -warnings-as-errors="*" "/repo/$source" -- "${compile[@]}"
			fi
		' _ "$source" "$output"
}

# main compiles and lints the selected C files; --write stores the rebuilt eBPF objects instead of comparing them.
main() {
	local script_root
	script_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
	# shellcheck source=scripts/ci/lib/lint-tools.sh
	. "$script_root/scripts/ci/lib/lint-tools.sh"
	parse_args "$@"
	readonly root write
	git -C "$root" rev-parse --is-inside-work-tree >/dev/null
	[[ -f "$root/.clang-tidy" ]] || { printf 'missing Clang-Tidy configuration: %s\n' "$root/.clang-tidy" >&2; return 1; }

	# shellcheck source=/dev/null
	. "$root/tools/tool-versions.env"
	docker_bin="${DOCKER_BIN:-}"
	if [[ -z "$docker_bin" ]] && command -v docker >/dev/null; then
		docker_bin="$(command -v docker)"
	fi
	if [[ -z "$docker_bin" || ! -x "$docker_bin" ]]; then
		printf 'Docker is required for digest-pinned Clang %s\n' "$CLANG_VERSION" >&2
		return 1
	fi

	local -a files=()
	collect_files
	if (( ${#files[@]} == 0 )); then
		if [[ -n "${CI_SCOPE_BASE:-}" ]]; then
			printf 'ci-scope: no C files changed; skipping c-quality\n'
			return 0
		fi
		printf 'Clang selected no repository C files\n' >&2
		return 1
	fi

	headers="$(resolve_headers)"
	readonly headers
	for header in bpf_helpers.h bpf_helper_defs.h bpf_endian.h; do
		[[ -f "$headers/$header" ]] || { printf 'missing pinned eBPF header: %s\n' "$header" >&2; return 1; }
	done
	work="$(mktemp -d "${TMPDIR:-/tmp}/golusoris-clang.XXXXXX")"
	image="silkeh/clang:${CLANG_IMAGE_TAG}@${CLANG_IMAGE_DIGEST}"
	readonly image docker_bin

	local source object output
	for source in "${files[@]}"; do
		output="${source//\//__}.o"
		run_clang "$source" "$output"
		[[ "$source" == *.bpf.c ]] || continue
		object="${source%.c}.o"
		if [[ "$write" == true ]]; then
			install -m 0644 "$work/$output" "$root/$object"
		elif [[ ! -f "$root/$object" ]] || ! cmp -s "$work/$output" "$root/$object"; then
			printf 'eBPF object differs: %s; run scripts/ci/c-quality.sh --write\n' "$object" >&2
			return 1
		fi
	done
	printf 'Clang/clang-tidy: %d repository C files passed\n' "${#files[@]}"
}

main "$@"
