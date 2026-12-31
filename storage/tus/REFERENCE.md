<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Reference — storage/tus/

## API

```go
type Handler struct{ /* ... */ }
func (h *Handler) Mount(r chi.Router)
func (h *Handler) BasePath() string
func (h *Handler) OnComplete(
    id string,
    fn func(context.Context, CompletedUpload) error,
) error

type CompletedUpload struct {
    ID, Key string
    Size int64
    MetaData map[string]string
}
```

framework never grabs router — app mounts handler so its own
middleware (auth, ratelimit) wraps tus routes.

## Wiring

```go
fx.New(
    golusoris.Core,
    storage.Module,
    tus.Module,   // provides *tus.Handler
    fx.Invoke(func(r chi.Router, h *tus.Handler) { h.Mount(r) }),
)
```

Requires `storage.Bucket`, `*slog.Logger`, `clock.Clock`, `*config.Config`.
Config keys live under `storage.tus` prefix (`enabled`, `base_path`,
`max_size`, `key_prefix`, `replica_tag`, `scratch`, `scratch_dir`, `upload_expiry`,
`expiry_sweep_interval`, `disable_*` flags, tusd timeouts).
`max_size` defaults to a finite 5 GiB and must be positive.
`scratch` accepts only `local`; empty or unknown values fail construction.
Empty `scratch_dir`: private process temp root per Handler; removed on shutdown.
Persistent restart recovery: configure app-unique `scratch_dir`; never share
between applications.

`enabled: false`: inert handler. `Mount`: no routes. direct `ServeHTTP`: 404.

`OnStart`: one bounded worker. Drains tusd notifications. Retries durable
completion receipts. Sweeps expired scratch each `expiry_sweep_interval`.
`OnStop`: cancel, join, final best-effort expiry sweep. Join timeout returns
context error and leaves scratch open; active callback retains shared state.
Join timeout error + warn log name worker step (`list completions`, `complete upload <id>`,
`sweep expired uploads`, `wait for work`): stuck call visible in CI output (#736).

## Migration and maintenance

- Migration: replace `OnComplete(fn)` with `OnComplete("stable.id.v1", fn)` and
 handle registration error. Versioned receipts reject pre-version state; drain
 old completion receipts before upgrade.
- Maintenance walks at most 256 directory entries per call and carries an
  advancing cursor across ticks; shutdown closes retained directory handles.
  Resumed cursor hitting directory end restarts once in same call: entries
  created after previous pass seen next tick, no empty pass.
