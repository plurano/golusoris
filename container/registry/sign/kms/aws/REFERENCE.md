<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Reference — container/registry/sign/kms/aws/

## API

```go
s, err := aws.New(ctx, aws.Config{
    Key: "alias/image-signing", // key ID, key ARN, alias name or alias ARN
    // Region: "eu-central-1",  // empty: key ARN region, else default chain (AWS_REGION)
    // Endpoint: "https://vpce-...kms.eu-central-1.vpce.amazonaws.com",
    // AWS: &awsCfg,            // nil: config.LoadDefaultConfig
})
sig, err := sign.Image(ctx, client, ref, sign.Signer{Key: s}, sign.Options{})
sigs, err := sign.Verify(ctx, client, ref, sign.Policy{Key: s.Public(), InsecureIgnoreTlog: true})
```

## IAM policy

```json
{"Effect": "Allow", "Action": ["kms:GetPublicKey", "kms:Sign"], "Resource": "arn:aws:kms:<region>:<account>:key/<id>"}
```

## Tests

- `aws_test.go` + `fake_test.go`: httptest KMS JSON-protocol fake (`TrentService.*`), real keys.
  - Config: invalid table rejected before I/O (0 requests); key forms (ID, ARN, alias, alias ARN, 2048-byte alias, `mrk-`); region resolution via SigV4 scope.
  - Sign: every spec/hash/padding (request algorithm + message type asserted, signature verified); Ed25519 message 0/1/4096 ok, 4097 rejected; bad opts before I/O; algorithm missing from key list; alias moved -> pinned key; 8 concurrent signs (race).
  - Answers: denied, 500, other key/algorithm, no key ID, foreign/no signature, non-JSON; foreign `GetPublicKey` ARN; unsupported keys (usage, specs, secp256k1 SPKI, bad DER, swapped key -> first Sign fails).
  - Bounds: Timeout bounds `Sign` + `New`; 1ns valid but times out.
- `chain_test.go` (not parallel, `t.Setenv`): default chain with env keys, IRSA against httptest STS (`AWS_ENDPOINT_URL_STS`), EKS Pod Identity agent fake; no credentials, rejected web identity token, no region.
- `image_test.go`: `sign.Image` -> `sign.Verify` (ggcr in-process registry) per spec via fake; foreign key -> `ErrNoValidSignature`; denied KMS -> `sign.Image` fails.
- `server_test.go` (Docker; `internal/localstackdev`; skip on `-short`/no Docker): LocalStack 4.14.0 KMS + STS. Image round trip per P-256/384/521/RSA-2048 key, PSS SHA-256/512, alias moved after `New` keeps pinned key, encrypt key + secp256k1 rejected, missing alias, disabled key. `TestServer_IRSA`: role ARN + token file exchanged at LocalStack STS.
- Gaps: LocalStack 4.14 lacks `ECC_NIST_EDWARDS25519` (Ed25519 = fake only); LocalStack resolves alias targets given as key ID only (test uses key ID); LocalStack skips SigV4 and IAM policy checks.

## internal/localstackdev

- `Start(t)` -> `Server{Endpoint, Region}`; mapped port; `SERVICES=kms,sts`; ready = `Ready.` log + `/_localstack/health` kms+sts available (bounded poll).
- Pins `images.go`: `LocalStackImage` (localstack/localstack 4.14.0), `RyukImage`. LocalStack 2026.03+ needs auth token: `renovate.json` holds `localstack/localstack` < 2026. Renovate test-image manager covers file; `scripts/ci/renovate-policy-test.py` expects 2 pins; `TestRyukMatchesRootPin` = lockstep with root `internal/testimages`.
