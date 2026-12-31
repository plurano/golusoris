#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

# Offline policy test for install-gosec.sh: a fake go records every call, so the
# retried fetch of the cmd package and the offline build are proven without network.

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root
# INSTALL_GOSEC_UNDER_TEST swaps in another installer copy, for the red proof on an old version.
installer="${INSTALL_GOSEC_UNDER_TEST:-$repo_root/scripts/ci/install-gosec.sh}"
readonly installer
# shellcheck source=scripts/ci/lib/policy-test.sh
. "$repo_root/scripts/ci/lib/policy-test.sh"
policy_suite_init "golusoris-install-gosec"

# shellcheck source=tools/tool-versions.env disable=SC1091
. "$repo_root/tools/tool-versions.env"
readonly cmd_target="github.com/securego/gosec/v2/cmd/gosec@${GOSEC_VERSION}"
readonly xtools_pin="$GOSEC_XTOOLS_VERSION"

fake_bin="$suite_root/bin"
mkdir -p "$fake_bin" "$suite_root/repo/scripts/ci" "$suite_root/repo/tools"
install -m 0755 "$installer" "$suite_root/repo/scripts/ci/install-gosec.sh"
install -m 0755 "$repo_root/scripts/ci/retry.sh" "$suite_root/repo/scripts/ci/retry.sh"
install -m 0644 "$repo_root/tools/tool-versions.env" "$suite_root/repo/tools/tool-versions.env"

cat >"$fake_bin/go" <<'FAKE'
#!/usr/bin/env bash
set -euo pipefail
case "$1" in
env) printf '%s\n' "$FAKE_GOPATH" ;;
mod) ;;
get)
	printf 'get GOPROXY=%s %s\n' "${GOPROXY-unset}" "${*:2}" >>"$GO_LOG"
	left="$(cat "$FAKE_GET_FAILS")"
	if ((left > 0)); then
		printf '%d\n' "$((left - 1))" >"$FAKE_GET_FAILS"
		printf 'stream error: stream ID 3; INTERNAL_ERR\n' >&2
		exit 1
	fi
	;;
build)
	printf 'build GOPROXY=%s %s\n' "${GOPROXY-unset}" "${*:2}" >>"$GO_LOG"
	if [[ "${FAKE_BUILD_FAILS:-0}" == 1 ]]; then
		printf 'build failed\n' >&2
		exit 1
	fi
	printf '#!/bin/sh\n' >"$3"
	chmod +x "$3"
	;;
version) printf '%s: go1.27.4\n\tdep\tgolang.org/x/tools\t%s\th1:fake=\n' "$3" "$FAKE_XTOOLS" ;;
*) exit 2 ;;
esac
FAKE
chmod +x "$fake_bin/go"

failures=0

# fail records one finding and lets the suite go on, so a red run names every finding.
fail() {
	printf '%s: %s\n' "$1" "$2" >&2
	failures=$((failures + 1))
}

# count prints how many lines of a case log start with the given call name.
count() {
	count_prefix "$1 " "$2"
}

# count_prefix prints how many lines of a file start with a fixed string; awk prints 0 for none.
count_prefix() {
	awk -v want="$1" 'index($0, want) == 1 { n++ } END { print n + 0 }' "$2"
}

# count_containing prints how many lines of a file hold a fixed string anywhere.
count_containing() {
	awk -v want="$1" 'index($0, want) > 0 { n++ } END { print n + 0 }' "$2"
}

# run_case runs the installer offline; caller pins and GOPROXY are dropped so only the installer sets them.
run_case() {
	local name="$1" attempts="$2" get_fails="$3" build_fails="$4"
	local case_dir="$suite_root/$name"
	mkdir -p "$case_dir/gobin"
	: >"$case_dir/go.log"
	printf '%d\n' "$get_fails" >"$case_dir/get-fails"
	local status=0
	env -u GOPROXY -u GOSEC_VERSION -u GOSEC_XTOOLS_VERSION \
		PATH="$fake_bin:$PATH" GO_LOG="$case_dir/go.log" FAKE_GET_FAILS="$case_dir/get-fails" \
		FAKE_BUILD_FAILS="$build_fails" FAKE_XTOOLS="$xtools_pin" FAKE_GOPATH="$case_dir/gopath" \
		GOBIN="$case_dir/gobin" RETRY_ATTEMPTS="$attempts" RETRY_DELAY_SECONDS=0 \
		bash "$suite_root/repo/scripts/ci/install-gosec.sh" >"$case_dir/out" 2>&1 || status=$?
	printf '%d' "$status"
}

# expect_counts checks the get and build call counts of one case.
expect_counts() {
	local name="$1" want_get="$2" want_build="$3" log="$suite_root/$1/go.log"
	local got_get got_build
	got_get="$(count get "$log")"
	got_build="$(count build "$log")"
	((got_get == want_get)) || fail "$name" "want $want_get get calls, got $got_get"
	((got_build == want_build)) || fail "$name" "want $want_build build calls, got $got_build"
}

# P1: one transient fetch failure is retried; every fetch names the cmd package; the one build is offline.
status="$(run_case p1 3 1 0)"
((status == 0)) || fail p1 "installer exited $status: $(tail -n 3 "$suite_root/p1/out")"
expect_counts p1 2 1
cmd_gets="$(count_containing " $cmd_target " "$suite_root/p1/go.log")"
((cmd_gets == 2)) || fail p1 "want 2 get calls naming $cmd_target, got $cmd_gets"
offline_builds="$(count_prefix 'build GOPROXY=off ' "$suite_root/p1/go.log")"
((offline_builds == 1)) || fail p1 "build did not run with GOPROXY=off: $(awk '/^build /' "$suite_root/p1/go.log")"
[[ -x "$suite_root/p1/gobin/gosec" ]] || fail p1 "no gosec binary installed"

# N1: a fetch that never succeeds stops after RETRY_ATTEMPTS and never builds.
status="$(run_case n1 3 9 0)"
((status != 0)) || fail n1 "installer exited 0 although every fetch failed"
expect_counts n1 3 0

# N2: a failing build is not retried and fails the install.
status="$(run_case n2 3 0 1)"
((status != 0)) || fail n2 "installer exited 0 although the build failed"
expect_counts n2 1 1

# B1: one attempt allowed, one transient failure: no retry, no build.
status="$(run_case b1 1 1 0)"
((status != 0)) || fail b1 "installer exited 0 with RETRY_ATTEMPTS=1 and one fetch failure"
expect_counts b1 1 0

# B2: two transient failures within three attempts still install.
status="$(run_case b2 3 2 0)"
((status == 0)) || fail b2 "installer exited $status: $(tail -n 3 "$suite_root/b2/out")"
expect_counts b2 3 1

if ((failures > 0)); then
	printf 'install-gosec policy tests failed: %d finding(s)\n' "$failures" >&2
	exit 1
fi
printf 'install-gosec policy tests passed\n'
