<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — container/registry/sign/kms/gcp/

`crypto.Signer` over Google Cloud KMS asymmetric key version: key never leaves Cloud KMS, signs for `sign.Image`. Own go.mod; non-test code = stdlib `net/http` + `golang.org/x/oauth2` (no Cloud KMS SDK).

## API

- Credentials: `TokenSource` nil -> `google.FindDefaultCredentials(Scope)` per token refresh: `GOOGLE_APPLICATION_CREDENTIALS` (service account key, workload identity federation `external_account` incl. projected k8s token file), gcloud ADC file, GKE metadata server (Workload Identity). `TokenSource` set -> wrapped in `oauth2.ReuseTokenSource`.
- Key = full `cryptoKeyVersions/<n>` name: version pinned by config (asymmetric keys: no primary version). IDs start alnum; project allows `.`/`:` (domain-scoped); no `..` -> no escape from `/v1/`.
- `New`: validates config before I/O (`ErrInvalidConfig`), `GET v1/<key>/publicKey`; answer `name` = key, `pemCrc32c` match required (`ErrChecksum`); algorithm vs PEM key family/curve/size checked.
- Algorithms: `EC_SIGN_P256_SHA256`, `EC_SIGN_P384_SHA384`, `EC_SIGN_ED25519`, `RSA_SIGN_PSS_{2048,3072,4096}_SHA256`, `RSA_SIGN_PSS_4096_SHA512`, `RSA_SIGN_PKCS1_{2048,3072,4096}_SHA256`, `RSA_SIGN_PKCS1_4096_SHA512`. Raw PKCS #1, secp256k1, PQ -> `ErrUnsupportedKey`.
- `Sign(rand, digest, opts)`: rand unused. One algorithm per version: `opts.HashFunc()` = version hash, `*rsa.PSSOptions` iff PSS version (salt `Auto`, `EqualsHash` or hash size), digest length checked; Ed25519: hash 0, `data` field (pure), Ed25519ph/ctx rejected. Rejections `ErrUnsupportedHash` before I/O. sign.Image signs RSA with PKCS #1 v1.5 SHA-256: PSS and SHA-512 versions fail there.
- Integrity: request carries `digestCrc32c`/`dataCrc32c`; answer needs `verifiedDigestCrc32c`/`verifiedDataCrc32c` true, `signatureCrc32c` match (`ErrChecksum`), `name` = key; signature verified locally (PSS with caller's salt length).
- Timeout (HISS-02): `Config.Timeout` (default 30s) bounds `publicKey` and each `Sign` whole, ADC token refresh included: ADC token cached; refresh re-runs `google.FindDefaultCredentials` under request ctx (oauth2 token sources keep creation ctx). `Config.TokenSource` = no ctx (caller's bound); token requests also capped by `http.Client.Timeout`.
- No retries: Cloud KMS errors and checksum mismatches return to caller.
- Bounds: response <= 1 MiB.
- koanf tags on scalar fields; no fx module: stateless constructor (Hard Rule 3). JSON tags camelCase = REST wire format (`.golangci.yml` tagliatelle exclusion).

## Notes

- Dependency choice (Hard Rule 2), measured `go list -m all` / go.sum, probe module per option: stdlib + `golang.org/x/oauth2` v0.37.0 3/4 clean; `cloud.google.com/go/kms` v1.35.0 (gRPC) 188/96; sigstore `pkg/signature/kms/gcp` v1.11.0 230/112. Both alternatives pull `golang.org/x/net` v0.58 + `x/crypto` v0.55 with govulncheck findings.
- Module graph weight = tests only: `sign` (e2e). No root golusoris require (vault notes apply).

## Rules behind the reference

- IAM on key: `roles/cloudkms.signerVerifier`, or only `cloudkms.cryptoKeyVersions.useToSign` + `cloudkms.cryptoKeyVersions.viewPublicKey`. `https` endpoint with private CA needs `Transport`.

API, IAM and tests: [REFERENCE.md](REFERENCE.md). Read before changing this package.
