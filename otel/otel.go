// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Package otel wires OpenTelemetry — tracer, meter, and logger — with an
// OTLP gRPC exporter. The SDK registers itself as the global OTel provider
// so [httpx/middleware.OTel] and [httpx/client] produce spans automatically.
//
// A slog-bridge is registered via [otelslog.NewHandler] so every slog call
// is also emitted as an OTel log record. Apps that wire both
// [github.com/plurano/golusoris/core/log] and [otel.Module] get HTTP access logs, app logs, spans,
// and metrics on the same export pipeline.
//
// Config keys (env: APP_OTEL_*):
//
//	otel.enabled             # master switch (default true)
//	otel.endpoint            # OTLP gRPC target, e.g. "otel-collector:4317"
//	otel.insecure            # plaintext gRPC (default true — collectors
//	                         # usually live in-cluster)
//	otel.service.name        # service.name resource attr; defaults to the
//	                         # binary's build-info path / argv basename when
//	                         # unset (see loadOptions)
//	otel.service.version     # service.version
//	otel.service.namespace   # service.namespace
//	otel.sample.ratio        # parent-based ratio sampler, 0-1 (default 1.0)
//	otel.export.traces       # enable trace export (default true)
//	otel.export.metrics      # enable metric export (default true)
//	otel.export.logs         # enable log export (default true)
//	otel.export.prometheus   # serve OTel metrics on the Prometheus registry
//	                         # (default false; works without an OTLP endpoint)
//	otel.logs.trace_ids      # stamp trace_id/span_id/trace_flags on slog
//	                         # records with a span in context (default true;
//	                         # needs otel.enabled)
//
// The module installs a no-op tracer/meter/logger — so app code using the
// OTel API costs nothing and never touches the network — when any of these
// hold: otel.enabled=false (master switch), OTEL_SDK_DISABLED=true (standard
// OTel kill switch), or no OTLP endpoint is configured (neither otel.endpoint
// nor any OTEL_EXPORTER_OTLP_*_ENDPOINT env var is set) and
// otel.export.prometheus is off. The endpoint case is the 12-factor default:
// no collector wired → silently no-op.
package otel

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	otelapi "go.opentelemetry.io/otel"
	otlplog "go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	otlpmetric "go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	otlptrace "go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	nooplog "go.opentelemetry.io/otel/log/noop"
	noopmetric "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	nooptrace "go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/fx"

	"github.com/plurano/golusoris/core/config"
	corelog "github.com/plurano/golusoris/core/log"
)

// providerBuildTimeout bounds resource detection and exporter construction.
const providerBuildTimeout = 10 * time.Second

// Options configures the OTel SDK.
type Options struct {
	Enabled  bool           `koanf:"enabled"`
	Endpoint string         `koanf:"endpoint"`
	Insecure bool           `koanf:"insecure"`
	Service  ServiceOptions `koanf:"service"`
	Sample   SampleOptions  `koanf:"sample"`
	Export   ExportOptions  `koanf:"export"`
	Logs     LogsOptions    `koanf:"logs"`
}

// ServiceOptions identifies the service in OTel resource attributes.
type ServiceOptions struct {
	Name      string `koanf:"name"`
	Version   string `koanf:"version"`
	Namespace string `koanf:"namespace"`
}

// SampleOptions tunes trace sampling.
type SampleOptions struct {
	Ratio float64 `koanf:"ratio"`
}

// ExportOptions toggles per-signal export. Useful when a collector only
// accepts one signal type or an app is noisy in one dimension.
type ExportOptions struct {
	Traces  bool `koanf:"traces"`
	Metrics bool `koanf:"metrics"`
	Logs    bool `koanf:"logs"`
	// Prometheus adds a pull reader that serves every OTel instrument on the
	// app's Prometheus registry, so /metrics shows them with exemplars. It
	// needs no OTLP endpoint; traces and logs still do.
	Prometheus bool `koanf:"prometheus"`
}

// DefaultOptions returns the opinionated defaults.
func DefaultOptions() Options {
	return Options{
		Enabled:  true,
		Insecure: true,
		Sample:   SampleOptions{Ratio: 1.0},
		Export:   ExportOptions{Traces: true, Metrics: true, Logs: true},
		Logs:     LogsOptions{TraceIDs: true},
	}
}

// Providers bundles the three signal providers so Shutdown can tear them
// all down in one call. Apps can inject this if they need the underlying
// SDK handles (most don't — use the global API via otel.Tracer / Meter /
// slog.Default).
type Providers struct {
	Tracer *sdktrace.TracerProvider
	Meter  *sdkmetric.MeterProvider
	Logger *sdklog.LoggerProvider

	shutdownOnce sync.Once
	shutdownErr  error
}

// Shutdown flushes + stops the providers. Errors from individual
// providers are joined so one failure doesn't hide the others.
func (p *Providers) Shutdown(ctx context.Context) error {
	p.shutdownOnce.Do(func() {
		p.detachGlobals()
		p.shutdownErr = p.shutdown(ctx)
	})
	return p.shutdownErr
}

func (p *Providers) shutdown(ctx context.Context) error {
	var errs []error
	if p.Tracer != nil {
		if err := p.Tracer.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("otel: tracer shutdown: %w", err))
		}
	}
	if p.Meter != nil {
		if err := p.Meter.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("otel: meter shutdown: %w", err))
		}
	}
	if p.Logger != nil {
		if err := p.Logger.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("otel: logger shutdown: %w", err))
		}
	}
	return errors.Join(errs...)
}

func (p *Providers) detachGlobals() {
	if p.Tracer != nil && otelapi.GetTracerProvider() == p.Tracer {
		otelapi.SetTracerProvider(nooptrace.NewTracerProvider())
	}
	if p.Meter != nil && otelapi.GetMeterProvider() == p.Meter {
		otelapi.SetMeterProvider(noopmetric.NewMeterProvider())
	}
	if p.Logger != nil && otelapi.GetLoggerProvider() == p.Logger {
		otelapi.SetLoggerProvider(nooplog.NewLoggerProvider())
	}
}

// New constructs the providers, registers them as OTel globals, installs the
// W3C TraceContext + Baggage propagator, and returns a Providers handle.
// Apps usually don't call this directly — use [Module].
//
// New degrades to a silent no-op (empty Providers, global OTel stays no-op,
// no exporter, no network) when any of these hold:
//   - opts.Enabled is false (master switch),
//   - OTEL_SDK_DISABLED=true (standard OTel kill switch), or
//   - no OTLP endpoint is configured via otel.endpoint or the standard
//     OTEL_EXPORTER_OTLP_*_ENDPOINT env vars (12-factor default) and
//     otel.export.prometheus is off.
//
// otel.export.prometheus registers on prometheus.DefaultRegisterer; use
// [NewWithRegisterer] for another registry.
func New(ctx context.Context, opts Options) (*Providers, error) {
	return NewWithRegisterer(ctx, opts, prometheus.DefaultRegisterer)
}

// NewWithRegisterer is [New] with the registerer otel.export.prometheus
// registers its collector on; nil means prometheus.DefaultRegisterer.
func NewWithRegisterer(ctx context.Context, opts Options, reg prometheus.Registerer) (*Providers, error) {
	if skipOTel(opts) {
		return &Providers{}, nil
	}
	res, err := buildResource(ctx, opts)
	if err != nil {
		return nil, fmt.Errorf("otel: resource: %w", err)
	}

	providers := &Providers{}
	if err := buildProviders(ctx, res, opts, reg, providers); err != nil {
		return nil, cleanupPartialProviders(ctx, providers, err)
	}

	installGlobals(providers)
	otelapi.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	return providers, nil
}

func cleanupPartialProviders(parent context.Context, providers *Providers, buildErr error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	defer cancel()
	if err := providers.Shutdown(ctx); err != nil {
		return errors.Join(buildErr, fmt.Errorf("otel: clean up partial providers: %w", err))
	}
	return buildErr
}

func installGlobals(providers *Providers) {
	if providers.Tracer != nil {
		otelapi.SetTracerProvider(providers.Tracer)
	}
	if providers.Meter != nil {
		otelapi.SetMeterProvider(providers.Meter)
	}
	if providers.Logger != nil {
		otelapi.SetLoggerProvider(providers.Logger)
	}
}

// skipOTel reports whether New must degrade to a silent no-op — see New's
// doc comment for the three conditions.
func skipOTel(opts Options) bool {
	return !opts.Enabled || sdkDisabled() || (!exporterConfigured(opts) && !opts.Export.Prometheus)
}

// buildProviders builds every enabled signal; OTLP-backed signals only when an
// endpoint is configured, the Prometheus pull reader regardless.
func buildProviders(ctx context.Context, res *resource.Resource, opts Options, reg prometheus.Registerer, providers *Providers) error {
	otlp := exporterConfigured(opts)
	if err := buildTracer(ctx, res, opts, otlp, providers); err != nil {
		return err
	}
	if err := buildMeter(ctx, res, opts, otlp, reg, providers); err != nil {
		return err
	}
	return buildLogger(ctx, res, opts, otlp, providers)
}

// buildTracer builds the tracer provider when trace export is enabled.
func buildTracer(ctx context.Context, res *resource.Resource, opts Options, otlp bool, providers *Providers) error {
	if !otlp || !opts.Export.Traces {
		return nil
	}
	p, err := buildTracerProvider(ctx, res, opts)
	if err != nil {
		return err
	}
	providers.Tracer = p
	return nil
}

// buildMeter builds the meter provider when OTLP or Prometheus metric export
// is enabled.
func buildMeter(ctx context.Context, res *resource.Resource, opts Options, otlp bool, reg prometheus.Registerer, providers *Providers) error {
	readers, err := meterReaders(ctx, opts, otlp, reg)
	if err != nil {
		return err
	}
	if len(readers) == 0 {
		return nil
	}
	providers.Meter = sdkmetric.NewMeterProvider(append(readers, sdkmetric.WithResource(res))...)
	return nil
}

// buildLogger builds the logger provider when log export is enabled.
func buildLogger(ctx context.Context, res *resource.Resource, opts Options, otlp bool, providers *Providers) error {
	if !otlp || !opts.Export.Logs {
		return nil
	}
	p, err := buildLoggerProvider(ctx, res, opts)
	if err != nil {
		return err
	}
	providers.Logger = p
	return nil
}

func buildResource(ctx context.Context, opts Options) (*resource.Resource, error) {
	attrs := make([]attributeKV, 0, 3+8)
	attrs = append(
		attrs,
		attributeKV{semconv.ServiceNameKey, opts.Service.Name},
		attributeKV{semconv.ServiceVersionKey, opts.Service.Version},
		attributeKV{semconv.ServiceNamespaceKey, opts.Service.Namespace},
	)
	// Pull pod metadata from the k8s downward API (matches log package convention).
	attrs = append(attrs, podInfoAttrs()...)

	resOpts := []resource.Option{
		resource.WithFromEnv(),
		resource.WithProcess(),
		resource.WithTelemetrySDK(),
		resource.WithAttributes(toKVs(attrs)...),
	}
	res, err := resource.New(ctx, resOpts...)
	if err != nil {
		return nil, fmt.Errorf("resource.New: %w", err)
	}
	return res, nil
}

func buildTracerProvider(ctx context.Context, res *resource.Resource, opts Options) (*sdktrace.TracerProvider, error) {
	exp, err := otlptrace.New(
		ctx,
		dialOpts(opts)...,
	)
	if err != nil {
		return nil, fmt.Errorf("otel: trace exporter: %w", err)
	}
	return sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exp, sdktrace.WithBatchTimeout(5*time.Second)),
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(opts.Sample.Ratio))),
	), nil
}

// meterReaders builds the Prometheus pull reader first: it starts no
// goroutine, so a later OTLP failure only has to shut it down.
func meterReaders(ctx context.Context, opts Options, otlp bool, reg prometheus.Registerer) ([]sdkmetric.Option, error) {
	readers := make([]sdkmetric.Option, 0, 3)
	var pull sdkmetric.Reader
	if opts.Export.Prometheus {
		r, err := newPrometheusReader(ctx, reg)
		if err != nil {
			return nil, err
		}
		pull = r
		readers = append(readers, sdkmetric.WithReader(r))
	}
	if !otlp || !opts.Export.Metrics {
		return readers, nil
	}
	exp, err := otlpmetric.New(ctx, metricDialOpts(opts)...)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("otel: metric exporter: %w", err), shutdownReader(ctx, pull))
	}
	return append(readers, sdkmetric.WithReader(sdkmetric.NewPeriodicReader(exp, sdkmetric.WithInterval(15*time.Second)))), nil
}

func buildLoggerProvider(ctx context.Context, res *resource.Resource, opts Options) (*sdklog.LoggerProvider, error) {
	exp, err := otlplog.New(ctx, logDialOpts(opts)...)
	if err != nil {
		return nil, fmt.Errorf("otel: log exporter: %w", err)
	}
	return sdklog.NewLoggerProvider(
		sdklog.WithProcessor(sdklog.NewBatchProcessor(exp)),
		sdklog.WithResource(res),
	), nil
}

// loadOptions unmarshals config into Options. When Enabled=true and
// otel.service.name was not set, it defaults the name from the binary's build
// info / argv (see [defaultServiceName]) so a shared bootstrap can enable OTel
// fleet-wide with zero per-binary config (issue #254). It errors only when the
// name can be neither configured nor derived.
func loadOptions(cfg *config.Config) (Options, error) {
	opts := DefaultOptions()
	if err := cfg.Unmarshal("otel", &opts); err != nil {
		return Options{}, fmt.Errorf("otel: load options: %w", err)
	}
	if opts.Enabled && opts.Service.Name == "" {
		opts.Service.Name = defaultServiceName()
	}
	if opts.Enabled && opts.Service.Name == "" {
		return Options{}, errors.New("otel: otel.service.name is required when otel is enabled and cannot be derived from build info or argv")
	}
	return opts, nil
}

// ModuleWithSlogBridge adds the slog → OTel logs bridge. With
// [corelog.Module] in the graph the injected *slog.Logger (and therefore
// slog.Default) fans every record out to the OTel logger provider; with an
// app-supplied *slog.Logger only slog.Default gains the bridge. Apps that want
// every slog call exported as an OTel log record include this module (in
// addition to [Module]).
//
// Kept separate from [Module] because some apps use slog but route logs
// through Sentry + stdout only, not OTel.
var ModuleWithSlogBridge = fx.Module(
	"golusoris.otel.slog_bridge",
	fx.Provide(newBridgeState),
	fx.Provide(corelog.AsMiddleware(bridgeMiddleware)),
	fx.Invoke(installDefaultBridge),
)

// Module provides *Providers, wires lifecycle shutdown, and contributes
// [TraceHandler] to the core/log middleware group (otel.logs.trace_ids).
// Requires config.Module + log.Module already present. The providers are
// built at app start, so the OTel globals are live without an explicit
// *Providers consumer. The module degrades to a no-op (empty Providers,
// global OTel stays no-op, no network) when otel.enabled is false,
// OTEL_SDK_DISABLED=true, or no OTLP endpoint is configured — see [New].
var Module = fx.Module(
	"golusoris.otel",
	fx.Provide(loadOptions),
	fx.Provide(newModuleProviders),
	fx.Provide(corelog.AsMiddleware(traceMiddleware)),
	fx.Invoke(logConfigured),
)

// moduleProvidersParams lets an app hand its own Prometheus registry to
// otel.export.prometheus; without one the default registerer is used.
type moduleProvidersParams struct {
	fx.In

	Lifecycle  fx.Lifecycle
	Options    Options
	Registerer prometheus.Registerer `optional:"true"`
}

// newModuleProviders builds the providers without depending on *slog.Logger,
// so log middleware can depend on *Providers without a cycle.
func newModuleProviders(p moduleProvidersParams) (*Providers, error) {
	// Exporters and resource detection use ctx only while constructing.
	ctx, cancel := context.WithTimeout(context.Background(), providerBuildTimeout)
	defer cancel()
	providers, err := NewWithRegisterer(ctx, p.Options, p.Registerer)
	if err != nil {
		return nil, err
	}
	p.Lifecycle.Append(fx.Hook{
		OnStop: func(ctx context.Context) error {
			return providers.Shutdown(ctx)
		},
	})
	return providers, nil
}

func logConfigured(logger *slog.Logger, opts Options, providers *Providers) {
	logger.Info(
		"otel: configured",
		slog.Bool("enabled", opts.Enabled),
		slog.Bool("active", providers.Tracer != nil || providers.Meter != nil || providers.Logger != nil),
		slog.String("endpoint", opts.Endpoint),
		slog.String("service", opts.Service.Name),
	)
}
