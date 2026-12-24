<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# container/registry/credentials

Registry credential chain behind `container/registry`'s injectable `authn.Keychain` seam. Workload identity first; no static cloud keys.

## API

- `Credential{Username, Password, RefreshToken, AccessToken, ExpiresAt}` -> `authn.AuthConfig{Username, Password, IdentityToken, RegistryToken}`.
- Host = `authn.Resource.RegistryStr()`: `ghcr.io`, `harbor.example.com:8443`, Docker Hub `index.docker.io`.
- Not serving host -> `ErrNoCredential` -> `authn.Anonymous` -> multi-keychain moves on.
- Any other error stops chain and surfaces. No silent anonymous fallback.
- `Cache`: keeps credentials with `ExpiresAt` until `ExpiresAt - skew`; zero `ExpiresAt` never cached; 256 hosts max.
- Context-less `Resolve` bounded by `ResolveTimeout` (30s); ggcr calls `ResolveContext`.

## Don't

- Don't return empty `Credential{}` with nil error for unknown host; return `ErrNoCredential`.
- Don't log `Credential` values.
- Don't point tests at real cloud endpoints; `ecr` tests block non-loopback egress.
- Docker `credsStore`/`credHelpers` run `docker-credential-<name>` binaries; set `docker_config.disabled` in hardened pods.

## Rules behind the reference

- Rejected, do not swap in: ggcr `google.Keychain` (silent anonymous fallback) and `k8schain`, `amazon-ecr-credential-helper`, `cloud.google.com/go/auth`, `docker-credential-acr-env`.
- `StaticFiles`: secret files re-read per lookup (rotation), 64 KiB cap. Chain order: static -> cloud (cached) -> `authn.DefaultKeychain`; first match wins.
- Cloud host patterns stay disjoint: fx value-group order carries no meaning.
- Don't use ggcr `google.Keychain`: silent anonymous fallback, first resolution cached forever, execs `gcloud`.

API, providers, fx wiring and dependency choice: [REFERENCE.md](REFERENCE.md). Read before changing this package.
