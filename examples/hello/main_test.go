// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"go.uber.org/fx"

	"github.com/golusoris/golusoris/core/log"
	"github.com/golusoris/golusoris/testutil/fxtest"
	"github.com/golusoris/golusoris/testutil/testctx"
)

const testTimeout = 5 * time.Second

type listenAddr struct {
	mu   sync.Mutex
	addr string
}

// bound returns the captured listener address or fails the test when absent.
func (a *listenAddr) bound(t *testing.T) string {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.addr == "" {
		t.Fatal("server start did not log a bound address")
	}
	return a.addr
}

type addrHandler struct {
	slog.Handler

	dst *listenAddr
}

// Handle records the kernel-assigned address logged by httpx/server on startup.
func (h addrHandler) Handle(ctx context.Context, r slog.Record) error {
	if r.Message == "httpx/server: listening" {
		r.Attrs(func(a slog.Attr) bool {
			if a.Key == "addr" {
				h.dst.mu.Lock()
				h.dst.addr = a.Value.String()
				h.dst.mu.Unlock()
				return false
			}
			return true
		})
	}
	return h.Handler.Handle(ctx, r)
}

// WithAttrs keeps the address capture active on derived loggers.
func (h addrHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return addrHandler{Handler: h.Handler.WithAttrs(attrs), dst: h.dst}
}

// WithGroup keeps the address capture active on grouped loggers.
func (h addrHandler) WithGroup(name string) slog.Handler {
	return addrHandler{Handler: h.Handler.WithGroup(name), dst: h.dst}
}

// doGet performs a bounded GET request on a private transport and returns status and body.
func doGet(ctx context.Context, t *testing.T, client *http.Client, url string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatalf("build request for %s: %v", url, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	body, readErr := io.ReadAll(resp.Body)
	if closeErr := resp.Body.Close(); closeErr != nil {
		t.Fatalf("close body for %s: %v", url, closeErr)
	}
	if readErr != nil {
		t.Fatalf("read body for %s: %v", url, readErr)
	}
	return resp.StatusCode, string(body)
}

// TestHello starts the shared composition on a free local port across APP_LOG_LEVEL values.
func TestHello(t *testing.T) {
	tests := []struct {
		name  string
		level string
	}{
		{name: "info", level: "info"},
		{name: "error", level: "error"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("APP_LOG_LEVEL", tc.level)
			runHello(t)
		})
	}
}

// runHello starts the shared composition on a free local port, checks GET / and stops via fxtest.
func runHello(t *testing.T) {
	t.Helper()
	prev := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prev) })
	t.Setenv("APP_HTTP_ADDR", "127.0.0.1:0")

	captured := &listenAddr{}
	fxtest.New(
		t,
		options(),
		fx.StartTimeout(testTimeout),
		fx.StopTimeout(testTimeout),
		fx.Decorate(func(o log.Options) log.Options {
			// Keep Info enabled so APP_LOG_LEVEL above info does not filter out the listening record.
			o.Level = slog.LevelInfo
			o.Output = io.Discard
			return o
		}),
		fx.Provide(log.AsMiddleware(func() log.HandlerMiddleware {
			return log.HandlerMiddleware{
				Name: "capture-addr",
				Wrap: func(next slog.Handler) slog.Handler {
					return addrHandler{Handler: next, dst: captured}
				},
			}
		})),
	)

	transport := http.DefaultTransport.(*http.Transport).Clone()
	t.Cleanup(transport.CloseIdleConnections)
	client := &http.Client{Transport: transport, Timeout: testTimeout}
	ctx := testctx.Deadline(t, testTimeout)
	base := "http://" + captured.bound(t)

	status, body := doGet(ctx, t, client, base+"/")
	if status != http.StatusOK {
		t.Fatalf("GET / status = %d, want %d", status, http.StatusOK)
	}
	if want := "hello from golusoris\n"; body != want {
		t.Fatalf("GET / body = %q, want %q", body, want)
	}

	missingStatus, _ := doGet(ctx, t, client, base+"/missing")
	if missingStatus != http.StatusNotFound {
		t.Fatalf("GET /missing status = %d, want %d", missingStatus, http.StatusNotFound)
	}
}

type errResponseWriter struct {
	header http.Header
	writes int
	body   string
}

// Header returns the response header map.
func (w *errResponseWriter) Header() http.Header { return w.header }

// WriteHeader discards the status code for the failing writer stub.
func (*errResponseWriter) WriteHeader(int) {}

// Write simulates a broken client connection.
func (w *errResponseWriter) Write(body []byte) (int, error) {
	w.writes++
	w.body = string(body)
	return 0, errors.New("broken pipe")
}

// TestHelloWriteError verifies hello returns cleanly when the response write fails.
func TestHelloWriteError(t *testing.T) {
	t.Parallel()
	w := &errResponseWriter{header: make(http.Header)}
	hello(w, httptest.NewRequest(http.MethodGet, "/", http.NoBody))
	if w.writes != 1 || w.body != "hello from golusoris\n" {
		t.Fatalf("got %d writes, last body %q, want one greeting", w.writes, w.body)
	}
	if got := w.Header().Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Fatalf("Content-Type = %q, want text/plain; charset=utf-8", got)
	}
}
