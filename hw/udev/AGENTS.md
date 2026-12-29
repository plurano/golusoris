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

`NewMonitor` forwards udev events onto buffered channel (cap 64) until
`ctx` cancel or go-udev event loop failure. Linux + CGO: nil `ctx` -> error;
canceled `ctx` -> closed stream, no netlink socket.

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
- After `Events()` closes, drain both go-udev channels until devices close
  or 2 s idle. Each device or error restarts idle timer. Sender checks
  cancellation at next epoll wake (1 s), only once queue empty. No
  total limit: endless event storm keeps forwarder draining. Sender silent
  over 2 s, then sending, still blocks inside go-udev.
