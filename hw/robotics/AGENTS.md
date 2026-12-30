<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — hw/robotics/

Thin wrapper over gobot for orchestrating robotic platforms (Arduino, Raspberry
Pi, drones). Stateless utility — **no fx wiring**. Own go.mod sub-module; import
directly: `github.com/golusoris/golusoris/hw/robotics`.

## API

```go
master := robotics.NewMaster()                 // owns a gobot.Robots collection
master.AddRobot(robotics.NewRobot("name", workFn))
return master.Start()                         // stops robots on os.Interrupt

// re-exports so callers need no direct gobot import:
type Robot = gobot.Robot
type Connection = gobot.Connection
type Device = gobot.Device
```

## Why gobot.io/x/gobot/v2

Single API across many hardware adapters (Firmata, GPIO, drone SDKs). `Master` owns interrupt subscription. Startup failure -> stop started robots only; failing robot untouched (gobot behaviour), its connected connections stay open. Why: gobot adaptors fault in Finalize after failed Connect; recovering faults corrupts Windows heap (golang/go#81238).

## Notes

- Separate go.mod because gobot pulls CGO adapters for each hardware platform.
- `Master.Start` blocks until os.Interrupt -> app with other work -> own goroutine.
- `NewRobot` wires empty connection/device set; add hardware via  re-exported `gobot.Connection` / `gobot.Device` types directly.
