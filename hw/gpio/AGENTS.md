<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — hw/gpio/

GPIO, SPI, and I²C helpers over periph.io. Stateless utility — **no fx wiring**.
Own go.mod sub-module; import directly: `github.com/golusoris/golusoris/hw/gpio`.

## API

```go
gpio.Init()                          // run registered drivers — call once at startup

pin, err := gpio.OpenPin("GPIO17")   // by name
pin.High(); pin.Low(); pin.Read()

bus, err := gpio.OpenI2C(1)          // /dev/i2c-1
bus.Tx(0x48, write, read); bus.Close()

port, err := gpio.OpenSPI("/dev/spidev0.0")
conn, err := port.Connect(speedHz, mode, bits); port.Close()
```

## Why periph.io/x/conn

Pure-Go peripheral I/O (no cgo) with driver registry. Host detection
(Raspberry Pi, BeagleBone, etc.) needs host driver package, e.g.
`periph.io/x/host/v3`; this module imports none.

## Notes

- `Init` must run before any Open call; runs only drivers app registered.
 No driver registered: `Init` succeeds, every Open fails.
- Separate go.mod: keeps periph.io out of module graph of apps without
 peripheral hardware.
- Tests: periph fakes (`gpiotest`, `i2ctest`, `spitest`) registered in
 process-global registries; tests that register run serially.
- `OpenPin` opens for output; `Dir`/`Out`/`In` are exported for callers that
 branch on direction.
- Bus/port handles wrap closers — `Close` them; not safe for concurrent Tx.
