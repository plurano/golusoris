<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — internal/requesterr

Strips request URL from HTTP client errors before wrap.

## Contract

- `*url.Error` text repeats URL: `http.Client.Do`, `http.NewRequestWithContext`,
  `url.Parse`. Retrying `httpx/client` repeats URL again in inner error.
- Wrap each send, new-request, parse error whose URL holds credential:
  `fmt.Errorf("pkg: post: %w", requesterr.Redact(err))`.
- `Redact(nil)` -> nil; chain without `*url.Error` -> unchanged.
- Else unexported error: fixed allow-list text, never text from `err`.
  Extra `known` sentinels keep own text; caller guarantees URL-free text.
- `errors.Is` answers from original. No `Unwrap`: `errors.As` never reaches
  `*url.Error`. Original lives only in closure.
- Implements `net.Error`; `Timeout`/`Temporary` follow original.
- New text row: add to `rules` (ordered, first match wins) plus test row.
- Linux, darwin, windows: no build tags.
