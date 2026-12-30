// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Package river boots a [jobs.Client] backed by a real Postgres
// container (via testutil/pg) and the river migrations applied. Used by
// tests that need to exercise actual worker execution.
//
// Usage:
//
//	func TestMyWorker(t *testing.T) {
//	    rv := rivertest.Start(t, rivertest.Options{
//	        Register: func(w *jobs.Workers) {
//	            if err := jobs.Register(w, &MyWorker{}); err != nil {
//	                t.Fatalf("Register: %v", err)
//	            }
//	        },
//	    })
//	    _, err := rv.Client.Insert(ctx, MyArgs{ID: "x"}, nil)
//	    ...
//	}
//
// Each call spins a fresh Postgres + river setup — tests are isolated.
// Docker is required (testutil/pg contract).
package river

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"

	"github.com/plurano/golusoris/jobs"
	pgtest "github.com/plurano/golusoris/testutil/pg"
)

// Options tunes the harness.
type Options struct {
	// Register is invoked after NewWorkers() so the test can register
	// worker implementations before the client starts. Optional — an
	// insert-only client is built when nil.
	Register func(w *jobs.Workers)
	// JobTimeout caps each job invocation (default 5s for fast tests).
	JobTimeout time.Duration
	// StartTimeout caps the client Start call (default 10s).
	StartTimeout time.Duration
	// Queues registers named queues beyond "default" so tests can exercise
	// multi-queue behaviour.
	Queues map[string]jobs.QueueConfig
	// Observer, if set, is wired for insert + completion metrics.
	Observer jobs.Observer
}

// Harness is returned by [Start]. Fields are set; don't mutate.
type Harness struct {
	Pool    *pgxpool.Pool
	Workers *jobs.Workers
	Client  *jobs.Client
}

// withDefaults returns a copy of o with zero timeouts replaced by defaults.
func (o Options) withDefaults() Options {
	if o.JobTimeout == 0 {
		o.JobTimeout = 5 * time.Second
	}
	if o.StartTimeout == 0 {
		o.StartTimeout = 10 * time.Second
	}
	return o
}

// Start boots the harness. Tears everything down via t.Cleanup.
func Start(t *testing.T, opts Options) *Harness {
	t.Helper()
	opts = opts.withDefaults()

	pool := pgtest.Start(t)
	applyRiverMigrations(t, pool, opts.StartTimeout)

	workers := jobs.NewWorkers()
	if opts.Register != nil {
		opts.Register(workers)
	}

	client := newJobsClient(t, pool, opts, workers)
	startHarness(t, client, opts)

	return &Harness{Pool: pool, Workers: workers, Client: client}
}

// applyRiverMigrations runs river's own schema migrations against pool,
// bounded by timeout.
func applyRiverMigrations(t *testing.T, pool *pgxpool.Pool, timeout time.Duration) {
	t.Helper()
	// Migration ctx is short-lived, scoped to this call only.
	migCtx, migCancel := context.WithTimeout(context.Background(), timeout)
	defer migCancel()

	driver := riverpgxv5.New(pool)
	migrator, err := rivermigrate.New(driver, nil)
	if err != nil {
		t.Fatalf("testutil/river: build migrator: %v", err)
	}
	if _, migErr := migrator.Migrate(migCtx, rivermigrate.DirectionUp, nil); migErr != nil {
		t.Fatalf("testutil/river: migrate: %v", migErr)
	}
}

// newJobsClient builds the jobs.Client wired to pool with opts and workers.
func newJobsClient(t *testing.T, pool *pgxpool.Pool, opts Options, workers *jobs.Workers) *jobs.Client {
	t.Helper()
	logger := slog.New(slog.DiscardHandler)
	client, err := jobs.New(pool, jobs.Options{
		Enabled:  true,
		Queue:    jobs.QueueOptions{Default: jobs.QueueDefault{Max: 2}, Queues: opts.Queues},
		Job:      jobs.JobOptions{Timeout: opts.JobTimeout, MaxAttempts: 3},
		Observer: opts.Observer,
	}, workers, logger)
	if err != nil {
		t.Fatalf("testutil/river: new client: %v", err)
	}
	return client
}

// defaultHarnessLifetime bounds the pollers when the test binary runs
// without -timeout; it matches go test's default.
const defaultHarnessLifetime = 10 * time.Minute

// deadliner is the Deadline half of *testing.T.
type deadliner interface {
	Deadline() (time.Time, bool)
}

// harnessDeadline is the test binary's deadline, or now plus
// defaultHarnessLifetime when none is set.
func harnessDeadline(src deadliner, now time.Time) time.Time {
	if deadline, ok := src.Deadline(); ok {
		return deadline
	}
	return now.Add(defaultHarnessLifetime)
}

// startHarness starts client's pollers when workers are registered — a
// harness with no workers is insert-only and needs no Start. Start ctx must
// outlive this call: river uses it as the parent for its long-running
// pollers, so it lasts until the test deadline and Stop is tied to t.Cleanup.
func startHarness(t *testing.T, client *jobs.Client, opts Options) {
	t.Helper()
	if opts.Register == nil {
		return
	}
	startCtx, startCancel := context.WithDeadline(context.Background(), harnessDeadline(t, time.Now()))
	if err := client.Start(startCtx); err != nil {
		startCancel()
		t.Fatalf("testutil/river: start: %v", err)
	}
	if opts.Observer != nil {
		t.Cleanup(jobs.Observe(client, opts.Observer))
	}
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer stopCancel()
		if serr := client.Stop(stopCtx); serr != nil {
			t.Logf("testutil/river: stop client: %v", serr)
		}
		startCancel()
	})
}

// WaitForJob polls the river jobs table until a job matching kind reaches
// the terminal state (completed or discarded), or the deadline fires.
func (h *Harness) WaitForJob(ctx context.Context, kind string) (*river.JobListResult, error) {
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(10 * time.Second)
	}
	for time.Now().Before(deadline) {
		params := river.NewJobListParams().Kinds(kind).First(1)
		res, err := h.Client.JobList(ctx, params)
		if err != nil {
			return nil, err
		}
		if len(res.Jobs) > 0 {
			j := res.Jobs[0]
			if j.State == "completed" || j.State == "discarded" {
				return res, nil
			}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	return nil, context.DeadlineExceeded
}
