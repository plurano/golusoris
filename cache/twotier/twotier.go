// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Package twotier composes the L1 in-process cache (cache/memory, otter) and
// the L2 distributed cache (cache/redis, rueidis) into a single read-through,
// write-through cache with singleflight de-duplication.
//
// A read goes L1 → L2 → loader: a hit in a faster tier short-circuits and
// back-fills the tiers it skipped. A write fans out to both tiers. Concurrent
// loads of the same key are coalesced so the loader runs once.
//
// Values cross the L1/L2 boundary as JSON: L1 stores the live Go value, L2
// stores its JSON encoding (Redis is a byte store, and JSON keeps the cache
// language-agnostic across replicas).
//
// Bulk invalidation: InvalidatePrefix evicts every entry under a key prefix
// from both tiers (otter is scanned via Keys(); Redis via SCAN MATCH + UNLINK).
//
// L1-only mode: cache.twotier.l2 = none drops the distributed tier; the same
// typed API and singleflight serve a single process without Redis.
//
// Cross-replica invalidation: with a [Broadcaster], every Set, Delete and
// InvalidatePrefix sends one notice and peers evict that key or prefix from
// their L1. Delivery is at most once, so a lost notice leaves a peer stale
// until its L1 TTL; invalidation therefore requires a positive L1 TTL.
//
// Disabled / nil-passthrough mode: a nil *Cache is a valid no-op cache. Every
// method is nil-safe — Get falls straight through to the loader, Set/Delete and
// InvalidatePrefix do nothing — so call sites never branch on whether caching
// is configured.
//
// Usage:
//
//	fx.New(
//	    golusoris.Core,
//	    golusoris.CacheMemory, // *memory.Cache (L1)
//	    golusoris.CacheRedis,  // rueidis.Client (L2)
//	    golusoris.CacheTwoTier // *twotier.TwoTier
//	)
//
//	// Get a typed view and read through it:
//	users := twotier.Typed[*User](tt, "user")
//	u, err := users.Get(ctx, id, func(ctx context.Context) (*User, error) {
//	    return db.LoadUser(ctx, id)
//	})
//
// Config key prefix: cache.twotier.*
package twotier

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/golusoris/golusoris/cache/memory"
	"github.com/golusoris/golusoris/cache/singleflight"
)

// l2 is the minimal distributed-tier contract twotier needs. The rueidis
// adapter ([redisL2]) implements it in production; tests supply an in-memory
// stub. Keeping the surface this small is what makes the package hermetically
// testable without the full rueidis.Client interface.
type l2 interface {
	// Get returns the raw bytes for key and true, (nil, false) on miss.
	Get(ctx context.Context, key string) ([]byte, bool, error)
	// Set stores raw bytes for key with the given TTL (0 = no expiry).
	Set(ctx context.Context, key string, val []byte, ttl time.Duration) error
	// Del removes key.
	Del(ctx context.Context, key string) error
	// DelPrefix removes every key whose name starts with prefix. The redis
	// adapter implements this with a cursor-paged SCAN MATCH "<prefix>*" +
	// batched UNLINK; the test stub iterates its map.
	DelPrefix(ctx context.Context, prefix string) error
}

// Loader fetches a value from the origin on a full cache miss.
type Loader[V any] func(ctx context.Context) (V, error)

type flightKey struct {
	key    string
	epoch  uint64
	fenced bool
	load   bool // Ordinary misses and mismatched warm waiters must share a flight that always returns bytes.
}

// warmValue preserves the leader's exact view type even when a waiter accepts any dynamic value.
type warmValue[V any] struct{ value V }

// flightResult holds either the stored bytes or, with raw nil, the L1 entry that ended the flight.
type flightResult struct {
	raw  []byte
	warm any
}

const l2StripeCount = 64

// pendingWrite fits in a fixed array without allocation because stripe locks admit one key writer per stripe.
type pendingWrite struct {
	key           string
	active, dirty bool
}

// TwoTier is the untyped two-tier cache. It is created by the fx module and
// shared across the app; callers obtain a type-safe view via [Typed].
//
// A nil *TwoTier is a valid disabled cache (see package doc).
type TwoTier struct {
	l1               *memory.Cache
	l2               l2
	l1Only           bool
	logger           *slog.Logger
	l1TTL            time.Duration
	l2TTL            time.Duration
	l2Timeout        time.Duration
	l2Order          [l2StripeCount]sync.Mutex
	l2Prefix         sync.RWMutex
	l2FillGate       sync.RWMutex
	mutation         sync.RWMutex
	epoch            uint64
	l2Pending        [l2StripeCount]pendingWrite
	prefixPending    pendingWrite // The exclusive prefix gate admits one prefix delete at a time.
	group            *singleflight.Group[flightKey, flightResult]
	origin           string
	broadcaster      Broadcaster
	broadcastTimeout time.Duration
}

// Typed is a type-safe view over a [TwoTier] with a key prefix. Multiple typed
// views can share one TwoTier without colliding. V is the stored value type.
//
// A view built from a nil *TwoTier is itself a disabled no-op view.
type Typed[V any] struct {
	tt     *TwoTier
	prefix string
}

// NewTyped returns a typed view over tt with the given key prefix. tt may be
// nil, in which case the view is a no-op (Get always calls the loader).
func NewTyped[V any](tt *TwoTier, prefix string) *Typed[V] {
	return &Typed[V]{tt: tt, prefix: prefix}
}

func (t *Typed[V]) key(k string) string {
	return t.prefix + ":" + k
}

// Get returns the value for k, reading through L1 → L2 → loader. The first
// tier that has it wins and back-fills the faster tiers it skipped.
// Concurrent unfenced misses for the same key and epoch share one load, and
// each decodes the stored bytes as its own type. If a second L1 check inside
// that shared call finds a value instead, only waiting views of the same type
// reuse it. Views of other types go on to load.
// The load fills L1 before releasing waiters unless a concurrent write
// superseded or fenced the fill, or decoding as the leader's type failed.
// Views sharing a prefix fill L1 with the load leader's type. A later load can replace it with a different type.
//
// Each Get fenced by a pending shared-L2 write reads L2 on its own. A decodable
// hit wins. An L2 error uses the current warm L1 entry when present. An L2 miss,
// corrupt value, or error with no warm entry falls through to the loader.
// Fenced Gets share loader calls for the same key and epoch and write neither tier.
//
// On a disabled (nil) cache, Get calls loader directly and caches nothing.
func (t *Typed[V]) Get(ctx context.Context, k string, loader Loader[V]) (V, error) {
	if t.tt == nil {
		return loader(ctx)
	}
	key := t.key(k)

	snapshot := t.l1Snapshot(key)
	if snapshot.fenced {
		return t.getFenced(ctx, key, snapshot, loader)
	}
	if snapshot.ok {
		return snapshot.cached, nil
	}

	return t.getAfterMiss(ctx, key, snapshot.epoch, loader)
}

// getAfterMiss keeps callers from different mutation epochs in separate flights.
func (t *Typed[V]) getAfterMiss(ctx context.Context, key string, epoch uint64, loader Loader[V]) (V, error) {
	flight := flightKey{key: key, epoch: epoch}
	result, _, err := t.tt.group.Do(ctx, flight, func(flightCtx context.Context) (flightResult, error) {
		// Another flight may have filled L1 between the miss and this flight.
		current := t.l1Snapshot(key)
		if current.ok && current.epoch == epoch && !current.fenced {
			return flightResult{warm: warmValue[V]{current.cached}}, nil
		}
		return t.loadFlight(flightCtx, key, epoch, loader)
	})
	if err == nil && result.raw == nil {
		if warm, ok := result.warm.(warmValue[V]); ok {
			return warm.value, nil
		}
		// The leader's type may lack fields of V, so only a flight that carries the stored bytes can answer.
		result, err = t.loadFlight(ctx, key, epoch, loader)
	}
	if err != nil {
		var zero V
		return zero, fmt.Errorf("cache/twotier: get %q: %w", key, err)
	}
	return decodeLoadedValue[V](result.raw)
}

// loadFlight fills L1 before releasing waiters from either path.
func (t *Typed[V]) loadFlight(ctx context.Context, key string, epoch uint64, loader Loader[V]) (flightResult, error) {
	flight := flightKey{key: key, epoch: epoch, load: true}
	result, _, err := t.tt.group.Do(ctx, flight, func(flightCtx context.Context) (flightResult, error) {
		raw, value, loadErr := t.load(flightCtx, key, epoch, loader)
		if loadErr != nil {
			return flightResult{}, loadErr
		}
		if value != nil {
			t.setL1IfCurrent(key, *value, epoch)
		}
		return flightResult{raw: raw}, nil
	})
	return result, err //nolint:wrapcheck // getAfterMiss adds the key once for both flights.
}

type l1ReadSnapshot[V any] struct {
	cached V
	epoch  uint64
	ok     bool
	fenced bool
}

// l1Snapshot captures the epoch, pending fence, and typed L1 entry together so an unfenced Get acts on one consistent view.
func (t *Typed[V]) l1Snapshot(key string) l1ReadSnapshot[V] {
	t.tt.mutation.RLock()
	defer t.tt.mutation.RUnlock()
	snapshot := l1ReadSnapshot[V]{epoch: t.tt.epoch, fenced: !t.tt.l1Only && t.tt.fillFenced(key)}
	snapshot.cached, snapshot.ok = t.l1Value(key)
	return snapshot
}

// l1Value reads the typed L1 entry; the caller holds mutation.
func (t *Typed[V]) l1Value(key string) (V, bool) {
	raw, found := t.tt.l1.GetIfPresent(key)
	if !found {
		var zero V
		return zero, false
	}
	value, ok := raw.(V)
	return value, ok
}

// currentL1 rereads L1 after a fenced L2 error so a write committed during the read wins over the snapshot.
func (t *Typed[V]) currentL1(key string) (V, bool) {
	t.tt.mutation.RLock()
	defer t.tt.mutation.RUnlock()
	return t.l1Value(key)
}

// getFenced reads L2 outside singleflight so a pending write can be observed ahead of an older flight.
func (t *Typed[V]) getFenced(ctx context.Context, key string, snapshot l1ReadSnapshot[V], loader Loader[V]) (V, error) {
	raw, ok, err := t.tt.getL2(ctx, key)
	if err != nil {
		t.tt.logger.WarnContext(ctx, "cache/twotier: fenced L2 get failed", slog.String("key", key), slog.Any("error", err))
		if cached, warm := t.currentL1(key); warm {
			return cached, nil
		}
	} else if ok {
		var cached V
		if decodeErr := json.Unmarshal(raw, &cached); decodeErr == nil {
			return cached, nil
		}
		t.tt.logger.WarnContext(ctx, "cache/twotier: corrupt fenced L2 value, falling through", slog.String("key", key))
	}
	return t.loadFenced(ctx, key, snapshot.epoch, loader)
}

// loadFenced shares origin work without letting a fenced Get back-fill either tier.
func (t *Typed[V]) loadFenced(ctx context.Context, key string, epoch uint64, loader Loader[V]) (V, error) {
	flight := flightKey{key: key, epoch: epoch, fenced: true}
	result, _, err := t.tt.group.Do(ctx, flight, func(ctx context.Context) (flightResult, error) {
		raw, loadErr := encodeLoadedValue(ctx, loader)
		return flightResult{raw: raw}, loadErr
	})
	if err != nil {
		var zero V
		return zero, fmt.Errorf("cache/twotier: get %q: %w", key, err)
	}
	return decodeLoadedValue[V](result.raw)
}

// decodeLoadedValue restores the typed value returned by a shared flight.
func decodeLoadedValue[V any](raw []byte) (V, error) {
	var value V
	if err := json.Unmarshal(raw, &value); err != nil {
		var zero V
		return zero, fmt.Errorf("cache/twotier: decode loaded value: %w", err)
	}
	return value, nil
}

func (t *Typed[V]) setL1(key string, value V) {
	t.tt.l1.Set(key, value)
	if t.tt.l1TTL > 0 {
		t.tt.l1.SetExpiresAfter(key, t.tt.l1TTL)
	}
}

// setL1IfCurrent evicts a shared-L2 fenced key like an L1 TTL or capacity eviction at that instant, even after a newer L1 commit or if the pending write fails.
// After either eviction, each separate Get flight reads L2 until L1 refills. A covering pending write evicts again. Without a fence, a changed epoch skips the install.
// With no covering pending write and the epoch unchanged since the Get's miss, an L2 hit can fill L1 and a loader after L2 expiry can fill both tiers, even with a value older than the last successful Set.
func (t *Typed[V]) setL1IfCurrent(key string, value V, epoch uint64) {
	t.tt.mutation.Lock()
	defer t.tt.mutation.Unlock()
	if !t.tt.l1Only && t.tt.fillFenced(key) {
		t.tt.l1.Invalidate(key)
		return
	}
	if t.tt.epoch == epoch {
		t.setL1(key, value)
	}
}

// fillFenced reports whether a pending write covers the key while the caller holds mutation.
func (t *TwoTier) fillFenced(key string) bool {
	pending := t.l2Pending[l2StripeIndex(key)]
	prefix := t.prefixPending
	return (pending.active && pending.key == key) || (prefix.active && strings.HasPrefix(key, prefix.key))
}

// load keeps an independent decode for L1 so each waiter can decode the shared bytes as its own type.
func (t *Typed[V]) load(ctx context.Context, key string, epoch uint64, loader Loader[V]) ([]byte, *V, error) {
	if raw, ok, err := t.tt.getL2(ctx, key); err != nil {
		t.tt.logger.WarnContext(ctx, "cache/twotier: L2 get failed, falling through", slog.Any("error", err))
	} else if ok {
		var cached V
		if decodeErr := json.Unmarshal(raw, &cached); decodeErr == nil {
			return raw, &cached, nil
		}
		t.tt.logger.WarnContext(ctx, "cache/twotier: corrupt L2 value, falling through",
			slog.String("key", key))
		if deleteErr := t.tt.deleteL2IfCurrent(ctx, key, epoch); deleteErr != nil {
			t.tt.logger.WarnContext(ctx, "cache/twotier: delete corrupt L2 value",
				slog.String("key", key), slog.Any("error", deleteErr))
		}
	}

	raw, err := encodeLoadedValue(ctx, loader)
	if err != nil {
		return nil, nil, err
	}
	if serr := t.tt.setL2IfCurrent(ctx, key, raw, epoch); serr != nil {
		t.tt.logger.WarnContext(ctx, "cache/twotier: L2 set failed", slog.Any("error", serr))
	}
	var value V
	if decodeErr := json.Unmarshal(raw, &value); decodeErr == nil {
		return raw, &value, nil
	}
	// Other views may still decode the bytes even if the leader cannot populate L1.
	return raw, nil, nil
}

// encodeLoadedValue carries the loader result between typed callers in a flight.
func encodeLoadedValue[V any](ctx context.Context, loader Loader[V]) ([]byte, error) {
	value, err := loader(ctx)
	if err != nil {
		return nil, fmt.Errorf("loader: %w", err)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("cache/twotier: encode loaded value: %w", err)
	}
	return raw, nil
}

// l2StripeIndex uses FNV-1a over the composed key to select a stripe without allocating.
func l2StripeIndex(key string) int {
	const offset64 uint64 = 14695981039346656037
	const prime64 uint64 = 1099511628211
	hash := offset64
	for i := range len(key) {
		hash ^= uint64(key[i])
		hash *= prime64
	}
	return int(hash % l2StripeCount)
}

// lockL2Key keeps each key's L2 writes ordered with same-key writes and prefix deletes.
func (t *TwoTier) lockL2Key(stripe int) func() {
	t.l2Prefix.RLock()
	lock := &t.l2Order[stripe]
	lock.Lock()
	return func() {
		lock.Unlock()
		t.l2Prefix.RUnlock()
	}
}

// lockL2Fill keeps peer notices behind the epoch check and L2 write of a fill or repair.
func (t *TwoTier) lockL2Fill() func() {
	t.l2FillGate.RLock()
	return t.l2FillGate.RUnlock
}

// waitForL2Fills drains L2 fills and repairs that passed their epoch check before the local commit.
func (t *TwoTier) waitForL2Fills() {
	t.l2FillGate.Lock()
	defer t.l2FillGate.Unlock()
}

// lockInvalidationFill makes key and prefix notices wait for in-flight L2 fills and repairs across all stripes.
func (t *TwoTier) lockInvalidationFill(inv Invalidation) func() {
	switch inv.Kind {
	case InvalidationKey, InvalidationPrefix:
		t.l2FillGate.Lock()
		return t.l2FillGate.Unlock
	default:
		return func() {}
	}
}

// beginPendingWrite fences L1 fills without holding mutation during L2 I/O.
func (t *TwoTier) beginPendingWrite(pending *pendingWrite, key string) {
	t.mutation.Lock()
	*pending = pendingWrite{key: key, active: true}
	t.mutation.Unlock()
}

// clearPendingWrite removes the fence when a panic or Goexit interrupts the L2 commit.
func (t *TwoTier) clearPendingWrite(pending *pendingWrite) {
	t.mutation.Lock()
	*pending = pendingWrite{}
	t.mutation.Unlock()
}

// isCurrentEpoch checks the fence without holding mutation during L2 I/O.
func (t *TwoTier) isCurrentEpoch(epoch uint64) bool {
	t.mutation.RLock()
	defer t.mutation.RUnlock()
	return t.epoch == epoch
}

// getL2 bounds the wait for one L2 read reply in Get; the Redis client's pipeline admission stays outside the bound.
func (t *TwoTier) getL2(ctx context.Context, key string) ([]byte, bool, error) {
	l2Ctx, cancel := context.WithTimeout(ctx, t.l2Timeout)
	defer cancel()
	raw, ok, err := t.l2.Get(l2Ctx, key)
	if err != nil {
		return nil, false, fmt.Errorf("cache/twotier: L2 get: %w", err)
	}
	return raw, ok, nil
}

// setL2IfCurrent fences loader fills superseded before they acquire the write locks.
// The local write barrier orders this fill before a successful local write returns, and peers can see the L2 change while the barrier waits.
// It waits under the caller context: a shorter bound would release the gate while Redis may still run the queued SET.
func (t *TwoTier) setL2IfCurrent(ctx context.Context, key string, raw []byte, epoch uint64) error {
	stripe := l2StripeIndex(key)
	defer t.lockL2Key(stripe)()
	defer t.lockL2Fill()()
	if !t.isCurrentEpoch(epoch) {
		return nil
	}
	if err := t.l2.Set(ctx, key, raw, t.l2TTL); err != nil {
		return fmt.Errorf("cache/twotier: set current L2 value: %w", err)
	}
	return nil
}

// deleteL2IfCurrent prevents corruption repair from deleting a superseding write; it waits under the caller context like setL2IfCurrent.
func (t *TwoTier) deleteL2IfCurrent(ctx context.Context, key string, epoch uint64) error {
	stripe := l2StripeIndex(key)
	defer t.lockL2Key(stripe)()
	defer t.lockL2Fill()()
	if !t.isCurrentEpoch(epoch) {
		return nil
	}
	if err := t.l2.Del(ctx, key); err != nil {
		return fmt.Errorf("cache/twotier: delete current L2 value: %w", err)
	}
	return nil
}

// Set writes v to L2 and tells peers to evict k. An L1-only cache always
// publishes v to L1. With shared L2, Set publishes v to L1 unless a peer notice
// for k or a prefix covering k arrives during the write. A disabled cache is a
// no-op. An error wrapping [ErrBroadcast] means the local write succeeded but
// peers were not told. After committing, Set waits for older L2 fills and repairs before broadcasting.
func (t *Typed[V]) Set(ctx context.Context, k string, v V) error {
	if t.tt == nil {
		return nil
	}
	key := t.key(k)
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("cache/twotier: encode value: %w", err)
	}
	if err := t.setBoth(ctx, key, raw, v); err != nil {
		return err
	}
	t.tt.waitForL2Fills()
	return t.tt.broadcast(ctx, InvalidationKey, key)
}

// setBoth advances the epoch and updates L1 only after L2 accepts the write.
func (t *Typed[V]) setBoth(ctx context.Context, key string, raw []byte, value V) error {
	stripe := l2StripeIndex(key)
	unlock := t.tt.lockL2Key(stripe)
	defer unlock()
	pending := &t.tt.l2Pending[stripe]
	committed := false
	t.tt.beginPendingWrite(pending, key)
	defer func() {
		if !committed {
			t.tt.clearPendingWrite(pending)
		}
	}()
	err := t.tt.l2.Set(ctx, key, raw, t.tt.l2TTL)
	t.tt.mutation.Lock()
	defer t.tt.mutation.Unlock()
	dirty := pending.dirty
	*pending = pendingWrite{}
	committed = true
	if err != nil {
		return fmt.Errorf("cache/twotier: L2 set: %w", err)
	}
	t.tt.epoch++
	// L1-only caches have no newer L2 value to read after a peer notice.
	if t.tt.l1Only || !dirty {
		t.setL1(key, value)
	} else {
		t.tt.l1.Invalidate(key)
	}
	return nil
}

// Delete removes k from both tiers and tells peers to evict it. On a disabled
// cache it is a no-op. An error wrapping [ErrBroadcast] means k is gone
// locally but peers were not told. After committing, Delete waits for older L2 fills and repairs before broadcasting.
func (t *Typed[V]) Delete(ctx context.Context, k string) error {
	if t.tt == nil {
		return nil
	}
	key := t.key(k)
	if err := t.tt.deleteBoth(ctx, key); err != nil {
		return err
	}
	t.tt.waitForL2Fills()
	return t.tt.broadcast(ctx, InvalidationKey, key)
}

// deleteBoth fences fills during L2 deletion and evicts L1 on success. A fenced fill can evict L1 during the write via [Typed.setL1IfCurrent].
func (t *TwoTier) deleteBoth(ctx context.Context, key string) error {
	stripe := l2StripeIndex(key)
	unlock := t.lockL2Key(stripe)
	defer unlock()
	pending := &t.l2Pending[stripe]
	committed := false
	t.beginPendingWrite(pending, key)
	defer func() {
		if !committed {
			t.clearPendingWrite(pending)
		}
	}()
	err := t.l2.Del(ctx, key)
	t.mutation.Lock()
	defer t.mutation.Unlock()
	*pending = pendingWrite{}
	committed = true
	if err != nil {
		return fmt.Errorf("cache/twotier: L2 delete: %w", err)
	}
	t.epoch++
	t.l1.Invalidate(key)
	return nil
}

// InvalidatePrefix evicts every entry under this view whose user key starts
// with prefix, from both tiers. The view's own key prefix is composed in
// exactly as Get/Set/Delete do (t.key), so passing "" clears the whole view.
//
// L1 has no native prefix delete: otter is scanned via Keys() and matching
// entries are Invalidated one by one. L2 is cleared by the adapter's prefix
// delete (SCAN MATCH + UNLINK on Redis). On a disabled cache it is a no-op.
func (t *Typed[V]) InvalidatePrefix(ctx context.Context, prefix string) error {
	if t.tt == nil {
		return nil
	}
	return t.tt.InvalidatePrefix(ctx, t.key(prefix))
}

// InvalidatePrefix evicts every entry whose composed key starts with prefix,
// from both tiers. It takes already-composed keys (no view prefix is added);
// the typed [Typed.InvalidatePrefix] is the per-view wrapper. A nil *TwoTier
// is a no-op.
//
// L1 (otter) is scanned via Keys() because it has no native prefix delete;
// matching keys are Invalidated individually and forgotten from singleflight.
// L2 prefix eviction is delegated to the [l2] adapter. Peers are told to
// evict the prefix; an error wrapping [ErrBroadcast] means they were not.
// After committing, InvalidatePrefix waits for older L2 fills and repairs before broadcasting.
func (t *TwoTier) InvalidatePrefix(ctx context.Context, prefix string) error {
	if t == nil {
		return nil
	}
	if err := t.invalidatePrefixBoth(ctx, prefix); err != nil {
		return err
	}
	t.waitForL2Fills()
	return t.broadcast(ctx, InvalidationPrefix, prefix)
}

// invalidatePrefixBoth fences matching fills during L2 deletion and evicts matching L1 entries on success. A fenced fill can evict its key during the write via [Typed.setL1IfCurrent].
func (t *TwoTier) invalidatePrefixBoth(ctx context.Context, prefix string) error {
	// A refused prefix delete must not fence fills.
	if prefix == "" {
		return fmt.Errorf("cache/twotier: L2 invalidate prefix %q: %w", prefix, errEmptyPrefix)
	}
	t.l2Prefix.Lock()
	defer t.l2Prefix.Unlock()
	committed := false
	t.beginPendingWrite(&t.prefixPending, prefix)
	defer func() {
		if !committed {
			t.clearPendingWrite(&t.prefixPending)
		}
	}()
	err := t.l2.DelPrefix(ctx, prefix)
	t.mutation.Lock()
	defer t.mutation.Unlock()
	t.prefixPending = pendingWrite{}
	committed = true
	if err != nil {
		return fmt.Errorf("cache/twotier: L2 invalidate prefix %q: %w", prefix, err)
	}
	t.epoch++
	t.evictL1Prefix(prefix)
	return nil
}

// evictL1Prefix drops every string L1 key under prefix; callers hold mutation.
func (t *TwoTier) evictL1Prefix(prefix string) {
	for rawKey := range t.l1.Keys() {
		key, ok := rawKey.(string)
		if !ok {
			continue
		}
		if strings.HasPrefix(key, prefix) {
			t.l1.Invalidate(key)
		}
	}
}

// broadcast tells peers about one local mutation, bounded by broadcastTimeout.
func (t *TwoTier) broadcast(ctx context.Context, kind InvalidationKind, key string) error {
	if t.broadcaster == nil {
		return nil
	}
	sendCtx, cancel := context.WithTimeout(ctx, t.broadcastTimeout)
	defer cancel()
	if err := t.broadcaster.Broadcast(sendCtx, Invalidation{Origin: t.origin, Kind: kind, Key: key}); err != nil {
		return fmt.Errorf("%w: %s %q: %w", ErrBroadcast, kind, key, err)
	}
	return nil
}

// Listen subscribes to peer invalidations and returns the func that stops
// it. Without a [Broadcaster], or on a nil *TwoTier, it is a no-op. The fx
// module calls it on start.
func (t *TwoTier) Listen() (stop func()) {
	if t == nil || t.broadcaster == nil {
		return func() {}
	}
	return t.broadcaster.Subscribe(t.applyInvalidation)
}

// applyInvalidation evicts a peer's mutation from L1 and fences in-flight
// loads; L2 already holds the peer's write.
func (t *TwoTier) applyInvalidation(inv Invalidation) {
	if inv.Origin == t.origin {
		return
	}
	defer t.lockInvalidationFill(inv)()
	t.mutation.Lock()
	defer t.mutation.Unlock()
	switch inv.Kind {
	case InvalidationKey:
		t.epoch++
		pending := &t.l2Pending[l2StripeIndex(inv.Key)]
		if pending.active && pending.key == inv.Key {
			pending.dirty = true
		}
		t.l1.Invalidate(inv.Key)
	case InvalidationPrefix:
		t.epoch++
		for i := range l2StripeCount {
			pending := &t.l2Pending[i]
			if pending.active && strings.HasPrefix(pending.key, inv.Key) {
				pending.dirty = true
			}
		}
		t.evictL1Prefix(inv.Key)
	default:
		t.logger.Warn("cache/twotier: ignore unknown invalidation kind", slog.String("kind", string(inv.Kind)))
	}
}
