<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — httpx/form

Decodes HTML form submissions into Go structs via go-playground/form/v4.

## Conventions

- App code calls `r.ParseForm()` then `dec.Decode(&req, r.PostForm)`.
- Struct tags: `form:"field_name"`. Missing-field errors flow through as `*gerr.Error` with `CodeBadRequest` — app handlers can return them directly through ogenkit / JSON error path.
- Validation is separate step: after Decode, run struct through `validate.Validator` in `github.com/plurano/golusoris/core/validate`.

## Don't

- Don't use this for JSON request bodies — ogen handles those. This is strictly for `application/x-www-form-urlencoded` + `multipart/form-data`.
