// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package client_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/golusoris/golusoris/httpx/client"
)

var _ = client.Options{} == client.Options{} //nolint:gocritic // WHY: public option structs stay comparable, HISS-14.

type urlTraceCase struct {
	name        string
	query       string
	want        string
	extra       []string
	userinfo    bool
	fragment    string
	rawFragment string
	opaque      bool
}

// TestURLFullRedactsSecrets verifies secret query parameters are masked while ordinary parameters stay intact.
func TestURLFullRedactsSecrets(t *testing.T) {
	t.Parallel()
	for _, test := range []urlTraceCase{
		{name: "positive", query: "api_key=s3cr3t&q=1", want: "api_key=REDACTED&q=1"},
		{name: "negative", query: "z=2&q=a%20b&q=%2f", want: "z=2&q=a%20b&q=%2f"},
		{name: "no query"},
		{name: "semicolon separator", query: "a=1;api_key=s3cr3t", want: "a=1;api_key=REDACTED"},
		{name: "mixed separators", query: ";api_key=first;;token=second&secret=third;", want: ";api_key=REDACTED&secret=REDACTED"},
		{name: "semicolon after secret value", query: "token=a;q=1&b=2", want: "token=REDACTED&b=2"},
		{name: "secret default", query: "secret=hidden", want: "secret=REDACTED"},
		{name: "query fragment", query: "q=1", want: "q=1", fragment: "api_key=s3cr3t", rawFragment: "api_key=%733cr3t"},
		{name: "fragment only", fragment: "token=x"},
		{name: "raw fragment only", rawFragment: "token=x"},
		{name: "userinfo no query", userinfo: true},
		{name: "opaque query", query: "api_key=hidden", want: "api_key=REDACTED", opaque: true},
		{name: "opaque semicolon", query: "q=1;api_key=hidden", want: "q=1;api_key=REDACTED", opaque: true},
		{name: "opaque clean", query: "q=1", want: "q=1", opaque: true},
		{name: "custom mixed case", query: "MY-secret=hidden", want: "MY-secret=REDACTED", extra: []string{"mY_SeCrEt"}},
		{name: "zero extras", query: "custom=visible&token=hidden", want: "custom=visible&token=REDACTED"},
		{name: "unicode custom", query: "%C3%84-key=hidden", want: "%C3%84-key=REDACTED", extra: []string{"äKEY"}},
		{name: "plus custom", query: "my+key=hidden", want: "my+key=REDACTED", extra: []string{"MY KEY"}},
		{name: "encoded separators", query: "api%2D%5Fkey=hidden", want: "api%2D%5Fkey=REDACTED"},
		{name: "malformed name", query: "api%zzkey=visible&api_key=hidden", want: "api%zzkey=visible&api_key=REDACTED"},
		{name: "mixed case", query: "API_KEY=hidden&q=1", want: "API_KEY=REDACTED&q=1"},
		{name: "repeated and empty", query: "token=first&token=second&token=&q=1", want: "token=REDACTED&token=REDACTED&token=REDACTED&q=1"},
		{name: "bare name", query: "api-key&q=1", want: "api-key=REDACTED&q=1"},
		{name: "extra keeps defaults", query: "My_Secret=extra&api_key=builtin&q=1", want: "My_Secret=REDACTED&api_key=REDACTED&q=1", extra: []string{"my-secret"}},
		{name: "encoded name", query: "api%5Fkey=hidden&q=1", want: "api%5Fkey=REDACTED&q=1"},
		{name: "malformed value", query: "api_key=hidden%zz&q=1", want: "api_key=REDACTED&q=1"},
		{name: "semicolon value", query: "api_key=prefix;private-suffix&q=1", want: "api_key=REDACTED&q=1"},
		{name: "second question mark", query: "token=q&x=1?sig=SEC", want: "token=REDACTED&x=1?sig=REDACTED"},
		{name: "second question mark non-secret", query: "token=q&x=1?plain=keep", want: "token=REDACTED&x=1?plain=keep"},
		{name: "second question mark clean", query: "x=1?plain=keep", want: "x=1?plain=keep"},
		{name: "question mark value", query: "token=SEC?tail=SEC2&x=1", want: "token=REDACTED&x=1"},
		{name: "userinfo", query: "api_key=hidden&q=1", want: "api_key=REDACTED&q=1", userinfo: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			checkURLTrace(t, test)
		})
	}
}

// TestURLFullRedactsQuestionMarkNames verifies configured secret names containing '?' stay masked in url.full.
func TestURLFullRedactsQuestionMarkNames(t *testing.T) {
	t.Parallel()
	extra := []string{"custom?key"}
	for _, test := range []urlTraceCase{
		{name: "question name alone", query: "custom?key=hidden", want: "custom?key=REDACTED", extra: extra},
		{name: "encoded question name alone", query: "custom%3Fkey=hidden", want: "custom%3Fkey=REDACTED", extra: extra},
		{name: "upper question name alone", query: "CUSTOM?KEY=hidden", want: "CUSTOM?KEY=REDACTED", extra: extra},
		{name: "question name after param", query: "api_key=dummy&custom?key=hidden", want: "api_key=REDACTED&custom?key=REDACTED", extra: extra},
		{name: "encoded question name after param", query: "api_key=dummy&custom%3Fkey=hidden", want: "api_key=REDACTED&custom%3Fkey=REDACTED", extra: extra},
		{name: "upper question name after param", query: "api_key=dummy&CUSTOM?KEY=hidden", want: "api_key=REDACTED&CUSTOM?KEY=REDACTED", extra: extra},
		{name: "question name before param", query: "custom?key=hidden&q=1", want: "custom?key=REDACTED&q=1", extra: extra},
		{name: "encoded question name before param", query: "custom%3Fkey=hidden&q=1", want: "custom%3Fkey=REDACTED&q=1", extra: extra},
		{name: "upper question name before param", query: "CUSTOM?KEY=hidden&q=1", want: "CUSTOM?KEY=REDACTED&q=1", extra: extra},
		{name: "question name middle", query: "api_key=dummy&custom?key=hidden&q=1", want: "api_key=REDACTED&custom?key=REDACTED&q=1", extra: extra},
		{name: "question name behind question", query: "x?custom?key=hidden", want: "x?custom?key=REDACTED", extra: extra},
		{name: "question name behind semicolon", query: "x=1;custom?key=hidden", want: "x=1;custom?key=REDACTED", extra: extra},
		{name: "question name split parts unmasked", query: "custom=1&key=2", want: "custom=1&key=2", extra: extra},
		{name: "question name prefix mismatch unmasked", query: "custom?other=keep", want: "custom?other=keep", extra: extra},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			checkURLTrace(t, test)
		})
	}
}

func checkURLTrace(t *testing.T, test urlTraceCase) {
	t.Helper()
	received := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		received <- req.URL.RawQuery
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)
	exporter := tracetest.NewInMemoryExporter()
	provider := trace.NewTracerProvider(trace.WithSyncer(exporter))
	t.Cleanup(func() { shutdownTraceProvider(t, provider) })
	c := client.New(client.Options{TracerProvider: provider, SecretParams: client.NewSecretParams(test.extra...)})
	t.Cleanup(c.CloseIdleConnections)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req := newURLTraceRequest(t, ctx, server.URL, test)
	original := req.URL.String()
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err = resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
	if got := req.URL.String(); got != original {
		t.Fatalf("request URL = %q, want unchanged %q", got, original)
	}
	select {
	case got := <-received:
		if got != test.query {
			t.Fatalf("upstream query = %q, want %q", got, test.query)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	want := server.URL + "/"
	if test.want != "" {
		want += "?" + test.want
	}
	checkURLFull(t, exporter, want)
}

func newURLTraceRequest(t *testing.T, ctx context.Context, base string, test urlTraceCase) *http.Request {
	t.Helper()
	target := base + "/"
	if test.query != "" {
		target += "?" + test.query
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	if test.userinfo {
		req.URL.User = url.UserPassword("trace-user", "trace-password")
	}
	req.URL.Fragment = test.fragment
	req.URL.RawFragment = test.rawFragment
	if test.opaque {
		req.URL.Opaque = "//" + req.URL.Host + req.URL.RequestURI()
		req.URL.RawQuery = ""
	}
	return req
}

func checkURLFull(t *testing.T, exporter *tracetest.InMemoryExporter, want string) {
	t.Helper()
	spans := exporter.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("exported spans = %d, want 1", len(spans))
	}
	for _, attr := range spans[0].Attributes {
		if attr.Key == "url.full" {
			if got := attr.Value.AsString(); got != want {
				t.Fatalf("url.full = %q, want %q", got, want)
			}
			return
		}
	}
	t.Fatal("url.full missing")
}

func shutdownTraceProvider(t *testing.T, provider *trace.TracerProvider) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 5*time.Second)
	defer cancel()
	if err := provider.Shutdown(ctx); err != nil {
		t.Error(err)
	}
}

type signedURLTraceCase struct {
	name    string
	query   string
	want    string
	secrets []string
}

// TestSignedURLRedaction verifies client.New redacts signed-URL credentials across all recorded span attributes.
func TestSignedURLRedaction(t *testing.T) {
	t.Parallel()
	const allQuery = "X-Amz-Signature=amz-sig-v&X-Amz-Credential=amz-cred-v&X-Amz-Security-Token=amz-sts-v" +
		"&sig=azure-sig-v&X-Goog-Signature=goog-sig-v&X-Goog-Credential=goog-cred-v&partNumber=2"
	const allWant = "X-Amz-Signature=REDACTED&X-Amz-Credential=REDACTED&X-Amz-Security-Token=REDACTED" +
		"&sig=REDACTED&X-Goog-Signature=REDACTED&X-Goog-Credential=REDACTED&partNumber=2"
	for _, test := range []signedURLTraceCase{
		{
			name:    "all signature parameters",
			query:   allQuery,
			want:    allWant,
			secrets: []string{"amz-sig-v", "amz-cred-v", "amz-sts-v", "azure-sig-v", "goog-sig-v", "goog-cred-v"},
		},
		{
			name:    "signature alone",
			query:   "X-Amz-Signature=solo-sig-v",
			want:    "X-Amz-Signature=REDACTED",
			secrets: []string{"solo-sig-v"},
		},
		{
			name:    "signature with token",
			query:   "token=shared-token-val&X-Goog-Signature=goog-sig-paired-val&page=3",
			want:    "token=REDACTED&X-Goog-Signature=REDACTED&page=3",
			secrets: []string{"shared-token-val", "goog-sig-paired-val"},
		},
		{
			name:    "percent-encoded sig",
			query:   "%73ig=encoded-sig-v&format=json",
			want:    "%73ig=REDACTED&format=json",
			secrets: []string{"encoded-sig-v"},
		},
		{
			name:    "second question mark sig",
			query:   "token=q&x=1?sig=SEC",
			want:    "token=REDACTED&x=1?sig=REDACTED",
			secrets: []string{"SEC"},
		},
		{
			name:    "non-secret after second question mark",
			query:   "token=tok-val&x=1?plain=keep&y=2",
			want:    "token=REDACTED&x=1?plain=keep&y=2",
			secrets: []string{"tok-val"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			checkSignedURLTrace(t, test)
		})
	}
}

// checkSignedURLTrace sends one request through client.New and checks upstream query delivery and recorded spans.
func checkSignedURLTrace(t *testing.T, test signedURLTraceCase) {
	t.Helper()
	received := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		received <- req.URL.RawQuery
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)
	recorder := tracetest.NewSpanRecorder()
	provider := trace.NewTracerProvider(trace.WithSpanProcessor(recorder))
	t.Cleanup(func() { shutdownTraceProvider(t, provider) })
	c := client.New(client.Options{TracerProvider: provider})
	t.Cleanup(c.CloseIdleConnections)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/?"+test.query, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err = resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-received:
		if got != test.query {
			t.Fatalf("upstream query = %q, want %q", got, test.query)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	checkRecordedSpanRedaction(t, recorder, server.URL+"/?"+test.want, test.secrets)
}

// checkRecordedSpanRedaction asserts url.full matches want and no recorded span attribute leaks a secret value.
func checkRecordedSpanRedaction(t *testing.T, recorder *tracetest.SpanRecorder, want string, secrets []string) {
	t.Helper()
	spans := recorder.Ended()
	if len(spans) != 1 {
		t.Fatalf("recorded spans = %d, want 1", len(spans))
	}
	var gotURLFull string
	for _, attr := range spans[0].Attributes() {
		rendered := attr.Value.String()
		for _, secret := range secrets {
			if strings.Contains(rendered, secret) {
				t.Fatalf("span attribute %q = %q leaks %q", attr.Key, rendered, secret)
			}
		}
		if attr.Key == "url.full" {
			gotURLFull = attr.Value.AsString()
		}
	}
	if gotURLFull != want {
		t.Fatalf("url.full = %q, want %q", gotURLFull, want)
	}
}
