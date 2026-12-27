// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package client

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/fx"

	"github.com/golusoris/golusoris/core/clock"
	"github.com/golusoris/golusoris/httpx/internal/secretparam"
)

type attributeCountingSpan struct {
	trace.Span
	writes int
}

func (*attributeCountingSpan) IsRecording() bool { return true }

func (s *attributeCountingSpan) SetAttributes(...attribute.KeyValue) { s.writes++ }

type requestCheckingTransport struct {
	testing *testing.T
	want    *http.Request
	span    *attributeCountingSpan
	writes  int
}

func (r *requestCheckingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r.testing.Helper()
	if req != r.want {
		r.testing.Error("redacting transport replaced request")
	}
	if r.span.writes != r.writes {
		r.testing.Errorf("attribute writes before upstream = %d, want %d", r.span.writes, r.writes)
	}
	return &http.Response{StatusCode: http.StatusNoContent, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
}

func TestRedactingTransportAttributeWrites(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name        string
		query       string
		fragment    string
		rawFragment string
		opaque      string
		span        bool
		writes      int
	}{
		{name: "secret with span", query: "api_key=hidden", span: true, writes: 1},
		{name: "no secret with span", query: "q=1", span: true},
		{name: "fragment without query", fragment: "token=x", span: true, writes: 1},
		{name: "raw fragment without query", rawFragment: "token=x", span: true, writes: 1},
		{name: "opaque without raw query", opaque: "//example.test/?api_key=hidden", span: true, writes: 1},
		{name: "no span", query: "api_key=hidden"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			span := &attributeCountingSpan{}
			if test.span {
				ctx = trace.ContextWithSpan(ctx, span)
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1/?"+test.query, http.NoBody)
			if err != nil {
				t.Fatal(err)
			}
			req.URL.Fragment = test.fragment
			req.URL.RawFragment = test.rawFragment
			req.URL.Opaque = test.opaque
			inner := &requestCheckingTransport{testing: t, want: req, span: span, writes: test.writes}
			transport := &redactingTransport{next: inner, secrets: secretparam.Set(secretparam.Defaults(), nil)}
			resp, err := transport.RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			if err = resp.Body.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestRedactedURLNoSecretAllocations verifies clean queries allocate nothing during redaction checks.
func TestRedactedURLNoSecretAllocations(t *testing.T) { //nolint:paralleltest // WHY: testing.AllocsPerRun forbids execution during parallel tests.
	secrets := secretparam.Set(secretparam.Defaults(), nil)
	for _, query := range []string{"q=1&a=2", "q=1?a=2", "Q=1;not_a_secret=2", "%71=1&not%2Dsecret=2", "q=1&&;", "api%zzkey=x", "%=x", "%C3%84=1", ""} {
		target := &url.URL{Scheme: "http", Host: "example.test", RawQuery: query}
		allocations := testing.AllocsPerRun(100, func() {
			if result, changed := redactedURL(target, secrets); changed || result != "" {
				t.Fatalf("unexpected redaction: %q", result)
			}
		})
		if allocations != 0 {
			t.Errorf("query %q: allocations = %v, want 0", query, allocations)
		}
	}
}

// TestRedactedURLOpaqueAndRawQuery verifies opaque queries joined with RawQuery redact secrets without mutating input.
func TestRedactedURLOpaqueAndRawQuery(t *testing.T) {
	t.Parallel()
	const redacted = "http://example.test/?token=REDACTED"
	for _, test := range []struct {
		target url.URL
		want   string
	}{
		{url.URL{
			Scheme: "http", Opaque: "//example.test/?token=hidden#secret=fragment",
			RawQuery: "api_key=second", Fragment: "third", RawFragment: "%74hird",
		}, redacted},
		{url.URL{Scheme: "http", Opaque: "//example.test/?token=prefix", RawQuery: "private-suffix&q=1"}, redacted + "&q=1"},
		{url.URL{Scheme: "http", Opaque: "//example.test/?token=prefix", ForceQuery: true}, redacted},
		{url.URL{Scheme: "http", Opaque: "//example.test/?q=1?api_key=SEC"}, "http://example.test/?q=1?api_key=REDACTED"},
	} {
		original := test.target
		got, changed := redactedURL(&test.target, secretparam.Set(secretparam.Defaults(), nil))
		if !changed || got != test.want {
			t.Fatalf("redacted URL = %q, changed = %v, want %q", got, changed, test.want)
		}
		if test.target != original {
			t.Fatal("redactedURL mutated its input")
		}
	}
}

func TestRedactedURLOpaqueWithoutSecret(t *testing.T) {
	t.Parallel()
	target := &url.URL{Scheme: "http", Opaque: "//example.test/?q=prefix", RawQuery: "suffix"}
	if got, changed := redactedURL(target, secretparam.Set(secretparam.Defaults(), nil)); changed || got != "" {
		t.Fatalf("redacted URL = %q, changed = %v, want unchanged", got, changed)
	}
}

// TestRedactedQueryPrintableASCIINames verifies NewSecretParams masks printable ASCII parameter names.
func TestRedactedQueryPrintableASCIINames(t *testing.T) {
	t.Parallel()
	type asciiCase struct {
		name  string
		query string
	}
	cases := make([]asciiCase, 0, '~'-' '+1)
	for ch := byte(' '); ch <= '~'; ch++ {
		if strings.IndexByte("&;=%+#_-", ch) >= 0 {
			continue
		}
		param := string([]byte{'a', ch, 'b'})
		cases = append(cases, asciiCase{name: param, query: param + "=hidden&q=1"})
	}
	for _, test := range cases {
		got, changed := redactedQuery(test.query, NewSecretParams(test.name).withDefaults())
		want := test.name + "=REDACTED&q=1"
		if !changed || got != want {
			t.Errorf("name %q: redactedQuery(%q) = (%q, %v), want (%q, true)", test.name, test.query, got, changed, want)
		}
	}
}

// TestRedactedQueryLongQuestionMarks verifies scanning across many '?' separators stays linear.
// It compares two lengths in one run, so the result does not depend on the machine, the race detector or coverage.
//
//nolint:paralleltest // WHY: the time comparison needs a run without parallel tests of this package.
func TestRedactedQueryLongQuestionMarks(t *testing.T) {
	const (
		rounds   = 3
		segments = 1 << 15
		growth   = 8
		// A linear scan takes about growth times as long, a rescan about growth*growth times.
		limit = 2 * growth
	)
	var wallClock clock.Clock
	if err := fx.New(fx.NopLogger, clock.Module, fx.Populate(&wallClock)).Err(); err != nil {
		t.Fatal(err)
	}
	// WHY: no secret names, so the scan is not hidden behind the cost of comparing names.
	measure := func(query string) time.Duration {
		start := wallClock.Now()
		got, changed := redactedQuery(query, nil)
		elapsed := wallClock.Since(start)
		if changed || got != "" {
			t.Fatalf("redactedQuery() = (%q, %v), want (\"\", false)", got, changed)
		}
		return elapsed
	}
	short, long := strings.Repeat("?q", segments), strings.Repeat("?q", growth*segments)
	shortest, longest := measure(short), measure(long)
	for range rounds - 1 {
		shortest, longest = min(shortest, measure(short)), min(longest, measure(long))
	}
	t.Logf("short %v, long %v", shortest, longest)
	if longest > limit*shortest {
		t.Fatalf("redactedQuery() took %v for %d segments and %v for %d, want at most %d times as long",
			shortest, segments, longest, growth*segments, limit)
	}
}

// TestRedactedQueryBareQuestionMarkName verifies a valueless '?' secret name masks through ';' up to the next '&'.
func TestRedactedQueryBareQuestionMarkName(t *testing.T) {
	t.Parallel()
	secrets := NewSecretParams("custom?key").withDefaults()
	for _, test := range []struct {
		name  string
		query string
		want  string
	}{
		{name: "semicolon suffix", query: "custom?key;x=hidden", want: "custom?key=REDACTED"},
		{name: "ampersand suffix", query: "custom?key&q=1", want: "custom?key=REDACTED&q=1"},
		{name: "bare alone", query: "custom?key", want: "custom?key=REDACTED"},
		{name: "surrounded bare semicolon", query: "q=1&custom?key;x=hidden&z=2", want: "q=1&custom?key=REDACTED&z=2"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, changed := redactedQuery(test.query, secrets)
			if !changed || got != test.want {
				t.Fatalf("redactedQuery(%q) = (%q, %v), want (%q, true)", test.query, got, changed, test.want)
			}
		})
	}
}
