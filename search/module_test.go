// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package search

import (
	"log/slog"
	"testing"

	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"

	"github.com/plurano/golusoris/core/config"
	"github.com/plurano/golusoris/testutil/configfile"
)

// TestLoadOptions_DefaultsOnEmptyConfig confirms an empty config drives the
// documented default: the in-memory backend.
func TestLoadOptions_DefaultsOnEmptyConfig(t *testing.T) {
	t.Parallel()
	cfg, err := config.New(config.Options{})
	if err != nil {
		t.Fatalf("config.New: %v", err)
	}
	opts, err := loadOptions(cfg)
	if err != nil {
		t.Fatalf("loadOptions: %v", err)
	}
	if opts.Backend != backendMemory {
		t.Errorf("expected default backend %q, got %q", backendMemory, opts.Backend)
	}
}

// TestLoadOptions_ReadsConfig confirms the backend selector is read from config.
func TestLoadOptions_ReadsConfig(t *testing.T) {
	t.Parallel()
	cfg, err := config.New(config.Options{
		Files: []string{configfile.Write(t, "search:\n  backend: memory\n")},
	})
	if err != nil {
		t.Fatalf("config.New: %v", err)
	}
	opts, err := loadOptions(cfg)
	if err != nil {
		t.Fatalf("loadOptions: %v", err)
	}
	if opts.Backend != backendMemory {
		t.Errorf("expected backend %q, got %q", backendMemory, opts.Backend)
	}
}

// TestNewBackend_DefaultIsMemory confirms the constructor builds a
// *MemorySearcher for the default backend.
func TestNewBackend_DefaultIsMemory(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.DiscardHandler)
	got, err := newBackend(defaultOptions(), logger)
	if err != nil {
		t.Fatalf("newBackend: %v", err)
	}
	if _, ok := got.(*MemorySearcher); !ok {
		t.Errorf("expected *MemorySearcher, got %T", got)
	}
}

// TestNewBackend_UnknownBackendErrors confirms an unknown selector is rejected.
func TestNewBackend_UnknownBackendErrors(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.DiscardHandler)
	if _, err := newBackend(Options{Backend: "nope"}, logger); err == nil {
		t.Fatal("expected error for unknown backend, got nil")
	}
}

// TestNewBackend_ExternalBackendNotWired confirms selecting an external backend
// is an explicit error (those are app-wired, not Module-wired).
func TestNewBackend_ExternalBackendNotWired(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.DiscardHandler)
	for _, b := range []string{backendTypesense, backendMeilisearch, backendPgFTS} {
		if _, err := newBackend(Options{Backend: b}, logger); err == nil {
			t.Errorf("expected error for unwired backend %q, got nil", b)
		}
	}
}

// TestNewBackend_DisabledIsNoOp confirms that gating search off via config
// wires the no-op backend regardless of the selected implementation.
func TestNewBackend_DisabledIsNoOp(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.DiscardHandler)
	off := false
	got, err := newBackend(Options{Enabled: &off, Backend: backendMemory}, logger)
	if err != nil {
		t.Fatalf("newBackend: %v", err)
	}
	if _, ok := got.(*MemorySearcher); ok {
		t.Fatal("disabled backend should not be a *MemorySearcher")
	}
	res, err := got.Search(t.Context(), "c", Query{Q: "*"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(res.Hits) != 0 {
		t.Errorf("disabled backend should return empty results, got %d", len(res.Hits))
	}
}

// TestOptions_EnabledDefault confirms an absent config key leaves search on.
func TestOptions_EnabledDefault(t *testing.T) {
	t.Parallel()
	if !defaultOptions().enabled() {
		t.Error("search should be enabled by default")
	}
	off := false
	if (Options{Enabled: &off}).enabled() {
		t.Error("explicit enabled=false should gate search off")
	}
}

// TestLoadOptions_ReadsEnabledFalse confirms the gate is read from config.
func TestLoadOptions_ReadsEnabledFalse(t *testing.T) {
	t.Parallel()
	cfg, err := config.New(config.Options{
		Files: []string{configfile.Write(t, "search:\n  enabled: false\n")},
	})
	if err != nil {
		t.Fatalf("config.New: %v", err)
	}
	opts, err := loadOptions(cfg)
	if err != nil {
		t.Fatalf("loadOptions: %v", err)
	}
	if opts.enabled() {
		t.Error("expected enabled=false from config")
	}
}

// TestModule_ProvidesMemoryBackend boots the Module against an empty config and
// confirms it provides a *MemorySearcher as search.Backend.
func TestModule_ProvidesMemoryBackend(t *testing.T) {
	t.Parallel()
	cfg, err := config.New(config.Options{})
	if err != nil {
		t.Fatalf("config.New: %v", err)
	}
	var got Backend
	app := fxtest.New(
		t,
		fx.Provide(func() *config.Config { return cfg }),
		fx.Provide(func() *slog.Logger { return slog.New(slog.DiscardHandler) }),
		Module,
		fx.Populate(&got),
	)
	app.RequireStart()
	t.Cleanup(app.RequireStop)

	if _, ok := got.(*MemorySearcher); !ok {
		t.Errorf("expected *MemorySearcher from Module, got %T", got)
	}
}
