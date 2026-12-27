// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Package golusoris is a Go framework for production backends: pick the
// modules you need for config, logging, database, HTTP, jobs and auth.
// It provides these capabilities as [go.uber.org/fx] modules (or plain
// constructors for stateless packages), along with telemetry, caching,
// Kubernetes, notifications, storage and AI.
//
// # Composing an app
//
// This root package is the full-framework umbrella: importing it links every
// subsystem its groupings reference, so the module graph and govulncheck see
// all of them even when an app wires only [Core]. New services can start from
// [github.com/golusoris/golusoris/bootstrap], which holds the same [Core] and
// [HTTP] groupings without the rest, and add the subpackage modules they need:
//
//	fx.New(
//	    bootstrap.Core, // github.com/golusoris/golusoris/bootstrap
//	    bootstrap.HTTP,
//	    otel.Module,    // github.com/golusoris/golusoris/otel
//	).Run()
//
// Apps that import this root package pick the groupings they need:
//
//	package main
//
//	import (
//	    "go.uber.org/fx"
//
//	    "github.com/golusoris/golusoris"
//	    "github.com/golusoris/golusoris/otel"
//	)
//
//	func main() {
//	    fx.New(
//	        golusoris.Core, // config + log + clock + id + validate + crypto
//	        // golusoris.DB,   // pgx pool + migrations
//	        // otel.Module,    // tracer + meter + logs + OTLP exporter
//	        // golusoris.HTTP, // chi router + HTTP server
//	        // golusoris.Jobs, // river client + worker registry
//	        // ... pick what you need
//	    ).Run()
//	}
//
// # Subpackages
//
// Foundational capabilities live in the lean core sub-module
// (github.com/golusoris/golusoris/core) and root subpackages. Packages with
// configuration or lifecycle state expose an [fx.Module]; stateless packages
// expose constructors and functions directly:
//
//   - [github.com/golusoris/golusoris/core/config] — koanf v2 loader for env
//     and files, with file-watch and SIGHUP reload
//   - [github.com/golusoris/golusoris/core/log] — slog factory (colored tint
//     output in terminals, JSON in production)
//   - [github.com/golusoris/golusoris/core/errors] — typed error codes with
//     HTTP status and RFC 9457 mapping (no Fx module)
//   - [github.com/golusoris/golusoris/core/crypto] — argon2id password
//     hashing, AES-GCM encryption and random tokens
//   - [github.com/golusoris/golusoris/core/clock] — mockable wall clock for
//     testable time-dependent code
//   - [github.com/golusoris/golusoris/core/id] — UUIDv7 and KSUID generators
//   - [github.com/golusoris/golusoris/core/validate] — go-playground/validator
//     wrapper mapping failures to validation errors
//   - [github.com/golusoris/golusoris/i18n] — go-i18n message bundle with HTTP
//     locale negotiation
//
// More modules are documented in their own packages.
//
// # Conventions
//
// All time uses [github.com/golusoris/golusoris/core/clock.Clock] (never
// [time.Now] outside the clock package). Errors use
// [github.com/golusoris/golusoris/core/errors] or wrap with
// fmt.Errorf("pkg: op: %w", err). Logs use [*log/slog.Logger] from
// [github.com/golusoris/golusoris/core/log]. Outside generated code, packages
// define no init() functions; startup and shutdown run through
// [go.uber.org/fx] lifecycle hooks.
//
// # Versioning
//
// Development happens on main, with [release-please] opening release pull
// requests and tagging versions from Conventional Commits (the root module and
// core/ are versioned separately). Before v1.0, minor releases may contain
// breaking API changes: breaking commits carry a "!" marker and a "Migration:"
// footer, breaking releases add a guide under docs/migrations/, and CI
// compares public module APIs with go-apidiff.
//
// [release-please]: https://github.com/googleapis/release-please
package golusoris
