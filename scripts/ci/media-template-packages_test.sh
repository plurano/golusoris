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
printf -v args ' %q' "$@"
printf '%s\n' "${args# }" >>"$STUB_LOG"
cat >/dev/null # docker run reads stdin: the next stage must not be lost to it
[[ "$*" != *withdrawn=* ]]
STUB
chmod +x "$work/bin/docker"
export STUB_LOG="$work/calls"
cases=0

# Run the script on the template from stdin and compare exit code and docker calls.
check() { # name, expected exit code, expected docker calls; template on stdin
	local status=0 calls
	cat >"$work/template"
	: >"$STUB_LOG"
	PATH="$work/bin:$PATH" bash "$here/media-template-packages.sh" linux/amd64 "$work/template" >"$work/out" 2>&1 || status=$?
	calls="$(wc -l <"$STUB_LOG")"
	if [[ "$status" != "$2" || "$calls" -ne "$3" ]]; then
		printf 'media-template-packages_test: %s: exit %s with %s calls, want %s with %s\n' "$1" "$status" "$calls" "$2" "$3" >&2
		cat "$work/out" >&2
		return 1
	fi
	cases=$((cases + 1))
}

# A valid list in the same stage must not mask an unread instruction.
reject() {
	check "$1" 1 0 <<T
FROM base:1
RUN apk add valid=1
$2
T
	grep -Fq "$work/template:${4:-3}: $3" "$work/out"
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
diff -u - "$STUB_LOG" <<'T'
run --rm --platform linux/amd64 --user 0 --entrypoint apk base:1 add --no-cache --simulate one=1-r0 two=2-r0
run --rm --platform linux/amd64 --user 0 --entrypoint apk base:2 add --no-cache --simulate four=4-r0
T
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
diff -u - "$STUB_LOG" <<'T'
run --rm --platform linux/amd64 --user 0 --entrypoint apk base:1 add --no-cache --simulate withdrawn=1-r0
run --rm --platform linux/amd64 --user 0 --entrypoint apk base:2 add --no-cache --simulate four=4-r0
T
check "withdrawn in the last stage" 1 1 <<'T'
FROM base:1
RUN apk add --no-cache \
    one=1-r0 \
    withdrawn=1-r0
T
diff -u - "$STUB_LOG" <<'T'
run --rm --platform linux/amd64 --user 0 --entrypoint apk base:1 add --no-cache --simulate one=1-r0 withdrawn=1-r0
T
check "stage without packages" 1 0 <<'T'
FROM base:1
RUN echo nothing
T
check "no stage" 1 0 <<'T'
# empty
T
check "junk before a pinned package" 1 0 <<'T'
FROM base:1
RUN apk add @one=1
T
grep -Fxq "$work/template:2: invalid apk entry: @one=1" "$work/out"

reject "tab after RUN" $'RUN\tapk add missed=1' 'unsupported apk'
reject "double space after RUN" 'RUN  apk add missed=1' 'unsupported apk'
reject "compound command" 'RUN apk update && apk add missed=1' 'unsupported apk'
reject "mount before apk" 'RUN --mount=type=cache apk add missed=1' 'unsupported apk'
reject "apk by path" 'RUN /sbin/apk add missed=1' 'unsupported apk'
reject "second command" 'RUN apk add one=1 && echo done' 'invalid apk entry: &&'
reject "attached separator" 'RUN apk add one=1;true' 'invalid apk entry: one=1;true'
reject "unpinned package" 'RUN apk add one=1 missing' 'invalid apk entry: missing'
reject "unpinned continuation" $'RUN apk add one=1 \\\n    missing' 'invalid apk entry: missing' 4
reject "empty version" 'RUN apk add missing=' 'invalid apk entry: missing='
reject "empty name" 'RUN apk add ~1' 'invalid apk entry: ~1'
reject "command attached to flag" 'RUN apk add --no-cache;true one=1' 'unsupported apk option: --no-cache;true'
reject "flags only" 'RUN apk add --no-cache' 'empty apk list'
reject "unfinished list" "RUN apk add one=1 \\" 'unfinished apk list'
reject "continued command" $'RUN echo \\\nRUN apk add missed=1' 'unsupported apk' 4

reject "exec form" 'RUN ["apk", "add", "missed=1"]' 'unsupported apk'
reject "lower-case from" $'from base:2\nRUN apk add missed=1' 'unsupported FROM'
reject "tab after FROM" $'FROM\tbase:2\nRUN apk add missed=1' 'unsupported FROM'
reject "indented FROM" $' FROM base:2\nRUN apk add missed=1' 'unsupported FROM'
reject "flag before the image" $'FROM --platform=linux/arm64 base:2\nRUN apk add missed=1' 'unsupported FROM'
reject "FROM without image" 'FROM ' 'unsupported FROM'
reject "image from a variable" "FROM \${BASE}" 'unsupported FROM'
reject "continued FROM" $'FROM \\\n    base:2\nRUN apk add missed=1' 'unsupported FROM'
reject "FROM with an attached backslash" $'FROM\\\n base:2\nRUN apk add missed=1' 'line continuation attached'
reject "split FROM" $'FR\\\nOM base:2\nRUN apk add missed=1' 'line continuation attached'
reject "split apk" $'RUN ap\\\nk add missed=1' 'line continuation attached'
reject "double backslash" $'RUN echo x\\\\\nFROM base:2\nRUN apk add missed=1' 'line continuation attached'
reject "joined packages" $'RUN apk add one=1\\\ntwo=2' 'line continuation attached'
reject "escape directive" $'# Escape = `\nFROM base:2\nRUN apk add missed=1' 'unsupported parser directive'
reject "syntax directive" '#syntax=example.test/frontend' 'unsupported parser directive'
reject "heredoc" $'COPY <<EOF /x\nFROM base:9\nEOF\nRUN apk add missed=1' 'unsupported heredoc'
reject "no-break space before FROM" $'\xc2\xa0FROM base:2\nRUN apk add missed=1' 'unsupported character'
reject "carriage return" $'FROM base:2\r\nRUN apk add missed=1' 'unsupported character'
reject "unknown instruction" 'ONBUILD RUN true' 'unsupported instruction'
reject "indented instruction" ' RUN true' 'unsupported instruction'
reject "version range" 'RUN apk add one<2' 'invalid apk entry: one<2'
reject "other repository" 'RUN apk add --repository=https://example.test/os one=1' 'unsupported apk option: --repository='
reject "option that starts like an accepted one" 'RUN apk add --no-cached one=1' 'unsupported apk option: --no-cached'
reject "apk add inside a list" $'RUN apk add one=1 \\\nRUN apk add two=2' 'invalid apk entry: RUN' 4
reject "attached backslash with blanks" $'RUN echo x\\  \nFROM base:2\nRUN apk add missed=1' 'line continuation attached'
reject "text after the image" $'FROM base:2 builder\nRUN apk add missed=1' 'unsupported FROM'
reject "indented directive" $'  # escape=`\nFROM base:2\nRUN apk add missed=1' 'unsupported parser directive'
reject "escape directive after a no-break space" $'#\xc2\xa0escape=`\nFROM base:2\nRUN apk add missed=1' 'unsupported character'
reject "syntax directive after an ideographic space" $'#\xe3\x80\x80syntax=example.test/frontend' 'unsupported character'
reject "form feed in a comment" $'#\fescape=`' 'unsupported character'
reject "bare FROM" $'FROM\nRUN apk add missed=1' 'unsupported FROM'
reject "health check" 'HEALTHCHECK CMD true' 'unsupported instruction'
reject "shell" 'SHELL ["/bin/sh"]' 'unsupported instruction'
reject "earlier stage as image" $'FROM base:2 AS Builder\nRUN apk add two=2\nFROM builder\nRUN apk add three=3' 'unsupported FROM of an earlier stage: builder' 5

check "stage named like its own image" 0 2 <<'T'
FROM base AS base
RUN apk add one=1
FROM base:2
RUN apk add two=2
T

check "continued line that starts with FROM, spaces after a backslash" 0 1 <<T
FROM base:1
RUN echo apkindex \\$(printf '  ')
FROM here \\
from there
RUN apk add --update-cache one=1 \\$(printf '  ')
    two=2
T
diff -u - "$STUB_LOG" <<'T'
run --rm --platform linux/amd64 --user 0 --entrypoint apk base:1 add --no-cache --simulate one=1 two=2
T

status=0
bash "$here/media-template-packages.sh" linux/amd64 >"$work/out" 2>&1 || status=$?
if ((status != 2)); then
	printf 'media-template-packages_test: a missing argument gave exit %s, want 2\n' "$status" >&2
	exit 1
fi
grep -Fq 'usage: media-template-packages.sh' "$work/out"

check "apk before first stage" 1 0 <<'T'
RUN apk add missed=1
FROM base:1
RUN apk add valid=1
T
grep -Fq "$work/template:1: apk before FROM" "$work/out"

check "comments and blank lines inside a list" 0 1 <<'T'
# RUN apk add ignored
FROM base:1
RUN echo myapk
RUN apk add -U --no-cache \
    one=1-r0 \

    # apk add ignored
    two~2.0
RUN apk add three=3
T
diff -u - "$STUB_LOG" <<'T'
run --rm --platform linux/amd64 --user 0 --entrypoint apk base:1 add --no-cache --simulate one=1-r0 two~2.0 three=3
T

# Even valid partial output must be discarded on a reader error.
cat >"$work/bin/awk" <<'STUB'
#!/usr/bin/env bash
printf 'base:1 one=1\n'
exit 23
STUB
chmod +x "$work/bin/awk"
check "reader failed after a stage" 23 0 </dev/null
printf 'media-template-packages_test: %d cases passed\n' "$cases"
