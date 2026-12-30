<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Reference — container/registry/sign/kms/gcp/

## API

```go
s, err := gcp.New(ctx, gcp.Config{
    Key: "projects/p/locations/europe-west3/keyRings/r/cryptoKeys/k/cryptoKeyVersions/1",
    // Endpoint: "https://cloudkms.googleapis.com", // default DefaultEndpoint
    // TokenSource: ts,  // nil: Application Default Credentials, Scope cloudkms
    // Transport: rt,    // KMS + token requests; nil = http.DefaultTransport clone
})
sig, err := sign.Image(ctx, client, ref, sign.Signer{Key: s}, sign.Options{})
sigs, err := sign.Verify(ctx, client, ref, sign.Policy{Key: s.Public(), InsecureIgnoreTlog: true})
```

## IAM

`roles/cloudkms.signerVerifier` on key, or `cloudkms.cryptoKeyVersions.useToSign` + `cloudkms.cryptoKeyVersions.viewPublicKey`.

## Tests

- `gcp_test.go` + `fake_test.go`: httptest Cloud KMS REST fake (`getPublicKey`, `asymmetricSign`), real keys, real CRC32C.
  - Config: invalid table rejected before I/O (0 requests, 0 token calls); name boundaries (domain-scoped project, `_`/`-`, version 0); endpoint path prefix; https needs CA (`Transport`).
  - Sign: every algorithm/opts (digest field + CRC asserted, signature verified); bad opts before I/O; 8 concurrent signs (race); token reused (1 call / 3 signs).
  - Answers: 403/500/non-JSON, other version name, no name, CRC unverified / data CRC instead / signature CRC wrong / absent, bad base64, foreign signature, > 1 MiB, `ErrChecksum`; public key: name, pemCrc32c, raw PKCS #1, secp256k1, ML-DSA, family/curve/size mismatch, no PEM, bad DER; 404, token error.
  - Bounds: Timeout bounds `Sign` + `New`; 1ns valid but times out; answer 1 MiB ok, +1 rejected.
- `adc_test.go` (not parallel, `t.Setenv`): `GOOGLE_APPLICATION_CREDENTIALS` service account key -> fake token endpoint (JWT bearer grant); workload identity federation config with file subject token -> fake STS token exchange; token fetched once for 2 signs. Missing file, rejected subject token.
- `image_test.go`: `sign.Image` -> `sign.Verify` (ggcr in-process registry) for P-256, P-384, RSA PKCS #1 2048, Ed25519 via fake; foreign key -> `ErrNoValidSignature`; PSS version and denied sign -> `sign.Image` fails.
- Gap: no Cloud KMS emulator exists; fake follows REST reference (docs.cloud.google.com/kms/docs/reference/rest). GKE metadata server path not exercised.
