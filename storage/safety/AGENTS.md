<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — storage/safety/

Hardens user uploads before they reach `storage.Bucket`. Four independent concerns, **security-critical (85% coverage gate)**:

1. **Metadata stripping** — drops EXIF/GPS/XMP/text chunks by re-encoding  raster image through stdlib (`image/jpeg`, `image/png`, `image/gif`). No dep.
2. **SSRF-guarded fetch-by-URL** — `code.dny.dev/ssrf` validates resolved IP at dial time. scheme + host allowlists re-run every redirect hop.
3. **Path-traversal-safe object keys** — pure stdlib lexical validation.
4. **Magic-byte content-type detection** — `h2non/filetype` sniffs real type from content, with declared-vs-sniffed mismatch check callers can run against client-supplied `Content-Type`.

`Stripper` + `Fetcher` are fx-provided; `CleanKey` / `MustBeLocal` / `Detect` / `DetectBytes` / `CheckDeclaredType` are pure package functions (also used by local storage backend).

## Notes

- **Deny-by-default media types.** Strip accepts only `image/jpeg|jpg|png|gif`. SVG/PDF/Office are never "stripped" — reject by content-type upstream (SVG is XSS/SSRF vector and must never be served inline). WEBP/AVIF/TIFF need govips (CGO) and are out of scope.
- **Decode-bomb guards run first.** `max_bytes` bounds encoded buffering. `image.DecodeConfig` + division-safe `max_pixels` runs before full decode.
- **Strip cancellation starts before source access.** Pre-canceled request reads zero bytes; phase-one buffering polls context around every source read.
- **`Fetcher` is only sanctioned URL-fetch entry point.** default `http.Client` elsewhere bypasses SSRF guard. `allow_private=true` disables guard for trusted internal fetches and logs warning.
- **`Detect`'s read bound is always enforced** (HISS-02): `maxHeaderBytes <= 0` -> 8192 default, never unbounded (unlike `CleanKey`'s `maxLen` 0). Short read = ok; zero bytes = `ErrEmptyInput`.
- Fetch errors pass through `requesterr.Redact` (presigned query signature); `ErrBlockedAddress` names `req.URL.Hostname()` only.
- GIF: sum all frame pixels before `gif.DecodeAll` (decode bomb).
- Fetch deadlines use `context.WithTimeout`; deliberately not the injectable clock.
- `CheckDeclaredType` flags actual disagreement only: empty declared type or unmatched `Detection` -> nil. Unparseable declaration -> `ErrDeclaredTypeInvalid`, never raw-string fallback.
- `Detect` preallocates `maxHeaderBytes`, or reader's `Len()` when smaller; reads never pass `maxHeaderBytes`.
- Keys: dot, empty, trailing slash, backslash, control/null, Windows-invalid/ADS characters, per-component trailing space/dot, device names (`CON`/`NUL`/...) fail on every host OS: Linux-validated key stays safe on Windows. Local-disk backends should also enforce with `os.Root`.
- SSRF guard = `net.Dialer.Control` hook under instrumented transport; never replaces client. IANA deny set, no hand-rolled `net.IP.IsPrivate`.
- Secure defaults stay: `allowed_schemes` `["https"]`, `allow_private` false, `max_redirects` 3, `max_bytes` 32 MiB, `timeout` 15s, `max_pixels` 40000000, `keys.max_len` 1024.
- `auto_orient` bakes JPEG orientation before strip. `Category` mirrors `h2non/filetype` verbatim (PDF = archive).
- No `init()`, no fx lifecycle: guard + client hold nothing at rest.

API, choices per concern and notes: [REFERENCE.md](REFERENCE.md). Read before changing this package.
