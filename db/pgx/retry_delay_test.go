// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package pgx_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/golusoris/golusoris/core/clock"
	dbpgx "github.com/golusoris/golusoris/db/pgx"
)

// A larger budget distinguishes the successful attempt from the retry limit.
func TestRetryLogsSuccessfulAttempt(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	clk := instantClock{clock.NewFake()}
	opts := retryOptions()
	opts.Retry.Attempts = 5
	calls := 0
	err := dbpgx.Retry(t.Context(), opts, logger, clk, func(context.Context) error {
		calls++
		if calls < 3 {
			return errors.New("database starting")
		}
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, 3, calls)

	var entry struct {
		Msg     string `json:"msg"`
		Attempt int    `json:"attempt"`
	}
	lines := bytes.TrimSpace(logs.Bytes())
	require.NoError(t, json.Unmarshal(lines[bytes.LastIndexByte(lines, '\n')+1:], &entry))
	require.Equal(t, "db/pgx: connected", entry.Msg)
	require.Equal(t, 3, entry.Attempt)
}

// Boundary: five attempts log four warnings whose delays start at Initial, double, then stay at Max.
func TestRetryWarnsWithDoublingDelaysCappedAtMax(t *testing.T) {
	t.Parallel()
	opts := dbpgx.Options{
		ConnectTimeout: time.Second,
		Retry:          dbpgx.RetryOptions{Attempts: 5, Initial: time.Millisecond, Max: 3 * time.Millisecond},
	}
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	clk := clock.NewFake()
	result := make(chan error, 1)
	go func() {
		result <- dbpgx.Retry(t.Context(), opts, logger, clk, func(context.Context) error {
			return errors.New("database starting")
		})
	}()
	for range 4 {
		require.NoError(t, clk.BlockUntilContext(t.Context(), 1))
		clk.Advance(opts.Retry.Max)
	}
	require.ErrorContains(t, <-result, "connect failed after 5 attempts")

	var delays []time.Duration
	for line := range strings.SplitSeq(strings.TrimSpace(logs.String()), "\n") {
		var entry struct {
			Msg       string `json:"msg"`
			Attempt   int    `json:"attempt"`
			NextDelay int64  `json:"next_delay"`
		}
		require.NoError(t, json.Unmarshal([]byte(line), &entry))
		require.Equal(t, "db/pgx: connect failed, will retry", entry.Msg)
		require.Equal(t, len(delays)+1, entry.Attempt)
		delays = append(delays, time.Duration(entry.NextDelay))
	}
	require.Equal(t, []time.Duration{time.Millisecond, 2 * time.Millisecond, 3 * time.Millisecond, 3 * time.Millisecond}, delays)
}
