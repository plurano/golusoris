<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Reference — pdf/

## Generation (`pdf`)

| Symbol | Purpose |
| --- | --- |
| `pdf.NewRendererContext(ctx, Options)` | start persistent Chrome bound to `ctx`; return `*Renderer` |
| `Renderer.RenderURL(ctx, url, RenderOptions)` | navigate + print → PDF bytes |
| `Renderer.RenderHTML(ctx, html, RenderOptions)` | render HTML data URL |
| `Renderer.Close()` | kill the browser process |
| `pdf.Options` | `Timeout`, `LaunchTimeout`, `NoSandbox`, `DisableGPU`, `ChromePath` |
| `pdf.RenderOptions` | layout, scale, background, margins, paper |

```go
r, err := pdf.NewRendererContext(ctx, pdf.Options{Timeout: 30 * time.Second})
if err != nil { return err }
defer r.Close()
opts := pdf.RenderOptions{PrintBackground: true}
data, err := r.RenderHTML(ctx, "<h1>Invoice</h1>", opts)
```

## Parsing (`pdf/parse`)

```go
info, err := parse.Info(ctx, r, "report.pdf")
err = parse.Validate(ctx, r)
err = parse.Merge(ctx, []string{"a.pdf", "b.pdf"}, "out.pdf")
```
