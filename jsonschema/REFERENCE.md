<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Reference — jsonschema/

## Why invopop/jsonschema (generation)

### Dependency diligence (HISS-19 / hard-rule #2)

New direct dependency: `github.com/invopop/jsonschema v0.14.0`. It adds four
transitive (`// indirect`) `go.mod` entries. PR's actual `go.mod` diff confirms
this, unlike fuller test-inclusive `go mod graph` view:

- `github.com/bahlo/generic-list-go v0.2.0`
- `github.com/buger/jsonparser v1.1.2`
- `github.com/pb33f/ordered-map/v2 v2.3.1`
- `go.yaml.in/yaml/v4 v4.0.0-rc.2`

`go.yaml.in/yaml/v2` and `.../v3` already existed before this change. Module
graph output also lists `invopop/jsonschema`'s test-only dependencies:
`stretchr/testify`, `davecgh/go-spew`, `pmezard/go-difflib`, and
`gopkg.in/yaml.v3`. Those never enter our `go.mod` or build because we import
only non-test package. Reproduce full view with
`go mod graph | grep invopop`.

  ```console
  $ go mod graph | grep invopop
  github.com/golusoris/golusoris github.com/invopop/jsonschema@v0.14.0
  github.com/invopop/jsonschema@v0.14.0 github.com/pb33f/ordered-map/v2@v2.3.1
  github.com/invopop/jsonschema@v0.14.0 github.com/stretchr/testify@v1.11.1
  github.com/invopop/jsonschema@v0.14.0 github.com/bahlo/generic-list-go@v0.2.0
  github.com/invopop/jsonschema@v0.14.0 github.com/buger/jsonparser@v1.1.2
  github.com/invopop/jsonschema@v0.14.0 github.com/davecgh/go-spew@v1.1.1
  github.com/invopop/jsonschema@v0.14.0 github.com/pmezard/go-difflib@v1.0.0
  github.com/invopop/jsonschema@v0.14.0 go.yaml.in/yaml/v4@v4.0.0-rc.2
  github.com/invopop/jsonschema@v0.14.0 gopkg.in/yaml.v3@v3.0.1
  github.com/invopop/jsonschema@v0.14.0 go@1.24
  ```

**Licences** (read from each module's own licence file in local module
cache, not assumed from module name):

| Module | Version | Licence file | SPDX id | EUPL-1.2 compatible? |
| --- | --- | --- | --- | --- |
| `invopop/jsonschema` | v0.14.0 | `COPYING` (MIT wording) | `MIT` | yes — permissive |
| `pb33f/ordered-map/v2` | v2.3.1 | `LICENSE` | `Apache-2.0` | yes — permissive |
| `bahlo/generic-list-go` | v0.2.0 | `LICENSE` (Go Authors BSD template) | `BSD-3-Clause` | yes — permissive |
| `buger/jsonparser` | v1.1.2 | `LICENSE` | `MIT` | yes — permissive |
| `go.yaml.in/yaml/v4` | v4.0.0-rc.2 | `LICENSE` (dual) | `MIT OR Apache-2.0` | yes — permissive |

 All five are permissive (MIT / Apache-2.0 / BSD-3-Clause), not copyleft.
 "EUPL-1.2 compatible" here means: using unmodified permissive dependency
 never forces relicense of our EUPL-1.2 code, and none of these licences'
 own obligations (attribution + notice preservation) conflict with EUPL-1.2.
 This differs from this repo's `LICENSE` (`Compatible Licences` appendix,
 Article 5). That clause lists copyleft licences: GPL, AGPL, OSL, EPL, CeCILL,
 MPL, LGPL, EUPL, and LiLiQ-R. EUPL-covered derivative work may use listed
 outbound licence when combined with work under one. It governs outbound
 relicensing, not inbound use of unmodified permissive dependencies. Permissive
 licences therefore need not appear. None of
 these five modules are vendored into this repository (no `vendor/` dir), so
 `reuse lint` — which covers files committed to this git tree — is
 unaffected; no new `LICENSES/*.txt` entry is needed for them.

**Maintenance status** (`gh api repos/invopop/jsonschema`, 2026-09-15 live
query): latest tag `v0.14.0` was published 2026-04-23. Repository is active,
but `pushed_at` equals `published_at`. No commits follow that release. GitHub's
`open_issues_count` reports 60 open issues and PRs together. Five months without
follow-up commit signals slow maintenance, not blocking risk alone. Named
alternative `mcuadros/go-jsonschema-generator` is worse: no tagged release and
last commit in March 2020.
 `go.yaml.in/yaml/v4` is pinned at release candidate (`v4.0.0-rc.2`);  local module cache already holds newer `rc.3`/`rc.6` snapshots pulled in by
 other work in this repo, so upstream is still iterating past RC we're
 on. It is transitive-of-transitive (via `pb33f/ordered-map/v2`, not
 `invopop/jsonschema` directly) and not on our `Generate`/`RoundTrip` call
 path (see `govulncheck` below).

**Vulnerabilities** (`govulncheck ./jsonschema/...`, govulncheck v1.8.0,
vuln.go.dev DB dated 2026-09-10):

  ```console
  $ govulncheck ./jsonschema/...
  Go: go1.27.1-X:nodwarf5
  Scanner: govulncheck@v1.8.0
  DB: https://vuln.go.dev
  DB updated: 2026-09-10 14:48:42 +0000 UTC

  No vulnerabilities found.
  ```
