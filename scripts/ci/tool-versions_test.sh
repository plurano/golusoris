#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root

check_llvm_mingw_pin() {
	python3 - "$1" "$repo_root/renovate.json" <<'PY'
import json
import pathlib
import re
import sys

content = pathlib.Path(sys.argv[1]).read_text(encoding="utf-8")
version = re.findall(r"(?m)^LLVM_MINGW_VERSION=([0-9]{8})$", content)
digest = re.findall(r"(?m)^LLVM_MINGW_UCRT_AARCH64_SHA256=([0-9a-f]{64})$", content)
if len(version) != 1 or len(digest) != 1:
    raise SystemExit("llvm-mingw requires one dated version and one SHA-256 archive digest")
managers = json.loads(pathlib.Path(sys.argv[2]).read_text(encoding="utf-8"))["customManagers"]
paired = [manager for manager in managers if manager.get("depNameTemplate") == "mstorsjo/llvm-mingw"]
if len(paired) != 1:
    raise SystemExit("llvm-mingw requires exactly one paired Renovate manager")
manager = paired[0]
if manager.get("datasourceTemplate") != "github-release-attachments" or manager.get("versioningTemplate") != "loose":
    raise SystemExit("llvm-mingw pair requires release-attachment datasource and loose versioning")
pattern = re.sub(r"\(\?<([A-Za-z]+)>", r"(?P<\1>", manager["matchStrings"][0])
matches = [match.groupdict() for match in re.finditer(pattern, content)]
if matches != [dict(currentValue=version[0], currentDigest=digest[0])]:
    raise SystemExit("llvm-mingw version and digest must match one adjacent Renovate pair")
for generic_pattern in managers[0]["matchStrings"]:
    pattern = re.sub(r"\(\?<([A-Za-z]+)>", r"(?P<\1>", generic_pattern)
    if any("LLVM_MINGW_VERSION=" in match.group() for match in re.finditer(pattern, content)):
        raise SystemExit("llvm-mingw version must not also match the generic Renovate manager")
PY
}
check_llvm_mingw_pin "$repo_root/tools/tool-versions.env"

duplicate_pins="$(awk -F= '/^[A-Za-z0-9_]+=/ { print $1 }' "$repo_root/tools/tool-versions.env" | sort | uniq -d)"
if [[ -n "$duplicate_pins" ]]; then
	printf 'duplicate tool pin in tools/tool-versions.env: %s\n' "$duplicate_pins" >&2
	exit 1
fi

# shellcheck source=/dev/null
. "$repo_root/tools/tool-versions.env"

for value in \
	"$GOFUMPT_VERSION" \
	"$GOLANGCI_LINT_VERSION" \
	"$GOSEC_VERSION" \
	"$GOSEC_XTOOLS_VERSION" \
	"$GOVULNCHECK_VERSION" \
	"$GO_COMPAT_TOOL_VERSION" \
	"$LEFTHOOK_VERSION" \
	"$MOCKERY_VERSION" \
	"$AIR_VERSION" \
	"$SQLC_VERSION" \
	"$OGEN_VERSION" \
	"$MIGRATE_VERSION" \
	"$CONTROLLER_GEN_VERSION" \
	"$GO_MUTESTING_VERSION" \
	"$HELM_VERSION" \
	"$BUF_VERSION" \
	"v$SHELLCHECK_VERSION" \
	"$ACTIONLINT_VERSION" \
	"$SHFMT_VERSION" \
	"v$GORELEASER_VERSION" \
	"v$SYFT_VERSION" \
	"v$COSIGN_VERSION" \
	"v$GITLEAKS_VERSION" \
	"v$TERRAFORM_VERSION" \
	"v$MKDOCS_MATERIAL_VERSION" \
	"$KUBECONFORM_VERSION" \
	"$KUBERNETES_SCHEMA_VERSION" \
	"v$REUSE_VERSION" \
	"v$SEMGREP_VERSION" \
	"v$TRIVY_VERSION" \
	"v$RUFF_VERSION" \
	"v$CLANG_VERSION"; do
	if [[ ! "$value" =~ ^v[0-9] ]]; then
		printf 'invalid repository tool version: %s\n' "$value" >&2
		exit 1
	fi
done

if [[ ! "$SHELLCHECK_LINUX_X64_SHA256" =~ ^[0-9a-f]{64}$ ]]; then
	printf 'invalid ShellCheck archive digest: %s\n' "$SHELLCHECK_LINUX_X64_SHA256" >&2
	exit 1
fi
if [[ ! "$GITLEAKS_LINUX_X64_SHA256" =~ ^[0-9a-f]{64}$ ]]; then
	printf 'invalid gitleaks archive digest: %s\n' "$GITLEAKS_LINUX_X64_SHA256" >&2
	exit 1
fi
if [[ ! "$SEMGREP_IMAGE_DIGEST" =~ ^sha256:[0-9a-f]{64}$ ]]; then
	printf 'invalid Semgrep image digest: %s\n' "$SEMGREP_IMAGE_DIGEST" >&2
	exit 1
fi
if [[ ! "$TERRAFORM_IMAGE_DIGEST" =~ ^sha256:[0-9a-f]{64}$ ]]; then
	printf 'invalid Terraform image digest: %s\n' "$TERRAFORM_IMAGE_DIGEST" >&2
	exit 1
fi
if [[ ! "$MKDOCS_MATERIAL_IMAGE_DIGEST" =~ ^sha256:[0-9a-f]{64}$ ]]; then
	printf 'invalid MkDocs Material image digest: %s\n' \
		"$MKDOCS_MATERIAL_IMAGE_DIGEST" >&2
	exit 1
fi
if [[ ! "$KUBECONFORM_IMAGE_DIGEST" =~ ^sha256:[0-9a-f]{64}$ ]]; then
	printf 'invalid kubeconform image digest: %s\n' "$KUBECONFORM_IMAGE_DIGEST" >&2
	exit 1
fi
if [[ ! "$REUSE_IMAGE_DIGEST" =~ ^sha256:[0-9a-f]{64}$ ]]; then
	printf 'invalid REUSE image digest: %s\n' "$REUSE_IMAGE_DIGEST" >&2
	exit 1
fi
for schema_commit in "$KUBERNETES_SCHEMA_COMMIT" "$CRD_SCHEMA_COMMIT" "$SEMGREP_RULES_COMMIT"; do
	if [[ ! "$schema_commit" =~ ^[0-9a-f]{40}$ ]]; then
		printf 'invalid schema commit: %s\n' "$schema_commit" >&2
		exit 1
	fi
done
if [[ ! "$TRIVY_IMAGE_DIGEST" =~ ^sha256:[0-9a-f]{64}$ ]]; then
	printf 'invalid Trivy image digest: %s\n' "$TRIVY_IMAGE_DIGEST" >&2
	exit 1
fi
if [[ ! "$RUFF_IMAGE_DIGEST" =~ ^sha256:[0-9a-f]{64}$ ]]; then
	printf 'invalid Ruff image digest: %s\n' "$RUFF_IMAGE_DIGEST" >&2
	exit 1
fi
if [[ ! "$CLANG_IMAGE_DIGEST" =~ ^sha256:[0-9a-f]{64}$ ]]; then
	printf 'invalid Clang image digest: %s\n' "$CLANG_IMAGE_DIGEST" >&2
	exit 1
fi
if [[ "$CLANG_IMAGE_TAG" != 22-bookworm ]]; then
	printf 'unexpected Clang image tag: %s\n' "$CLANG_IMAGE_TAG" >&2
	exit 1
fi

if git -C "$repo_root" grep -nE 'go (install|run) [^[:space:]]+@latest' -- . \
	':(exclude)docs/upstream/**' \
	':(exclude).config/hiss/testdata/**'; then
	printf 'tracked executable guidance bypasses repository tool pins\n' >&2
	exit 1
fi

for variable in \
	LEFTHOOK_VERSION \
	MOCKERY_VERSION \
	AIR_VERSION \
	SQLC_VERSION \
	OGEN_VERSION \
	MIGRATE_VERSION \
	CONTROLLER_GEN_VERSION \
	GO_MUTESTING_VERSION \
	HELM_VERSION \
	SHFMT_VERSION \
	ACTIONLINT_VERSION; do
	if ! grep -Fq "\$(${variable})" "$repo_root/Makefile"; then
		printf 'tools-bootstrap does not consume %s\n' "$variable" >&2
		exit 1
	fi
done

if ! grep -Fq "github.com/vektra/mockery/v3@\$(MOCKERY_VERSION)" "$repo_root/Makefile"; then
	printf 'tools-bootstrap does not install the Mockery v3 authority\n' >&2
	exit 1
fi
if [[ "$(grep -Fc "\$(MOCKERY) --config \$(MOCKERY_CONFIG)" "$repo_root/tools/Makefile.shared")" -ne 2 ]]; then
	printf 'generation targets do not consume the canonical Mockery config\n' >&2
	exit 1
fi
if grep -Eq '^[[:space:]]*-\$\((SQLC|OGEN)\)|\|\| true' "$repo_root/tools/Makefile.shared"; then
	printf 'generation target suppresses generator failure\n' >&2
	exit 1
fi

direct_workflows=(
	"$repo_root/.github/workflows/ci.yml"
	"$repo_root/.gitea/workflows/ci.yml"
	"$repo_root/.gitea/workflows/security-scan.yml"
)
if grep -En 'go install [^[:space:]]+@v[0-9]' "${direct_workflows[@]}"; then
	printf 'direct workflow bypasses tools/tool-versions.env\n' >&2
	exit 1
fi
for workflow in "${direct_workflows[@]}"; do
	if ! grep -Fq 'scripts/ci/install-gosec.sh' "$workflow"; then
		printf 'direct workflow bypasses scripts/ci/install-gosec.sh: %s\n' "$workflow" >&2
		exit 1
	fi
done
for workflow in "$repo_root"/.github/workflows/*.yml "$repo_root"/.gitea/workflows/*.yml; do
	if grep -En 'go install [^[:space:]]*gosec@' "$workflow"; then
		printf 'workflow runs raw go install for gosec instead of scripts/ci/install-gosec.sh: %s\n' \
			"$workflow" >&2
		exit 1
	fi
done

# Expand both .yml and .yaml workflows so recursive policy scans cover either extension.
expand_workflows() {
	local source="${1:?expected a source folder}" target="${2:?expected a target folder}" workflow
	mkdir -p "$target" || return 1
	for workflow in "$source"/*.yml "$source"/*.yaml; do
		[[ -e "$workflow" || -L "$workflow" ]] || continue
		python3 -B "$repo_root/scripts/ci/composite_expand.py" "$workflow" >"$target/${workflow##*/}" || return 1
	done
}

# Prove expand_workflows handles both extensions, missing globs and expansion errors under if/||.
check_expand_workflows() {
	local root="$install_suite/expand-fixture" source target
	local -a files=()
	source="$root/.github/workflows"
	target="$install_suite/expand-target"
	mkdir -p "$source" "$root/.github/actions" || return 1
	cp -R "$repo_root/.github/actions/setup-image-signing" "$root/.github/actions/" || return 1
	printf 'name: a\non: push\njobs: {}\n' >"$source/a.yml" || return 1
	printf 'name: b\non: push\njobs:\n  b:\n    runs-on: ubuntu-26.04\n    steps:\n      - uses: ./.github/actions/setup-image-signing\n' \
		>"$source/b.yaml" || return 1
	expand_workflows "$source" "$target/both" || return 1
	if [[ ! -f "$target/both/a.yml" || ! -f "$target/both/b.yaml" ]] ||
		! grep -Fq 'sigstore/cosign-installer' "$target/both/b.yaml"; then
		printf 'expand_workflows missed .yml or .yaml output\n' >&2
		return 1
	fi
	rm "$source/b.yaml" || return 1
	expand_workflows "$source" "$target/yml-only" || return 1
	files=("$target/yml-only"/*)
	if [[ "${files[*]}" != "$target/yml-only/a.yml" || ! -f "$target/yml-only/a.yml" ]]; then
		printf 'expand_workflows failed on a folder without .yaml files\n' >&2
		return 1
	fi
	printf 'name: b\non: push\njobs: {}\n' >"$source/b.yaml" || return 1
	rm "$source/a.yml" || return 1
	expand_workflows "$source" "$target/yaml-only" || return 1
	files=("$target/yaml-only"/*)
	if [[ "${files[*]}" != "$target/yaml-only/b.yaml" || ! -f "$target/yaml-only/b.yaml" ]]; then
		printf 'expand_workflows failed on a folder without .yml files\n' >&2
		return 1
	fi
	printf 'name: bad\non: push\njobs:\n  bad:\n    steps:\n      - uses: ./.github/actions/unknown\n' \
		>"$source/a.yml" || return 1
	if expand_workflows "$source" "$target/bad" 2>/dev/null; then
		printf 'expand_workflows ignored a failing expansion\n' >&2
		return 1
	fi
	rm -rf "$root" "$target"
}

install_suite="$(mktemp -d "${TMPDIR:-/tmp}/golusoris-tool-installs.XXXXXX")"
trap 'rm -rf "$install_suite"' EXIT
check_expand_workflows
expanded_workflows="$install_suite/.github/workflows"
expand_workflows "$repo_root/.github/workflows" "$expanded_workflows"

cosign_version_pattern="^GitVersion:[[:space:]]+v?${COSIGN_VERSION//./\\.}(\\+dirty)?[[:space:]]*\$"
# shellcheck disable=SC2016 # Literal workflow guard text; the workflow shell expands it, not this test.
cosign_version_guard='cosign_version="$(cosign version)"; grep -Eq "^GitVersion:[[:space:]]+v?${COSIGN_VERSION//./\\.}(\+dirty)?[[:space:]]*$" <<<"$cosign_version"'
cosign_version_workflows=(
	"$expanded_workflows/rebuild-on-base.yml"
	"$expanded_workflows/release-build.yml"
	"$expanded_workflows/release-go.yml"
	"$expanded_workflows/release-tool-contract.yml"
	"$expanded_workflows/tiny-litert-sidecar-image.yml"
	"$expanded_workflows/tiny-trainer-images.yml"
	"$expanded_workflows/verify-provenance.yml"
)
for workflow in "${cosign_version_workflows[@]}"; do
	if ! grep -Fq "$cosign_version_guard" "$workflow"; then
		printf 'workflow bypasses the exact Cosign runner contract: %s\n' \
			"$workflow" >&2
		exit 1
	fi
done
if grep -rHnF 'cosign version' \
	"$expanded_workflows" "$repo_root/scripts" | \
	grep -Fv "$repo_root/scripts/ci/tool-versions_test.sh:" | \
	grep -Fv '# renovate:' | \
	grep -Fv "$cosign_version_guard"; then
	printf 'Cosign version guard diverges from the exact runner contract\n' >&2
	exit 1
fi
for version in "v$COSIGN_VERSION" "v$COSIGN_VERSION+dirty"; do
	if ! grep -Eq "$cosign_version_pattern" <<<"GitVersion: $version"; then
		printf 'Cosign runner contract rejects supported version: %s\n' "$version" >&2
		exit 1
	fi
done
for version in \
	'v0.0.0' \
	"v$COSIGN_VERSION+other" \
	"v$COSIGN_VERSION+dirty.extra" \
	"v$COSIGN_VERSION+dirty+other" \
	"v$COSIGN_VERSION-dirty" \
	"v${COSIGN_VERSION}0"; do
	if grep -Eq "$cosign_version_pattern" <<<"GitVersion: $version"; then
		printf 'Cosign runner contract accepts unsupported version: %s\n' "$version" >&2
		exit 1
	fi
done

# installer_inputs prints the <key> input of every step that uses <action>, or
# MISSING when such a step omits it.
installer_inputs() {
	local workflow="$1" action="$2" key="$3"
	awk -v action="uses: $action@" -v key="$key:" '
		function flush() { if (active) print (value == "" ? "MISSING" : value) }
		/^      - / { flush(); active = 0; value = "" }
		index($0, action) { active = 1 }
		active && $1 == key { sub("^[[:space:]]*" key "[[:space:]]*", ""); value = $0 }
		END { flush() }
	' "$workflow"
}

# require_inputs fails unless <workflow> uses <action> and every use sets <key> to <want>.
require_inputs() {
	local workflow="$1" action="$2" key="$3" want="$4"
	local -a values=()
	mapfile -t values < <(installer_inputs "$workflow" "$action" "$key")
	if ((${#values[@]} == 0)); then
		printf 'workflow does not install %s through %s: %s\n' "$key" "$action" "$workflow" >&2
		return 1
	fi
	local value
	for value in "${values[@]}"; do
		if [[ "$value" != "$want" ]]; then
			printf 'workflow %s input %s is %s, want %s: %s\n' \
				"$action" "$key" "$value" "$want" "$workflow" >&2
			return 1
		fi
	done
}

# check_release_tool_installs proves every release-tool workflow installs the
# tools/tool-versions.env pins through the SHA-pinned official installers.
check_release_tool_installs() {
	local workflows="$1"
	local name workflow
	for name in rebuild-on-base release-build release-go release-tool-contract tiny-litert-sidecar-image tiny-trainer-images verify-provenance; do
		# shellcheck disable=SC2016 # Match the literal workflow expression; it must not expand here.
		require_inputs "$workflows/$name.yml" sigstore/cosign-installer \
			cosign-release 'v${{ env.COSIGN_VERSION }}' || return 1
	done
	for name in rebuild-on-base release-build release-go release-tool-contract tiny-litert-sidecar-image tiny-trainer-images; do
		# shellcheck disable=SC2016 # Match the literal workflow expression; it must not expand here.
		require_inputs "$workflows/$name.yml" anchore/sbom-action/download-syft \
			syft-version 'v${{ env.SYFT_VERSION }}' || return 1
	done
	for name in release-build release-go release-tool-contract; do
		# shellcheck disable=SC2016 # Match the literal workflow expression; it must not expand here.
		require_inputs "$workflows/$name.yml" goreleaser/goreleaser-action \
			version 'v${{ env.GORELEASER_VERSION }}' || return 1
		require_inputs "$workflows/$name.yml" goreleaser/goreleaser-action \
			install-only true || return 1
	done
	for workflow in "$workflows"/*.yml; do
		if grep -Fq 'uses: sigstore/cosign-installer@' "$workflow"; then
			# shellcheck disable=SC2016 # Match the literal workflow expression; it must not expand here.
			require_inputs "$workflow" sigstore/cosign-installer \
				cosign-release 'v${{ env.COSIGN_VERSION }}' || return 1
		fi
		if grep -Fq 'uses: anchore/sbom-action/download-syft@' "$workflow"; then
			# shellcheck disable=SC2016 # Match the literal workflow expression; it must not expand here.
			require_inputs "$workflow" anchore/sbom-action/download-syft \
				syft-version 'v${{ env.SYFT_VERSION }}' || return 1
		fi
	done
	for name in rebuild-on-base release-build release-go release-tool-contract tiny-litert-sidecar-image tiny-trainer-images verify-provenance; do
		if grep -HnE 'pre-baked|verify-arc-runner-tools' "$workflows/$name.yml"; then
			printf 'release-tool workflow relies on a pre-baked runner image\n' >&2
			return 1
		fi
	done
	for name in ci release-tool-contract; do
		if ! grep -Eq 'uses:[[:space:]]+plurano/horistes/actions/install-gitleaks@[0-9a-f]{40}' \
			"$workflows/$name.yml"; then
			printf 'workflow bypasses the verified gitleaks installer: %s\n' \
				"$workflows/$name.yml" >&2
			return 1
		fi
		if grep -Eq 'scripts/ci/install-gitleaks\.sh' "$workflows/$name.yml"; then
			printf 'workflow uses local gitleaks installer: %s\n' \
				"$workflows/$name.yml" >&2
			return 1
		fi
	done
	if grep -rHnE 'gitleaks version\)" = "[0-9]' "$workflows"; then
		printf 'workflow hard-codes the gitleaks version instead of GITLEAKS_VERSION\n' >&2
		return 1
	fi
}

# ci_go_input_default prints the default value of <input> declared in the
# workflow_call inputs block of <workflow>, or MISSING when omitted or unset.
ci_go_input_default() {
	local workflow="$1" input="$2"
	awk -v target="$input" '
		/^    inputs:/ { in_inputs = 1; next }
		in_inputs && (/^[^[:space:]]/ || (/^    [a-zA-Z0-9_-]+:/ && !/^    inputs:/)) {
			in_inputs = 0
			active = 0
		}
		in_inputs && /^      [a-zA-Z0-9_-]+:/ {
			cur = $1
			sub(/:$/, "", cur)
			active = (cur == target)
			next
		}
		in_inputs && active && /^[[:space:]]+default:/ {
			val = $0
			sub(/^[[:space:]]+default:[[:space:]]*/, "", val)
			sub(/[[:space:]]+#.*$/, "", val)
			sub(/^["'\''"]/, "", val)
			sub(/["'\''"]$/, "", val)
			found = 1
			print (val == "" ? "MISSING" : val)
			exit
		}
		END { if (!found) print "MISSING" }
	' "$workflow"
}

# check_ci_go_defaults proves ci-go.yml workflow_call tool defaults match
# their authority pins in tools/tool-versions.env.
check_ci_go_defaults() {
	local target="$1"
	local workflow="$target"
	if [[ -d "$target" ]]; then
		workflow="$target/ci-go.yml"
	fi
	local -a mappings=(
		"golangci-version:$GOLANGCI_LINT_VERSION"
		"gofumpt-version:$GOFUMPT_VERSION"
		"gosec-version:$GOSEC_VERSION"
		"gosec-xtools-version:$GOSEC_XTOOLS_VERSION"
		"govulncheck-version:$GOVULNCHECK_VERSION"
		"apidiff-version:$GO_COMPAT_TOOL_VERSION"
	)
	local mapping input want got
	for mapping in "${mappings[@]}"; do
		input="${mapping%%:*}"
		want="${mapping#*:}"
		got="$(ci_go_input_default "$workflow" "$input")"
		if [[ "$got" == "MISSING" ]]; then
			printf 'reusable workflow %s default is missing: %s\n' \
				"$input" "$workflow" >&2
			return 1
		fi
		if [[ "$got" != "$want" ]]; then
			printf 'reusable workflow %s default is %s, want %s: %s\n' \
				"$input" "$got" "$want" "$workflow" >&2
			return 1
		fi
	done
}

check_release_tool_installs "$expanded_workflows"
check_ci_go_defaults "$expanded_workflows/ci-go.yml"
for mutation in missing-digest short-digest long-digest invalid-version broken-pair double-tracking; do
	fixture="$install_suite/llvm-mingw-$mutation.env"
	expected_error='llvm-mingw requires one dated version and one SHA-256 archive digest'
	case "$mutation" in
	missing-digest) sed '/^LLVM_MINGW_UCRT_AARCH64_SHA256=/d' "$repo_root/tools/tool-versions.env" >"$fixture" ;;
	short-digest) sed '/^LLVM_MINGW_UCRT_AARCH64_SHA256=/s/.$//' "$repo_root/tools/tool-versions.env" >"$fixture" ;;
	long-digest) sed '/^LLVM_MINGW_UCRT_AARCH64_SHA256=/s/$/0/' "$repo_root/tools/tool-versions.env" >"$fixture" ;;
	invalid-version) sed '/^LLVM_MINGW_VERSION=/s/.$//' "$repo_root/tools/tool-versions.env" >"$fixture" ;;
	broken-pair)
		sed '/^LLVM_MINGW_VERSION=/G' "$repo_root/tools/tool-versions.env" >"$fixture"
		expected_error='llvm-mingw version and digest must match one adjacent Renovate pair'
		;;
	double-tracking)
		awk '/^LLVM_MINGW_VERSION=/ { print "# renovate: datasource=github-releases depName=mstorsjo/llvm-mingw versioning=loose" } { print }' "$repo_root/tools/tool-versions.env" >"$fixture"
		expected_error='llvm-mingw version must not also match the generic Renovate manager'
		;;
	esac
	if cmp -s "$repo_root/tools/tool-versions.env" "$fixture"; then
		printf 'llvm-mingw negative control did not mutate: %s\n' "$mutation" >&2
		exit 1
	fi
	if check_llvm_mingw_pin "$fixture" >"$install_suite/llvm-mingw-error" 2>&1; then
		printf 'llvm-mingw pin check accepted negative control: %s\n' "$mutation" >&2
		exit 1
	fi
	grep -Fq "$expected_error" "$install_suite/llvm-mingw-error"
done
# expect_install_rejection <mutation-name> <file> <sed-expression>
expect_install_rejection() {
	local name="$1" file="$2" expression="$3"
	rm -rf "${install_suite:?}/${name:?}"
	cp -R "$expanded_workflows" "$install_suite/$name"
	sed -i "$expression" "$install_suite/$name/$file"
	if cmp -s "$expanded_workflows/$file" "$install_suite/$name/$file"; then
		printf 'negative control %s did not mutate %s\n' "$name" "$file" >&2
		exit 1
	fi
	if check_release_tool_installs "$install_suite/$name" >/dev/null 2>&1; then
		printf 'release tool install check accepted negative control %s\n' "$name" >&2
		exit 1
	fi
}
# shellcheck disable=SC2016 # Match the literal workflow expression; it must not expand here.
expect_install_rejection cosign-drift release-build.yml \
	's/cosign-release: v\${{ env\.COSIGN_VERSION }}/cosign-release: v0.0.1/'
# shellcheck disable=SC2016 # Match the literal workflow expression; it must not expand here.
expect_install_rejection syft-drift tiny-trainer-images.yml \
	's/syft-version: v\${{ env\.SYFT_VERSION }}/syft-version: v0.0.1/'
# shellcheck disable=SC2016 # Match the literal workflow expression; it must not expand here.
expect_install_rejection goreleaser-drift release-go.yml \
	's/version: v\${{ env\.GORELEASER_VERSION }}/version: v0.0.1/'
expect_install_rejection goreleaser-runs release-build.yml '/install-only: true/d'
expect_install_rejection missing-cosign verify-provenance.yml \
	's/uses: sigstore\/cosign-installer@/uses: example\/cosign-installer@/'
expect_install_rejection prebaked rebuild-on-base.yml \
	's/Verify pinned supply-chain tools/Verify pre-baked supply-chain tools/'
# shellcheck disable=SC2016 # Match the literal runtime variable in workflow YAML.
expect_install_rejection gitleaks-literal ci.yml \
	's/= "\$GITLEAKS_VERSION"/= "8.30.1"/'
expect_install_rejection gitleaks-installer ci.yml \
	's#plurano/horistes/actions/install-gitleaks@#example/install-gitleaks@#'

# expect_ci_go_default_rejection <mutation-name> <sed-expression>
expect_ci_go_default_rejection() {
	local name="$1" expression="$2"
	rm -rf "${install_suite:?}/${name:?}"
	mkdir -p "$install_suite/$name"
	cp "$expanded_workflows/ci-go.yml" "$install_suite/$name/ci-go.yml"
	sed -i "$expression" "$install_suite/$name/ci-go.yml"
	if cmp -s "$expanded_workflows/ci-go.yml" "$install_suite/$name/ci-go.yml"; then
		printf 'negative control %s did not mutate ci-go.yml\n' "$name" >&2
		exit 1
	fi
	if check_ci_go_defaults "$install_suite/$name/ci-go.yml" >/dev/null 2>&1; then
		printf 'ci-go default check accepted negative control %s\n' "$name" >&2
		exit 1
	fi
}
expect_ci_go_default_rejection golangci-default-drift \
	"s/default: $GOLANGCI_LINT_VERSION/default: v0.0.1/"
expect_ci_go_default_rejection golangci-default-missing \
	"/default: $GOLANGCI_LINT_VERSION/d"

goreleaser_version_pattern="GitVersion:[[:space:]]+v?${GORELEASER_VERSION//./\\.}([[:space:]]|$)"
syft_version_pattern="Version:[[:space:]]+${SYFT_VERSION//./\\.}([[:space:]]|$)"
# shellcheck disable=SC2016 # Literal workflow guard text; the workflow shell expands it, not this test.
goreleaser_version_guard='goreleaser_version="$(goreleaser --version)"; grep -Eq "GitVersion:[[:space:]]+v?${GORELEASER_VERSION//./\\.}([[:space:]]|$)" <<<"$goreleaser_version"'
# shellcheck disable=SC2016 # Literal workflow guard text; the workflow shell expands it, not this test.
syft_version_guard='syft_version="$(syft version)"; grep -Eq "Version:[[:space:]]+${SYFT_VERSION//./\\.}([[:space:]]|$)" <<<"$syft_version"'
goreleaser_version_workflows=(
	"$expanded_workflows/release-build.yml"
	"$expanded_workflows/release-go.yml"
	"$expanded_workflows/release-tool-contract.yml"
)
syft_version_workflows=(
	"$expanded_workflows/tiny-litert-sidecar-image.yml"
	"$expanded_workflows/rebuild-on-base.yml"
	"$expanded_workflows/release-build.yml"
	"$expanded_workflows/release-go.yml"
	"$expanded_workflows/release-tool-contract.yml"
	"$expanded_workflows/tiny-trainer-images.yml"
)
for workflow in "${goreleaser_version_workflows[@]}"; do
	if ! grep -Fq "$goreleaser_version_guard" "$workflow"; then
		printf 'workflow bypasses the locked GoReleaser runner contract: %s\n' \
			"$workflow" >&2
		exit 1
	fi
done
for workflow in "${syft_version_workflows[@]}"; do
	if ! grep -Fq "$syft_version_guard" "$workflow"; then
		printf 'workflow bypasses the locked Syft runner contract: %s\n' \
			"$workflow" >&2
		exit 1
	fi
done
if grep -rHnF 'goreleaser --version' \
	"$expanded_workflows" "$repo_root/scripts" | \
	grep -Fv "$repo_root/scripts/ci/tool-versions_test.sh:" | \
	grep -Fv "$goreleaser_version_guard"; then
	printf 'GoReleaser version guard diverges from the locked runner contract\n' >&2
	exit 1
fi
if grep -rHnF 'syft version' \
	"$expanded_workflows" "$repo_root/scripts" | \
	grep -Fv "$repo_root/scripts/ci/tool-versions_test.sh:" | \
	grep -Fv '# renovate:' | \
	grep -Fv "$syft_version_guard"; then
	printf 'Syft version guard diverges from the locked runner contract\n' >&2
	exit 1
fi
for version in "$GORELEASER_VERSION" "v$GORELEASER_VERSION"; do
	if ! grep -Eq "$goreleaser_version_pattern" <<<"GitVersion: $version"; then
		printf 'GoReleaser runner contract rejects supported version: %s\n' \
			"$version" >&2
		exit 1
	fi
done
if grep -Eq "$goreleaser_version_pattern" <<<"GitVersion: ${GORELEASER_VERSION}0"; then
	printf 'GoReleaser runner contract accepts a version suffix\n' >&2
	exit 1
fi
if ! grep -Eq "$syft_version_pattern" <<<"Version: $SYFT_VERSION"; then
	printf 'Syft runner contract rejects the locked version\n' >&2
	exit 1
fi
if grep -Eq "$syft_version_pattern" <<<"Version: ${SYFT_VERSION}0"; then
	printf 'Syft runner contract accepts a version suffix\n' >&2
	exit 1
fi

sbom_attestation_workflows=(
	"$expanded_workflows/rebuild-on-base.yml"
	"$expanded_workflows/release-go.yml"
	"$expanded_workflows/tiny-litert-sidecar-image.yml"
	"$expanded_workflows/tiny-trainer-images.yml"
)
for workflow in "${sbom_attestation_workflows[@]}"; do
	if ! grep -Fq 'artifact-metadata: write' "$workflow" || \
		! grep -Fq 'actions/attest@1e69f48acb82d1966a394da916b4c1698aa569d6' "$workflow" || \
		! grep -Fq 'sbom-path:' "$workflow" || \
		! grep -Fq 'push-to-registry: true' "$workflow"; then
		printf 'workflow does not publish a signed OCI SBOM attestation: %s\n' \
			"$workflow" >&2
		exit 1
	fi
done
attestation_workflow_paths=(
	'.github/workflows/rebuild-on-base.yml'
	'.github/workflows/release-build.yml'
	'.github/workflows/release-go.yml'
	'.github/workflows/sbom.yml'
	'.github/workflows/tiny-litert-sidecar-image.yml'
	'.github/workflows/tiny-trainer-images.yml'
)
for relative_workflow in "${attestation_workflow_paths[@]}"; do
	workflow="$repo_root/$relative_workflow"
	if ! grep -Fq 'artifact-metadata: write' "$workflow"; then
		printf 'attestation workflow lacks artifact metadata permission: %s\n' \
			"$workflow" >&2
		exit 1
	fi
done
mapfile -t discovered_attestation_workflows < <(
	cd "$install_suite"
	grep -lE 'uses:[[:space:]]+actions/attest(-build-provenance)?@' .github/workflows/*.yml | sort
)
if [[ "${discovered_attestation_workflows[*]}" != "${attestation_workflow_paths[*]}" ]]; then
	printf 'attestation workflow inventory changed: found %s, expected %s\n' \
		"${discovered_attestation_workflows[*]}" "${attestation_workflow_paths[*]}" >&2
	exit 1
fi
if git -C "$repo_root" grep -nF 'cosign attach sbom' -- \
	'.github/actions/*/action.yml' '.github/workflows/*.yml' '.gitea/workflows/*.yml' 'scripts/**/*.sh' \
	':(exclude)scripts/ci/tool-versions_test.sh' \
	':(exclude)scripts/ci/lib/publish-policy.sh' \
	':(exclude)scripts/ci/tiny-trainer-publish-policy_test.sh' \
	':(exclude)scripts/ci/tiny-litert-sidecar-publish-policy_test.sh'; then
	printf 'workflow uses deprecated Cosign SBOM attachment instead of attestation\n' >&2
	exit 1
fi

# Strips comments so commented-out invocations cannot satisfy wrapper execution gates.
code_lines() {
	awk -v q="'" '
	{
		sq = 0
		dq = 0
		cut = 0
		len = length($0)
		for (i = 1; i <= len; i++) {
			c = substr($0, i, 1)
			if (!sq && c == "\\") {
				i++
				continue
			}
			if (!dq && c == q) {
				sq = !sq
				continue
			}
			if (!sq && c == "\"") {
				dq = !dq
				continue
			}
			if (!sq && !dq && c == "#") {
				if (i == 1) {
					cut = i
					break
				}
				prev = substr($0, i - 1, 1)
				if (prev == " " || prev == "\t") {
					cut = i
					break
				}
			}
		}
		if (cut > 0) {
			print substr($0, 1, cut - 1)
		} else {
			print $0
		}
	}' "$1"
}

# Asserts comment stripping preserves inline hashes and cuts real comments.
check_code_lines() {
	local cases=(
		'yes:echo "a #b"; bash scripts/ci/semgrep-scan.sh'
		'yes:echo '"'"'a #b'"'"'; bash scripts/ci/semgrep-scan.sh'
		"yes:echo \"it's #1\" && bash scripts/ci/semgrep-scan.sh"
		"yes:echo \${x##*/} && bash scripts/ci/semgrep-scan.sh"
		'no:# bash scripts/ci/semgrep-scan.sh'
		'no:    # bash scripts/ci/semgrep-scan.sh'
		'no:run: true # bash scripts/ci/semgrep-scan.sh'
		'no:echo "a" # bash scripts/ci/semgrep-scan.sh'
		'no:echo "a\" b" # bash scripts/ci/semgrep-scan.sh'
		'yes:echo "a\" #b"; bash scripts/ci/semgrep-scan.sh'
	)
	local entry want line out has
	for entry in "${cases[@]}"; do
		want="${entry%%:*}"
		line="${entry#*:}"
		out="$(code_lines - <<<"$line")"
		has=no
		if grep -Fq 'scripts/ci/semgrep-scan.sh' <<<"$out"; then
			has=yes
		fi
		if [[ "$has" != "$want" ]]; then
			printf 'code_lines case failed (%s): %s\n' "$want" "$line" >&2
			exit 1
		fi
	done
}
check_code_lines

# Gitea workflows may reach the wrapper through the shared security-gates.sh sequence.
workflow_runs_semgrep() {
	local workflow="$1" code gates
	code="$(code_lines "$workflow")"
	if grep -Fq 'scripts/ci/semgrep-scan.sh' <<<"$code"; then
		return 0
	fi
	[[ "$workflow" == "$repo_root/.gitea/"* ]] || return 1
	gates="$(code_lines "$repo_root/scripts/ci/security-gates.sh")"
	grep -Fq 'scripts/ci/security-gates.sh' <<<"$code" &&
		grep -Fq 'scripts/ci/semgrep-scan.sh' <<<"$gates"
}

custom_semgrep_workflows=(
	"$repo_root/.github/workflows/ci.yml"
	"$repo_root/.gitea/workflows/ci.yml"
	"$repo_root/.gitea/workflows/security-scan.yml"
)
for workflow in "${custom_semgrep_workflows[@]}"; do
	if ! workflow_runs_semgrep "$workflow"; then
		printf 'workflow bypasses the digest-pinned custom Semgrep wrapper: %s\n' \
			"$workflow" >&2
		exit 1
	fi
done
if ! grep -Fq 'bash scripts/ci/semgrep-registry.sh' \
	"$repo_root/.github/workflows/security-scan.yml" || \
	! grep -Fq 'tools/tool-versions.env' "$repo_root/scripts/ci/semgrep-registry.sh" || \
	! grep -Fq "@\${SEMGREP_IMAGE_DIGEST}" "$repo_root/scripts/ci/semgrep-registry.sh"; then
	printf 'registry Semgrep workflow does not consume the image digest authority\n' >&2
	exit 1
fi
if git -C "$repo_root" grep -nE 'semgrep(==|/semgrep:)[0-9]' -- \
	'.github/workflows/*.yml' '.gitea/workflows/*.yml' 'scripts/**/*.sh'; then
	printf 'tracked Semgrep command bypasses tools/tool-versions.env\n' >&2
	exit 1
fi
if git -C "$repo_root" grep -nF 'pipx run' -- \
	'.github/workflows/*.yml' '.gitea/workflows/*.yml' 'scripts/**/*.sh' | grep -F semgrep; then
	printf 'Semgrep uses an unlocked pipx dependency graph\n' >&2
	exit 1
fi
if git -C "$repo_root" grep -nE '(pip(x|3)?[^[:cntrl:]]+(install|run)[^[:cntrl:]]+reuse|python3?[[:space:]]+-m[[:space:]]+reuse)' -- \
	'.github/workflows/*.yml' '.gitea/workflows/*.yml' 'scripts/**/*.sh' \
	':(exclude)scripts/ci/tool-versions_test.sh'; then
	printf 'REUSE bypasses the immutable image authority\n' >&2
	exit 1
fi
if git -C "$repo_root" grep -nE 'pip(3)?[[:space:]]+install[^[:cntrl:]]+mkdocs-material' -- \
	'.github/workflows/*.yml' '.gitea/workflows/*.yml' 'scripts/**/*.sh' \
	':(exclude)scripts/ci/tool-versions_test.sh'; then
	printf 'MkDocs uses an unlocked pip dependency graph\n' >&2
	exit 1
fi
if ! grep -Fq 'scripts/ci/mkdocs-build.sh --site-dir site' \
	"$repo_root/.github/workflows/docs.yml"; then
	printf 'Pages workflow bypasses the immutable MkDocs authority\n' >&2
	exit 1
fi

if ! grep -Fq 'scripts/ci/trivy-scan.sh' "$repo_root/.github/workflows/security-scan.yml" || \
	! grep -Fq 'scripts/ci/trivy-scan.sh' "$repo_root/.gitea/workflows/security-scan.yml" || \
	! grep -Fq 'trivy-scan' "$repo_root/Makefile"; then
	printf 'Trivy authority is not consumed by local and hosted security gates\n' >&2
	exit 1
fi

gitea_ci="$repo_root/.gitea/workflows/ci.yml"
for gate in semgrep-scan shellcheck actionlint terraform-validate mkdocs-build kubeconform reuse-lint; do
	if [[ "$gate" == semgrep-scan ]]; then
		gitea_check=(workflow_runs_semgrep "$gitea_ci")
	else
		gitea_check=(grep -Fq "scripts/ci/${gate}.sh" "$gitea_ci")
	fi
	if ! grep -Fq "scripts/ci/${gate}.sh" "$repo_root/.github/workflows/ci.yml" || \
		! "${gitea_check[@]}" || \
		! grep -Fq "$gate" "$repo_root/Makefile"; then
		printf '%s authority is not consumed by local and hosted gates\n' "$gate" >&2
		exit 1
	fi
done

for gate in python-lint python-tests c-quality; do
	if ! grep -Fq "scripts/ci/${gate}.sh" "$repo_root/.github/workflows/ci.yml" || \
		! grep -Fq "scripts/ci/${gate}.sh" "$repo_root/.gitea/workflows/ci.yml" || \
		! grep -Fq "$gate" "$repo_root/Makefile"; then
		printf '%s authority is not consumed by local and hosted gates\n' "$gate" >&2
		exit 1
	fi
done

for wrapper in python-lint c-quality; do
	if ! grep -Fq -- '--network none' "$repo_root/scripts/ci/${wrapper}.sh" || \
		! grep -Fq -- '--read-only' "$repo_root/scripts/ci/${wrapper}.sh" || \
		! grep -Fq -- '--cap-drop ALL' "$repo_root/scripts/ci/${wrapper}.sh"; then
		printf '%s does not harden its immutable image authority\n' "$wrapper" >&2
		exit 1
	fi
done
if git -C "$repo_root" grep -nE '(pip(x|3)?[^[:cntrl:]]+(install|run)[^[:cntrl:]]+ruff|ruff(:|==)[0-9]|silkeh/clang:[^$[:space:]]+@sha256:)' -- \
	'.github/workflows/*.yml' '.gitea/workflows/*.yml' 'scripts/**/*.sh' 'Makefile' \
	':(exclude)scripts/ci/tool-versions_test.sh' \
	':(exclude)scripts/ci/python-lint-policy_test.sh' \
	':(exclude)scripts/ci/c-quality-policy_test.sh'; then
	printf 'Python or C gate bypasses tools/tool-versions.env\n' >&2
	exit 1
fi

apidiff_workflows=(
	"$repo_root/.github/workflows/ci.yml"
	"$repo_root/.github/workflows/ci-go.yml"
	"$repo_root/.gitea/workflows/ci.yml"
)
if grep -Fq 'golang.org/x/exp/cmd/apidiff' "${apidiff_workflows[@]}"; then
	printf 'workflow still uses export-bundle apidiff\n' >&2
	exit 1
fi
# check_go_tool_job proves one ci-go.yml job names its tool pin in GO_TOOL and
# runs the shared install step, read with every YAML alias written out.
# shellcheck disable=SC2016 # Match literal shell and GitHub expressions in workflow YAML.
check_go_tool_job() {
	local workflow="$1" job="$2" module="$3" input="$4" expanded block
	expanded="$(python3 -B "$repo_root/scripts/ci/workflow_aliases.py" "$workflow")" || return 1
	block="$(awk -v job="  $job:" '/^  [^ #]/ { active = ($0 == job) } active' <<<"$expanded")"
	grep -Fxq "      GO_TOOL: $module@\${{ inputs.$input }}" <<<"$block" &&
		grep -Fxq '          bash "$retry_root/scripts/ci/retry.sh" go install "$GO_TOOL"' <<<"$block"
}

check_ci_go_api_checker() {
	check_go_tool_job "$1" apidiff github.com/joelanford/go-apidiff apidiff-version
}

for workflow in "${apidiff_workflows[@]}"; do
	if [[ "$workflow" == */.github/workflows/ci-go.yml ]]; then
		check_ci_go_api_checker "$workflow"
	else
		grep -Fq "github.com/joelanford/go-apidiff@\${GO_COMPAT_TOOL_VERSION}" "$workflow"
	fi || {
		printf 'workflow does not install the repository API checker pin: %s\n' "$workflow" >&2
		exit 1
	}
done

for tool_job in \
	"lint mvdan.cc/gofumpt gofumpt-version" \
	"vuln golang.org/x/vuln/cmd/govulncheck govulncheck-version"; do
	read -r job module input <<<"$tool_job"
	if ! check_go_tool_job "$repo_root/.github/workflows/ci-go.yml" "$job" "$module" "$input"; then
		printf 'reusable workflow does not install the repository tool pin: %s\n' "$job" >&2
		exit 1
	fi
done

# Negative controls: a wrong pin, a wrong install command and an unknown alias fail.
expect_go_tool_rejection() {
	local name="$1" expression="$2" mutated
	mutated="$install_suite/go-tool-$name.yml"
	sed "$expression" "$repo_root/.github/workflows/ci-go.yml" >"$mutated"
	if cmp -s "$repo_root/.github/workflows/ci-go.yml" "$mutated"; then
		printf 'negative control %s did not mutate ci-go.yml\n' "$name" >&2
		exit 1
	fi
	if check_ci_go_api_checker "$mutated" 2>/dev/null; then
		printf 'API checker install check accepted negative control %s\n' "$name" >&2
		exit 1
	fi
}
expect_go_tool_rejection wrong-module 's|GO_TOOL: github.com/joelanford/go-apidiff@|GO_TOOL: example.com/other@|'
# shellcheck disable=SC2016 # The expression edits the literal workflow text.
expect_go_tool_rejection wrong-install 's|go install "$GO_TOOL"|go install "$OTHER_TOOL"|'
# policy-tests-expanded.sh runs this file on workflows that have no alias to plant in.
if [[ "${WORKFLOWS_EXPANDED:-}" != 1 ]]; then
	expect_go_tool_rejection unknown-alias 's|- \*install-go-tool|- *missing|'
	expect_go_tool_rejection missing-step 's|- \*install-go-tool|- run: "true"|'
fi

direct_apidiff_workflows=(
	"$repo_root/.github/workflows/ci.yml"
	"$repo_root/.gitea/workflows/ci.yml"
)
for workflow in "${direct_apidiff_workflows[@]}"; do
	if ! grep -Fq 'scripts/ci/go-apidiff.sh' "$workflow"; then
		printf 'direct workflow bypasses multi-module API coverage: %s\n' "$workflow" >&2
		exit 1
	fi
done

if ! grep -Fq "exit \"\$status\"" "$repo_root/.github/workflows/ci-go.yml"; then
	printf 'reusable workflow does not fail closed on API checker errors\n' >&2
	exit 1
fi
if ! grep -Fq -- "- apidiff" "$repo_root/.github/workflows/ci.yml" || \
	! grep -Fq "APIDIFF: \${{ needs.apidiff.result }}" "$repo_root/.github/workflows/ci.yml"; then
	printf 'GitHub aggregate gate does not require API compatibility execution\n' >&2
	exit 1
fi
if apidiff_lines="$(grep -A3 '^  apidiff:' "$repo_root/.github/workflows/ci.yml")" && \
	grep -Fq "renovate[bot]" <<<"$apidiff_lines"; then
	printf 'GitHub API compatibility job is skipped for Renovate\n' >&2
	exit 1
fi

for input in golangci-version gofumpt-version gosec-version gosec-xtools-version govulncheck-version apidiff-version apidiff-base-ref; do
	if ! grep -Fq "inputs.${input}" "$repo_root/.github/workflows/ci-go.yml"; then
		printf 'reusable CI input is not consumed: %s\n' "$input" >&2
		exit 1
	fi
done

if ! { vacuum_meta="$(grep -B1 '^VACUUM_VERSION=' "$repo_root/tools/tool-versions.env")" && \
	grep -Fxq '# renovate: datasource=go depName=github.com/daveshanley/vacuum versioning=semver' <<<"$vacuum_meta"; }; then
	printf 'vacuum pin is not tracked by the dependency bot\n' >&2
	exit 1
fi
reusable_workflow="$repo_root/.github/workflows/ci-go.yml"
# shellcheck disable=SC2016 # Match literal GitHub expressions in workflow YAML.
for marker in \
	'JOB_CONTEXT: ${{ toJSON(job) }}' \
	'.workflow_repository' \
	'.workflow_sha' \
	'repository: ${{ steps.workflow-source.outputs.repository }}' \
	'ref: ${{ steps.workflow-source.outputs.sha }}' \
	'path: .golusoris-ci' \
	'go-version-file: .golusoris-ci/go.mod' \
	'bash .golusoris-ci/scripts/ci/install-vacuum.sh "$RUNNER_TEMP/vacuum-bin"' \
	'bash .golusoris-ci/scripts/ci/openapi-ruleset-test.sh' \
	'ARGS+=(-r .golusoris-ci/tools/spectral/oas.yaml)' \
	'"$RUNNER_TEMP/vacuum-bin/vacuum" "${ARGS[@]}"'; do
	if ! grep -Fq "$marker" "$reusable_workflow"; then
		printf 'reusable OpenAPI lint job bypasses its workflow-revision pin authority: %s\n' \
			"$marker" >&2
		exit 1
	fi
done
if [[ "$(sed -n '/^extends:/p' "$repo_root/tools/spectral/oas.yaml")" != \
	'extends: ["spectral:oas"]' ]]; then
	printf 'default OpenAPI ruleset does not extend the spectral:oas rules\n' >&2
	exit 1
fi
for workflow in \
	"$reusable_workflow" \
	"$repo_root/.github/workflows/ci.yml" \
	"$repo_root/.gitea/workflows/ci.yml"; do
	if ! grep -Fq 'scripts/ci/install-vacuum.sh' "$workflow"; then
		printf 'OpenAPI lint skips the module-sum verified vacuum install: %s\n' "$workflow" >&2
		exit 1
	fi
	if grep -Eq 'go install[^[:cntrl:]]*daveshanley/vacuum|@stoplight/spectral-cli|tools/spectral/node_modules' "$workflow"; then
		printf 'OpenAPI lint resolves an unverified linter: %s\n' "$workflow" >&2
		exit 1
	fi
done

printf 'tool-version authority tests passed\n'
