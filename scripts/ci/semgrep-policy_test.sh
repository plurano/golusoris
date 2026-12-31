#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root

# shellcheck source=scripts/ci/lib/policy-test.sh
. "$repo_root/scripts/ci/lib/policy-test.sh"
policy_suite_init "golusoris-semgrep-policy"

new_repo() {
	local name="$1"
	local root="$suite_root/$name"
	mkdir -p "$root/scripts/ci/lib" "$root/tools"
	install -m 0755 "$repo_root/scripts/ci/semgrep-scan.sh" \
		"$root/scripts/ci/semgrep-scan.sh"
	install -m 0644 "$repo_root/scripts/ci/lib/lint-tools.sh" \
		"$root/scripts/ci/lib/lint-tools.sh"
	install -m 0644 "$repo_root/scripts/ci/semgrep-report.py" \
		"$root/scripts/ci/semgrep-report.py"
	install -m 0644 "$repo_root/tools/tool-versions.env" \
		"$root/tools/tool-versions.env"
	install -m 0644 "$repo_root/.semgrep.yml" "$root/.semgrep.yml"
	git -C "$root" init -q
	printf '%s\n' '.workingdir/' >"$root/.gitignore"
	printf '%s\n' "$root"
}

# Callers assert failure while rejecting unbound cleanup variables in error paths.
expect_semgrep_failure() {
	expect_failure_matching "$@" || return
	if [[ "$policy_failure_output" == *'unbound variable'* ]]; then
		printf 'Semgrep failure path leaked an unbound cleanup variable\n' >&2
		return 1
	fi
}

write_clean_go() {
	local root="$1"
	printf '%s\n' 'package clean' '' 'func Add(a, b int) int { return a + b }' \
		>"$root/clean.go"
}

clean_root="$(new_repo clean)"
write_clean_go "$clean_root"
git -C "$clean_root" add .
expect_success bash "$clean_root/scripts/ci/semgrep-scan.sh" --root "$clean_root"

positive_root="$(new_repo positive)"
cat >"$positive_root/bad.go" <<'EOF'
package bad

import "net/http"

var client = http.DefaultClient
EOF
git -C "$positive_root" add .
expect_semgrep_failure 'no-http-default-client' \
	bash "$positive_root/scripts/ci/semgrep-scan.sh" --root "$positive_root"

untracked_root="$(new_repo untracked)"
write_clean_go "$untracked_root"
git -C "$untracked_root" add .
cat >"$untracked_root/untracked.go" <<'EOF'
package clean

import "net/http"

var client = http.DefaultClient
EOF
expect_semgrep_failure 'untracked.go' \
	bash "$untracked_root/scripts/ci/semgrep-scan.sh" --root "$untracked_root"

fixture_root="$(new_repo fixtures)"
write_clean_go "$fixture_root"
mkdir -p "$fixture_root/.config/hiss/testdata/HISS-08/go/positive"
cp "$positive_root/bad.go" \
	"$fixture_root/.config/hiss/testdata/HISS-08/go/positive/bad.go"
git -C "$fixture_root" add .
expect_success bash "$fixture_root/scripts/ci/semgrep-scan.sh" --root "$fixture_root"

parse_root="$(new_repo parse-error)"
cat >"$parse_root/broken.go" <<'EOF'
package broken

func Unterminated() {
EOF
git -C "$parse_root" add .
expect_semgrep_failure 'Semgrep error:' \
	bash "$parse_root/scripts/ci/semgrep-scan.sh" --root "$parse_root"

write_generic_alias() {
	local path="$1"
	mkdir -p "$(dirname "$path")"
	printf '%s\n' 'package jobs' '' 'type Box[T any] struct{ V T }' '' \
		'type Job[T any] = Box[T]' >"$path"
}

alias_root="$(new_repo generic-alias)"
write_clean_go "$alias_root"
write_generic_alias "$alias_root/jobs/types.go"
git -C "$alias_root" add .
expect_success bash "$alias_root/scripts/ci/semgrep-scan.sh" --root "$alias_root"

alias_finding_root="$(new_repo generic-alias-finding)"
write_clean_go "$alias_finding_root"
mkdir -p "$alias_finding_root/jobs"
printf '%s\n' 'package jobs' '' 'import "time"' '' 'type Box[T any] struct{ V T }' '' \
	'type Job[T any] = Box[T]' '' 'func F() { time.Sleep(1) }' >"$alias_finding_root/jobs/types.go"
git -C "$alias_finding_root" add .
expect_semgrep_failure 'no-time-sleep-in-library' \
	bash "$alias_finding_root/scripts/ci/semgrep-scan.sh" --root "$alias_finding_root"

callback_fatal_root="$(new_repo httpcache-callback-fatal)"
mkdir -p "$callback_fatal_root/httpx/httpcache"
cat >"$callback_fatal_root/httpx/httpcache/planted_test.go" <<'EOF'
package httpcache

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPlanted(t *testing.T) {
	_ = func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "v1", req.Header.Get("If-None-Match"))
		return nil, nil
	}
}
EOF
git -C "$callback_fatal_root" add .
expect_semgrep_failure 'no-fatal-in-httpcache-transport-callback' \
	bash "$callback_fatal_root/scripts/ci/semgrep-scan.sh" --root "$callback_fatal_root"

callback_assert_root="$(new_repo httpcache-callback-assert)"
mkdir -p "$callback_assert_root/httpx/httpcache"
cat >"$callback_assert_root/httpx/httpcache/planted_test.go" <<'EOF'
package httpcache

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlanted(t *testing.T) {
	_ = func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, "v1", req.Header.Get("If-None-Match"))
		return nil, nil
	}
	require.Equal(t, 1, 1)
}
EOF
git -C "$callback_assert_root" add .
expect_success bash "$callback_assert_root/scripts/ci/semgrep-scan.sh" --root "$callback_assert_root"

handler_fatal_root="$(new_repo httpcache-handler-fatal)"
mkdir -p "$handler_fatal_root/httpx/httpcache"
cat >"$handler_fatal_root/httpx/httpcache/planted_test.go" <<'EOF'
package httpcache

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPlanted(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "GET", r.Method)
	}))
	defer server.Close()
}
EOF
git -C "$handler_fatal_root" add .
expect_semgrep_failure 'no-fatal-in-httpcache-transport-callback' \
	bash "$handler_fatal_root/scripts/ci/semgrep-scan.sh" --root "$handler_fatal_root"

handler_assert_root="$(new_repo httpcache-handler-assert)"
mkdir -p "$handler_assert_root/httpx/httpcache"
cat >"$handler_assert_root/httpx/httpcache/planted_test.go" <<'EOF'
package httpcache

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlanted(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "GET", r.Method)
	}))
	defer server.Close()
	require.Equal(t, 1, 1)
}
EOF
git -C "$handler_assert_root" add .
expect_success bash "$handler_assert_root/scripts/ci/semgrep-scan.sh" --root "$handler_assert_root"

# credential-url-in-do-error: url.Error repeats the request URL, so a credential in it reaches the error text.
# credential_case NAME fail|clean: plant one sender, its Send body read from stdin, and scan it.
credential_case() {
	local root
	root="$(new_repo "credential-url-$1")"
	{
		printf '%s\n' 'package planted' '' 'import (' '	"bytes"' '	"context"' '	"fmt"' '	"net/http"' '	"net/url"' '	"strings"' '' \
			'	"github.com/golusoris/golusoris/internal/requesterr"' ')' '' \
			'type Sender struct {' '	client *http.Client' '	Token, APIKey, WebhookURL, Endpoint string' '}' '' \
			'func (s *Sender) Send(ctx context.Context) error {'
		cat
		printf '%s\n' '	return resp.Body.Close()' '}'
	} >"$root/sender.go"
	git -C "$root" add .
	if [[ "$2" == clean ]]; then
		expect_success bash "$root/scripts/ci/semgrep-scan.sh" --root "$root"
		return
	fi
	expect_semgrep_failure 'credential-url-in-do-error' bash "$root/scripts/ci/semgrep-scan.sh" --root "$root"
}

# Positive: a token in the URL path, the Do error wrapped.
credential_case path fail <<'EOF'
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.example.invalid/bot"+s.Token+"/send", strings.NewReader("{}"))
	if err != nil {
		return fmt.Errorf("new request: %w", requesterr.Redact(err))
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("post: %w", err)
	}
EOF

# Positive: a key in the query, the Do error returned bare.
credential_case query fail <<'EOF'
	query := url.Values{}
	query.Set("key", s.APIKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.example.invalid/send?"+query.Encode(), strings.NewReader("{}"))
	if err != nil {
		return fmt.Errorf("new request: %w", requesterr.Redact(err))
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
EOF

# Positive: a webhook URL is itself the credential.
credential_case webhook fail <<'EOF'
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.WebhookURL, strings.NewReader("{}"))
	if err != nil {
		return fmt.Errorf("new request: %w", requesterr.Redact(err))
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("post: %w", err)
	}
EOF

# Positive: the new-request error repeats the URL too.
credential_case new-request fail <<'EOF'
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.example.invalid/bot"+s.Token+"/send", strings.NewReader("{}"))
	if err != nil {
		return fmt.Errorf("new request: %w", err)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("post: %w", requesterr.Redact(err))
	}
EOF

# Positive: the Do error leaves without an if block.
credential_case no-if-block fail <<'EOF'
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.example.invalid/bot"+s.Token+"/send", strings.NewReader("{}"))
	if err != nil {
		return requesterr.Redact(err)
	}
	resp, err := s.client.Do(req)
	if resp == nil {
		return err
	}
EOF

# Positive: the Do error is returned unconditionally, outside any if block.
credential_case unconditional-return fail <<'EOF'
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.example.invalid/bot"+s.Token+"/send", strings.NewReader("{}"))
	if err != nil {
		return requesterr.Redact(err)
	}
	resp, err := s.client.Do(req)
	_ = resp
	return err
EOF

# Positive: the new-request error leaves without an if block.
credential_case new-request-no-if-block fail <<'EOF'
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.example.invalid/bot"+s.Token+"/send", strings.NewReader("{}"))
	if req == nil {
		return err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return requesterr.Redact(err)
	}
EOF

# Positive: a helper that wraps the error keeps the URL in it.
credential_case rewrapped fail <<'EOF'
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.example.invalid/bot"+s.Token+"/send", strings.NewReader("{}"))
	if err != nil {
		return requesterr.Redact(err)
	}
	resp, err := s.client.Do(req)
	err = annotate(err)
	if err != nil {
		return err
	}
EOF

# Positive: a second request reuses the error variable.
credential_case second-request fail <<'EOF'
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.example.invalid/bot"+s.Token+"/send", strings.NewReader("{}"))
	if err != nil {
		return requesterr.Redact(err)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return requesterr.Redact(err)
	}
	resp, err = s.client.Do(req)
	if err != nil {
		return err
	}
EOF

# Negative: an error assigned again after the Do call is no request error.
credential_case reassigned clean <<'EOF'
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.example.invalid/bot"+s.Token+"/send", strings.NewReader("{}"))
	if err != nil {
		return requesterr.Redact(err)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return requesterr.Redact(err)
	}
	_, err = resp.Body.Read(make([]byte, 1))
	if err != nil {
		return fmt.Errorf("read: %w", err)
	}
EOF

# Negative: both errors pass through requesterr.Redact.
credential_case redacted clean <<'EOF'
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.example.invalid/bot"+s.Token+"/send", strings.NewReader("{}"))
	if err != nil {
		return fmt.Errorf("new request: %w", requesterr.Redact(err))
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("post: %w", requesterr.Redact(err))
	}
EOF

# Negative: a token in a header is not in the URL text.
credential_case header-only clean <<'EOF'
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.example.invalid/send", strings.NewReader("{}"))
	if err != nil {
		return fmt.Errorf("new request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+s.Token)
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("post: %w", err)
	}
EOF

# Negative: a token in the body is not in the URL text.
credential_case body-only clean <<'EOF'
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.example.invalid/send", strings.NewReader("token="+s.Token))
	if err != nil {
		return fmt.Errorf("new request: %w", err)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("post: %w", err)
	}
EOF

# Negative: the same through bytes.NewBuffer.
credential_case buffer-body clean <<'EOF'
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.example.invalid/send", bytes.NewBuffer([]byte(s.Token)))
	if err != nil {
		return fmt.Errorf("new request: %w", err)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("post: %w", err)
	}
EOF

# Boundary: a public base URL in a field called Endpoint is no credential.
credential_case public-endpoint clean <<'EOF'
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Endpoint+"/send", strings.NewReader("{}"))
	if err != nil {
		return fmt.Errorf("new request: %w", err)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("post: %w", err)
	}
EOF

symlink_root="$(new_repo symlink)"
mkdir -p "$suite_root/outside"
write_clean_go "$suite_root/outside"
ln -s "$suite_root/outside/clean.go" "$symlink_root/external.go"
git -C "$symlink_root" add .
expect_semgrep_failure 'Semgrep refuses symlink input' \
	bash "$symlink_root/scripts/ci/semgrep-scan.sh" --root "$symlink_root"

failure_root="$(new_repo scanner-failure)"
write_clean_go "$failure_root"
git -C "$failure_root" add .
cat >"$suite_root/docker-failure" <<'EOF'
#!/usr/bin/env bash
cat >/dev/null
exit 9
EOF
chmod +x "$suite_root/docker-failure"
expect_semgrep_failure 'Semgrep report is unreadable' env DOCKER_BIN="$suite_root/docker-failure" \
	bash "$failure_root/scripts/ci/semgrep-scan.sh" --root "$failure_root"

# xargs splits a long file list over several scanner runs; the report then holds one JSON document per run.
split_root="$(new_repo split-report)"
write_clean_go "$split_root"
printf '%s\n' 'package clean' '' 'func Sub(a, b int) int { return a - b }' >"$split_root/second.go"
git -C "$split_root" add .

# write_fake_docker NAME REPORT...: a docker stand-in that prints the given report documents.
write_fake_docker() {
	local path="$suite_root/$1"
	shift
	{
		printf '%s\n' '#!/usr/bin/env bash' 'cat >/dev/null'
		printf "printf '%%s\\\\n' %q\n" "$@"
	} >"$path"
	chmod +x "$path"
}

# write_fake_docker_exit STATUS NAME REPORT...: a docker stand-in that exits with STATUS.
write_fake_docker_exit() {
	local status="$1"
	local path="$suite_root/$2"
	shift 2
	{
		printf '%s\n' '#!/usr/bin/env bash' 'cat >/dev/null'
		printf "printf '%%s\\\\n' %q\n" "$@"
		printf 'exit %d\n' "$status"
	} >"$path"
	chmod +x "$path"
}

readonly split_first='{"errors":[],"results":[],"paths":{"scanned":["clean.go"]}}'
readonly split_second='{"errors":[],"results":[],"paths":{"scanned":["second.go"]}}'
readonly split_finding='{"errors":[],"results":[{"path":"second.go","check_id":"planted.rule","start":{"line":3},"extra":{"message":"planted"}}],"paths":{"scanned":["second.go"]}}'
readonly split_unscanned='{"errors":[],"results":[],"paths":{"scanned":[]}}'

write_fake_docker docker-split-clean "$split_first" "$split_second"
split_output="$(DOCKER_BIN="$suite_root/docker-split-clean" bash "$split_root/scripts/ci/semgrep-scan.sh" --root "$split_root")"
if [[ "$split_output" != *'2 repository Go files passed'* ]]; then
	printf 'split report was not merged: %s\n' "$split_output" >&2
	exit 1
fi
write_fake_docker docker-split-finding "$split_first" "$split_finding"
expect_semgrep_failure 'second.go:3: planted.rule: planted' env DOCKER_BIN="$suite_root/docker-split-finding" \
	bash "$split_root/scripts/ci/semgrep-scan.sh" --root "$split_root"
write_fake_docker docker-split-unscanned "$split_first" "$split_unscanned"
expect_semgrep_failure 'Semgrep did not scan selected file: second.go' env DOCKER_BIN="$suite_root/docker-split-unscanned" \
	bash "$split_root/scripts/ci/semgrep-scan.sh" --root "$split_root"
write_fake_docker docker-split-garbage "$split_first" 'not json'
expect_semgrep_failure 'Semgrep report is unreadable' env DOCKER_BIN="$suite_root/docker-split-garbage" \
	bash "$split_root/scripts/ci/semgrep-scan.sh" --root "$split_root"

fake_alias_root="$(new_repo fake-alias)"
write_clean_go "$fake_alias_root"
write_generic_alias "$fake_alias_root/jobs/types.go"
git -C "$fake_alias_root" add .

# Negative (fake docker): any PartialParsing error in jobs/types.go -> fails (no tolerance left).
readonly fake_alias_partial_parse='{"errors":[{"code":3,"level":"warn","type":["PartialParsing",[{"path":"jobs/types.go","start":{"line":4}}]],"message":"Syntax error","path":"jobs/types.go","spans":[{"file":"jobs/types.go","start":{"line":4}}]}],"results":[],"paths":{"scanned":["clean.go","jobs/types.go"]}}'
write_fake_docker_exit 123 docker-alias-partial-parse "$fake_alias_partial_parse"
expect_semgrep_failure 'Semgrep error:' env DOCKER_BIN="$suite_root/docker-alias-partial-parse" \
	bash "$fake_alias_root/scripts/ci/semgrep-scan.sh" --root "$fake_alias_root"

# Negative (fake docker): scanner status that is non-zero -> fails.
readonly fake_clean_report='{"errors":[],"results":[],"paths":{"scanned":["clean.go","jobs/types.go"]}}'
write_fake_docker_exit 9 docker-bad-status "$fake_clean_report"
expect_semgrep_failure 'Semgrep scanner failed with exit status 9' env DOCKER_BIN="$suite_root/docker-bad-status" \
	bash "$fake_alias_root/scripts/ci/semgrep-scan.sh" --root "$fake_alias_root"

# Boundary (fake docker): status 123, once tolerated for the alias exception, now fails on a clean report.
write_fake_docker_exit 123 docker-former-tolerated-status "$fake_clean_report"
expect_semgrep_failure 'Semgrep scanner failed with exit status 123' env DOCKER_BIN="$suite_root/docker-former-tolerated-status" \
	bash "$fake_alias_root/scripts/ci/semgrep-scan.sh" --root "$fake_alias_root"

# Proves expect_semgrep_failure rejects unbound variable leaks and accepts clean failures.
if expect_semgrep_failure 'planted' bash -c "printf 'planted\nline 1: x: unbound variable\n'; exit 1" 2>/dev/null; then
	printf 'expect_semgrep_failure accepted unbound variable leak\n' >&2
	exit 1
fi
expect_semgrep_failure 'planted' bash -c "printf 'planted\n'; exit 1"

printf 'Semgrep full-tree policy tests passed\n'
