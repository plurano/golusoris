<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Reference — cache/twotier/

## Usage

```go
// Wire (provides *twotier.TwoTier):
fx.New(
    golusoris.Core,
    golusoris.CacheMemory, // *memory.Cache  (L1)
    golusoris.CacheRedis,  // rueidis.Client (L2)
    golusoris.CacheTwoTier,
)

// Get a typed view and read through it:
func NewUserService(tt *twotier.TwoTier) *UserService {
    users := twotier.NewTyped[*User](tt, "user")
    return &UserService{cache: users}
}

func (s *UserService) Load(ctx context.Context, id string) (*User, error) {
    return s.cache.Get(ctx, id, func(ctx context.Context) (*User, error) {
        return s.db.LoadUser(ctx, id) // origin; runs once on a full miss
    })
}
```

## Key API

| Symbol | Purpose |
| --- | --- |
| `twotier.Module` | fx module — provides `*twotier.TwoTier`; starts `Listen` on fx start |
| `twotier.New(l1, opts, logger, ...Option)` | constructor; `WithRedis(client)` for `l2 = redis`, `WithBroadcaster(b)` for invalidation |
| `Broadcaster` / `NewBusBroadcaster(bus, topic, logger)` | invalidation channel; bus adapter over `realtime/pubsub` (`pubsub/redis` reuses L2 server) |
| `(*TwoTier).Listen()` | subscribe to peer notices; returns stop func |
| `ErrBroadcast` | wraps failed broadcast; local tiers already changed |
| `twotier.NewTyped[V](tt, prefix)` | Type-safe view with a key prefix |
| `Typed.Get(ctx, k, loader)` | Read-through L1 → L2 → loader; back-fills tiers |
| `Typed.Set(ctx, k, v)` | Write-through to both tiers |
| `Typed.Delete(ctx, k)` | Removes from both tiers |
| `Typed.InvalidatePrefix(ctx, prefix)` | Bulk-evicts every key under the view + `prefix` from both tiers (`""` clears the whole view) |
| `(*TwoTier).InvalidatePrefix(ctx, prefix)` | Same, but takes an already-composed key prefix (no view prefix added) |
