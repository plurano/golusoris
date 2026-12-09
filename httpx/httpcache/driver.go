// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package httpcache

import (
	"context"
	"errors"
	"fmt"
	"hash/maphash"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bartventer/httpcache/store"
	"github.com/bartventer/httpcache/store/driver"

	"github.com/golusoris/golusoris/cache/twotier"
)

const driverScheme = "golusoris-httpcache"

var (
	driverOnce sync.Once
	instances  sync.Map
	errMiss    = errors.New("httpcache: cache miss")
)

func registerDriver() {
	driverOnce.Do(func() { store.Register(driverScheme, driver.DriverFunc(openConnection)) })
}

func openConnection(u *url.URL) (driver.Conn, error) {
	conn, ok := instances.Load(u.Host)
	if !ok {
		return nil, errors.New("httpcache: unknown cache instance")
	}
	adapter, ok := conn.(*connection)
	if !ok {
		return nil, errors.New("httpcache: invalid cache instance")
	}
	return adapter, nil
}

const publishStripes = 64

// publications numbers successful stores and keeps, per key stripe, the number of the latest one, so a
// request that snapshots the sequence before its lookup can tell a store landed afterwards. The snapshot
// is one atomic load; only the miss path hashes the normalized URL key.
type publications struct {
	seed    maphash.Seed
	seq     atomic.Uint64
	locks   [publishStripes]sync.Mutex
	stripes [publishStripes]atomic.Uint64
}

func (p *publications) index(key string) uint64 {
	return maphash.String(p.seed, key) % publishStripes
}

// publish numbers a store under its stripe lock, so each stripe only ever moves to a newer number.
func (p *publications) publish(key string) {
	i := p.index(key)
	p.locks[i].Lock()
	p.stripes[i].Store(p.seq.Add(1))
	p.locks[i].Unlock()
}

// publishedSince reports whether a store on key's stripe was numbered after snapshot.
func (p *publications) publishedSince(key string, snapshot uint64) bool {
	return p.stripes[p.index(key)].Load() > snapshot
}

type connection struct {
	view      *twotier.Typed[[]byte]
	published *publications
	timeout   time.Duration
}

func (c *connection) Get(key string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()
	value, err := c.view.Get(ctx, key, func(context.Context) ([]byte, error) { return nil, errMiss })
	if errors.Is(err, errMiss) {
		return nil, fmt.Errorf("httpcache: get: %w", driver.ErrNotExist)
	}
	if err != nil {
		return nil, fmt.Errorf("httpcache: get: %w", err)
	}
	return value, nil
}

func (c *connection) Set(key string, value []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()
	if err := c.view.Set(ctx, key, value); err != nil {
		return fmt.Errorf("httpcache: set: %w", err)
	}
	// The engine writes a URL's refs last, under the normalized URL key, so the bump follows a visible store.
	c.published.publish(key)
	return nil
}

func (c *connection) Delete(key string) error {
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()
	if err := c.view.Delete(ctx, key); err != nil {
		return fmt.Errorf("httpcache: delete: %w", err)
	}
	return nil
}
