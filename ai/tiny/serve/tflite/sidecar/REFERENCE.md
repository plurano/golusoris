<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Reference — ai/tiny/serve/tflite/sidecar/

## Contract

- Prerequisites: python environment with `pip install -r requirements.lock`; `uv` for model generation; missing deps fail startup with clear ImportError.

## Publication and verification

- Image: `ghcr.io/golusoris/tiny-litert-sidecar`.
- Tag namespace: `tiny-litert-sidecar-vX.Y.Z`.
- Gate: `vars.TINY_LITERT_SIDECAR_PUBLISH_ENABLED == true`, environment `tiny-litert-sidecar-publish`.
- Verify: `bash scripts/ci/tiny-trainer-verify-image.sh ghcr.io/golusoris/tiny-litert-sidecar@sha256:... golusoris/golusoris <sha> refs/tags/tiny-litert-sidecar-vX.Y.Z tiny-litert-sidecar-image.yml tiny-litert-sidecar-`.
