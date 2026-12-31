#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root
# shellcheck source=scripts/ci/lib/policy-test.sh
. "$repo_root/scripts/ci/lib/policy-test.sh"
fixture_dir="$(mktemp -d "${TMPDIR:-/tmp}/golusoris-trivy-policy.XXXXXX")"
readonly fixture_dir
trap 'rm -rf "$fixture_dir"' EXIT

root_dependencies="$(go -C "$repo_root" list -deps ./...)"

# check_expiry VEX PRODUCT LABEL TODAY: the statement for PRODUCT must carry a date that has not passed.
check_expiry() {
	local vex="$1" product="$2" label="$3" today="$4" expires
	expires="$(jq -r --arg id "$product" \
		'first(.statements[] | select(any(.products[]; .["@id"] == $id))) | .status_notes // "" | sub("^expires: "; "")' \
		"$vex")"
	if [[ ! "$expires" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]]; then
		printf 'OpenVEX %s exception names no expiry date\n' "$label" >&2
		return 1
	fi
	if [[ "$today" > "$expires" ]]; then
		printf 'OpenVEX %s exception expired on %s\n' "$label" "$expires" >&2
		return 1
	fi
}

# A package exception holds while neither the package nor a subpackage of it is in a checked
# import graph and its date has not passed.
check_go_package_exception() {
	local vex="$1" product="$2" package="$3" dependencies="$4" today="$5"
	if ! jq -e --arg id "$product" \
		'any(.statements[]; any(.products[]; .["@id"] == $id))' "$vex" >/dev/null; then
		printf 'OpenVEX has no statement for %s\n' "$product" >&2
		return 1
	fi
	local imported
	imported="$(awk -v p="$package" '$0 == p || index($0, p "/") == 1' <<<"$dependencies" | sed -n '1p')"
	if [[ -n "$imported" ]]; then
		printf 'OpenVEX exception is stale: %s is in the import graph\n' "$imported" >&2
		return 1
	fi
	check_expiry "$vex" "$product" "$package" "$today"
}

# shellcheck source=scripts/ci/pillow-vex-exception.sh
. "$repo_root/scripts/ci/pillow-vex-exception.sh"

# OSV-Scanner ignores GHSA-fjhj-hvgg-j937 for every module in a manifest.
check_otlp_versions() {
	python3 -B - "$repo_root/scripts/ci" "$1" <<'PY'
import sys
from pathlib import Path

sys.path.insert(0, sys.argv[1])
import ci_scope
import gomod
import repo_git

root = Path(sys.argv[2])
otlp = "go.opentelemetry.io/otel/exporters/otlp/"
minimums = {
    # The advisory text gives the upper bounds missing from the base modules' OSV ranges.
    otlp + "otlptrace": "v1.3.0",
    otlp + "otlpmetric": "v0.26.0",
    otlp + "internal/retry": None,
    otlp + "otlptrace/otlptracegrpc": "v1.48.0",
    otlp + "otlptrace/otlptracehttp": "v1.48.0",
    otlp + "otlpmetric/otlpmetricgrpc": "v1.48.0",
    otlp + "otlpmetric/otlpmetrichttp": "v1.48.0",
    otlp + "otlplog/otlploggrpc": "v0.24.0",
    otlp + "otlplog/otlploghttp": "v0.24.0",
}

def check_version(module, version, location):
    """Apply the same advisory boundary to requirements and replacement targets."""
    if module not in minimums:
        return
    floor = minimums[module]
    if floor is None:
        sys.exit(f"{location} has no fixed release for GHSA-fjhj-hvgg-j937")
    if not version or not gomod.meets_release(version, floor):
        sys.exit(f"{location} below {floor} for GHSA-fjhj-hvgg-j937")

try:
    manifests = repo_git.staged_entries(root, "go.mod")
    if not 1 <= len(manifests) <= ci_scope.MAX_MODULES:
        print(f"Unexpected tracked go.mod count: {len(manifests)}", file=sys.stderr)
        sys.exit(3)
    for path in manifests:
        manifest = gomod.read_go_mod(root / path)
        for module, version in manifest.versions:
            check_version(module, version, f"{path}: {module} {version}")
        for replacement in manifest.replacements:
            old = replacement.old_path
            new = replacement.new_path
            source = f"{old} {replacement.old_version}" if replacement.old_version else old
            target = f"{new} {replacement.new_version}" if replacement.new_version else new
            location = f"{path}: replace {source} => {target}"
            if old in minimums and old != new:
                sys.exit(f"{location} changes module path for GHSA-fjhj-hvgg-j937")
            check_version(new, replacement.new_version, location)
except (repo_git.GitError, gomod.GoModError) as error:
    print(error, file=sys.stderr)
    sys.exit(3)
PY
}

# Set refusal_status to the exit code that a case requires; any failure passes without it.
expect_refusal() {
	local want="$1" check="$2" output status=0
	shift 2
	output="$("$check" "$@" 2>&1)" || status=$?
	if ((status == 0)); then
		printf 'OpenVEX policy accepted a case it must refuse: %s\n' "$want" >&2
		exit 1
	fi
	if [[ "$output" != *"$want"* ]]; then
		printf 'OpenVEX policy refused for another reason: got "%s", want "%s"\n' "$output" "$want" >&2
		exit 1
	fi
	if ((status != ${refusal_status:-$status})); then
		printf 'OpenVEX policy refused "%s" with exit %d, want %d\n' "$want" "$status" "$refusal_status" >&2
		exit 1
	fi
}

readonly vex_file="$repo_root/.trivy/openvex.json"
policy_date="$(date -u +%F)"
readonly policy_date
jq 'del(.statements[].status_notes)' "$vex_file" >"$fixture_dir/undated-vex.json"

readonly openpgp_product='pkg:golang/golang.org/x/crypto'
readonly openpgp_package='golang.org/x/crypto/openpgp'
graph_dependencies="$root_dependencies"$'\n'"$(go -C "$repo_root/core" list -deps ./...)"
readonly graph_dependencies
check_go_package_exception "$vex_file" "$openpgp_product" "$openpgp_package" "$graph_dependencies" "$policy_date"
expect_refusal 'is in the import graph' check_go_package_exception \
	"$vex_file" "$openpgp_product" "$openpgp_package" "$graph_dependencies"$'\n'"$openpgp_package" "$policy_date"
# The advisory lists the subpackages too; armor does not import the parent package.
expect_refusal 'openpgp/armor is in the import graph' check_go_package_exception \
	"$vex_file" "$openpgp_product" "$openpgp_package" "$graph_dependencies"$'\n'"$openpgp_package/armor" "$policy_date"
# A sibling package that only shares the name prefix is not the advisory's package.
check_go_package_exception \
	"$vex_file" "$openpgp_product" "$openpgp_package" "$graph_dependencies"$'\n'"${openpgp_package}x" "$policy_date"
expect_refusal 'expired on' check_go_package_exception \
	"$vex_file" "$openpgp_product" "$openpgp_package" "$graph_dependencies" 9999-12-31
expect_refusal 'names no expiry date' check_go_package_exception \
	"$fixture_dir/undated-vex.json" "$openpgp_product" "$openpgp_package" "$graph_dependencies" "$policy_date"
jq --arg id "$openpgp_product" 'del(.statements[] | select(any(.products[]; .["@id"] == $id)))' \
	"$vex_file" >"$fixture_dir/no-openpgp-vex.json"
expect_refusal 'no statement for' check_go_package_exception \
	"$fixture_dir/no-openpgp-vex.json" "$openpgp_product" "$openpgp_package" "$graph_dependencies" "$policy_date"

check_otlp_versions "$repo_root"
check_pillow_exception "$vex_file" "$repo_root"
(
	# Keep the fixture independent of the calling hook's index and Git configuration.
	for git_var in "${!GIT_@}"; do unset "$git_var"; done
	export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1

	readonly tree="$fixture_dir/python" pillow_vex="$fixture_dir/pillow-vex.json"
	git init -q "$tree"
	readonly otlp='go.opentelemetry.io/otel/exporters/otlp'
	readonly grpc="$otlp/otlptrace/otlptracegrpc"
	mkdir "$tree/nested"
	printf 'module example.com/root\n' >"$tree/go.mod"
	printf 'module example.com/nested\nrequire %s v1.48.0\nrequire %s/otlpmetric v0.26.0\n' "$grpc" "$otlp" >"$tree/nested/go.mod"
	refusal_status=3 expect_refusal 'tracked go.mod count' check_otlp_versions "$tree"
	git -C "$tree" add go.mod nested/go.mod
	check_otlp_versions "$tree"
	while read -r exporter version; do
		printf 'module example.com/nested\nrequire %s/%s %s // indirect\n' "$otlp" "$exporter" "$version" >"$tree/nested/go.mod"
		refusal_status=1 expect_refusal "nested/go.mod: $otlp/$exporter $version" check_otlp_versions "$tree"
	done <<'CASES'
otlptrace/otlptracegrpc v1.47.0
otlptrace/otlptracegrpc v1.9.0
otlptrace/otlptracehttp v1.48.0-rc.1
otlpmetric/otlpmetricgrpc v1.47.0
otlpmetric/otlpmetrichttp v1.48.0-rc.1
otlplog/otlploggrpc v0.23.0
otlplog/otlploghttp v0.24.0-rc.1
otlptrace v1.2.0
otlpmetric v0.25.0
CASES

	printf 'module example.com/nested\nrequire %s/internal/retry v1.17.0\n' "$otlp" >"$tree/nested/go.mod"
	refusal_status=1 expect_refusal "nested/go.mod: $otlp/internal/retry v1.17.0 has no fixed release" check_otlp_versions "$tree"

	# A safe requirement must not mask a replacement in the same manifest.
	write_otlp_replacement() {
		printf 'module example.com/nested\nrequire %s v1.48.0\nreplace %s\n' "$grpc" "$1" >"$tree/nested/go.mod"
	}
	for directive in \
		"$grpc => $grpc v1.47.0" \
		"$grpc v1.48.0 => $grpc v1.47.0" \
		"$grpc => example.com/fork v1.0.0" \
		"$grpc => ../local" \
		"example.com/other => $grpc v1.47.0" \
		"example.com/other => $otlp/internal/retry v1.18.0"; do
		write_otlp_replacement "$directive"
		refusal_status=1 expect_refusal "nested/go.mod: replace $directive" check_otlp_versions "$tree"
	done
	for directive in \
		"$grpc => $grpc v1.48.0" \
		"$grpc v1.48.0 => $grpc v1.49.0" \
		"$grpc => $grpc v1.48.1-0.20261201000000-abcdef012345" \
		"example.com/other => ../local"; do
		write_otlp_replacement "$directive"
		check_otlp_versions "$tree"
	done

	cat >"$pillow_vex" <<'JSON'
{"statements": [{
  "vulnerability": {"name": "GHSA-fixture"},
  "products": [{"@id": "pkg:pypi/pillow@13.0.0"}],
  "status": "not_affected"
}]}
JSON
	printf 'class MyImageMathHelper: pass\n' >"$tree/helper.py"
	printf 'ImageMath\n' >"$tree/notes.txt"
	printf 'from PIL import ImageMath\n' >"$tree/example.py"
	git -C "$tree" add helper.py notes.txt
	check_pillow_exception "$pillow_vex" "$tree"
	# The release job runs the script itself, which checks the repository it lies in.
	mkdir -p "$tree/scripts/ci" "$tree/.trivy"
	cp "$repo_root/scripts/ci/pillow-vex-exception.sh" "$tree/scripts/ci/"
	cp "$pillow_vex" "$tree/.trivy/openvex.json"
	expect_success bash "$tree/scripts/ci/pillow-vex-exception.sh"
	git -C "$tree" add example.py
	refusal_status=1 expect_refusal 'GHSA-fixture exception is stale: example.py' bash "$tree/scripts/ci/pillow-vex-exception.sh"
	refusal_status=1 expect_refusal 'GHSA-fixture exception is stale: example.py' check_pillow_exception "$pillow_vex" "$tree"

	jq '.statements[0].products[0]["@id"] = "pkg:pypi/pillow-helper@1"' "$pillow_vex" >"$fixture_dir/no-pillow.json"
	check_pillow_exception "$fixture_dir/no-pillow.json" "$tree"
	jq '.statements[0].status = "affected"' "$pillow_vex" >"$fixture_dir/affected.json"
	check_pillow_exception "$fixture_dir/affected.json" "$tree"

	printf 'from PIL import Image\n' >"$tree/example.py"
	printf 'from PIL import _imagingmath\n' >"$tree/types.pyi"
	git -C "$tree" add types.pyi
	expect_refusal 'GHSA-fixture exception is stale: types.pyi' check_pillow_exception "$pillow_vex" "$tree"

	# Stop Git discovering a parent repository when TMPDIR is inside a worktree.
	printf 'gitdir: missing\n' >"$fixture_dir/.git"
	refusal_status=3 expect_refusal 'git grep failed' check_pillow_exception "$pillow_vex" "$fixture_dir"
	printf '{' >"$fixture_dir/broken.json"
	refusal_status=3 expect_refusal 'jq: ' check_pillow_exception "$fixture_dir/broken.json" "$tree"
	for name in null '""' '" "' 7 '["GHSA-fixture"]'; do
		jq --argjson name "$name" '.statements[0].vulnerability.name = $name' "$pillow_vex" >"$fixture_dir/unnamed.json"
		refusal_status=3 expect_refusal 'has no advisory ID' check_pillow_exception "$fixture_dir/unnamed.json" "$tree"
	done
)

write_fake() {
	local body="$1"
	local dollar='$'
	{
		printf '%s\n' '#!/usr/bin/env bash' 'set -euo pipefail'
		printf '%s\n' "if [[ \"${dollar}{1:-}\" == \"--version\" ]]; then" \
			'  printf "Version: 0.74.0\\n"' '  exit 0' 'fi'
		printf '%s\n' "$body"
	} >"$fixture_dir/trivy"
	chmod +x "$fixture_dir/trivy"
}

write_fake 'printf "clean scan\\n"'
TRIVY_BIN="$fixture_dir/trivy" expect_success bash "$repo_root/scripts/ci/trivy-scan.sh"

write_fake 'printf "%s\\n" "WARN [helm scanner] Skipping chart" >&2'
if TRIVY_BIN="$fixture_dir/trivy" bash "$repo_root/scripts/ci/trivy-scan.sh" >/dev/null 2>&1; then
	printf 'Trivy policy accepted a skipped Helm chart\n' >&2
	exit 1
fi

write_fake 'exit 9'
if TRIVY_BIN="$fixture_dir/trivy" bash "$repo_root/scripts/ci/trivy-scan.sh" >/dev/null 2>&1; then
	printf 'Trivy policy hid scanner failure\n' >&2
	exit 1
fi

printf 'Trivy fail-closed policy controls passed\n'
