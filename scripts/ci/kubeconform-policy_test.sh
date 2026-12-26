#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root
suite_root="$(mktemp -d "${TMPDIR:-/tmp}/golusoris-kubeconform-policy.XXXXXX")"
readonly suite_root
trap 'rm -rf "$suite_root"' EXIT
# Expected pins come from the pin file, so a version bump never needs a test edit.
# shellcheck source=/dev/null
source "$repo_root/tools/tool-versions.env"

expect_failure() {
	local expected="$1"
	shift
	local output
	if output="$("$@" 2>&1)"; then
		printf 'expected failure: %s\n' "$*" >&2
		exit 1
	fi
	if [[ "$output" != *"$expected"* ]]; then
		printf 'missing diagnostic %q in: %s\n' "$expected" "$output" >&2
		exit 1
	fi
}

new_fixture() {
	local name="$1"
	local shape="$2"
	local root="$suite_root/$name"
	mkdir -p "$root/deploy/helm/templates"
	printf '%s\n' 'apiVersion: v2' 'name: fixture' 'version: 0.1.0' \
		>"$root/deploy/helm/Chart.yaml"
	cat >"$root/deploy/helm/templates/configmap.yaml" <<'EOF'
apiVersion: v1
kind: ConfigMap
metadata:
  name: chart-fixture
EOF
	cp "$repo_root/.config/hiss/testdata/HISS-10/kubernetes-yaml/$shape" \
		"$root/deploy/static.yaml"
	git -C "$root" init -q
	git -C "$root" add deploy
	printf '%s\n' "$root"
}

fake="$suite_root/kubeconform"
cat >"$fake" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
if [[ "${1:-}" == -v ]]; then
	printf '%s\n' "${FAKE_VERSION:-v0.8.0}"
	exit 0
fi
printf '%s\n' "$*" >"${FAKE_LOG:?}"
if [[ -n "${FAKE_CALLS_LOG:-}" ]]; then
	printf '%s\n' "$*" >>"$FAKE_CALLS_LOG"
fi
if [[ -n "${FAKE_RUN_COUNT_FILE:-}" ]]; then
	runs=0
	if [[ -f "$FAKE_RUN_COUNT_FILE" ]]; then
		runs="$(<"$FAKE_RUN_COUNT_FILE")"
	fi
	runs=$((runs + 1))
	printf '%d\n' "$runs" >"$FAKE_RUN_COUNT_FILE"
	if ((runs <= ${FAKE_DOWNLOAD_FAILS:-0})); then
		# kubeconform v0.8.0 words a connection failure and an HTTP status differently.
		if ((runs == 2)); then
			printf 'deploy/static.yaml - ConfigMap chart-fixture failed validation: error while downloading schema at https://example.invalid - received HTTP status 403\n' >&2
		else
			printf 'deploy/static.yaml - ConfigMap chart-fixture failed validation: failed downloading schema at https://example.invalid: timeout\n' >&2
		fi
		exit "${FAKE_EXIT_STATUS:-1}"
	fi
fi
if [[ "${FAKE_INVALID_MANIFEST:-false}" == true ]]; then
	printf "deploy/static.yaml - ConfigMap chart-fixture is invalid: additional properties 'unknownField' not allowed\n" >&2
	exit "${FAKE_EXIT_STATUS:-5}"
fi
if [[ "${FAKE_FAIL:-false}" == true ]]; then
	printf 'synthetic kubeconform failure\n' >&2
	exit 9
fi
EOF
chmod +x "$fake"

clean_root="$(new_fixture fake-clean negative/clean-configmap.yaml)"
fake_log="$suite_root/fake.log"
FAKE_LOG="$fake_log" KUBECONFORM_BIN="$fake" \
	bash "$repo_root/scripts/ci/kubeconform.sh" --root "$clean_root" >/dev/null
for required in \
	'-strict' \
	"-kubernetes-version ${KUBERNETES_SCHEMA_VERSION#v}" \
	"$KUBERNETES_SCHEMA_COMMIT" \
	"$CRD_SCHEMA_COMMIT" \
	'-skip AppStack'; do
	if ! grep -Fq -- "$required" "$fake_log"; then
		printf 'kubeconform contract lacks: %s\n' "$required" >&2
		exit 1
	fi
done

wrong_root="$(new_fixture wrong-version negative/clean-configmap.yaml)"
expect_failure 'kubeconform version is v0.0.0, want v0.8.0' \
	env FAKE_LOG="$fake_log" FAKE_VERSION=v0.0.0 KUBECONFORM_BIN="$fake" \
	bash "$repo_root/scripts/ci/kubeconform.sh" --root "$wrong_root"

failure_root="$(new_fixture scanner-failure negative/clean-configmap.yaml)"
expect_failure 'synthetic kubeconform failure' \
	env FAKE_LOG="$fake_log" FAKE_FAIL=true KUBECONFORM_BIN="$fake" \
	bash "$repo_root/scripts/ci/kubeconform.sh" --root "$failure_root"

symlink_root="$(new_fixture symlink negative/clean-configmap.yaml)"
ln -s static.yaml "$symlink_root/deploy/alias.yaml"
expect_failure 'kubeconform refuses symlink input' \
	env FAKE_LOG="$fake_log" KUBECONFORM_BIN="$fake" \
	bash "$repo_root/scripts/ci/kubeconform.sh" --root "$symlink_root"

# Schema download retry and delay validation policy block.
retry_count_file="$suite_root/retry.count"
retry_calls_file="$suite_root/retry.calls"

retry_transient_root="$(new_fixture retry-transient negative/clean-configmap.yaml)"
rm -f "$retry_count_file" "$retry_calls_file"
retry_rc=0
retry_out="$(
	FAKE_LOG="$fake_log" \
		FAKE_RUN_COUNT_FILE="$retry_count_file" \
		FAKE_CALLS_LOG="$retry_calls_file" \
		FAKE_DOWNLOAD_FAILS=2 \
		KUBECONFORM_RETRY_DELAY_SECONDS=0 \
		KUBECONFORM_BIN="$fake" \
		bash "$repo_root/scripts/ci/kubeconform.sh" --root "$retry_transient_root" 2>&1
)" || retry_rc=$?
if ((retry_rc != 0)); then
	printf 'expected transient download failure x2 then success to exit 0, got %d: %s\n' \
		"$retry_rc" "$retry_out" >&2
	exit 1
fi
if [[ ! -f "$retry_count_file" || "$(<"$retry_count_file")" != "3" ]]; then
	printf 'expected exactly 3 runs for transient download recovery, got %s\n' \
		"$(cat "$retry_count_file" 2>/dev/null || printf missing)" >&2
	exit 1
fi
if [[ "$retry_out" != *'failed downloading schema'* || "$retry_out" != *'::warning::kubeconform attempt 1/4'* || "$retry_out" != *'::warning::kubeconform attempt 2/4'* ]]; then
	printf 'missing visible attempt output or retry warnings: %s\n' "$retry_out" >&2
	exit 1
fi
unique_caches="$(awk '{for (i = 1; i < NF; i++) if ($i == "-cache") seen[$(i + 1)] = 1} END {n = 0; for (k in seen) n++; print n}' "$retry_calls_file")"
if [[ "$unique_caches" != "1" ]]; then
	printf 'expected 1 shared cache directory across retries, got %s\n' "$unique_caches" >&2
	exit 1
fi

retry_permanent_root="$(new_fixture retry-permanent negative/clean-configmap.yaml)"
rm -f "$retry_count_file" "$retry_calls_file"
retry_rc=0
retry_out="$(
	FAKE_LOG="$fake_log" \
		FAKE_RUN_COUNT_FILE="$retry_count_file" \
		FAKE_CALLS_LOG="$retry_calls_file" \
		FAKE_DOWNLOAD_FAILS=9 \
		FAKE_EXIT_STATUS=7 \
		KUBECONFORM_RETRY_DELAY_SECONDS=0 \
		KUBECONFORM_BIN="$fake" \
		bash "$repo_root/scripts/ci/kubeconform.sh" --root "$retry_permanent_root" 2>&1
)" || retry_rc=$?
if ((retry_rc != 7)); then
	printf 'expected permanent download failure to propagate exit 7, got %d: %s\n' \
		"$retry_rc" "$retry_out" >&2
	exit 1
fi
if [[ ! -f "$retry_count_file" || "$(<"$retry_count_file")" != "4" ]]; then
	printf 'expected exactly 4 runs for permanent download failure, got %s\n' \
		"$(cat "$retry_count_file" 2>/dev/null || printf missing)" >&2
	exit 1
fi
if [[ "$retry_out" != *'::warning::kubeconform attempt 3/4'* || "$retry_out" == *'::warning::kubeconform attempt 4/4'* ]]; then
	printf 'expected retry warnings on attempts 1..3 only: %s\n' "$retry_out" >&2
	exit 1
fi

retry_invalid_root="$(new_fixture retry-invalid negative/clean-configmap.yaml)"
rm -f "$retry_count_file"
retry_rc=0
retry_out="$(
	FAKE_LOG="$fake_log" \
		FAKE_RUN_COUNT_FILE="$retry_count_file" \
		FAKE_INVALID_MANIFEST=true \
		FAKE_EXIT_STATUS=5 \
		KUBECONFORM_RETRY_DELAY_SECONDS=0 \
		KUBECONFORM_BIN="$fake" \
		bash "$repo_root/scripts/ci/kubeconform.sh" --root "$retry_invalid_root" 2>&1
)" || retry_rc=$?
if ((retry_rc != 5)); then
	printf 'expected invalid manifest to fail at once with exit 5, got %d: %s\n' \
		"$retry_rc" "$retry_out" >&2
	exit 1
fi
if [[ ! -f "$retry_count_file" || "$(<"$retry_count_file")" != "1" ]]; then
	printf 'expected exactly 1 run for invalid manifest, got %s\n' \
		"$(cat "$retry_count_file" 2>/dev/null || printf missing)" >&2
	exit 1
fi
if [[ "$retry_out" == *'::warning::'* ]]; then
	printf 'unexpected retry warning on invalid manifest failure: %s\n' "$retry_out" >&2
	exit 1
fi

for bad_delay in 61 x; do
	rm -f "$retry_count_file"
	bad_rc=0
	bad_out="$(
		FAKE_LOG="$fake_log" \
			FAKE_RUN_COUNT_FILE="$retry_count_file" \
			KUBECONFORM_RETRY_DELAY_SECONDS="$bad_delay" \
			KUBECONFORM_BIN="$fake" \
			bash "$repo_root/scripts/ci/kubeconform.sh" --root "$clean_root" 2>&1
	)" || bad_rc=$?
	if ((bad_rc != 2)); then
		printf 'expected exit 2 for KUBECONFORM_RETRY_DELAY_SECONDS=%s, got %d: %s\n' \
			"$bad_delay" "$bad_rc" "$bad_out" >&2
		exit 1
	fi
	if [[ "$bad_out" != *'KUBECONFORM_RETRY_DELAY_SECONDS'* ]]; then
		printf 'missing KUBECONFORM_RETRY_DELAY_SECONDS diagnostic for %s: %s\n' \
			"$bad_delay" "$bad_out" >&2
		exit 1
	fi
	if [[ -e "$retry_count_file" ]]; then
		printf 'validator must not run on invalid delay %s\n' "$bad_delay" >&2
		exit 1
	fi
done

positive_root="$(new_fixture hiss-positive positive/unknown-field.yaml)"
expect_failure "additional properties 'unknownField' not allowed" \
	bash "$repo_root/scripts/ci/kubeconform.sh" --root "$positive_root"
for shape in negative/clean-configmap.yaml gap/local-appstack.yaml; do
	hiss_root="$(new_fixture "hiss-${shape%%/*}" "$shape")"
	bash "$repo_root/scripts/ci/kubeconform.sh" --root "$hiss_root" >/dev/null
done

printf 'kubeconform pin, schema, selection, failure, and HISS policy tests passed\n'
