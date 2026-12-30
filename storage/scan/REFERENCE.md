<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Reference — storage/scan/

## Config (prefix `storage.scan`)

| Key | Default | Notes |
| --- | --- | --- |
| `backend` | `clamd` | `clamd` \| `noop` |
| `address` | `127.0.0.1:3310` | host:port (tcp) or socket path (unix) |
| `network` | `tcp` | `tcp` \| `unix` |
| `conn_timeout` | `5s` | dial timeout |
| `cmd_timeout` | `30s` | per-command (scans are slow) |
| `conn_retries` | `2` | dial retries on timeout |
| `conn_sleep` | `200ms` | between dial retries |
| `max_size` | `25MB` | client-side cap; mirror clamd `StreamMaxLength` |
| `fail_open` | `false` | **SECURITY**: false = fail-closed (scanner down ⇒ reject). Default MUST stay false. |
| `ping_on_start` | `true` | boot-time reachability probe via fx OnStart |

`max_size`: exact rational parser; KiB/MiB/GiB, 1024-based; bare number = bytes.
finite `int64` result required. overflow, NaN, infinity, positive sub-byte reject.
empty / explicit `0` = no client-side guard; clamd still enforces `StreamMaxLength`.

## Why baruwa-enterprise/clamd

- **Structured result**: `ScanReader(ctx, io.Reader) ([]*Response, error)` with
 `Response{Filename, Signature, Status, Raw}` — surfaces actual signature
 name (`Eicar-Test-Signature`), non-negotiable for audit in trust boundary.
- **ctx-first** on every method (cancellation/deadline flows from request).
- **~zero-dep** (stdlib + INSTREAM 4-byte BE framing handled for us); MPL-2.0
 (file-level copyleft, fine as unmodified import — see ADR-0008, REUSE.toml).
- Alternatives rejected: `lyimmi/go-clamd` (bool-only verdict, no signature),
 `dutchcoders/go-clamd` (unmaintained, no ctx), hand-rolled INSTREAM client
 (parsing-bug surface in trust boundary). Full rationale in ADR-0008.
