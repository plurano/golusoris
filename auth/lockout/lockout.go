// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Package lockout implements per-identity login lockout: after N failed
// attempts within a window the identity is locked for a cooldown.
//
// Storage is pluggable via [Store]. The package ships a [MemoryStore]
// for tests and single-replica deployments.
//
// Usage:
//
//	lo, err := lockout.New(lockout.NewMemoryStore(), nil, lockout.Options{
//	    MaxFails: 5,
//	    Window:   15 * time.Minute,
//	    Cooldown: 30 * time.Minute,
//	})
//	if err != nil { return err }
//
//	// Before checking the password:
//	if err := lo.Check(ctx, username); err != nil { return err }
//	if !passwordOK { _ = lo.Fail(ctx, username); return ErrInvalid }
//	_ = lo.Reset(ctx, username)
package lockout

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jonboulle/clockwork"

	gerr "github.com/plurano/golusoris/core/errors"
	"github.com/plurano/golusoris/core/validate"
)

// Options tune the lockout policy.
type Options struct {
	// MaxFails is the number of failed attempts allowed before lockout.
	MaxFails int
	// Window is the duration over which fails are counted.
	Window time.Duration
	// Cooldown is how long an identity stays locked after MaxFails.
	Cooldown time.Duration
}

func (o Options) withDefaults() Options {
	if o.MaxFails == 0 {
		o.MaxFails = 5
	}
	if o.Window == 0 {
		o.Window = 15 * time.Minute
	}
	if o.Cooldown == 0 {
		o.Cooldown = 30 * time.Minute
	}
	return o
}

// State is the per-identity counter.
type State struct {
	Fails       int
	FirstFailAt time.Time
	LockedUntil time.Time
}

// Store is the backing store contract.
type Store interface {
	Get(ctx context.Context, key string) (State, error)
	// RecordFailure atomically resets stale windows, increments, and locks at threshold.
	RecordFailure(ctx context.Context, key string, now time.Time, opts Options) error
	Delete(ctx context.Context, key string) error
}

// Service guards an identity against brute-force login attempts.
type Service struct {
	store Store
	clk   clockwork.Clock
	opts  Options
}

// New returns a Service. clk may be nil and uses the real clock.
func New(store Store, clk clockwork.Clock, opts Options) (*Service, error) {
	if validate.IsNil(store) {
		return nil, errors.New("lockout: store is required")
	}
	if validate.IsNil(clk) {
		clk = clockwork.NewRealClock()
	}
	opts = opts.withDefaults()
	if opts.MaxFails <= 0 || opts.Window <= 0 || opts.Cooldown <= 0 {
		return nil, errors.New("lockout: MaxFails, Window, and Cooldown must be positive")
	}
	return &Service{store: store, clk: clk, opts: opts}, nil
}

// Check returns gerr.CodeUnauthorized when key is currently locked.
func (s *Service) Check(ctx context.Context, key string) error {
	if err := validateKey(key); err != nil {
		return err
	}
	st, err := s.store.Get(ctx, key)
	if err != nil {
		if isNotFound(err) {
			return nil
		}
		return fmt.Errorf("lockout: get: %w", err)
	}
	if !st.LockedUntil.IsZero() && s.clk.Now().Before(st.LockedUntil) {
		return gerr.Unauthorized("account locked")
	}
	return nil
}

// Fail records a failed attempt. When the count crosses MaxFails inside
// the window, the identity is locked for Cooldown.
func (s *Service) Fail(ctx context.Context, key string) error {
	if err := validateKey(key); err != nil {
		return err
	}
	if err := s.store.RecordFailure(ctx, key, s.clk.Now(), s.opts); err != nil {
		return fmt.Errorf("lockout: record failure: %w", err)
	}
	return nil
}

// Reset clears the failure counter for key (call after a successful login).
func (s *Service) Reset(ctx context.Context, key string) error {
	if err := validateKey(key); err != nil {
		return err
	}
	if err := s.store.Delete(ctx, key); err != nil && !isNotFound(err) {
		return fmt.Errorf("lockout: delete: %w", err)
	}
	return nil
}

// MemoryStore is an in-process Store for tests / single-replica use.
type MemoryStore struct {
	mu   sync.Mutex
	data map[string]memEntry
	clk  clockwork.Clock
}

type memEntry struct {
	state   State
	expires time.Time
}

// NewMemoryStore returns an initialised in-memory store using the real clock.
func NewMemoryStore() *MemoryStore {
	return NewMemoryStoreWithClock(clockwork.NewRealClock())
}

// NewMemoryStoreWithClock returns an initialised in-memory store with an injected clock.
func NewMemoryStoreWithClock(clk clockwork.Clock) *MemoryStore {
	return &MemoryStore{data: make(map[string]memEntry), clk: clk}
}

// Get returns the state or gerr.CodeNotFound.
func (m *MemoryStore) Get(_ context.Context, key string) (State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.data[key]
	if !ok {
		return State{}, gerr.NotFound("lockout: not found")
	}
	if !e.expires.IsZero() && m.clk.Now().After(e.expires) {
		delete(m.data, key)
		return State{}, gerr.NotFound("lockout: expired")
	}
	return e.state, nil
}

// RecordFailure atomically updates one identity using opts.
func (m *MemoryStore) RecordFailure(_ context.Context, key string, now time.Time, opts Options) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	storeNow := m.clk.Now()
	entry, ok := m.data[key]
	if ok && !entry.expires.IsZero() && storeNow.After(entry.expires) {
		ok = false
	}
	state := entry.state
	if !ok || state.FirstFailAt.IsZero() || now.Sub(state.FirstFailAt) > opts.Window {
		state = State{FirstFailAt: now}
	}
	state.Fails++
	ttl := opts.Window
	if state.Fails >= opts.MaxFails {
		state.LockedUntil = now.Add(opts.Cooldown)
		ttl = opts.Cooldown
	}
	m.data[key] = memEntry{state: state, expires: storeNow.Add(ttl)}
	return nil
}

// Delete removes the entry.
func (m *MemoryStore) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

func isNotFound(err error) bool {
	var e *gerr.Error
	return errors.As(err, &e) && e.Code == gerr.CodeNotFound
}

func validateKey(key string) error {
	if strings.TrimSpace(key) == "" {
		return gerr.Validation("lockout: identity key required")
	}
	return nil
}
