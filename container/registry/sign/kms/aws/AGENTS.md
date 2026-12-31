<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — container/registry/sign/kms/aws/

`crypto.Signer` over AWS KMS asymmetric key: key never leaves KMS, signs for `sign.Image`. Own go.mod; non-test code = `aws-sdk-go-v2` `service/kms` + `config` only.

## API

- Credentials: `Config.AWS` nil -> `config.LoadDefaultConfig`: env keys, shared files, IRSA (`AWS_ROLE_ARN` + `AWS_WEB_IDENTITY_TOKEN_FILE`), EKS Pod Identity (`AWS_CONTAINER_CREDENTIALS_FULL_URI` + token file), IMDS. `Config.Region` passed as `config.WithRegion` (web identity STS client built while loading). Set `Config.AWS` -> copied, used as is (credentials, retryer, HTTP client).
- Region: key/alias ARN region wins; `Config.Region` set and different -> `ErrInvalidConfig`. No region anywhere -> `ErrInvalidConfig`.
- `New`: validates config before I/O (`ErrInvalidConfig`), `GetPublicKey`, pins answered key ARN (alias moved later -> signer keeps old key, `Public` fixed). Answer ARN = same ARN, `:key/<id>` suffix for key ID, any key ARN for alias. Rejects usage != `SIGN_VERIFY`, empty algorithm list, key spec vs SPKI mismatch, curves Go lacks (secp256k1), SM2, ML-DSA (`ErrUnsupportedKey`).
- Key specs: `ECC_NIST_P256/P384/P521` (DER ECDSA), `RSA_2048/3072/4096`, `ECC_NIST_EDWARDS25519`.
- `Sign(rand, digest, opts)`: rand unused. ECDSA/RSA: `MessageType DIGEST`, algorithm from `opts.HashFunc()` (SHA-256/384/512), digest length checked. RSA: PKCS #1 v1.5, `*rsa.PSSOptions` -> `RSASSA_PSS_*`; salt `Auto`, `EqualsHash` or hash size only (KMS salts with hash length). Ed25519: hash 0, `ED25519_SHA_512`, `MessageType RAW`, message <= 4096 bytes; Ed25519ph/ctx rejected. Algorithm absent from key's `SigningAlgorithms` -> rejected. All rejections `ErrUnsupportedHash` before I/O.
- Answer: `KeyId` = pinned ARN, `SigningAlgorithm` = requested; signature verified locally against pinned public key (PSS with caller's salt length) before return.
- Timeout (HISS-02): `Config.Timeout` (default `DefaultTimeout` 30s) bounds `LoadDefaultConfig`, `GetPublicKey`, each `Sign` whole (SDK retries + credential refresh run under same ctx). `crypto.Signer.Sign` without ctx -> `context.Background` + Timeout.
- koanf tags on scalar fields; no fx module: stateless constructor (Hard Rule 3).

## Notes

- Dependency choice (Hard Rule 2), measured `go list -m all` / go.sum, probe module per option: aws-sdk-go-v2 `service/kms` v1.61.3 + `config` v1.33.8 16/30, govulncheck clean; sigstore `pkg/signature/kms/aws` v1.11.0 91/66, `golang.org/x/crypto` v0.55 findings, `init()` registration.
- Module graph weight = tests only: `sign` (e2e) + testcontainers. No root golusoris require (vault notes apply).
- LocalStack test pin stays < 2026 (2026.03+ needs auth token; `renovate.json` holds it). Pin count change -> update `scripts/ci/renovate-policy-test.py` (expects 2 for `images.go`).

## Rules behind the reference

- IAM on key: `kms:GetPublicKey` + `kms:Sign`.
- `RyukImage` in lockstep with root `internal/testimages` (`TestRyukMatchesRootPin`).

API, IAM policy and tests: [REFERENCE.md](REFERENCE.md). Read before changing this package.
