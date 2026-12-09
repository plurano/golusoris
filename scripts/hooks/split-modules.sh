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

note "split modules changed since ${base:0:12}: go mod tidy -diff"
GO_MODULE_GROUP=split CI_SCOPE_BASE="$base" scripts/ci/go-modules.sh tidy ||
	fail "split go mod tidy check failed: run go mod tidy in the named module"

note "split modules changed since ${base:0:12}: go fix -diff"
GO_MODULE_GROUP=split CI_SCOPE_BASE="$base" scripts/ci/go-modules.sh fix ||
	fail "split go fix check failed: run go fix ./... in the named module"
