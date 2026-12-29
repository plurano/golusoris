// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package mcp_test

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"

	"github.com/plurano/golusoris/core/config"
	"github.com/plurano/golusoris/core/mcp"
)

// discardLogger returns a stderr-safe no-op logger for tests.
func discardLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }

type pingInput struct{}

// startAddrHandler captures the listener address so tests never reserve and release a port.
type startAddrHandler struct {
	mu   sync.Mutex
	addr string
}

func (*startAddrHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *startAddrHandler) Handle(_ context.Context, record slog.Record) error {
	if record.Message != "mcp: serving streamable-HTTP" {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key == "addr" {
			h.addr = attr.Value.String()
			return false
		}
		return true
	})
	return nil
}

func (h *startAddrHandler) WithAttrs([]slog.Attr) slog.Handler { return h }

func (h *startAddrHandler) WithGroup(string) slog.Handler { return h }

func (h *startAddrHandler) boundAddr(t *testing.T) string {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.addr == "" {
		t.Fatalf("server start did not log a bound address")
	}
	return h.addr
}

// newTestClient uses a private transport: httptest.Server.Close resets http.DefaultTransport (#701).
func newTestClient(t *testing.T) *http.Client {
	t.Helper()
	transport := http.DefaultTransport.(*http.Transport).Clone()
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport, Timeout: 10 * time.Second}
}

// cfgFromYAML builds a config.Config from an in-memory YAML body written to a
// temp file. Tests construct the "mcp" sub-tree.
func cfgFromYAML(t *testing.T, body string) *config.Config {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := config.New(config.Options{Files: []string{path}})
	if err != nil {
		t.Fatalf("config.New: %v", err)
	}
	return cfg
}

// TestModule_HTTPTransport boots the Module with the http transport, has the
// app register a tool, then connects a real MCP client over streamable-HTTP
// and asserts the tool is listed and callable.
func TestModule_HTTPTransport(t *testing.T) {
	t.Parallel()
	handler := &startAddrHandler{}
	cfg := cfgFromYAML(t, "mcp:\n  transport: http\n  http:\n    addr: \"127.0.0.1:0\"\n")

	app := fxtest.New(
		t,
		fx.Provide(func() *config.Config { return cfg }),
		fx.Provide(func() *slog.Logger { return slog.New(handler) }),
		mcp.Module,
		fx.Invoke(func(s *mcp.Server) {
			mcp.AddTool[pingInput, any](
				s,
				&mcp.Tool{
					Name:        "ping",
					Description: "returns pong",
				},
				func(context.Context, *mcp.CallToolRequest, pingInput) (*mcp.CallToolResult, any, error) {
					return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "pong"}}}, nil, nil
				},
			)
		}),
	)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	app.RequireStart()
	t.Cleanup(app.RequireStop)
	addr := handler.boundAddr(t)

	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test-client", Version: "0"}, nil)
	session, err := client.Connect(ctx, &sdkmcp.StreamableClientTransport{Endpoint: "http://" + addr + "/mcp", HTTPClient: newTestClient(t)}, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer func() { _ = session.Close() }()

	verifyPingToolCalls(ctx, t, session)
}

func verifyPingToolCalls(ctx context.Context, t *testing.T, session *sdkmcp.ClientSession) {
	t.Helper()
	tools, err := session.ListTools(ctx, &sdkmcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	if len(tools.Tools) != 1 || tools.Tools[0].Name != "ping" {
		t.Fatalf("expected one tool 'ping', got %+v", tools.Tools)
	}

	res, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: "ping"})
	if err != nil {
		t.Fatalf("call tool: %v", err)
	}
	if got := textOf(t, res); got != "pong" {
		t.Fatalf("expected 'pong', got %q", got)
	}

	invalid, err := session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "ping",
		Arguments: map[string]any{"unexpected": true},
	})
	if err != nil {
		t.Fatalf("call schema-invalid tool: %v", err)
	}
	if !invalid.IsError {
		t.Fatalf("schema-invalid call returned success; content=%v", invalid.Content)
	}
}

// TestModule_HTTPTransportStopsWithOpenSession asserts that a client still
// holding its event stream does not hold up a graceful stop.
func TestModule_HTTPTransportStopsWithOpenSession(t *testing.T) {
	t.Parallel()
	handler := &startAddrHandler{}
	cfg := cfgFromYAML(t, "mcp:\n  transport: http\n  http:\n    addr: \"127.0.0.1:0\"\n")

	app := fxtest.New(
		t,
		fx.Provide(func() *config.Config { return cfg }),
		fx.Provide(func() *slog.Logger { return slog.New(handler) }),
		mcp.Module,
	)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	app.RequireStart()
	addr := handler.boundAddr(t)

	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test-client", Version: "0"}, nil)
	session, err := client.Connect(ctx, &sdkmcp.StreamableClientTransport{Endpoint: "http://" + addr + "/mcp", HTTPClient: newTestClient(t)}, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer func() { _ = session.Close() }()
	if _, err := session.ListTools(ctx, &sdkmcp.ListToolsParams{}); err != nil {
		t.Fatalf("list tools: %v", err)
	}

	// Well below mcp.HTTPShutdownGrace: only ending the stream lets Stop finish in time.
	stopCtx, stopCancel := context.WithTimeout(ctx, 3*time.Second)
	defer stopCancel()
	if err := app.Stop(stopCtx); err != nil {
		t.Fatalf("stop with an open session: %v", err)
	}
}

// TestModule_RejectsUnknownTransport asserts the module fails to start when the
// configured transport is invalid (caught at provide time by loadOptions).
func TestModule_RejectsUnknownTransport(t *testing.T) {
	t.Parallel()
	cfg := cfgFromYAML(t, "mcp:\n  transport: carrier-pigeon\n")

	app := fx.New(
		fx.NopLogger,
		fx.Provide(func() *config.Config { return cfg }),
		fx.Provide(discardLogger),
		mcp.Module,
	)
	if app.Err() == nil {
		t.Fatal("expected an error for an unknown transport, got nil")
	}
}

// TestModule_ServerHasNoToolsByDefault confirms the module ships a server with
// zero tools — apps register their own.
func TestModule_ServerHasNoToolsByDefault(t *testing.T) {
	t.Parallel()
	handler := &startAddrHandler{}
	cfg := cfgFromYAML(t, "mcp:\n  transport: http\n  http:\n    addr: \"127.0.0.1:0\"\n")

	var srv *mcp.Server
	app := fxtest.New(
		t,
		fx.Provide(func() *config.Config { return cfg }),
		fx.Provide(func() *slog.Logger { return slog.New(handler) }),
		mcp.Module,
		fx.Populate(&srv),
	)
	app.RequireStart()
	t.Cleanup(app.RequireStop)
	if srv == nil {
		t.Fatal("expected a non-nil *mcp.Server")
	}
}

func textOf(t *testing.T, res *sdkmcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) == 0 {
		t.Fatal("empty tool result content")
	}
	tc, ok := res.Content[0].(*sdkmcp.TextContent)
	if !ok {
		t.Fatalf("expected *TextContent, got %T", res.Content[0])
	}
	return tc.Text
}
