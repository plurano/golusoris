<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — media/game/

Thin wrapper over Ebitengine for 2D games and interactive apps. Direct-import —
**no fx wiring**; this is windowed game loop, not server component.

## API

```go
type MyGame struct{}
func (g *MyGame) Update() error                  { return nil }
func (g *MyGame) Draw(screen *game.Image)        { /* draw */ }
func (g *MyGame) Layout(ow, oh int) (int, int)   { return 320, 240 }

err := game.Run(&MyGame{}, game.Options{Title: "Hello", Width: 320, Height: 240})
img := game.NewImage(64, 64) // off-screen *ebiten.Image
```

`game.Game` and `game.Image` are aliases for `ebiten.Game` / `ebiten.Image`.
`Options` defaults: Width 640, Height 480, Title "golusoris game"; also
`WindowScale`, `Fullscreen`, `VSync`.

## Why Ebitengine

- dominant pure-Go 2D game library — simple `Update`/`Draw`/`Layout` contract,
 cross-platform windowing/audio behind one façade.

## Notes

- **CGO-gated, own go.mod sub-module.** Pulls audio/video drivers and platform
 windowing libs; needs display. Import directly:
 `github.com/plurano/golusoris/media/game`.
- `game.Run` blocks until window closes — own main goroutine; do not call
 it from fx lifecycle hook.
