// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Package pg starts a real PostgreSQL container via testcontainers-go and
// returns a connected [*pgxpool.Pool]. Tests using this helper need Docker
// reachable on the host; CI runners (ubuntu-latest) ship Docker by default.
//
// Usage:
//
//	func TestQuery(t *testing.T) {
//	    pool := pg.Start(t)
//	    // ... run tests against pool ...
//	}
//
// The container is terminated automatically via t.Cleanup. Each call gets a
// fresh container, so tests are isolated. For suites needing many tests
// against the same instance, share a pool via TestMain or a sync.Once helper.
package pg

import (
	"context"
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/plurano/golusoris/internal/testimages"
	"github.com/plurano/golusoris/testutil/internal/startgate"
)

// Defaults for the spawned container — kept small + deterministic.
const (
	defaultDB       = "test"
	defaultUser     = "test"
	defaultPassword = "test"
	// startTimeout bounds one container start (HISS-02) — image pull included.
	// It is deliberately generous: the CI runners begin every job with an
	// empty Docker image cache (docker info: "Images: 0") and `go test ./...`
	// launches every testcontainers-backed package at once, so one pull
	// competes with half a dozen others (timescaledb alone is >2 GB
	// uncompressed); the previous 60 s expired mid-pull. CI pre-pulls the
	// images (ci.yml "Pre-pull testcontainers images"), so this bound is the
	// fallback for cold caches, not the expected path. The other testutil
	// container helpers (clickhouse, kafka, nats, redis) use the same value.
	startTimeout = 3 * time.Minute
	// terminateTimeout bounds teardown (HISS-02): testcontainers' 10 s stop
	// grace plus container and volume removal.
	terminateTimeout = 30 * time.Second
)

// Options tweak the container. Zero value uses defaults.
type Options struct {
	// Image is an immutable Postgres image reference. Empty uses the repository pin.
	Image string
	// Database is the initial database name. Default "test".
	Database string
	// User is the superuser. Default "test".
	User string
	// Password is the superuser password. Default "test".
	Password string
	// Customizers are additional testcontainers options forwarded verbatim.
	Customizers []testcontainers.ContainerCustomizer
}

func (o Options) withDefaults() Options {
	if o.Image == "" {
		o.Image = testimages.Postgres
	}
	if o.Database == "" {
		o.Database = defaultDB
	}
	if o.User == "" {
		o.User = defaultUser
	}
	if o.Password == "" {
		o.Password = defaultPassword
	}
	return o
}

// Start boots a Postgres container and returns a connected *pgxpool.Pool.
// The container + pool are torn down via t.Cleanup. Fatals (not skips) on
// failure — Docker is a hard requirement per the testutil/pg contract.
func Start(t *testing.T, opts ...Options) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("testutil/pg: container-backed; skipped under -short")
	}
	testcontainers.SkipIfProviderIsNotHealthy(t) // skip cleanly when Docker is unavailable (e.g. macOS CI) instead of failing
	o := Options{}
	if len(opts) > 0 {
		o = opts[0]
	}
	o = o.withDefaults()

	// Queue for a boot slot first, so startTimeout only counts the boot itself.
	defer startgate.Acquire(t)()
	ctx, cancel := context.WithTimeout(context.Background(), startTimeout)
	defer cancel()

	container := startContainer(ctx, t, o)

	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("testutil/pg: connection string: %v", err)
	}

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("testutil/pg: open pool: %v", err)
	}
	t.Cleanup(pool.Close)

	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("testutil/pg: ping: %v", err)
	}
	return pool
}

// StartReplication boots a Postgres container configured for logical
// replication (wal_level=logical) and returns a connected pool together with
// a replication DSN suitable for db/cdc (it appends replication=database).
// Both the regular pool and the container are torn down via t.Cleanup.
func StartReplication(t *testing.T, opts ...Options) (*pgxpool.Pool, string) {
	t.Helper()
	if testing.Short() {
		t.Skip("testutil/pg: container-backed; skipped under -short")
	}
	testcontainers.SkipIfProviderIsNotHealthy(t) // skip cleanly when Docker is unavailable (e.g. macOS CI) instead of failing
	o := Options{}
	if len(opts) > 0 {
		o = opts[0]
	}
	o = o.withDefaults()
	// wal_level=logical is the only server setting db/cdc needs to operate.
	o.Customizers = append([]testcontainers.ContainerCustomizer{
		testcontainers.WithCmd("postgres", "-c", "wal_level=logical"),
	}, o.Customizers...)

	// Queue for a boot slot first, so startTimeout only counts the boot itself.
	defer startgate.Acquire(t)()
	ctx, cancel := context.WithTimeout(context.Background(), startTimeout)
	defer cancel()

	container := startContainer(ctx, t, o)
	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("testutil/pg: connection string: %v", err)
	}

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("testutil/pg: open pool: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("testutil/pg: ping: %v", err)
	}
	return pool, withReplication(t, dsn)
}

// withReplication adds replication=database as a query parameter to a URL-form
// DSN, which db/cdc's pgconn.Connect requires for logical replication.
func withReplication(t *testing.T, dsn string) string {
	t.Helper()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("testutil/pg: parse dsn: %v", err)
	}
	q := u.Query()
	q.Set("replication", "database")
	u.RawQuery = q.Encode()
	return u.String()
}

// StartTimescale boots a TimescaleDB container (timescaledb image, extension
// auto-loaded) and returns a connected pool. The container + pool are torn
// down via t.Cleanup. Use Options.Image to pin a different TimescaleDB tag.
func StartTimescale(t *testing.T, opts ...Options) *pgxpool.Pool {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t) // skip cleanly when Docker is unavailable (e.g. macOS CI) instead of failing
	o := Options{}
	if len(opts) > 0 {
		o = opts[0]
	}
	if o.Image == "" {
		o.Image = testimages.Timescale
	}
	o = o.withDefaults()

	// Queue for a boot slot first, so startTimeout only counts the boot itself.
	defer startgate.Acquire(t)()
	ctx, cancel := context.WithTimeout(context.Background(), startTimeout)
	defer cancel()

	container := startContainer(ctx, t, o)
	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("testutil/pg: connection string: %v", err)
	}

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("testutil/pg: open pool: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("testutil/pg: ping: %v", err)
	}
	// The timescaledb image ships the extension; CREATE EXTENSION makes it usable.
	if _, err := pool.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS timescaledb"); err != nil {
		t.Fatalf("testutil/pg: create timescaledb extension: %v", err)
	}
	return pool
}

// startContainer launches a container for a test and registers cleanup via t.Cleanup.
func startContainer(ctx context.Context, t *testing.T, o Options) *tcpostgres.PostgresContainer {
	t.Helper()
	if testing.Short() {
		t.Skip("testutil/pg: container-backed; skipped under -short")
	}
	container, err := runContainer(ctx, o)
	if err != nil {
		t.Fatalf("%v", err)
	}
	// Fresh ctx, not the start ctx: teardown must outlive the cancelled start ctx.
	t.Cleanup(func() { //nolint:contextcheck // cleanup intentionally uses a fresh context, not the start ctx
		if termErr := terminate(container, terminateTimeout); termErr != nil {
			t.Logf("%v", termErr)
		}
	})
	return container
}

// runContainer launches a Postgres-family container with the standard credentials customizers.
func runContainer(ctx context.Context, o Options) (*tcpostgres.PostgresContainer, error) {
	if err := testimages.Validate(o.Image); err != nil {
		return nil, fmt.Errorf("testutil/pg: validate image: %w", err)
	}
	customizers := append([]testcontainers.ContainerCustomizer{
		tcpostgres.WithDatabase(o.Database),
		tcpostgres.WithUsername(o.User),
		tcpostgres.WithPassword(o.Password),
		tcpostgres.BasicWaitStrategies(),
	}, o.Customizers...)
	customizers = append(customizers, testimages.WithPinnedReaper())

	container, err := tcpostgres.Run(ctx, o.Image, customizers...)
	if err != nil {
		return nil, fmt.Errorf("testutil/pg: start container: %w", err)
	}
	return container, nil
}

// terminator is the container teardown surface [terminate] needs.
type terminator interface {
	Terminate(ctx context.Context, opts ...testcontainers.TerminateOption) error
}

// terminate stops and removes ctr under its own timeout.
func terminate(ctr terminator, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if err := ctr.Terminate(ctx); err != nil {
		return fmt.Errorf("testutil/pg: terminate container: %w", err)
	}
	return nil
}

// DSN starts a container and returns its DSN (sslmode=disable). Use this when
// you need the raw connection string (e.g. to drive db/migrate). The container
// is cleaned up via t.Cleanup.
func DSN(t *testing.T, opts ...Options) string {
	t.Helper()
	if testing.Short() {
		t.Skip("testutil/pg: container-backed; skipped under -short")
	}
	testcontainers.SkipIfProviderIsNotHealthy(t) // skip cleanly when Docker is unavailable (e.g. macOS CI) instead of failing
	o := Options{}
	if len(opts) > 0 {
		o = opts[0]
	}
	o = o.withDefaults()

	// Queue for a boot slot first, so startTimeout only counts the boot itself.
	defer startgate.Acquire(t)()
	ctx, cancel := context.WithTimeout(context.Background(), startTimeout)
	defer cancel()

	container := startContainer(ctx, t, o)

	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("testutil/pg: connection string: %v", err)
	}
	return dsn
}
