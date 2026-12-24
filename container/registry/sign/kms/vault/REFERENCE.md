<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Reference — container/registry/sign/kms/vault/

## API

```go
s, err := vault.New(ctx, vault.Config{
    Address: "https://openbao.openbao.svc:8200", // http(s)://host[:port][/path]
    Key:     "image-signing",                     // transit key; Mount default "transit"
    Role:    "exports-signer",                    // SA-JWT login; AuthMount default "kubernetes"
    Transport: tlsTransport,                      // private CA roots; nil = http.DefaultTransport clone
})
sig, err := sign.Image(ctx, client, ref, sign.Signer{Key: s}, sign.Options{})
sigs, err := sign.Verify(ctx, client, ref, sign.Policy{Key: s.Public(), InsecureIgnoreTlog: true})
```

## Server policy

```hcl
path "transit/keys/<key>" { capabilities = ["read"] }
path "transit/sign/<key>/*" { capabilities = ["update"] }
path "transit/sign/<key>" { capabilities = ["update"] }   # ed25519 (no hash suffix)
```

## Tests

- `vault_test.go` + `fake_test.go`: httptest transit fake, real keys.
  - Config: invalid table rejected before I/O (0 requests); name boundaries; address path prefix.
  - Sign: every key type/hash/padding (body + path asserted, signature verified); version pinning (0/1/2; 3 missing); bad opts before I/O.
  - Server answers: 5xx, wrong version, bad base64, foreign signature, no data, non-JSON, > 1 MiB.
  - Login: mounts default/`jwt`/nested; re-login once + JWT re-read; relogin failure joined; token auth no re-login; 8 concurrent denials -> 1 login (race); JWT file missing/empty/64 KiB/64 KiB+1.
  - Bounds: Timeout bounds `Sign` + `New`; unsupported keys.
- `image_test.go`: `sign.Image` -> `sign.Verify` (ggcr in-process registry) per key type via fake; foreign key -> `ErrNoValidSignature`; denied transit -> `sign.Image` fails.
- `server_test.go` (Docker; `internal/vaultdev`; skip on `-short`/no Docker): Vault + OpenBao, versions pinned in `images.go`. Token auth (policy-scoped token) round trip per key type, rotation keeps pinned version, bad token 403. JWT auth method (ES256 SA token, `jwt_validation_pubkeys`), token TTL 2s waited out -> re-login proven, foreign audience 400. Kubernetes auth method: host network (Linux only, skip elsewhere) + httptest TLS TokenReview fake; accepted SA token round trip, rejected token 403.
- Gap: real kube-apiserver TokenReview not exercised (fake answers TokenReview; Vault/OpenBao k8s plugin real).

## internal/vaultdev

- `Start(t, vaultdev.Vault|vaultdev.OpenBao)` -> `Server{Address, Token, Flavor}`; mapped port; random per-test root token (gitleaks clean).
- `StartHostNetwork(t, flavor)`: host network, `127.0.0.1:<free port>` (dev cluster listener = port+1); server reaches test httptest servers (TokenReview fake). Linux only, skip elsewhere (Docker Desktop: no host networking). Bind `address already in use` (parallel test took probed port) -> fresh pair, max 3 tries; failed start terminated, error carries log tail. `vaultdev_test.go`: taken first port -> retry ok; always taken -> `errPortTaken` after 3 picks.
- `srv.Write` / `srv.Read`: root-token API call, path without `/v1/`, `Response{Data, Auth}`; non-2xx fails test.
- Pins `images.go`: `VaultImage` (hashicorp/vault, BUSL test use), `OpenBaoImage` (openbao/openbao), `RyukImage` (reaper). Renovate test-image manager covers file; `scripts/ci/renovate-policy-test.py` expects 3 pins; `TestRyukMatchesRootPin` = lockstep with root `internal/testimages`. Absent from CI cache manifest (module sweep pulls).
- Ready = dev banner log + `sys/health` 200 (bounded poll). No startgate (root-internal): 4 boots max per run.
