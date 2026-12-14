<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — hw/udev/

Linux device-event monitoring over libudev (via jochenvg/go-udev, CGO).
Stateless utility — **no fx wiring**. Own go.mod sub-module; import directly:
`github.com/golusoris/golusoris/hw/udev`.

## API

```go
mon, err := udev.NewMonitor(ctx)     // starts a netlink monitor
for ev := range mon.Events() {       // ev: Action, Subsystem, DevNode, Properties
    slog.Info("device", "action", ev.Action, "subsystem", ev.Subsystem)
}
```

`NewMonitor` spawns goroutine that forwards udev events onto buffered channel
(cap 64); closes channel on `ctx` cancel or go-udev event loop failure.

## Why jochenvg/go-udev

Idiomatic Go binding over libudev's netlink monitor with context-aware
`DeviceChan` — channel maps directly onto `Events()`.

## Notes

- Linux-only CGO (libudev headers required to build) — hence separate go.mod.
- Public API remains buildable elsewhere; `NewMonitor` returns
 `ErrUnsupported` on non-Linux targets or without CGO.
- Channel buffer 64; slow consumer back-pressures forwarding
 goroutine. Drain `Events()` promptly.
- go-udev epoll failure ends monitor: go-udev sends one error, closes both
  channels; `Events()` closes, error not surfaced.
- After stop, goroutine drains go-udev device and error channels (max 1024
  receives): go-udev sender ignores `ctx` while sending, exits at next epoll
  wake (1 s). Burst past 1024 devices after cancel still blocks go-udev
  sender; full fix needs ctx-aware send inside go-udev.
