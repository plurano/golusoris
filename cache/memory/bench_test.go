// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package memory_test

import (
	"testing"
	"time"

	"github.com/plurano/golusoris/cache/memory"
)

// BenchmarkTypedSetGet measures a Set+Get round trip on the otter-backed L1
// cache (the read-through hot path).
func BenchmarkTypedSetGet(b *testing.B) {
	c, err := memory.NewForTest(10_000, time.Minute)
	if err != nil {
		b.Fatal(err)
	}
	tc := memory.Typed[string, int](c, "bench")
	b.ReportAllocs()
	for b.Loop() {
		tc.Set("k", 42)
		_, _ = tc.Get("k")
	}
}

// BenchmarkTypedGetMiss measures a Get of a missing key on the otter-backed L1
// cache; scripts/ci/allocation-budgets.tsv caps its allocations.
func BenchmarkTypedGetMiss(b *testing.B) {
	c, err := memory.NewForTest(10_000, time.Minute)
	if err != nil {
		b.Fatal(err)
	}
	tc := memory.Typed[string, int](c, "bench")
	b.ReportAllocs()
	for b.Loop() {
		_, _ = tc.Get("missing")
	}
}
