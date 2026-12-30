// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Package safety hardens user uploads before they reach a storage backend:
// metadata stripping (EXIF/GPS/XMP/text chunks dropped via stdlib re-encode),
// SSRF-guarded fetch-by-URL (dial-time IP validation re-run on every redirect
// hop via code.dny.dev/ssrf), path-traversal-safe object keys, and magic-byte
// content-type detection (github.com/h2non/filetype) with a declared-vs-sniffed
// mismatch check.
//
// Security-critical (85% coverage gate). It is the only sanctioned fetch-by-URL
// entry point — a default http.Client elsewhere bypasses the SSRF guard.
//
// Usage:
//
//	fx.New(
//	    golusoris.Core,
//	    safety.Module, // provides safety.Stripper + safety.Fetcher
//	)
//
//	key, err := safety.CleanKey(userKey, 1024) // pure, no injection needed
//
// Config keys live under the "storage.safety" prefix.
package safety

import (
	"fmt"
	"log/slog"
	"time"

	"go.uber.org/fx"

	"github.com/plurano/golusoris/core/config"
)

const (
	defaultStripMaxBytes  int64 = 32 << 20
	defaultStripMaxPixels       = 40_000_000
)

// Options tunes upload hardening. Config keys live under "storage.safety".
type Options struct {
	// Strip configures metadata stripping.
	Strip StripOptions `koanf:"strip"`
	// Fetch configures the SSRF-guarded URL fetcher.
	Fetch FetchOptions `koanf:"fetch"`
	// Keys configures object-key validation.
	Keys KeyOptions `koanf:"keys"`
	// Detect configures magic-byte content-type detection.
	Detect DetectOptions `koanf:"detect"`
}

// StripOptions controls image metadata stripping.
type StripOptions struct {
	// AutoOrient bakes JPEG EXIF orientation into pixels before stripping so a
	// rotated phone photo displays upright after metadata is dropped.
	AutoOrient bool `koanf:"auto_orient"`
	// JPEGQuality is the re-encode quality (1-100) for JPEG output.
	JPEGQuality int `koanf:"jpeg_quality"`
	// MaxPixels rejects a raster above this size before decode. For animated
	// GIFs it also caps the sum of all frame pixels retained by gif.DecodeAll.
	MaxPixels int `koanf:"max_pixels"`
	// MaxBytes caps the encoded source buffered before decode.
	MaxBytes int64 `koanf:"max_bytes"`
}

// FetchOptions controls the SSRF-guarded fetcher.
type FetchOptions struct {
	// MaxBytes caps the response body size.
	MaxBytes int64 `koanf:"max_bytes"`
	// Timeout bounds the whole fetch (dial + redirects + body read).
	Timeout time.Duration `koanf:"timeout"`
	// AllowedSchemes is the URL scheme allowlist (default ["https"]).
	AllowedSchemes []string `koanf:"allowed_schemes"`
	// AllowHosts is an optional extra host allowlist; the SSRF guard still applies.
	AllowHosts []string `koanf:"allow_hosts"`
	// AllowPrivate disables the SSRF guard for trusted internal fetches. Logs a
	// warning when true.
	AllowPrivate bool `koanf:"allow_private"`
	// MaxRedirects bounds redirect hops; each hop is re-validated at dial time.
	MaxRedirects int `koanf:"max_redirects"`
}

// KeyOptions controls object-key validation.
type KeyOptions struct {
	// MaxLen rejects pathologically long keys.
	MaxLen int `koanf:"max_len"`
}

func defaultOptions() Options {
	return Options{
		Strip: StripOptions{
			AutoOrient:  true,
			JPEGQuality: 85,
			MaxPixels:   defaultStripMaxPixels,
			MaxBytes:    defaultStripMaxBytes,
		},
		Fetch: FetchOptions{
			MaxBytes:       33_554_432, // 32 MiB
			Timeout:        15 * time.Second,
			AllowedSchemes: []string{"https"},
			AllowHosts:     []string{},
			AllowPrivate:   false,
			MaxRedirects:   3,
		},
		Keys:   KeyOptions{MaxLen: 1024},
		Detect: DetectOptions{MaxHeaderBytes: defaultHeaderBytes},
	}
}

func loadOptions(cfg *config.Config) (Options, error) {
	opts := defaultOptions()
	if err := cfg.Unmarshal("storage.safety", &opts); err != nil {
		return Options{}, fmt.Errorf("storage/safety: load options: %w", err)
	}
	return opts, nil
}

func loggerOrDiscard(logger *slog.Logger) *slog.Logger {
	if logger == nil {
		return slog.New(slog.DiscardHandler)
	}
	return logger
}

// Module provides safety.Stripper and safety.Fetcher to the fx graph. CleanKey,
// MustBeLocal, Detect, DetectBytes, and CheckDeclaredType are pure package
// functions usable without injection — magic-byte detection is an in-memory
// byte match with no dial and no decode, so it needs no fx.Provide of its own;
// a caller that wants DetectOptions.MaxHeaderBytes from config can still read
// it off the fx-provided Options.Detect.
var Module = fx.Module(
	"golusoris.storage.safety",
	fx.Provide(loadOptions),
	fx.Provide(newStripper),
	fx.Provide(newFetcher),
)
