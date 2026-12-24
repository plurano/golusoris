<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — container/registry/sign/

In-process Sigstore signing + verification of OCI manifests by digest over [sigstore-go](https://github.com/sigstore/sigstore-go) `pkg/sign` + `pkg/verify`. No cosign binary, no exec (HISS-08). Output = layout `cosign sign` writes with new bundle format (cosign v3 default) -> `cosign verify` accepts output; `Verify` reads same layout back (own or cosign v3 signatures).

## Hard rules

- `Signer{Key}` -> public-key bundle. `Signer{IDToken}` -> keyless. Both -> Fulcio cert over caller key.
- koanf tags on scalar `Options` fields; no fx module: stateless function (Hard Rule 3).
- Sentinels: `ErrDigestRequired` (tag or bare repo), `ErrInvalidOptions` (signer/options/policy/key type), `ErrNoValidSignature` (no referrer bundle passes; wraps per-referrer reasons via `errors.Join`). First two checked before network I/O. Subject digest mismatch -> go-containerregistry error or `registry.ErrDigestMismatch`.
- Own go.mod: sigstore-go graph = +282 modules over `container/registry` (116 -> 398). Non-signing registry consumers stay lean. Root + core gain nothing.
- `rekor >= v1.5.4` required: v1.5.3 links `golang.org/x/crypto/openpgp` (GO-2026-5932, no fix) via `rekor/pkg/pki/pgp` init. v1.5.4 uses ProtonMail/go-crypto. `grpc >= v1.83.1` (GO-2026-6348).

## Rules behind the reference

- `Verify` fails closed: zero `Policy` needs Rekor entry, keyless also SCT; `Insecure*` fields = explicit opt-out. `Key` xor `Identities`. `Policy.Key` = only trusted key, never keys in `TrustedMaterial`.
- `TrustedMaterial` required except `Key` + `InsecureIgnoreTlog` without `SignedTimestamps`. Rekor v2 keyless: set `SignedTimestamps`; signing needs `TSAURL`.
- Identity regexps anchored `^(?:re)$` (cosign = substring). Predicate type must equal `PredicateType`; SBOM or provenance by same signer != image signature.
- List referrers unfiltered (ggcr reports `config.mediaType`). Bundle: exactly 1 layer, <= 1 MiB, >= v0.3.
- ID tokens + runtime bearer: never logged, never inside errors; <= 64 KiB; file or env re-read per call.
- `Options.Timeout` (2m) bounds whole exchange. `crypto.Signer.Sign` has no ctx: KMS signer bounds own call. sigstore-go Rekor clients ignore `Options.Transport`.
- `Image` + `ImageLayout` (same for verify) share one `store` code path. Wire format = cosign v3.1.3 parity; change only with cosign.

API, verify, layouts, ID tokens, wire format and tests: [REFERENCE.md](REFERENCE.md). Read before changing this package.
