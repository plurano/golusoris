<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Reference — httpx/extclient/

## Key API

| Symbol | Purpose |
| --- | --- |
| `extclient.New(opts, ...Option)` | Build a `*Client` for one host |
| `extclient.Get[T](ctx, c, path, hdrs)` | Decode cacheable GET JSON |
| `extclient.Post[T] / Put[T] / Delete[T]` | Send mutation; decode JSON |
| `extclient.WithCache(*memory.Cache)` | Attach pool for GET response caching |
| `extclient.WithLogger(*slog.Logger)` | Override transport logger |
| `extclient.Module` | fx module — provides `*Registry` |
| `Registry.Client(name)` | Look up a configured client by name |
| `extclient.APIError` / `ErrStatus` | Inspect non-2xx errors |

Generic helpers are package-level functions, not methods — Go has no type
params on methods, so `Client` stays non-generic and serves every response type.
