// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

//go:build linux

package client

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// threadCPUTime returns the processor time the calling thread has used.
func threadCPUTime(t *testing.T) time.Duration {
	t.Helper()
	var used unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_THREAD_CPUTIME_ID, &used); err != nil {
		t.Fatalf("read thread CPU time: %v", err)
	}
	return time.Duration(used.Nano())
}

// TestRedactedQueryLongQuestionMarks verifies that each '?' name is read without scanning the rest of the query again.
// Many names before a long tail must cost about as much as the names and the tail apart. The test counts the processor
// time of its own thread, so time spent waiting for other work on the machine is left out.
func TestRedactedQueryLongQuestionMarks(t *testing.T) {
	t.Parallel()
	const (
		rounds = 3
		names  = 1 << 14
		tail   = 1 << 22
		limit  = 4
	)
	secrets := map[string]struct{}{"custom?key": {}}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	measure := func(query string) time.Duration {
		var lowest time.Duration
		for round := range rounds {
			start := threadCPUTime(t)
			got, changed := redactedQuery(query, secrets)
			used := threadCPUTime(t) - start
			if changed || got != "" {
				t.Fatalf("redactedQuery() = (%q, %v), want (\"\", false)", got, changed)
			}
			if round == 0 || used < lowest {
				lowest = used
			}
		}
		return lowest
	}
	many, long := strings.Repeat("?q", names), strings.Repeat("q", tail)
	apart, joined := measure(many)+measure(long), measure(many+long)
	t.Logf("apart %v, joined %v", apart, joined)
	if joined > limit*apart {
		t.Fatalf("redactedQuery() used %v for %d names before %d bytes and %v for both apart, want at most %d times as much",
			joined, names, tail, apart, limit)
	}
}
