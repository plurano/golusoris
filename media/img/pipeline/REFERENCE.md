<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Reference — media/img/pipeline/

## Token format

`base64url(payload).base64url(HMAC-SHA256)`.

- Payload: `escape(key)|w|h|q|format|expiryUnix`.
- Compare: `hmac.Equal`.
- Verify: signature, expiry, all current bounds.

## Config (`media.img.pipeline` prefix)

```ini
media.img.pipeline.secret           = "<>=16 bytes>"
media.img.pipeline.allowed_formats  = jpeg,png,webp,gif
media.img.pipeline.max_width       = 4096
media.img.pipeline.max_height      = 4096
media.img.pipeline.max_pixels       = 16777216
media.img.pipeline.max_source_bytes = 33554432
media.img.pipeline.cache_control   = "public, max-age=31536000, immutable"
media.img.pipeline.default_ttl      = 5m
```
