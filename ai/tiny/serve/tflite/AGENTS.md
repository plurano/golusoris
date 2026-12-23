<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# ai/tiny/serve/tflite — AGENTS.md

[tiny.Predictor] that serves LiteRT (`.tflite`) classifiers produced by
[ai/tiny/litert] via Python inference sidecar over HTTP. Thin HTTP
client — sidecar holds TF-Lite interpreter.

## Don't

- Don't push weights from here — sidecar resolves `Model.URI` itself.
- Don't assume label order from model; always read `Prediction.Labels`
 (already sorted desc by score).
- Don't call `Predict` before `Load` — it errors `Load not called`.
- Don't create inline `http.Client{}` in production. Prefer `extclient.New()` or
  parent `httpx` transport for retry, circuit-breaker, and OTel.

Surface, options, sidecar contract, runtime status and tests: [REFERENCE.md](REFERENCE.md). Read before changing this package.
