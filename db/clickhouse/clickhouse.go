// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Package clickhouse provides an fx-wired ClickHouse client via
// ClickHouse/clickhouse-go/v2.
//
// Usage:
//
//	fx.New(clickhouse.Module) // requires "db.clickhouse.*" koanf config
//
// Config keys (koanf prefix "db.clickhouse"):
//
//	addr:     ["localhost:9000"]
//	database: "default"
//	username: "default"
//	password: ""
//	tls:      false
package clickhouse

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	chgo "github.com/ClickHouse/clickhouse-go/v2"
	chdriver "github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"go.uber.org/fx"

	"github.com/plurano/golusoris/core/config"
	"github.com/plurano/golusoris/core/validate"
)

// Config holds ClickHouse connection settings.
type Config struct {
	Addr     []string `koanf:"addr"`     // e.g. ["localhost:9000"]
	Database string   `koanf:"database"` // default "default"
	Username string   `koanf:"username"` // default "default"
	Password string   `koanf:"password"`
	TLS      bool     `koanf:"tls"`
}

// DB wraps a ClickHouse connection.
type DB struct {
	conn   chgo.Conn
	logger *slog.Logger
}

// Module is the fx module that provides a *DB.
//
//	fx.New(clickhouse.Module)
var Module = fx.Module(
	"golusoris.db.clickhouse",
	fx.Provide(newFromConfig),
)

type params struct {
	fx.In
	Config *config.Config
	Logger *slog.Logger
	LC     fx.Lifecycle
}

func newFromConfig(p params) (*DB, error) {
	if p.Config == nil {
		return nil, errors.New("clickhouse: config is required")
	}
	if p.Logger == nil {
		return nil, errors.New("clickhouse: logger is required")
	}
	var cfg Config
	if err := p.Config.Unmarshal("db.clickhouse", &cfg); err != nil {
		return nil, fmt.Errorf("clickhouse: config: %w", err)
	}
	if len(cfg.Addr) == 0 {
		cfg.Addr = []string{"localhost:9000"}
	}
	if cfg.Database == "" {
		cfg.Database = "default"
	}
	if cfg.Username == "" {
		cfg.Username = "default"
	}

	opts := driverOptions(cfg, p.Logger)

	conn, err := chgo.Open(opts)
	if err != nil {
		return nil, fmt.Errorf("clickhouse: open: %w", err)
	}

	db := &DB{conn: conn, logger: p.Logger}

	p.LC.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			if err := conn.Ping(ctx); err != nil {
				return fmt.Errorf("clickhouse: ping: %w", err)
			}
			return nil
		},
		OnStop: func(_ context.Context) error {
			return conn.Close()
		},
	})

	return db, nil
}

func driverOptions(cfg Config, logger *slog.Logger) *chgo.Options {
	opts := &chgo.Options{
		Addr: slices.Clone(cfg.Addr),
		Auth: chgo.Auth{
			Database: cfg.Database,
			Username: cfg.Username,
			Password: cfg.Password,
		},
		Logger: logger,
	}
	if cfg.TLS {
		opts.TLS = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	return opts
}

// Exec executes a DDL or DML statement.
func (d *DB) Exec(ctx context.Context, query string, args ...any) error {
	if d == nil || validate.IsNil(d.conn) {
		return errors.New("clickhouse: nil connection")
	}
	if err := d.conn.Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("clickhouse: exec: %w", err)
	}
	return nil
}

// Query runs a SELECT and returns rows. The caller must close the returned rows.
func (d *DB) Query(ctx context.Context, query string, args ...any) (chdriver.Rows, error) {
	if d == nil || validate.IsNil(d.conn) {
		return nil, errors.New("clickhouse: nil connection")
	}
	rows, err := d.conn.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("clickhouse: query: %w", err)
	}
	return rows, nil
}

// Conn returns the underlying chgo.Conn for advanced use (batch inserts, etc.).
func (d *DB) Conn() chgo.Conn { return d.conn }

// New constructs a *DB from an already-opened chgo.Conn. Intended for tests and
// advanced callers that manage the connection lifecycle themselves.
func New(conn chgo.Conn, log *slog.Logger) *DB {
	return &DB{conn: conn, logger: log}
}
