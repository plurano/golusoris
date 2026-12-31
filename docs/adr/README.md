<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Architecture Decision Records (ADRs)

This directory captures every architectural decision worth preserving — pinned dependencies, interface choices, cross-cutting conventions, deviations from defaults.

## Format

[Michael Nygard's format](https://cognitect.com/blog/2011/11/15/documenting-architecture-decisions) — see [`0000-template.md`](0000-template.md). Sourced from [joelparkerhenderson/architecture-decision-record](https://github.com/joelparkerhenderson/architecture-decision-record), which is the canonical reference for ADR styles, examples, and tooling.

## Conventions

- **Filename**: `NNNN-kebab-case-title.md`, zero-padded 4-digit ID.
- **Immutable**: once `Status: Accepted`, the body is frozen. To change a decision, write a new ADR with `Supersedes: ADR-NNNN`.
- **One decision per ADR**: if you find yourself writing "and also…", split it.
- **Tag** the ADR so future readers can grep by area (`db`, `http`, `security`, …).
- **Link** ADRs from the relevant per-package `AGENTS.md` so the rationale is one click away.

## Index

| ID | Title | Status | Tags |
| --- | --- | --- | --- |
| [ADR-0001](0001-fx-over-wire-for-di.md) | fx over wire for dependency injection | Accepted | core, di |
| [ADR-0002](0002-koanf-over-viper-for-config.md) | koanf over viper for configuration | Accepted | core, config |
| [ADR-0003](0003-slog-over-zap-for-logging.md) | slog (stdlib) over zap for logging | Accepted | core, observability |
| [ADR-0004](0004-ogen-over-oapi-codegen.md) | ogen over oapi-codegen for OpenAPI | Accepted | http, api |
| [ADR-0005](0005-river-over-asynq-for-jobs.md) | river over asynq for background jobs | Accepted | jobs, db |
| [ADR-0006](0006-pluggable-leader-election.md) | Pluggable leader election (k8s Lease + pg advisory) | Accepted | leader, runtime |
| [ADR-0007](0007-rfc-9457-problem-details.md) | RFC 9457 Problem Details for HTTP error bodies | Accepted | http, api |
| [ADR-0008](0008-upload-safety-strip-and-ssrf.md) | Upload hardening — strip-by-re-encode and SSRF via dialer Control | Accepted | storage, security, ssrf, uploads |
| [ADR-0009](0009-gonertia-for-inertia-adapter.md) | gonertia/v3 for the Inertia.js server adapter | Accepted | http, frontend, inertia |
| [ADR-0010](0010-goenvoy-multimodule-clients.md) | goenvoy multi-module clients wired onto the framework's resilient HTTP stack | Accepted | integrations, http, metadata, arr |
| [ADR-0011](0011-clamd-upload-malware-scan.md) | baruwa-enterprise/clamd for upload malware scanning, fail-closed by default | Accepted | security, storage, supply-chain |
| [ADR-0012](0012-tusd-handler-bucket-datastore.md) | storage/tus dependency choice | Accepted | storage, uploads, tus |
| [ADR-0013](0013-pure-go-audio-decoders.md) | media/audio dependency choice | Accepted | media, audio |
| [ADR-0014](0014-stdlib-html-template-sprout-seam.md) | htmltmpl dependency choice | Accepted | http, templating, security |
| [ADR-0015](0015-torrent-client-backends.md) | torrent client abstraction and backend dependencies | Accepted | torrent, media, backends, dependencies |
| [ADR-0016](0016-image-pipeline-signed-urls.md) | On-demand image pipeline gated by HMAC signed URLs | Accepted | media, img, http, security |
| [ADR-0017](0017-lean-core-submodule.md) | `core/` is a separate, lean Go module | Accepted | modules, dependencies, governance, breaking-change |
| [ADR-0018](0018-eupl-relicense-and-reuse.md) | Relicense to EUPL-1.2 + CC-BY-SA-4.0, REUSE, DCO | Accepted | licensing, compliance, governance |
| [ADR-0019](0019-praetor-governance-and-capability-contract.md) | Adopt praetor governance; publish `capabilities.yaml` | Accepted | governance, agents, tooling, fleet |
| [ADR-0020](0020-praetor-conformance-and-release-hardening.md) | Second-wave praetor conformance and release hardening | Proposed | governance, ci, security, releases, praetor |
| [ADR-0021](0021-github-hosted-runners.md) | Run golusoris CI on GitHub-hosted runners | Superseded by ADR-0022 (runner label) | ci, supply-chain, governance |
| [ADR-0022](0022-ubuntu-26-04-runners.md) | Run golusoris CI on ubuntu-26.04 GitHub-hosted runners | Accepted | ci, supply-chain, governance |
| [ADR-0023](0023-keep-handwritten-oauth2-server.md) | Keep hand-written OAuth2 authorization server | Accepted | auth, security, dependencies |
| [ADR-0024](0024-keep-flags-provider-contract.md) | Keep flags provider contract | Accepted | flags, dependencies |
| [ADR-0025](0025-keep-handwritten-session-engine.md) | Keep hand-written session engine | Accepted | auth, session, dependencies |
| [ADR-0026](0026-keep-handwritten-llm-clients.md) | Keep hand-written LLM provider clients | Accepted | ai, llm, dependencies |
| [ADR-0027](0027-keep-handwritten-man-renderer.md) | Keep the hand-written man page renderer | Accepted | clikit, cli, dependencies |
| [ADR-0028](0028-outbound-http-cache-transport.md) | Outbound HTTP response cache as a transport on bartventer/httpcache and cache/twotier | Accepted | http, cache, security, dependencies |
| [ADR-0029](0029-scorecard-publication-workflow.md) | Publish OpenSSF Scorecard results from a dedicated workflow | Accepted | ci, security, supply-chain |
| [ADR-0030](0030-full-application-builder.md) | Build full applications with `golusoris init` | Proposed | cli, mcp, scaffold, governance |

## Numbering policy

Use the next available sequential four-digit ID. ADR-0001 through ADR-0007
are *backfills*: decisions made before the ADR practice was formalised and
captured retroactively from commit history. Their status reflects current
code, not the original decision date.

ADR-0008 and later follow the normal proposed/accepted lifecycle.

## Further reading

- [joelparkerhenderson/architecture-decision-record](https://github.com/joelparkerhenderson/architecture-decision-record) — templates + alternatives (MADR, Y-statements, etc.) + tooling (`adr-tools`).
- [`docs/architecture/`](../architecture/README.md) — C4 diagrams (PlantUML) referenced from the ADRs.
