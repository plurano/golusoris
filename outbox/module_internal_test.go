// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package outbox

import (
	"context"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jonboulle/clockwork"
	"github.com/riverqueue/river"
	"go.uber.org/fx"

	"github.com/golusoris/golusoris/core/clock"
	"github.com/golusoris/golusoris/core/config"
	"github.com/golusoris/golusoris/jobs"
)

// startCounter counts the drainer's "starting" records, so a test sees whether Run was entered.
type startCounter struct {
	slog.Handler
	starts *atomic.Int32
}

// Handle counts the start record and drops everything.
func (h startCounter) Handle(_ context.Context, r slog.Record) error {
	if r.Message == "outbox/drainer: starting" {
		h.starts.Add(1)
	}
	return nil
}

// Enabled reports every level as enabled; the embedded discard handler reports none.
func (startCounter) Enabled(context.Context, slog.Level) bool { return true }

// newModuleApp wires Module without a database: a nil pool makes each drain fail, and Run keeps going.
func newModuleApp(t *testing.T, enabled bool, starts *atomic.Int32) *fx.App {
	t.Helper()
	cfg, err := config.New(config.Options{EnvPrefix: "OUTBOX_MODULE_TEST_"})
	if err != nil {
		t.Fatalf("config.New: %v", err)
	}
	return fx.New(
		fx.NopLogger,
		fx.Supply(cfg),
		fx.Provide(
			func() *pgxpool.Pool { return nil },
			func() *jobs.Client { return nil },
			func() clock.Clock { return clockwork.NewFakeClock() },
			func() *slog.Logger { return slog.New(startCounter{slog.DiscardHandler, starts}) },
			func() Dispatcher {
				return func(context.Context, Event) (river.JobArgs, *river.InsertOpts, error) { return nil, nil, nil }
			},
		),
		Module,
		fx.Decorate(func(opts DrainerOptions) DrainerOptions {
			opts.Enabled = enabled
			return opts
		}),
	)
}

// TestModuleStopEndsDrainer checks that stopping the app cancels Run and waits for it; a lost cancel hits the deadline.
func TestModuleStopEndsDrainer(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		enabled bool
		starts  int32
	}{
		{"enabled", true, 1},
		{"disabled", false, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var starts atomic.Int32
			app := newModuleApp(t, tt.enabled, &starts)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if err := app.Start(ctx); err != nil {
				t.Fatalf("start: %v", err)
			}
			if err := app.Stop(ctx); err != nil {
				t.Fatalf("stop: %v", err)
			}
			if got := starts.Load(); got != tt.starts {
				t.Fatalf("drainer starts = %d, want %d", got, tt.starts)
			}
		})
	}
}
