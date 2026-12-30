<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — ocr/

Extracts text from images using Tesseract via
[gosseract](https://github.com/otiai10/gosseract) (**CGO**). Separate Go module
(`github.com/plurano/golusoris/ocr`) so its CGO/system-dep weight doesn't
pull into core build.

Ships no-op stub by default: `NewReader` returns `ErrCGORequired` until real implementation is activated. There is no fx module — construct `Reader`
directly.

## Key API

| Symbol | Purpose |
| --- | --- |
| `ocr.NewReader(Options)` | build a `Reader` (stub until activated) |
| `ocr.Reader` | `Read(ctx, bytes)`, `ReadFile(ctx, path)`, `Close()` |
| `ocr.Options` | `Language` (`"eng"`, `"eng+fra"`), `TessdataPrefix`, `AllowList` |
| `ocr.ErrCGORequired` | returned when the CGO impl isn't compiled in |

## Activate the real implementation

```sh
# system deps (Debian/Ubuntu):
apt-get install libtesseract-dev tesseract-ocr-eng libleptonica-dev
# macOS: brew install tesseract

# 1. remove `//go:build ignore` from ocr/impl_gosseract.go
# 2. go get github.com/otiai10/gosseract/v2
# 3. go mod tidy
```

## Usage

```go
r, err := ocr.NewReader(ocr.Options{Language: "eng"})
if err != nil { return err } // ErrCGORequired if not activated
defer r.Close()
text, err := r.Read(ctx, imageBytes)
```

## Don't

- Don't add gosseract to root module — keep it in this nested module so
 core builds stay CGO-free.
- Don't share one `Reader` across goroutines — Tesseract client is stateful
 (it holds current image); make one per worker or guard with mutex.
- Don't forget `Close()` — client wraps native resources that leak otherwise.
- Don't OCR untrusted/huge images without bound — Tesseract is CPU-heavy; run
 it off request path (e.g. `jobs/` worker) with timeout.
