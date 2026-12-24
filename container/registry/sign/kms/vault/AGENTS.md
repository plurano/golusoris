<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — container/registry/sign/kms/vault/

`crypto.Signer` over HashiCorp Vault or OpenBao transit key: key never leaves server, signs for `sign.Image`. Own go.mod; non-test code = stdlib `net/http` only (no Vault SDK). Same transit + auth HTTP API on both servers.

## API

- Auth: exactly one of `Token` (token auth) or `Role`. `Role` -> POST `auth/<AuthMount>/login {role, jwt}`, JWT read from `JWTFile` (default `/var/run/secrets/kubernetes.io/serviceaccount/token`) at every login (kubelet rotation). `AuthMount: "jwt"` = JWT auth method validating SA tokens by issuer key/OIDC discovery: same request.
- Token lifetime: no clock, no lease tracking. 403 on sign under `Role` -> one re-login (file re-read) + one retry; second 403 returned. Concurrent denials share one login (`loginMu`, token compare). Token auth never re-logs in.
- `New`: validates config before I/O (`ErrInvalidConfig`), logs in (`Role`), GET `<Mount>/keys/<Key>`; pins `KeyVersion` (0 = `latest_version` at `New`) so `Public` stays fixed across rotation. Rejects `supports_signing: false`, `derived`, unknown types (`ErrUnsupportedKey`).
- Key types: `ecdsa-p256/p384/p521` (PKIX PEM), `rsa-2048/3072/4096` (PKIX PEM), `ed25519` (base64 raw 32 bytes). Type vs PEM key family mismatch -> `ErrUnsupportedKey`.
- `Sign(rand, digest, opts)`: rand unused. ECDSA/RSA: `prehashed: true`, path suffix `sha2-224|256|384|512` from `opts.HashFunc()`, digest length checked. RSA: `pkcs1v15`, `*rsa.PSSOptions` -> `pss` + `salt_length` (`auto`/`hash`/n). Ed25519: hash 0, digest = message, `prehashed: false` (pure; transit refuses Ed25519ph, OpenBao 2.7 silently ignores `prehashed`). Bad opts -> `ErrUnsupportedHash` before I/O.
- Answer `vault:v<N>:<base64>`: N = pinned version, else error; signature verified locally against pinned public key before return (rotated/swapped key fails here).
- Timeout (HISS-02): `Config.Timeout` (default `DefaultTimeout` 30s) bounds each `New` request and each `Sign` call whole (incl. re-login). `crypto.Signer.Sign` without ctx -> `context.Background` + Timeout. `http.Client.Timeout` = same value.
- Bounds: response <= 1 MiB, JWT file 1..64 KiB.
- Names: key = Vault pattern `\w(([\w-.@]+)?\w)?`; mounts = `/`-joined names (no `.`/`..`/empty segment -> no escape from `/v1/`). Address: no userinfo/query/fragment.
- koanf tags on scalar fields; no fx module: stateless constructor (Hard Rule 3).

## Notes

- Dependency choice (Hard Rule 2), measured `go list -m all` / `go mod graph` / go.sum, probe module per option: stdlib 1/2/0; `hashicorp/vault/api` v1.23.0 51/114/59; `openbao/openbao/api/v2` v2.7.1 50/98/54; sigstore `pkg/signature/kms/hashivault` v1.11.0 113/258/87. vault/api, openbao api, sigstore pick `golang.org/x/net` v0.47 (GO-2026-6617/6612/6611 reachable until bumped). sigstore provider also: `init()` registration, no ctx on transit calls, token only from env/`~/.vault-token`, `log.Printf`.
- Module graph weight = tests only: `sign` (e2e) + testcontainers. Own graph 442 modules / 2051 edges / 513 go.sum lines. Consumer importing `vault`: build list = stdlib + this module; pruned graph 147 modules, go.sum 290 lines (go.mod hashes).
- No root golusoris require: root `testutil/*` + `internal/testimages` unusable here (consumer `go mod tidy` resolves test imports of deps against released root, package absent until next root release).
- Image pin count change in `internal/vaultdev/images.go` -> update `scripts/ci/renovate-policy-test.py` (expects 3).

## Rules behind the reference

- Server policy: `read` on `transit/keys/<key>`, `update` on `transit/sign/<key>/*`; ed25519 also `transit/sign/<key>` (no hash suffix).
- `internal/vaultdev`: Vault image = BUSL, test use only; `RyukImage` in lockstep with root `internal/testimages`.

API, server policy and tests: [REFERENCE.md](REFERENCE.md). Read before changing this package.
