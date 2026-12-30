// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Package migrate wraps golang-migrate v4 with golusoris conventions: an fx
// module that opens a migrate.Migrate against the configured DB and (opt-in)
// runs Up() during fx start. A Migrator handle is also provided so apps can
// trigger migrations from CLI commands.
//
// Databases: PostgreSQL through [New] and [Module] (pgx/v5 driver); any other
// golang-migrate driver the program registers through [Open]. SQLite lives in
// the db/migrate/sqlite subpackage so that PostgreSQL-only programs do not link
// a SQLite driver.
//
// Atomic step: set Options.AtomicStep in code to run marked PostgreSQL
// migration files and their version write in one transaction.
//
// Sources:
//   - File path (default): set Options.Path to a directory of .sql files.
//   - Embedded fs.FS: pass an [fs.FS] via [WithFS] when constructing Options
//     in code (no koanf path for embed.FS).
//
// Config keys:
//
//	db.migrate.path     # directory of migrations (default "migrations")
//	db.migrate.auto     # run Up() on fx Start (default false)
//	db.migrate.dsn      # DSN; defaults to db.dsn if empty
//
// A migrator that inherits db.dsn also honours db.ssl.* and db.password_file,
// with the pool's precedence over the DSN; it reads those files once, when it
// is constructed. An explicit db.migrate.dsn names its own role and is used as
// given: it carries its password and TLS parameters itself. Module also uses
// db.retry and db.connect_timeout to wait for either DSN before opening.
package migrate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5" // registers pgx5 scheme
	"github.com/golang-migrate/migrate/v4/source"
	_ "github.com/golang-migrate/migrate/v4/source/file" // registers the file:// source for Options.Path
	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"

	"github.com/golusoris/golusoris/core/clock"
	"github.com/golusoris/golusoris/core/config"
	dbpgx "github.com/golusoris/golusoris/db/pgx"
)

// secretReadTimeout bounds reading db.password_file when the migrator is built.
const secretReadTimeout = 5 * time.Second

// Options configures the migrator.
type Options struct {
	// Path is a directory of .sql files (file:// source). Ignored when FS is set.
	Path string `koanf:"path"`
	// Auto runs Up() during fx OnStart. Off by default — many apps prefer
	// running migrations as a separate step (init container, CI job).
	Auto bool `koanf:"auto"`
	// DSN overrides db.dsn. Optional — leave empty to inherit.
	DSN string `koanf:"dsn"`

	// FS is an embedded source. Set via [WithFS]; never populated from config.
	FS fs.FS `koanf:"-"`

	// AtomicStep runs each migration file whose leading comments carry the
	// "-- migrate:atomic-step" line together with its clean version write in
	// one transaction. If the step fails before commit, the previous version
	// stays clean. An error after commit can leave the step applied with a
	// clean or dirty version. Call [Migrator.Version] before retrying.
	// Set in code; PostgreSQL (pgx5://) only, Open refuses other URLs.
	// Every migration body, marked or not, then ends after x-statement-timeout,
	// or after one hour without it.
	AtomicStep bool `koanf:"-"`
}

// WithFS returns Options with FS set, leaving Path/Auto/DSN intact. Use this
// in app wiring when migrations are embedded via embed.FS.
func (o Options) WithFS(f fs.FS) Options {
	o.FS = f
	return o
}

// Migrator is a thin wrapper around *migrate.Migrate that adds context-aware
// logging. Apps inject *Migrator and call Up/Down/Steps/Version.
type Migrator struct {
	m      *migrate.Migrate
	logger *slog.Logger
	// latest is the newest source version; hasLatest is false for an empty source.
	latest    uint
	hasLatest bool
	// src reads the dirty migration for the repair; pg is nil for non-PostgreSQL drivers.
	src source.Driver
	pg  *pgTarget
}

// Up runs all pending migrations. ErrNoChange is treated as success. On
// PostgreSQL a dirty version whose migration only builds indexes CONCURRENTLY
// is repaired first: the invalid indexes the interrupted build left are
// dropped and the version steps back one, so the build runs again. A clean
// database already past the newest source version is left as it is with a
// warning, so the previous release still starts during a rolling upgrade or
// rollback.
func (m *Migrator) Up() error {
	if err := m.reconcileConcurrentIndex(); err != nil {
		return err
	}
	if err := m.m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		if m.toleratesNewer(err) {
			return nil
		}
		return fmt.Errorf("db/migrate: up: %w", err)
	}
	m.logger.Info("db/migrate: up complete")
	return nil
}

// Down rolls back all migrations. ErrNoChange is treated as success.
func (m *Migrator) Down() error {
	if err := m.m.Down(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("db/migrate: down: %w", err)
	}
	m.logger.Info("db/migrate: down complete")
	return nil
}

// Steps applies n migrations (positive: up, negative: down).
func (m *Migrator) Steps(n int) error {
	if err := m.m.Steps(n); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("db/migrate: steps %d: %w", n, err)
	}
	return nil
}

// Version returns (version, dirty, err). version=0 means no migrations applied.
func (m *Migrator) Version() (uint, bool, error) {
	v, dirty, err := m.m.Version()
	if err != nil && !errors.Is(err, migrate.ErrNilVersion) {
		return 0, false, fmt.Errorf("db/migrate: version: %w", err)
	}
	return v, dirty, nil
}

// Force sets the recorded schema version and clears the dirty flag WITHOUT
// running any migration. Use it to recover from a dirty state (a migration that
// failed partway): force to the last known-good version, then re-run Up. A
// negative version resets to "no migrations applied". This changes only the
// migrate bookkeeping — the caller is responsible for the DB actually matching
// version.
func (m *Migrator) Force(version int) error {
	if err := m.m.Force(version); err != nil {
		return fmt.Errorf("db/migrate: force %d: %w", version, err)
	}
	return nil
}

// Close releases the migrator's resources. Apps using fx.Module don't call
// this — the lifecycle hook handles it.
func (m *Migrator) Close() error {
	src, db := m.m.Close()
	if src != nil {
		return fmt.Errorf("db/migrate: close source: %w", src)
	}
	if db != nil {
		return fmt.Errorf("db/migrate: close db: %w", db)
	}
	return nil
}

// New constructs a Migrator for PostgreSQL. If opts.FS is set it takes
// precedence over Path. opts.DSN is used as given; when it is empty the
// migrator inherits pgxOpts.DSN with db.ssl.* and db.password_file applied.
func New(opts Options, pgxOpts dbpgx.Options, logger *slog.Logger) (*Migrator, error) {
	dbURL, err := checkedDatabaseURL(opts, pgxOpts, logger)
	if err != nil {
		return nil, err
	}
	return Open(opts, dbURL, logger)
}

func checkedDatabaseURL(opts Options, pgxOpts dbpgx.Options, logger *slog.Logger) (string, error) {
	if opts.DSN == "" && pgxOpts.DSN == "" {
		return "", errors.New("db/migrate: no DSN (set db.migrate.dsn or db.dsn)")
	}
	if logger == nil {
		return "", errors.New("db/migrate: nil logger")
	}
	return databaseURL(opts.DSN, pgxOpts)
}

type moduleParams struct {
	fx.In

	Options dbpgx.Options
	Clock   clock.Clock
}

func buildMigrator(opts Options, params moduleParams, logger *slog.Logger) (*Migrator, error) {
	dbURL, err := checkedDatabaseURL(opts, params.Options, logger)
	if err != nil {
		return nil, err
	}
	if err = dbpgx.Retry(context.Background(), params.Options, logger, params.Clock, func(ctx context.Context) error {
		return probeDatabase(ctx, dbURL)
	}); err != nil {
		return nil, fmt.Errorf("db/migrate: wait for database: %w", err)
	}
	return Open(opts, dbURL, logger)
}

func probeDatabase(ctx context.Context, dbURL string) error {
	purl, err := url.Parse(dbURL)
	if err != nil {
		return fmt.Errorf("db/migrate: parse database URL: %w", err)
	}
	purl = migrate.FilterCustomQuery(purl)
	purl.Scheme = "postgres"
	conn, err := pgx.Connect(ctx, purl.String())
	if err != nil {
		return fmt.Errorf("db/migrate: connect: %w", err)
	}
	if err = conn.Close(ctx); err != nil {
		return fmt.Errorf("db/migrate: close connection: %w", err)
	}
	return nil
}

// databaseURL keeps an explicit migrator DSN as given: it names its own role,
// so the pool's password file and TLS options do not belong to it (#810).
// Only the inherited pool DSN takes them.
func databaseURL(explicit string, pgxOpts dbpgx.Options) (string, error) {
	if explicit != "" {
		return pgxToMigrateURL(explicit)
	}
	return migratorURL(pgxOpts.DSN, pgxOpts)
}

// migratorURL is the golang-migrate URL for the inherited pool dsn with
// db.ssl.* and db.password_file applied: the migrator connects outside the
// pool, and without them it fails where the pool connects (#771).
func migratorURL(dsn string, pgxOpts dbpgx.Options) (string, error) {
	// golang-migrate re-encodes the query with "+" for a space, which pgx reads as a literal plus.
	for _, file := range []string{pgxOpts.SSL.RootCert, pgxOpts.SSL.Cert, pgxOpts.SSL.Key} {
		if strings.Contains(file, " ") {
			return "", errors.New("db/migrate: a db.ssl file path contains a space, which the migrate driver cannot pass on")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), secretReadTimeout)
	defer cancel()
	dsn, err := pgxOpts.ConnString(ctx, dsn)
	if err != nil {
		return "", fmt.Errorf("db/migrate: apply db.ssl and db.password_file: %w", err)
	}
	return pgxToMigrateURL(dsn)
}

// Open constructs a Migrator for databaseURL, a golang-migrate database URL
// whose driver the program has registered (pgx5:// is registered by this
// package; db/migrate/sqlite registers sqlite://). If opts.FS is set it takes
// precedence over Path; opts.DSN is not read.
func Open(opts Options, databaseURL string, logger *slog.Logger) (*Migrator, error) {
	path := opts.Path
	if path == "" {
		path = "migrations"
	}
	src, err := openSource(opts.FS, path)
	if err != nil {
		return nil, err
	}
	latest, hasLatest, err := latestVersion(src)
	if err != nil {
		return nil, errors.Join(err, src.Close())
	}
	name := "file"
	if opts.FS != nil {
		name = "iofs"
	}
	m, err := newMigrate(name, src, databaseURL, opts.AtomicStep)
	if err != nil {
		return nil, errors.Join(err, src.Close())
	}
	return &Migrator{m: m, logger: logger, latest: latest, hasLatest: hasLatest, src: src, pg: newPGTarget(databaseURL)}, nil
}

// fileSourceURL builds the URL golang-migrate's file source parses. It joins
// host and path, so a Windows drive path needs file://C:/dir, not RFC 8089's
// file:///C:/dir (#643).
func fileSourceURL(path string) string {
	return fileSourceURLFor(path, runtime.GOOS == "windows")
}

func fileSourceURLFor(path string, windows bool) string {
	if !windows {
		return (&url.URL{Scheme: "file", Path: path}).String()
	}
	slashed := strings.ReplaceAll(path, `\`, "/")
	if isDriveAbsolute(slashed) {
		return (&url.URL{Scheme: "file", Host: slashed[:2], Path: slashed[2:]}).String()
	}
	return (&url.URL{Scheme: "file", Path: slashed}).String()
}

// isDriveAbsolute reports a slashed Windows path such as C:/dir.
func isDriveAbsolute(path string) bool {
	if len(path) < 3 || path[1] != ':' || path[2] != '/' {
		return false
	}
	letter := path[0] | 0x20 // ASCII lower case
	return letter >= 'a' && letter <= 'z'
}

// pgxToMigrateURL rewrites a pgx-style DSN ("postgres://...") into the
// pgx5:// scheme expected by the golang-migrate pgx/v5 driver and adds a
// lock_timeout of one minute to every pgx5 URL whose DSN sets none, so a
// migration blocked by another session's lock fails instead of waiting
// forever. Other schemes pass through unchanged.
func pgxToMigrateURL(dsn string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", fmt.Errorf("db/migrate: parse DSN: %w", err)
	}
	if u.Scheme == "" {
		return "", errors.New("db/migrate: DSN must be a URL such as postgres://; the keyword/value form is not supported")
	}
	if u.Scheme == "postgres" || u.Scheme == "postgresql" {
		u.Scheme = "pgx5"
	}
	if u.Scheme == "pgx5" {
		withDefaultLockTimeout(u)
	}
	return u.String(), nil
}

// LoadOptions unmarshals "db.migrate" into Options. Modules for other
// databases (db/migrate/sqlite) provide their Options through it.
func LoadOptions(cfg *config.Config) (Options, error) {
	var opts Options
	if err := cfg.Unmarshal("db.migrate", &opts); err != nil {
		return Options{}, fmt.Errorf("db/migrate: load options: %w", err)
	}
	return opts, nil
}

// Bind ties m to the fx lifecycle: Up() on start when opts.Auto is set, and a
// best-effort Close on stop that never fails the stop. A failed Up closes m,
// because fx runs no OnStop for a hook whose OnStart failed.
func Bind(lc fx.Lifecycle, m *Migrator, opts Options, logger *slog.Logger) {
	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			if !opts.Auto {
				return nil
			}
			if err := m.Up(); err != nil { //nolint:contextcheck // golang-migrate Up takes no context; the dirty repair carries its own bound (reconcileTimeout)
				return errors.Join(err, m.Close())
			}
			return nil
		},
		OnStop: func(ctx context.Context) error {
			// Best-effort: closing migrate also closes its DB; never fail fx stop on it.
			if cerr := m.Close(); cerr != nil {
				logger.WarnContext(ctx, "db/migrate: close", slog.String("error", cerr.Error()))
			}
			return nil
		},
	})
}

// lazyMigrator builds the Migrator on first use, so fx never builds it for an app that neither asks for it nor sets Auto.
type lazyMigrator struct {
	once  sync.Once
	build func() (*Migrator, error)
	auto  bool
	m     *Migrator
	err   error
}

func (l *lazyMigrator) get() (*Migrator, error) {
	l.once.Do(func() { l.m, l.err = l.build() })
	return l.m, l.err
}

// ProvideMigrator provides a *Migrator built by build from Options, the
// database options D and a *slog.Logger, bound to the fx lifecycle by [Bind].
// The Migrator is built on first request, or by an invoke during fx.New when
// Options.Auto is set, so Up() runs at fx start even if no constructor asks for
// it; a build error therefore fails fx.New. That invoke resolves Options and D
// in every graph, as fx resolves invoke parameters eagerly. Up() runs in hook
// order: a constructor that takes *Migrator gets its OnStart after Up(), while
// a module that needs the schema without taking *Migrator must be listed after
// the migrate module. Driver modules call it from their fx.Module;
// applications use [Module] or those modules.
func ProvideMigrator[D any](build func(Options, D, *slog.Logger) (*Migrator, error)) fx.Option {
	if build == nil {
		return fx.Error(errors.New("db/migrate: ProvideMigrator: nil build function"))
	}
	return fx.Options(
		fx.Provide(fx.Annotate(
			func(lc fx.Lifecycle, opts Options, db D, logger *slog.Logger) *lazyMigrator {
				return &lazyMigrator{auto: opts.Auto, build: func() (*Migrator, error) {
					m, err := build(opts, db, logger)
					if err != nil {
						return nil, err
					}
					Bind(lc, m, opts, logger)
					return m, nil
				}}
			}), fx.Private),
		fx.Provide(func(l *lazyMigrator) (*Migrator, error) { return l.get() }),
		fx.Invoke(func(l *lazyMigrator) error {
			if !l.auto {
				return nil
			}
			if _, err := l.get(); err != nil {
				return fmt.Errorf("db/migrate: build auto migrator: %w", err)
			}
			return nil
		}),
	)
}

// Module provides a *Migrator for PostgreSQL and (when db.migrate.auto=true)
// runs Up() on fx Start, whether or not anything requests the *Migrator.
// Requires [config.Module], [log.Module], [clock.Module], and [dbpgx.Module]
// in the same fx graph. Waits for the database like the pool before opening.
//
// Apps embedding migrations should override Options via fx.Replace:
//
//	fx.Replace(migrate.Options{Auto: true}.WithFS(myEmbedFS))
var Module = fx.Module(
	"golusoris.db.migrate",
	fx.Provide(LoadOptions),
	ProvideMigrator(buildMigrator),
)
