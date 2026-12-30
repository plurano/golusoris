<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# ai/tiny/serve/tflite — AGENTS.md

[tiny.Predictor] that serves LiteRT (`.tflite`) classifiers produced by [ai/tiny/litert] via Python inference sidecar over HTTP. Thin HTTP client — sidecar holds TF-Lite interpreter.

## Don't

- Don't push weights from here — sidecar resolves `Model.URI` itself.
- Don't assume label order from model; always read `Prediction.Labels` (already sorted desc by score).
- Don't call `Predict` before `Load` — it errors `Load not called`.
- Don't create inline `http.Client{}` in production. Prefer `extclient.New()` or parent `httpx` transport for retry, circuit-breaker, and OTel.

## Rules behind the reference

- `Load` requires TaskKind=classify, Format=tflite, Modality=image, non-empty URI, expected SHA-256 in `Model.Metadata["sha256"]`, at least two unique non-empty labels.
- `Predict` takes image `[]byte` or base64 string; result probabilities finite, in `[0,1]`, matching loaded labels, else error.
- Injected client cloned; zero timeout -> 30s. `/classify` body capped at `MaxResponseBytes` (256 KiB).
- In-process Go backend deferred: CGo `libtensorflowlite` would reach every consumer.
- Sidecar publish needs `vars.TINY_LITERT_SIDECAR_PUBLISH_ENABLED == true` + environment `tiny-litert-sidecar-publish`.

Surface, options, sidecar contract, runtime status and tests: [REFERENCE.md](REFERENCE.md). Read before changing this package.
