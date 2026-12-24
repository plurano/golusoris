<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Reference — storage/azblob/

## Tests

- `internal_test.go`: option bounds, SAS headers, metadata names, expiry
  rounding, user delegation via TLS httptest, credential chain build, copy
  polling with fake clock.
- `azblob_test.go`: `testutil/objstore.StartAzurite` + `RunConformance`
  (`PresignEnforced`, `URLFetchable`), staged-block unseekable upload, MD5
  enforcement.
