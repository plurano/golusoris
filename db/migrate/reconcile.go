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
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database"
	"github.com/jackc/pgx/v5"
)

const (
	// defaultLockTimeout bounds every lock wait of a migration whose DSN sets no lock_timeout.
	defaultLockTimeout = "1min"
	// markerPrefix starts the migrations-table comment that records a repair in progress.
	markerPrefix = "golusoris-repair "
	// defaultMigrationsTable is the pgx/v5 driver's table when x-migrations-table is unset.
	defaultMigrationsTable = "schema_migrations"
	// reconcileTimeout bounds the dirty-version repair, DROP INDEX CONCURRENTLY included.
	reconcileTimeout = 10 * time.Minute
	// maxMigrationBytes caps how much of the dirty migration is read to classify it.
	maxMigrationBytes = 1 << 20
	// maxIdentifierBytes is PostgreSQL's identifier length, NAMEDATALEN-1 in a default build; a larger build
	// only makes clipped names compare equal more often, which keeps the dirty error.
	maxIdentifierBytes = 63
	// maxConcurrentIndexes caps the indexes one migration may name.
	maxConcurrentIndexes = 64
)

// sqlIdent matches one plain or double-quoted SQL identifier.
const sqlIdent = `(?:"(?:[^"]|"")+"|[A-Za-z_][A-Za-z0-9_$]*)`

// concurrentIndex matches CREATE [UNIQUE] INDEX CONCURRENTLY [IF NOT EXISTS] <name> ON [ONLY] <[schema.]table>,
// capturing the index name and the table reference.
var concurrentIndex = regexp.MustCompile(
	`(?is)^CREATE\s+(?:UNIQUE\s+)?INDEX\s+CONCURRENTLY\s+(?:IF\s+NOT\s+EXISTS\s+)?` +
		`(` + sqlIdent + `)\s+ON\s+(?:ONLY\s+)?(` + sqlIdent + `(?:\s*\.\s*` + sqlIdent + `)?)(?:\s|\(|$)`)

// concurrentDrop matches DROP INDEX CONCURRENTLY [IF EXISTS] [schema.]<name> [CASCADE|RESTRICT], capturing the name.
var concurrentDrop = regexp.MustCompile(
	`(?is)^DROP\s+INDEX\s+CONCURRENTLY\s+(?:IF\s+EXISTS\s+)?(?:` + sqlIdent + `\s*\.\s*)?(` + sqlIdent + `)` +
		`(?:\s+(?:CASCADE|RESTRICT))?$`)

// indexBuild is one CREATE INDEX CONCURRENTLY of the dirty migration: the index's relation name and its table reference.
type indexBuild struct {
	name  string
	table string
}

// withDefaultLockTimeout adds lock_timeout to a pgx5 URL that carries none, so a blocked migration fails instead of waiting forever.
// A key in any letter case, or lock_timeout inside options, counts as set: PostgreSQL setting names ignore case.
func withDefaultLockTimeout(u *url.URL) {
	for key, values := range u.Query() {
		key = strings.ToLower(key)
		if key == "lock_timeout" || key == "options" && slices.ContainsFunc(values, mentionsLockTimeout) {
			return
		}
	}
	// Appended, not re-encoded: the DSN's own parameters keep their text and order.
	if u.RawQuery != "" {
		u.RawQuery += "&"
	}
	u.RawQuery += "lock_timeout=" + defaultLockTimeout
}

// mentionsLockTimeout reports whether an options value sets lock_timeout.
func mentionsLockTimeout(value string) bool {
	return strings.Contains(strings.ToLower(value), "lock_timeout")
}

// pgTarget is what the dirty-version repair needs to reach PostgreSQL outside golang-migrate.
// dbName is the driver's lock input: the URL path, not current_database() (pgx/v5 Open sets DatabaseName to purl.Path);
// an empty path falls back to current_database() in tryLock, as the driver's WithInstance does.
type pgTarget struct {
	connString string
	dbName     string
	table      string
	schema     string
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
	dbName := u.Path
	u = migrate.FilterCustomQuery(u)
	u.Scheme = "postgres"
	return &pgTarget{connString: u.String(), dbName: dbName, table: table}
}

// concurrentIndexBuilds returns the index builds when every statement of sql builds an index CONCURRENTLY.
func concurrentIndexBuilds(sql string) ([]indexBuild, bool) {
	stmts, ok := splitStatements(sql)
	if !ok || len(stmts) == 0 || len(stmts) > maxConcurrentIndexes {
		return nil, false
	}
	builds := make([]indexBuild, 0, len(stmts))
	for _, stmt := range stmts {
		match := concurrentIndex.FindStringSubmatch(stmt)
		if match == nil {
			return nil, false
		}
		builds = append(builds, indexBuild{name: relationName(match[1]), table: match[2]})
	}
	return builds, true
}

// relationName is the catalog spelling of an identifier: quotes removed, or folded to lower case when unquoted,
// then clipped to maxIdentifierBytes like the server does, so names that alias there compare equal here.
func relationName(ident string) string {
	name := strings.ToLower(ident)
	if strings.HasPrefix(ident, `"`) {
		name = strings.ReplaceAll(ident[1:len(ident)-1], `""`, `"`)
	}
	return clipIdentifier(name)
}

// clipIdentifier cuts name to maxIdentifierBytes without splitting a UTF-8 sequence (PostgreSQL pg_mbcliplen).
func clipIdentifier(name string) string {
	if len(name) <= maxIdentifierBytes {
		return name
	}
	end := maxIdentifierBytes
	for range utf8.UTFMax {
		if utf8.RuneStart(name[end]) {
			break
		}
		end--
	}
	return name[:end]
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
// It also records the schema the driver keeps its table in, current_schema() like the driver.
func (t *pgTarget) tryLock(ctx context.Context, conn *pgx.Conn) (bool, string, error) {
	var current string
	if err := conn.QueryRow(ctx, "SELECT current_database(), current_schema()").Scan(&current, &t.schema); err != nil {
		return false, "", fmt.Errorf("db/migrate: reconcile: database and schema: %w", err)
	}
	if t.dbName == "" {
		t.dbName = current
	}
	lockID, err := database.GenerateAdvisoryLockId(t.dbName, t.schema, t.table)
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
	if err != nil {
		return err
	}
	if !dirty {
		return m.pg.clearStaleMarker(ctx, conn)
	}
	builds, err := m.concurrentIndexesOf(version)
	if err != nil || len(builds) == 0 {
		return err
	}
	invalid, proceed, err := m.pg.repairTargets(ctx, conn, version, builds)
	if err != nil || !proceed {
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

// repairTargets returns the indexes to drop and whether the repair goes ahead. An invalid index is the evidence
// that this version's up build was interrupted: a failed down of the next version also leaves this version dirty,
// but builds no invalid index, so that state keeps the dirty error. The drops commit one by one before the step
// back, so the repair first records its progress marker; a marker for exactly this dirty version means an earlier
// repair already passed the evidence check and only the drops or the step back are left.
func (t *pgTarget) repairTargets(ctx context.Context, conn *pgx.Conn, version uint, builds []indexBuild) ([]pgx.Identifier, bool, error) {
	comment, err := t.tableComment(ctx, conn)
	if err != nil {
		return nil, false, err
	}
	resuming := comment == repairMarker(version)
	if !resuming && comment != "" {
		// A comment of the operator's is never overwritten; a marker of another version is stale.
		return nil, false, nil
	}
	invalid, err := invalidIndexes(ctx, conn, builds)
	if err != nil {
		return nil, false, err
	}
	if resuming {
		return invalid, true, nil
	}
	if len(invalid) == 0 {
		return nil, false, nil
	}
	if _, err = conn.Exec(ctx, "COMMENT ON TABLE "+t.qualifiedTable()+" IS '"+repairMarker(version)+"'"); err != nil {
		return nil, false, fmt.Errorf("db/migrate: reconcile: record progress: %w", err)
	}
	return invalid, true, nil
}

// repairMarker is the migrations-table comment that records a repair of version in progress.
func repairMarker(version uint) string {
	return markerPrefix + strconv.FormatUint(uint64(version), 10)
}

// tableComment returns the migrations table's comment, empty when it has none or the table is missing.
func (t *pgTarget) tableComment(ctx context.Context, conn *pgx.Conn) (string, error) {
	var comment string
	err := conn.QueryRow(ctx, "SELECT coalesce(obj_description(to_regclass($1), 'pg_class'), '')",
		t.qualifiedTable()).Scan(&comment)
	if err != nil {
		return "", fmt.Errorf("db/migrate: reconcile: read progress: %w", err)
	}
	return comment, nil
}

// clearStaleMarker removes a progress marker from a clean migrations table: an operator Force after a failed
// repair leaves it behind, and it must never vouch for a later dirty state.
func (t *pgTarget) clearStaleMarker(ctx context.Context, conn *pgx.Conn) error {
	comment, err := t.tableComment(ctx, conn)
	if err != nil || !strings.HasPrefix(comment, markerPrefix) {
		return err
	}
	if _, err = conn.Exec(ctx, "COMMENT ON TABLE "+t.qualifiedTable()+" IS NULL"); err != nil {
		return fmt.Errorf("db/migrate: reconcile: clear stale progress: %w", err)
	}
	return nil
}

// qualifiedTable is the driver's migrations table in the driver's schema, quoted.
func (t *pgTarget) qualifiedTable() string {
	return pgx.Identifier{t.schema, t.table}.Sanitize()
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
	table := t.qualifiedTable()
	var exists bool
	if err := conn.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists); err != nil {
		return 0, false, fmt.Errorf("db/migrate: reconcile: find %s: %w", table, err)
	}
	if !exists {
		return 0, false, nil
	}
	var version int64
	var dirty bool
	err := conn.QueryRow(ctx, "SELECT version, dirty FROM "+table+" LIMIT 1").Scan(&version, &dirty)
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

// concurrentIndexesOf returns the index builds of version's up migration, or none when it does more than build
// indexes CONCURRENTLY, or when the next version's down migration names one of them: a down marks its target
// version dirty first, and an interrupted DROP INDEX CONCURRENTLY leaves the index invalid like an interrupted build.
func (m *Migrator) concurrentIndexesOf(version uint) ([]indexBuild, error) {
	up, found, err := m.readMigration(version, true)
	if err != nil || !found {
		return nil, ignoreTooLarge(err)
	}
	builds, ok := concurrentIndexBuilds(up)
	if !ok {
		return nil, nil
	}
	next, err := m.src.Next(version)
	if errors.Is(err, os.ErrNotExist) {
		return builds, nil
	}
	if err != nil {
		return nil, fmt.Errorf("db/migrate: reconcile: version after %d: %w", version, err)
	}
	down, found, err := m.readMigration(next, false)
	if err != nil || found && nextDownBlocks(down, builds) {
		return nil, ignoreTooLarge(err)
	}
	return builds, nil
}

// errMigrationTooLarge marks a migration body over maxMigrationBytes, which the repair never classifies.
var errMigrationTooLarge = errors.New("db/migrate: reconcile: migration exceeds read limit")

// ignoreTooLarge turns an oversized body into "no repair" without an error; other errors pass through.
func ignoreTooLarge(err error) error {
	if errors.Is(err, errMigrationTooLarge) {
		return nil
	}
	return err
}

// readMigration reads one migration body; found is false when the source has none, errMigrationTooLarge when it
// exceeds maxMigrationBytes, so an unread down never passes as an absent one.
func (m *Migrator) readMigration(version uint, up bool) (string, bool, error) {
	read, direction := m.src.ReadDown, "down"
	if up {
		read, direction = m.src.ReadUp, "up"
	}
	body, _, err := read(version)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("db/migrate: reconcile: read %s migration %d: %w", direction, version, err)
	}
	data, err := io.ReadAll(io.LimitReader(body, maxMigrationBytes+1))
	if cerr := body.Close(); cerr != nil {
		err = errors.Join(err, cerr)
	}
	if err != nil {
		return "", false, fmt.Errorf("db/migrate: reconcile: read %s migration %d: %w", direction, version, err)
	}
	if len(data) > maxMigrationBytes {
		return "", false, fmt.Errorf("%s migration %d: %w", direction, version, errMigrationTooLarge)
	}
	return string(data), true, nil
}

// nextDownBlocks reports whether the next version's down migration may have left one of the indexes invalid.
// Only a CONCURRENTLY statement commits part of its work before it can fail, so every other statement is safe;
// a concurrent statement passes only as CREATE or DROP INDEX CONCURRENTLY on a plainly spelled other index.
// Text the scan or the parse cannot read (dollar quotes, U& escapes, REINDEX, ...) blocks.
func nextDownBlocks(sql string, builds []indexBuild) bool {
	stmts, ok := splitStatements(sql)
	if !ok {
		return true
	}
	for _, stmt := range stmts {
		if !strings.Contains(strings.ToLower(stmt), "concurrently") {
			continue
		}
		name, parsed := concurrentTarget(stmt)
		if !parsed || slices.ContainsFunc(builds, func(b indexBuild) bool { return b.name == name }) {
			return true
		}
	}
	return false
}

// concurrentTarget returns the catalog name of the index a CREATE or DROP INDEX CONCURRENTLY statement targets.
func concurrentTarget(stmt string) (string, bool) {
	if match := concurrentIndex.FindStringSubmatch(stmt); match != nil {
		return relationName(match[1]), true
	}
	if match := concurrentDrop.FindStringSubmatch(stmt); match != nil {
		return relationName(match[1]), true
	}
	return "", false
}

// invalidIndexes returns the indexes the interrupted build left invalid, each looked up on its own table,
// so it resolves in the table's schema; none means leave the version alone, also when one index is already valid,
// because rerunning the migration would fail on it.
func invalidIndexes(ctx context.Context, conn *pgx.Conn, builds []indexBuild) ([]pgx.Identifier, error) {
	invalid := make([]pgx.Identifier, 0, len(builds))
	for _, build := range builds {
		var schema, relname string
		var valid bool
		err := conn.QueryRow(ctx, `SELECT n.nspname, c.relname, i.indisvalid
			FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE i.indrelid = to_regclass($1) AND c.relname = $2`, build.table, build.name).Scan(&schema, &relname, &valid)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("db/migrate: reconcile: inspect index %s: %w", build.name, err)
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

// stepBack records prev as the clean version the way the driver's SetVersion does, and clears the progress marker;
// no prev means no version.
func (t *pgTarget) stepBack(ctx context.Context, conn *pgx.Conn, prev uint, hasPrev bool) error {
	table := t.qualifiedTable()
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		// Clearing the progress marker commits with the step back, so a failed step back keeps it for a retry.
		if _, err := tx.Exec(ctx, "COMMENT ON TABLE "+table+" IS NULL"); err != nil {
			return fmt.Errorf("clear progress: %w", err)
		}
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
