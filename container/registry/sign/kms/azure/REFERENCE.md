<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Reference — container/registry/sign/kms/azure/

## API

```go
s, err := azure.New(ctx, azure.Config{
    Vault: "https://signing.vault.azure.net", // https://host[:port]; Managed HSM too
    Key:   "image-signing",
    // Version: "<32 hex>",     // empty: current version pinned at New
    // Credential: cred,        // nil: azidentity.NewDefaultAzureCredential
    // Transport: rt,           // vault + default-credential token requests
})
sig, err := sign.Image(ctx, client, ref, sign.Signer{Key: s}, sign.Options{})
sigs, err := sign.Verify(ctx, client, ref, sign.Policy{Key: s.Public(), InsecureIgnoreTlog: true})
```

## RBAC

`Key Vault Crypto User` (keys/read + keys/sign/action) on key; Managed HSM: `Managed HSM Crypto User`.

## Tests

- `azure_test.go` + `fake_test.go`: httptest TLS Key Vault data-plane fake (`GET keys/<n>[/<v>]`, `POST keys/<n>/<v>/sign`) behind 401 bearer challenge; self-signed cert for `signing.vault.example.com`, transport dials fake for any host; real keys, JOSE r||s answers.
  - Config: invalid table rejected before I/O (0 requests, 0 token requests); name boundaries (127-char key, 32-hex version).
  - Sign: every curve/hash/padding (alg, base64url value, version path asserted, signature verified); version pinning (current, explicit, rotation after `New`, missing version); bad opts before I/O; one 503 retried by azcore; 8 concurrent signs (race).
  - Answers: 403, non-JSON, other version/key/vault `kid`, no `kid`, short or DER signature, foreign signature; key answers: disabled, no sign op, symmetric, no kty, P-256K, no curve, short x, off-curve, curve mismatch, RSA modulus/exponent; foreign `kid` on `GetKey`, no key.
  - Credential: scope from challenge; credential error; foreign challenge resource refused before any token request.
  - Bounds: Timeout bounds `Sign` + `New`; 1ns valid but times out.
- `default_test.go` (not parallel, `t.Setenv`): `NewDefaultAzureCredential` with AKS workload identity variables + `AZURE_AUTHORITY_HOST` -> fake Entra (MSAL instance + tenant discovery, client assertion grant); token cached across 2 signs; rejected assertion.
- `image_test.go`: `sign.Image` -> `sign.Verify` (ggcr in-process registry) for P-256/384/521, RSA via fake; foreign key -> `ErrNoValidSignature`; denied vault -> `sign.Image` fails.
- `lowkey_test.go` runs signer against Lowkey Vault container, skips without Docker.
- Gaps: fake follows data-plane REST shape azkeys v1.5.0 sends. Managed identity (IMDS) path not exercised.
