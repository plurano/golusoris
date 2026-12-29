// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package memory_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"

	"github.com/plurano/golusoris/cache/memory"
	"github.com/plurano/golusoris/core/config"
)

type collidingKey struct{ id int }

func (collidingKey) String() string { return "same" }

func TestTypedCacheSetGet(t *testing.T) {
	t.Parallel()
	c, err := memory.NewForTest(100, 0)
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	tc := memory.Typed[string, int](c, "num")
	tc.Set("a", 42)

	v, ok := tc.Get("a")
	if !ok {
		t.Fatal("expected hit")
	}
	if v != 42 {
		t.Errorf("got %d, want 42", v)
	}
}

func TestTypedCacheSetReportsInsertThenReplacement(t *testing.T) {
	t.Parallel()
	cache, err := memory.NewForTest(10, 0)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	typed := memory.Typed[string, int](cache, "num")
	if inserted := typed.Set("a", 1); !inserted {
		t.Fatal("first Set reported replacement")
	}
	if inserted := typed.Set("a", 2); inserted {
		t.Fatal("second Set reported insertion")
	}
	if value, ok := typed.Get("a"); !ok || value != 2 {
		t.Fatalf("Get = (%d, %t), want replacement", value, ok)
	}
}

func TestTypedCacheDelete(t *testing.T) {
	t.Parallel()
	c, err := memory.NewForTest(100, 0)
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	tc := memory.Typed[string, string](c, "s")
	tc.Set("k", "v")
	tc.Delete("k")

	if _, ok := tc.Get("k"); ok {
		t.Error("expected miss after delete")
	}
}

func TestTypedCacheMiss(t *testing.T) {
	t.Parallel()
	c, err := memory.NewForTest(100, 0)
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	tc := memory.Typed[string, int](c, "x")
	if _, ok := tc.Get("missing"); ok {
		t.Error("expected miss")
	}
}

func TestPrefixIsolation(t *testing.T) {
	t.Parallel()
	c, err := memory.NewForTest(100, 0)
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	a := memory.Typed[string, int](c, "ns-a")
	b := memory.Typed[string, int](c, "ns-b")
	a.Set("k", 1)
	b.Set("k", 2)

	va, _ := a.Get("k")
	vb, _ := b.Get("k")
	if va != 1 || vb != 2 {
		t.Errorf("prefix isolation broken: a=%d b=%d", va, vb)
	}
}

func TestTypedCacheUsesExactGenericKeyIdentity(t *testing.T) {
	t.Parallel()

	cache, err := memory.NewForTest(10, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	typed := memory.Typed[collidingKey, string](cache, "collision")
	typed.Set(collidingKey{id: 1}, "first")
	typed.Set(collidingKey{id: 2}, "second")
	first, firstOK := typed.Get(collidingKey{id: 1})
	second, secondOK := typed.Get(collidingKey{id: 2})
	if !firstOK || !secondOK || first != "first" || second != "second" {
		t.Fatalf("values = (%q,%t) (%q,%t), want distinct exact keys", first, firstOK, second, secondOK)
	}
}

// TestModule_StartsAndStops boots the memory Module via fxtest to cover
// defaultOptions, loadOptions, and newCache.
func TestModule_StartsAndStops(t *testing.T) {
	t.Parallel()
	cfg, err := config.New(config.Options{})
	if err != nil {
		t.Fatalf("config.New: %v", err)
	}

	app := fxtest.New(
		t,
		fx.Provide(func() *config.Config { return cfg }),
		fx.Provide(func() *slog.Logger { return slog.New(slog.DiscardHandler) }),
		memory.Module,
		fx.Invoke(func(*memory.Cache) {}),
	)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := app.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := app.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
}
