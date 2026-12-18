// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package migrate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database"
	"github.com/jackc/pgx/v5"
)

const (
	// defaultLockTimeout bounds every lock wait of a migration whose DSN sets no lock_timeout.
	defaultLockTimeout = "1min"
	// defaultMigrationsTable is the pgx/v5 driver's table when x-migrations-table is unset.
	defaultMigrationsTable = "schema_migrations"
	// reconcileTimeout bounds the dirty-version repair, DROP INDEX CONCURRENTLY included.
	reconcileTimeout = 10 * time.Minute
	// maxMigrationBytes caps how much of the dirty migration is read to classify it.
	maxMigrationBytes = 1 << 20
	// maxConcurrentIndexes caps the indexes one migration may name.
	maxConcurrentIndexes = 64
)

var (
	// sqlComment matches line and block comments, which never hold a statement to classify.
	sqlComment = regexp.MustCompile(`(?s)--[^\n]*|/\*.*?\*/`)
	// concurrentIndex matches one CREATE [UNIQUE] INDEX CONCURRENTLY [IF NOT EXISTS] <name> ON statement.
	concurrentIndex = regexp.MustCompile(
		`(?is)^CREATE\s+(?:UNIQUE\s+)?INDEX\s+CONCURRENTLY\s+(?:IF\s+NOT\s+EXISTS\s+)?` +
			`("(?:[^"]|"")+"|[A-Za-z_][A-Za-z0-9_$]*)\s+ON\s`)
)

// withDefaultLockTimeout adds lock_timeout to a pgx5 URL that carries none, so a blocked migration fails instead of waiting forever.
func withDefaultLockTimeout(u *url.URL) {
	if _, set := u.Query()["lock_timeout"]; set {
		return
	}
	// Appended, not re-encoded: the DSN's own parameters keep their text and order.
	if u.RawQuery != "" {
		u.RawQuery += "&"
	}
	u.RawQuery += "lock_timeout=" + defaultLockTimeout
}

// pgTarget is what the dirty-version repair needs to reach PostgreSQL outside golang-migrate.
type pgTarget struct {
	connString string
	table      string
}

// newPGTarget returns the repair target for a pgx5 URL, or nil when the repair cannot mirror the driver's table and lock.
func newPGTarget(databaseURL string) *pgTarget {
	u, err := url.Parse(databaseURL)
	if err != nil || u.Scheme != "pgx5" {
		return nil
	}
	q := u.Query()
	if q.Get("x-migrations-table-quoted") != "" {
		return nil
	}
	table := q.Get("x-migrations-table")
	if table == "" {
		table = defaultMigrationsTable
	}
	u = migrate.FilterCustomQuery(u)
	u.Scheme = "postgres"
	return &pgTarget{connString: u.String(), table: table}
}

// concurrentIndexNames returns the index names when every statement of sql builds an index CONCURRENTLY.
func concurrentIndexNames(sql string) ([]string, bool) {
	parts := strings.Split(sqlComment.ReplaceAllString(sql, " "), ";")
	names := make([]string, 0, 1)
	for _, part := range parts {
		stmt := strings.TrimSpace(part)
		if stmt == "" {
			continue
		}
		match := concurrentIndex.FindStringSubmatch(stmt)
		if match == nil || len(names) == maxConcurrentIndexes {
			return nil, false
		}
		names = append(names, match[1])
	}
	return names, len(names) > 0
}

// reconcileConcurrentIndex repairs a dirty version whose migration only builds indexes CONCURRENTLY:
// it drops the invalid indexes the interrupted build left and steps back one version, so Up runs it again.
// It holds the driver's advisory lock and skips when another migrator holds it.
func (m *Migrator) reconcileConcurrentIndex() error {
	if m.pg == nil || m.src == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), reconcileTimeout)
	defer cancel()
	conn, err := pgx.Connect(ctx, m.pg.connString)
	if err != nil {
		return fmt.Errorf("db/migrate: reconcile: connect: %w", err)
	}
	locked, lockID, err := m.pg.tryLock(ctx, conn)
	if err != nil || !locked {
		return errors.Join(err, closeConn(ctx, conn))
	}
	err = m.reconcileLocked(ctx, conn)
	return errors.Join(err, unlock(ctx, conn, lockID), closeConn(ctx, conn))
}

// unlock releases the repair's advisory lock with a fresh bound, so a spent repair deadline still releases it.
func unlock(ctx context.Context, conn *pgx.Conn, lockID string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), secretReadTimeout)
	defer cancel()
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_unlock($1)", lockID); err != nil {
		return fmt.Errorf("db/migrate: reconcile: unlock: %w", err)
	}
	return nil
}

// closeConn closes a repair connection with a fresh bound, so a spent repair deadline still closes it.
func closeConn(ctx context.Context, conn *pgx.Conn) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), secretReadTimeout)
	defer cancel()
	if err := conn.Close(ctx); err != nil {
		return fmt.Errorf("db/migrate: reconcile: close: %w", err)
	}
	return nil
}

// tryLock takes the advisory lock golang-migrate's pgx/v5 driver takes (same id inputs), without waiting.
func (t *pgTarget) tryLock(ctx context.Context, conn *pgx.Conn) (bool, string, error) {
	var dbName, schema string
	if err := conn.QueryRow(ctx, "SELECT current_database(), current_schema()").Scan(&dbName, &schema); err != nil {
		return false, "", fmt.Errorf("db/migrate: reconcile: database and schema: %w", err)
	}
	lockID, err := database.GenerateAdvisoryLockId(dbName, schema, t.table)
	if err != nil {
		return false, "", fmt.Errorf("db/migrate: reconcile: lock id: %w", err)
	}
	var locked bool
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", lockID).Scan(&locked); err != nil {
		return false, "", fmt.Errorf("db/migrate: reconcile: lock: %w", err)
	}
	return locked, lockID, nil
}

// reconcileLocked does the repair once the advisory lock is held; any doubt leaves the dirty version to Up's error.
func (m *Migrator) reconcileLocked(ctx context.Context, conn *pgx.Conn) error {
	version, dirty, err := m.pg.version(ctx, conn)
	if err != nil || !dirty {
		return err
	}
	names, err := m.concurrentIndexesOf(version)
	if err != nil || len(names) == 0 {
		return err
	}
	invalid, err := invalidIndexes(ctx, conn, names)
	if err != nil || invalid == nil {
		return err
	}
	if err = dropIndexes(ctx, conn, invalid); err != nil {
		return err
	}
	prev, hasPrev, err := m.previousVersion(version)
	if err != nil {
		return err
	}
	if err = m.pg.stepBack(ctx, conn, prev, hasPrev); err != nil {
		return err
	}
	m.logger.WarnContext(ctx, "db/migrate: dropped invalid concurrent indexes of dirty version and stepped back",
		slog.Uint64("version", uint64(version)), slog.Int("indexes", len(invalid)))
	return nil
}

// dropIndexes drops the invalid indexes an interrupted concurrent build left.
func dropIndexes(ctx context.Context, conn *pgx.Conn, indexes []pgx.Identifier) error {
	for _, index := range indexes {
		if _, err := conn.Exec(ctx, "DROP INDEX CONCURRENTLY IF EXISTS "+index.Sanitize()); err != nil {
			return fmt.Errorf("db/migrate: reconcile: drop invalid index %s: %w", index.Sanitize(), err)
		}
	}
	return nil
}

// version reads the driver's single version row; a missing table or row is a clean, empty database.
func (t *pgTarget) version(ctx context.Context, conn *pgx.Conn) (uint, bool, error) {
	var exists bool
	if err := conn.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", t.table).Scan(&exists); err != nil {
		return 0, false, fmt.Errorf("db/migrate: reconcile: find %s: %w", t.table, err)
	}
	if !exists {
		return 0, false, nil
	}
	var version int64
	var dirty bool
	err := conn.QueryRow(ctx, "SELECT version, dirty FROM "+pgx.Identifier{t.table}.Sanitize()+" LIMIT 1").Scan(&version, &dirty)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("db/migrate: reconcile: read version: %w", err)
	}
	if version < 0 {
		return 0, false, nil
	}
	return uint(version), dirty, nil
}

// concurrentIndexesOf returns the index names of version's up migration, or none when it does more than build indexes CONCURRENTLY.
func (m *Migrator) concurrentIndexesOf(version uint) ([]string, error) {
	body, _, err := m.src.ReadUp(version)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("db/migrate: reconcile: read migration %d: %w", version, err)
	}
	data, err := io.ReadAll(io.LimitReader(body, maxMigrationBytes+1))
	if cerr := body.Close(); cerr != nil {
		err = errors.Join(err, cerr)
	}
	if err != nil {
		return nil, fmt.Errorf("db/migrate: reconcile: read migration %d: %w", version, err)
	}
	if len(data) > maxMigrationBytes {
		return nil, nil
	}
	names, ok := concurrentIndexNames(string(data))
	if !ok {
		return nil, nil
	}
	return names, nil
}

// invalidIndexes returns the named indexes the interrupted build left invalid; nil means leave the version alone,
// because one named index is already valid and rerunning the migration would fail on it.
func invalidIndexes(ctx context.Context, conn *pgx.Conn, names []string) ([]pgx.Identifier, error) {
	invalid := make([]pgx.Identifier, 0, len(names))
	for _, name := range names {
		var schema, relname string
		var valid bool
		err := conn.QueryRow(ctx, `SELECT n.nspname, c.relname, i.indisvalid
			FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE i.indexrelid = to_regclass($1)`, name).Scan(&schema, &relname, &valid)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("db/migrate: reconcile: inspect index %s: %w", name, err)
		}
		if valid {
			return nil, nil
		}
		invalid = append(invalid, pgx.Identifier{schema, relname})
	}
	return invalid, nil
}

// previousVersion returns the source version before version; hasPrev is false for the first migration.
func (m *Migrator) previousVersion(version uint) (uint, bool, error) {
	prev, err := m.src.Prev(version)
	if errors.Is(err, os.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("db/migrate: reconcile: version before %d: %w", version, err)
	}
	return prev, true, nil
}

// stepBack records prev as the clean version the way the driver's SetVersion does; no prev means no version.
func (t *pgTarget) stepBack(ctx context.Context, conn *pgx.Conn, prev uint, hasPrev bool) error {
	table := pgx.Identifier{t.table}.Sanitize()
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "TRUNCATE "+table); err != nil {
			return fmt.Errorf("truncate: %w", err)
		}
		if !hasPrev {
			return nil
		}
		if prev > math.MaxInt64 {
			return fmt.Errorf("version %d exceeds int64", prev)
		}
		if _, err := tx.Exec(ctx, "INSERT INTO "+table+" (version, dirty) VALUES ($1, false)", int64(prev)); err != nil {
			return fmt.Errorf("insert: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("db/migrate: reconcile: step back: %w", err)
	}
	return nil
}
