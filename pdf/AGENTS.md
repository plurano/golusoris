<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — pdf/

Two concerns, both in separate Go module
(`github.com/golusoris/golusoris/pdf`) to keep heavyweight deps out of core
build:

- **`pdf`** — *generates* PDFs from URL or raw HTML using headless Chrome via
 [chromedp](https://github.com/chromedp/chromedp).
- **`pdf/parse`** — *reads* text, metadata, and page info from existing PDFs
 using [pdfcpu](https://github.com/pdfcpu/pdfcpu) (pure-Go, no CGO).

No fx module — construct `Renderer` directly and `Close()` it.

## Generation (`pdf`)

Chrome/Chromium must be installed and discoverable via PATH, `CHROME_PATH`,
`CHROMIUM_PATH`, or `Options.ChromePath`. One browser process per `Renderer`,
reused across calls. Each render owns transient tab; concurrent calls stay
page-isolated. Caller cancellation or `Timeout` closes only its tab;
`Renderer.Close` cancels every active render and browser process.
Discovery precedence: `Options.ChromePath` > `CHROME_PATH` > `CHROMIUM_PATH` >
chromedp PATH lookup.

Start-up budget = `LaunchTimeout` (default: max of `Timeout`, 60s), apart from
per-render `Timeout`. Cold Chrome start reads ~250 MB before first tab answers;
slow CI disks need 15-25 s. Default pipe transport, no debugging port; launch
deadline cancels browser + allocator, waits for process cleanup. chromedp start
limit (30 s, pipe mode) off: `LaunchTimeout` sole bound. Launch error
carries last 4 KiB of Chrome output, or says Chrome printed nothing.
Spent `LaunchTimeout` -> fail without starting Chrome.

## Don't

- Don't add chromedp/pdfcpu to root module — keep them in this nested
 module so core stays light.
- Don't create `Renderer` per request — it spawns browser; build one,
 reuse it, `Close()` on shutdown.
- Don't render untrusted URLs/HTML without isolation — headless Chrome will
 fetch remote resources and execute JS (SSRF / resource-exhaustion risk). Run
 it sandboxed, on allowlist, off request path.
- Don't set `NoSandbox` outside locked-down container — it removes Chrome
 security boundary.

API table and examples: [REFERENCE.md](REFERENCE.md). Read before changing this package.
