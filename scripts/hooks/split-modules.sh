#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2
#
# pre-push: go mod tidy and go fix checks for the split modules the pushed commits change; CI module sweep covers every module.
set -euo pipefail
. "$(dirname "$0")/lib.sh"

need_tool go "https://go.dev/dl/"
need_tool python3 "https://www.python.org/downloads/"
cd "$(git rev-parse --show-toplevel)"
# git exports GIT_DIR/GIT_WORK_TREE/GIT_INDEX_FILE to hooks; the module scripts run
# git themselves and must inspect this checkout, not the hook's environment.
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX GIT_COMMON_DIR

base="$(git merge-base HEAD refs/remotes/origin/main 2>/dev/null)" ||
	skip "no merge base with origin/main; the CI module sweep checks split modules"

# Compiler and pkg-config messages for an absent system library; any other failure keeps the phase advice.
readonly missing_library='fatal error: .*(No such file or directory|file not found)|was not found in the pkg-config search path'

# run_phase runs one go-modules.sh phase on the changed split modules and names a missing cgo library apart from a real finding.
run_phase() {
	local phase="$1" advice="$2" log status=0
	log="$(mktemp "${TMPDIR:-/tmp}/golusoris-split-$phase.XXXXXX")"
	GO_MODULE_GROUP=split CI_SCOPE_BASE="$base" scripts/ci/go-modules.sh "$phase" >"$log" 2>&1 || status=$?
	cat "$log" >&2
	if ((status != 0)) && grep -Eq "$missing_library" "$log"; then
		rm -f -- "$log"
		fail "split $phase check could not compile a cgo package: install the system libraries scripts/ci/install-cgo-libs.sh lists (missing one named above)"
	fi
	rm -f -- "$log"
	((status == 0)) || fail "$advice"
}

note "split modules changed since ${base:0:12}: go mod tidy -diff"
run_phase tidy "split go mod tidy check failed: run go mod tidy in the named module"

note "split modules changed since ${base:0:12}: go fix -diff"
run_phase fix "split go fix check failed: run go fix ./... in the named module"
