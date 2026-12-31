// SPDX-FileCopyrightText: 2016 Matthias Kadenbach <https://github.com/mattes/migrate>
// SPDX-FileCopyrightText: 2018 Dale Hui <https://github.com/golang-migrate/migrate>
// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: MIT

// Package pgx5atomic is the vendored golang-migrate v4.20.1 database/pgx/v5 driver with the atomic-step option; it is dropped once upstream releases that option.
package pgx5atomic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	nurl "net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database"
	"github.com/golang-migrate/migrate/v4/database/multistmt"
	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
)

var (
	multiStmtDelimiter = []byte(";")

	// DefaultMigrationsTable names the version table when the URL sets none.
	DefaultMigrationsTable = "schema_migrations"
	// DefaultMultiStatementMaxSize bounds one multi-statement migration file.
	DefaultMultiStatementMaxSize = 10 * 1 << 20 // 10 MB
)

var (
	// ErrNilConfig reports a WithInstance call without a config.
	ErrNilConfig = errors.New("no config")
	// ErrNoDatabaseName reports a connection whose current database is empty.
	ErrNoDatabaseName = errors.New("no database name")
	// ErrNoSchema reports a connection whose current schema is empty.
	ErrNoSchema = errors.New("no schema")
)

// errParseURL replaces the url.Parse error, whose text echoes the URL and its password.
var errParseURL = errors.New("pgx5atomic: parse url: invalid database url")

// Config holds the driver options parsed from the URL or passed to WithInstance.
type Config struct {
	MigrationsTable       string
	DatabaseName          string
	SchemaName            string
	migrationsSchemaName  string
	migrationsTableName   string
	StatementTimeout      time.Duration
	MigrationsTableQuoted bool
	MultiStatementEnabled bool
	MultiStatementMaxSize int
	// AtomicStep runs a migration file that carries AtomicStepMarker and its
	// clean version write in one implicit transaction. The driver commits
	// no dirty version beforehand. The batch writes it inside the transaction.
	// Files without the marker keep the default order.
	AtomicStep bool
}

// Postgres is a golang-migrate database driver over one pgx/v5 connection.
type Postgres struct {
	// Locking and unlocking need to use the same connection
	conn     *sql.Conn
	db       *sql.DB
	isLocked atomic.Bool

	// Atomic step state: the dirty version migrate asked for and not yet
	// written, and the version a marked file already committed clean.
	atomicPending    int
	atomicHasPending bool
	atomicDone       bool
	atomicVersion    int

	// Open and WithInstance need to guarantee that config is never nil
	config *Config
}

// WithInstance returns a driver over an open database; config must not be nil.
func WithInstance(instance *sql.DB, config *Config) (database.Driver, error) {
	if config == nil {
		return nil, ErrNilConfig
	}

	if config.AtomicStep && config.MultiStatementEnabled {
		return nil, ErrAtomicStepMultiStatement
	}

	ctx, cancel := boundedContext(config.StatementTimeout, migrate.DefaultLockTimeout)
	defer cancel()

	if err := instance.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("pgx5atomic: ping: %w", err)
	}
	if err := resolveNames(ctx, instance, config); err != nil {
		return nil, err
	}
	if err := splitMigrationsTable(config); err != nil {
		return nil, err
	}

	conn, err := instance.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("pgx5atomic: conn: %w", err)
	}

	px := &Postgres{
		conn:   conn,
		db:     instance,
		config: config,
	}

	if err := px.ensureVersionTable(); err != nil {
		return nil, errors.Join(err, conn.Close())
	}

	return px, nil
}

// resolveNames fills an empty database or schema name from the session.
func resolveNames(ctx context.Context, instance *sql.DB, config *Config) error {
	if config.DatabaseName == "" {
		name, err := currentName(ctx, instance, `SELECT CURRENT_DATABASE()`, ErrNoDatabaseName)
		if err != nil {
			return err
		}
		config.DatabaseName = name
	}
	if config.SchemaName == "" {
		name, err := currentName(ctx, instance, `SELECT CURRENT_SCHEMA()`, ErrNoSchema)
		if err != nil {
			return err
		}
		config.SchemaName = name
	}
	return nil
}

// currentName runs a single-value name query and refuses an empty result with empty.
func currentName(ctx context.Context, instance *sql.DB, query string, empty error) (string, error) {
	var name string
	if err := instance.QueryRowContext(ctx, query).Scan(&name); err != nil {
		return "", &database.Error{OrigErr: err, Query: []byte(query)}
	}
	if name == "" {
		return "", empty
	}
	return name, nil
}

// splitMigrationsTable derives the schema and table the version row lives in.
func splitMigrationsTable(config *Config) error {
	if len(config.MigrationsTable) == 0 {
		config.MigrationsTable = DefaultMigrationsTable
	}
	config.migrationsSchemaName = config.SchemaName
	config.migrationsTableName = config.MigrationsTable
	if !config.MigrationsTableQuoted {
		return nil
	}
	re := regexp.MustCompile(`"(.*?)"`)
	result := re.FindAllStringSubmatch(config.MigrationsTable, -1)
	if len(result) == 0 {
		return fmt.Errorf("%q MigrationsTable is not quoted", config.MigrationsTable)
	}
	config.migrationsTableName = result[len(result)-1][1]
	if len(result) == 2 {
		config.migrationsSchemaName = result[0][1]
	} else if len(result) > 2 {
		return fmt.Errorf("\"%s\" MigrationsTable contains too many dot characters", config.MigrationsTable)
	}
	return nil
}

// Open parses a pgx5 URL, opens the database and returns a driver over it.
func (p *Postgres) Open(url string) (database.Driver, error) {
	purl, err := nurl.Parse(url)
	if err != nil {
		return nil, errParseURL
	}
	config, err := configFromURL(purl)
	if err != nil {
		return nil, err
	}

	// Driver is registered as pgx, but connection string must use postgres schema
	// when making actual connection
	// i.e. pgx://user:password@host:port/db => postgres://user:password@host:port/db
	purl.Scheme = "postgres"

	db, err := sql.Open("pgx/v5", migrate.FilterCustomQuery(purl).String())
	if err != nil {
		return nil, fmt.Errorf("pgx5atomic: open: %w", err)
	}
	px, err := WithInstance(db, config)
	if err != nil {
		if closeErr := db.Close(); closeErr != nil {
			return nil, errors.Join(err, fmt.Errorf("pgx5atomic: close: %w", closeErr))
		}
		return nil, err
	}
	return px, nil
}

// configFromURL reads the x- options of purl into a Config.
func configFromURL(purl *nurl.URL) (*Config, error) {
	query := purl.Query()
	config := &Config{DatabaseName: purl.Path, MigrationsTable: query.Get("x-migrations-table")}
	quoted, err := quotedTableOption(query, config.MigrationsTable)
	if err != nil {
		return nil, err
	}
	timeout, err := intOption(query, "x-statement-timeout", 0)
	if err != nil {
		return nil, err
	}
	maxSize, err := intOption(query, "x-multi-statement-max-size", DefaultMultiStatementMaxSize)
	if err != nil {
		return nil, err
	}
	if maxSize <= 0 {
		maxSize = DefaultMultiStatementMaxSize
	}
	config.MigrationsTableQuoted, config.MultiStatementMaxSize = quoted, maxSize
	config.StatementTimeout = time.Duration(timeout) * time.Millisecond
	if config.MultiStatementEnabled, err = boolOption(query, "x-multi-statement"); err != nil {
		return nil, err
	}
	if config.AtomicStep, err = boolOption(query, "x-atomic-step"); err != nil {
		return nil, err
	}
	return config, nil
}

// quotedTableOption parses x-migrations-table-quoted and refuses an unquoted table under it.
func quotedTableOption(query nurl.Values, table string) (bool, error) {
	quoted, err := boolOption(query, "x-migrations-table-quoted")
	if err != nil {
		return false, err
	}
	if len(table) > 0 && quoted && (table[0] != '"' || table[len(table)-1] != '"') {
		return false, fmt.Errorf("x-migrations-table must be quoted (for instance '\"migrate\".\"schema_migrations\"') when x-migrations-table-quoted is enabled, current value is: %s", table)
	}
	return quoted, nil
}

// boolOption parses the boolean option name; an absent option is false.
func boolOption(query nurl.Values, name string) (bool, error) {
	raw := query.Get(name)
	if raw == "" {
		return false, nil
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("unable to parse option %s: %w", name, err)
	}
	return value, nil
}

// intOption parses the integer option name; an absent option is fallback.
func intOption(query nurl.Values, name string, fallback int) (int, error) {
	raw := query.Get(name)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("unable to parse option %s: %w", name, err)
	}
	return value, nil
}

// Close closes the dedicated connection, then the database.
func (p *Postgres) Close() error {
	if err := errors.Join(p.conn.Close(), p.db.Close()); err != nil {
		return fmt.Errorf("pgx5atomic: close: %w", err)
	}
	return nil
}

// Lock takes the session advisory lock for the migrations table; see
// https://www.postgresql.org/docs/9.6/static/explicit-locking.html#ADVISORY-LOCKS
func (p *Postgres) Lock() error {
	err := database.CasRestoreOnErr(&p.isLocked, false, true, database.ErrLocked, func() error {
		aid, err := database.GenerateAdvisoryLockId(p.config.DatabaseName, p.config.migrationsSchemaName, p.config.migrationsTableName)
		if err != nil {
			return fmt.Errorf("pgx5atomic: lock id: %w", err)
		}

		// Waits for the lock up to the call bound; upstream waits forever.
		ctx, cancel := p.callContext()
		defer cancel()
		query := `SELECT pg_advisory_lock($1)`
		if _, err := p.conn.ExecContext(ctx, query, aid); err != nil {
			return &database.Error{OrigErr: err, Err: "try lock failed", Query: []byte(query)}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("pgx5atomic: lock: %w", err)
	}
	return nil
}

// Unlock releases the session advisory lock Lock took.
func (p *Postgres) Unlock() error {
	err := database.CasRestoreOnErr(&p.isLocked, true, false, database.ErrNotLocked, func() error {
		aid, err := database.GenerateAdvisoryLockId(p.config.DatabaseName, p.config.migrationsSchemaName, p.config.migrationsTableName)
		if err != nil {
			return fmt.Errorf("pgx5atomic: lock id: %w", err)
		}

		ctx, cancel := p.callContext()
		defer cancel()
		query := `SELECT pg_advisory_unlock($1)`
		if _, err := p.conn.ExecContext(ctx, query, aid); err != nil {
			return &database.Error{OrigErr: err, Query: []byte(query)}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("pgx5atomic: unlock: %w", err)
	}
	return nil
}

// Run runs one migration body; under AtomicStep a pending dirty version runs
// the body and the clean version write together.
func (p *Postgres) Run(migration io.Reader) error {
	if p.config.AtomicStep && p.atomicHasPending {
		return p.runPending(migration)
	}
	if p.config.MultiStatementEnabled {
		var err error
		if e := multistmt.Parse(migration, multiStmtDelimiter, p.config.MultiStatementMaxSize, func(m []byte) bool {
			if err = p.runStatement(m); err != nil {
				return false
			}
			return true
		}); e != nil {
			return fmt.Errorf("pgx5atomic: split statements: %w", e)
		}
		return err
	}
	migr, err := io.ReadAll(migration)
	if err != nil {
		return fmt.Errorf("pgx5atomic: read migration: %w", err)
	}
	return p.runStatement(migr)
}

func (p *Postgres) runStatement(statement []byte) error {
	return p.execStatement(statement, statement, 0)
}

// execStatement sends query and reports errors against statement, the part
// of query that starts offset characters in (the atomic step wraps it).
func (p *Postgres) execStatement(query []byte, statement []byte, offset int) error {
	ctx, cancel := p.atomicContext()
	defer cancel()
	if strings.TrimSpace(string(query)) == "" {
		return nil
	}
	if _, err := p.conn.ExecContext(ctx, string(query)); err != nil {
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
			line, col, lineColOK := computeLineFromPos(string(statement), int(pgErr.Position)-offset)
			message := "migration failed: " + pgErr.Message
			if lineColOK {
				message = fmt.Sprintf("%s (column %d)", message, col)
			}
			if pgErr.Detail != "" {
				message = fmt.Sprintf("%s, %s", message, pgErr.Detail)
			}
			return database.Error{OrigErr: err, Err: message, Query: statement, Line: line}
		}
		return database.Error{OrigErr: err, Err: "migration failed", Query: statement}
	}
	return nil
}

// computeLineFromPos converts a PostgreSQL error position (1-based, in characters) in s to a line and column.
func computeLineFromPos(s string, pos int) (line uint, col uint, ok bool) {
	// replace crlf with lf
	s = strings.ReplaceAll(s, "\r\n", "\n")
	// pg docs: pos uses index 1 for the first character, and positions are measured in characters not bytes
	runes := []rune(s)
	if pos < 0 || pos > len(runes) {
		return 0, 0, false
	}
	sel := runes[:pos]
	line = uint(runesCount(sel, newLine) + 1)
	col = uint(pos - 1 - runesLastIndex(sel, newLine))
	return line, col, true
}

const newLine = '\n'

// runesCount counts target in input.
func runesCount(input []rune, target rune) int {
	var count int
	for _, r := range input {
		if r == target {
			count++
		}
	}
	return count
}

// runesLastIndex returns the index of the last target in input, or -1.
func runesLastIndex(input []rune, target rune) int {
	for i, r := range slices.Backward(input) {
		if r == target {
			return i
		}
	}
	return -1
}

// SetVersion records version and dirty; under AtomicStep it defers the dirty
// write of a marked body to Run.
func (p *Postgres) SetVersion(version int, dirty bool) error {
	if p.config.AtomicStep && p.atomicSetVersion(version, dirty) {
		return nil
	}
	return p.writeVersion(version, dirty)
}

// writeVersion replaces the version row in its own transaction.
func (p *Postgres) writeVersion(version int, dirty bool) error {
	ctx, cancel := p.callContext()
	defer cancel()
	tx, err := p.conn.BeginTx(ctx, &sql.TxOptions{})
	if err != nil {
		return &database.Error{OrigErr: err, Err: "transaction start failed"}
	}

	query := `TRUNCATE ` + quoteIdentifier(p.config.migrationsSchemaName) + `.` + quoteIdentifier(p.config.migrationsTableName) // #nosec G202 -- identifiers quoted with quoteIdentifier, values bound
	if _, err := tx.ExecContext(ctx, query); err != nil {
		if errRollback := tx.Rollback(); errRollback != nil {
			err = errors.Join(err, errRollback)
		}
		return &database.Error{OrigErr: err, Query: []byte(query)}
	}

	// Also re-write the schema version for nil dirty versions to prevent
	// empty schema version for failed down migration on the first migration
	// See: https://github.com/golang-migrate/migrate/issues/330
	if version >= 0 || (version == database.NilVersion && dirty) {
		query = `INSERT INTO ` + quoteIdentifier(p.config.migrationsSchemaName) + `.` + quoteIdentifier(p.config.migrationsTableName) + ` (version, dirty) VALUES ($1, $2)`
		if _, err := tx.ExecContext(ctx, query, version, dirty); err != nil {
			if errRollback := tx.Rollback(); errRollback != nil {
				err = errors.Join(err, errRollback)
			}
			return &database.Error{OrigErr: err, Query: []byte(query)}
		}
	}

	if err := tx.Commit(); err != nil {
		return &database.Error{OrigErr: err, Err: "transaction commit failed"}
	}

	return nil
}

// Version reads the recorded version; a missing table or row is NilVersion.
func (p *Postgres) Version() (version int, dirty bool, err error) {
	query := `SELECT version, dirty FROM ` + quoteIdentifier(p.config.migrationsSchemaName) + `.` + quoteIdentifier(p.config.migrationsTableName) + ` LIMIT 1`
	ctx, cancel := p.callContext()
	defer cancel()
	err = p.conn.QueryRowContext(ctx, query).Scan(&version, &dirty)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return database.NilVersion, false, nil

	case err != nil:
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.SQLState() == pgerrcode.UndefinedTable {
			return database.NilVersion, false, nil
		}
		return 0, false, &database.Error{OrigErr: err, Query: []byte(query)}

	default:
		return version, dirty, nil
	}
}

// Drop drops every base table of the current schema.
func (p *Postgres) Drop() (err error) {
	// select all tables in current schema
	query := `SELECT table_name FROM information_schema.tables WHERE table_schema=(SELECT current_schema()) AND table_type='BASE TABLE'`
	ctx, cancel := p.callContext()
	defer cancel()
	tables, err := p.conn.QueryContext(ctx, query)
	if err != nil {
		return &database.Error{OrigErr: err, Query: []byte(query)}
	}
	defer func() {
		if errClose := tables.Close(); errClose != nil {
			err = errors.Join(err, errClose)
		}
	}()

	// delete one table after another
	tableNames := make([]string, 0)
	for tables.Next() {
		var tableName string
		if err := tables.Scan(&tableName); err != nil {
			return fmt.Errorf("pgx5atomic: scan table name: %w", err)
		}
		if len(tableName) > 0 {
			tableNames = append(tableNames, tableName)
		}
	}
	if err := tables.Err(); err != nil {
		return &database.Error{OrigErr: err, Query: []byte(query)}
	}

	for _, t := range tableNames {
		query = `DROP TABLE IF EXISTS ` + quoteIdentifier(t) + ` CASCADE`
		dropCtx, dropCancel := p.callContext()
		_, execErr := p.conn.ExecContext(dropCtx, query)
		dropCancel()
		if execErr != nil {
			return &database.Error{OrigErr: execErr, Query: []byte(query)}
		}
	}
	return nil
}

// ensureVersionTable checks if versions table exists and, if not, creates it.
// Note that this function locks the database, which deviates from the usual
// convention of "caller locks" in the Postgres type.
func (p *Postgres) ensureVersionTable() (err error) {
	if err = p.Lock(); err != nil {
		return err
	}

	defer func() {
		if e := p.Unlock(); e != nil {
			err = errors.Join(err, e)
		}
	}()

	// This block checks whether the `MigrationsTable` already exists. This is useful because it allows read only postgres
	// users to also check the current version of the schema. Previously, even if `MigrationsTable` existed, the
	// `CREATE TABLE IF NOT EXISTS...` query would fail because the user does not have the CREATE permission.
	// Taken from https://github.com/mattes/migrate/blob/master/database/postgres/postgres.go#L258
	ctx, cancel := p.callContext()
	defer cancel()
	query := `SELECT COUNT(1) FROM information_schema.tables WHERE table_schema = $1 AND table_name = $2 LIMIT 1`
	row := p.conn.QueryRowContext(ctx, query, p.config.migrationsSchemaName, p.config.migrationsTableName)

	var count int
	err = row.Scan(&count)
	if err != nil {
		return &database.Error{OrigErr: err, Query: []byte(query)}
	}

	if count == 1 {
		return nil
	}

	query = `CREATE TABLE IF NOT EXISTS ` + quoteIdentifier(p.config.migrationsSchemaName) + `.` + quoteIdentifier(p.config.migrationsTableName) + ` (version bigint not null primary key, dirty boolean not null)`
	if _, err = p.conn.ExecContext(ctx, query); err != nil {
		return &database.Error{OrigErr: err, Query: []byte(query)}
	}

	return nil
}

// Copied from lib/pq implementation: https://github.com/lib/pq/blob/v1.9.0/conn.go#L1611
func quoteIdentifier(name string) string {
	end := strings.IndexRune(name, 0)
	if end > -1 {
		name = name[:end]
	}
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
