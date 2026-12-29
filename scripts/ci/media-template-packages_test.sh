#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

# Planted cases for media-template-packages.sh with a docker stub: no network, no daemon.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
work="$(mktemp -d)"
trap 'rm -rf -- "$work"' EXIT
mkdir "$work/bin"
cat >"$work/bin/docker" <<'STUB'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"$STUB_LOG"
[[ "$*" != *withdrawn=* ]]
STUB
chmod +x "$work/bin/docker"
export STUB_LOG="$work/calls"

# Run the script on the template from stdin and compare exit code and docker calls.
check() { # name, expected exit code, expected docker calls; template on stdin
	local status=0 calls
	cat >"$work/template"
	: >"$STUB_LOG"
	PATH="$work/bin:$PATH" bash "$here/media-template-packages.sh" linux/amd64 "$work/template" >"$work/out" 2>&1 || status=$?
	calls="$(wc -l <"$STUB_LOG")"
	if [[ "$status" != "$2" || "$calls" != "$3" ]]; then
		printf 'media-template-packages_test: %s: exit %s with %s calls, want %s with %s\n' "$1" "$status" "$calls" "$2" "$3" >&2
		cat "$work/out" >&2
		return 1
	fi
}

check "both stages resolve" 0 2 <<'T'
FROM base:1 AS builder
RUN apk add --no-cache \
    one=1-r0 \
    two=2-r0
RUN echo three=3
FROM base:2
RUN apk add --no-cache four=4-r0
T
grep -Fq 'base:1 add --no-cache --simulate one=1-r0 two=2-r0' "$STUB_LOG"
grep -Fq 'base:2 add --no-cache --simulate four=4-r0' "$STUB_LOG"
if grep -Fq 'three=3' "$STUB_LOG"; then
	printf 'media-template-packages_test: a line after the package list was read as packages\n' >&2
	exit 1
fi

check "first stage withdrawn, second still checked" 1 2 <<'T'
FROM base:1 AS builder
RUN apk add --no-cache withdrawn=1-r0
FROM base:2
RUN apk add --no-cache four=4-r0
T
check "withdrawn in the last stage" 1 1 <<'T'
FROM base:1
RUN apk add --no-cache \
    one=1-r0 \
    withdrawn=1-r0
T
check "stage without packages" 1 0 <<'T'
FROM base:1
RUN echo nothing
T
check "no stage" 1 0 <<'T'
# empty
T
printf 'media-template-packages_test: 5 cases passed\n'
