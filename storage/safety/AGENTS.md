<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — storage/safety/

Hardens user uploads before they reach `storage.Bucket`. Four independent
concerns, **security-critical (85% coverage gate)**:

1. **Metadata stripping** — drops EXIF/GPS/XMP/text chunks by re-encoding  raster image through stdlib (`image/jpeg`, `image/png`, `image/gif`). No dep.
2. **SSRF-guarded fetch-by-URL** — `code.dny.dev/ssrf` validates resolved IP
 at dial time. scheme + host allowlists re-run every redirect hop.
3. **Path-traversal-safe object keys** — pure stdlib lexical validation.
4. **Magic-byte content-type detection** — `h2non/filetype` sniffs real
 type from content, with declared-vs-sniffed mismatch check callers can
 run against client-supplied `Content-Type`.

`Stripper` + `Fetcher` are fx-provided; `CleanKey` / `MustBeLocal` / `Detect` /
`DetectBytes` / `CheckDeclaredType` are pure package functions (also used by
local storage backend).

## Notes

- **Deny-by-default media types.** Strip accepts only `image/jpeg|jpg|png|gif`.
 SVG/PDF/Office are never "stripped" — reject by content-type upstream (SVG is
 XSS/SSRF vector and must never be served inline). WEBP/AVIF/TIFF need
 govips (CGO) and are out of scope.
- **Decode-bomb guards run first.** `max_bytes` bounds encoded buffering.
 `image.DecodeConfig` + division-safe `max_pixels` runs before full decode.
- **Strip cancellation starts before source access.** Pre-canceled requests read
  zero bytes; bounded phase-one buffering polls context before and after every
  source read.
- **`Fetcher` is only sanctioned URL-fetch entry point.** default
 `http.Client` elsewhere bypasses SSRF guard. `allow_private=true` disables
 guard for trusted internal fetches and logs warning.
- **`Detect`'s read bound is always enforced.** Unlike `CleanKey`'s optional
 `maxLen` (0 = unbounded), `maxHeaderBytes <= 0` falls back to fixed 8192
 default rather than disabling cap — arbitrary `io.Reader` must never
 be drained without scalar bound (HISS-02). short read (source has
 fewer bytes than bound) is not error; only zero bytes is
 (`ErrEmptyInput`).
- Fetch errors pass through `requesterr.Redact` (presigned query signature); `ErrBlockedAddress` names `req.URL.Hostname()` only.

Full API, config and notes: [REFERENCE.md](REFERENCE.md). Read it before changing this package.
