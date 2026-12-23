<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# ai/tiny/serve — AGENTS.md

Inference adapters for `tiny.Predictor`. Each subpackage wraps specific runtime so loaded `tiny.Model` artifacts can be served via
unified `tiny.Predictor` interface.

HTTP clients: clone caller client. Preserve positive timeout. Replace zero
timeout with adapter bound: Ollama 60s; LiteRT 30s.

Layout, contract and split from trainers: [REFERENCE.md](REFERENCE.md). Read before changing this package.
