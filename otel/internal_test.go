// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package otel

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	otelapi "go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/sdk/resource"

	"github.com/plurano/golusoris/core/config"
)

func TestPartialProviderFailureNeverPublishesGlobals(t *testing.T) {
	t.Parallel()
	previousTracer := otelapi.GetTracerProvider()
	providers := &Providers{}
	valid := Options{
		Insecure: true,
		Endpoint: "127.0.0.1:1",
		Sample:   SampleOptions{Ratio: 1},
		Export:   ExportOptions{Traces: true},
	}
	if err := buildTracer(context.Background(), resource.Empty(), valid, true, providers); err != nil {
		t.Fatalf("buildTracer: %v", err)
	}
	if got := otelapi.GetTracerProvider(); got != previousTracer {
		t.Fatalf("tracer global changed before complete construction: %T", got)
	}

	invalid := Options{
		Insecure: true,
		Endpoint: "bad\x00host",
		Export:   ExportOptions{Metrics: true},
	}
	buildErr := buildMeter(context.Background(), resource.Empty(), invalid, true, nil, providers)
	if buildErr == nil {
		t.Fatal("buildMeter: expected invalid endpoint error")
	}
	if err := cleanupPartialProviders(context.Background(), providers, buildErr); err == nil {
		t.Fatal("cleanupPartialProviders: expected original build error")
	}
	if got := otelapi.GetTracerProvider(); got != previousTracer {
		t.Fatalf("tracer global changed after partial failure: %T", got)
	}
}

func TestDefaultOptions_enabled(t *testing.T) {
	t.Parallel()
	opts := DefaultOptions()
	if !opts.Enabled {
		t.Error("Enabled = false, want true")
	}
}

func TestDefaultOptions_sampleRatio(t *testing.T) {
	t.Parallel()
	opts := DefaultOptions()
	if opts.Sample.Ratio != 1.0 {
		t.Errorf("Sample.Ratio = %v, want 1.0", opts.Sample.Ratio)
	}
}

func TestDefaultOptions_insecure(t *testing.T) {
	t.Parallel()
	opts := DefaultOptions()
	if !opts.Insecure {
		t.Error("Insecure = false, want true")
	}
}

func TestDefaultOptions_exportToggles(t *testing.T) {
	t.Parallel()
	opts := DefaultOptions()
	if !opts.Export.Traces {
		t.Error("Export.Traces = false, want true")
	}
	if !opts.Export.Metrics {
		t.Error("Export.Metrics = false, want true")
	}
	if !opts.Export.Logs {
		t.Error("Export.Logs = false, want true")
	}
}

func TestLoadOptions_defaultsServiceName(t *testing.T) {
	t.Parallel()
	cfg, err := config.New(config.Options{EnvPrefix: "TEST_OTEL_"})
	if err != nil {
		t.Fatal(err)
	}
	// Default opts have Enabled=true but no configured service name; loadOptions
	// must derive one from build info / argv instead of erroring (issue #254).
	opts, err := loadOptions(cfg)
	if err != nil {
		t.Fatalf("loadOptions() should derive a service name, got error: %v", err)
	}
	if opts.Service.Name == "" {
		t.Error("Service.Name = \"\", want a derived name")
	}
	// Under `go test`, the build-info path is "<module>/otel.test", so the
	// derived name is "otel" (last segment, extension stripped).
	if opts.Service.Name != "otel" {
		t.Errorf("Service.Name = %q, want %q", opts.Service.Name, "otel")
	}
}

func TestLoadOptions_explicitServiceNameOverridesDerived(t *testing.T) {
	// t.Setenv is incompatible with t.Parallel().
	t.Setenv("TEST_OTEL3_OTEL_SERVICE_NAME", "myapp")
	cfg, err := config.New(config.Options{EnvPrefix: "TEST_OTEL3_"})
	if err != nil {
		t.Fatal(err)
	}
	opts, err := loadOptions(cfg)
	if err != nil {
		t.Fatalf("loadOptions(): %v", err)
	}
	if opts.Service.Name != "myapp" {
		t.Errorf("Service.Name = %q, want %q (explicit config must win)", opts.Service.Name, "myapp")
	}
}

func TestDefaultServiceName_derivesFromBuildInfo(t *testing.T) {
	t.Parallel()
	// The test binary's build-info path ends in "otel.test", so the derived
	// name strips the ".test" extension down to "otel".
	if got := defaultServiceName(); got != "otel" {
		t.Errorf("defaultServiceName() = %q, want %q", got, "otel")
	}
}

func TestCleanServiceName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"plain", "server", "server"},
		{"strips exe extension", "server.exe", "server"},
		{"strips test extension", "otel.test", "otel"},
		{"dot sentinel", ".", ""},
		{"separator sentinel", string(filepath.Separator), ""},
		{"empty", "", ""},
		{"keeps dotted name", "my.svc", "my"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := cleanServiceName(tc.in); got != tc.want {
				t.Errorf("cleanServiceName(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// TestSkipOTel_disabled is the master-switch case: Enabled=false always
// skips, regardless of endpoint/env.
func TestSkipOTel_disabled(t *testing.T) {
	t.Parallel()
	if !skipOTel(Options{Enabled: false, Endpoint: "127.0.0.1:1"}) {
		t.Error("skipOTel(Enabled: false) = false, want true")
	}
}

// TestSkipOTel_sdkDisabledEnv proves the OTEL_SDK_DISABLED kill switch skips
// even with an endpoint configured.
func TestSkipOTel_sdkDisabledEnv(t *testing.T) {
	// t.Setenv is incompatible with t.Parallel().
	t.Setenv("OTEL_SDK_DISABLED", "true")
	if !skipOTel(Options{Enabled: true, Endpoint: "127.0.0.1:1"}) {
		t.Error("skipOTel with OTEL_SDK_DISABLED=true = false, want true")
	}
}

// TestSkipOTel_noEndpoint is the boundary case: enabled, no kill switch, but
// no OTLP endpoint configured anywhere — the 12-factor default.
func TestSkipOTel_noEndpoint(t *testing.T) {
	// t.Setenv is incompatible with t.Parallel().
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_METRICS_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", "")
	t.Setenv("OTEL_SDK_DISABLED", "")
	if !skipOTel(Options{Enabled: true, Endpoint: ""}) {
		t.Error("skipOTel with no endpoint = false, want true")
	}
}

// TestSkipOTel_configured is the negative case: none of the skip conditions
// hold, so New should proceed to build real providers.
func TestSkipOTel_configured(t *testing.T) {
	// t.Setenv is incompatible with t.Parallel().
	t.Setenv("OTEL_SDK_DISABLED", "")
	if skipOTel(Options{Enabled: true, Endpoint: "127.0.0.1:1"}) {
		t.Error("skipOTel with enabled+endpoint = true, want false")
	}
}

func TestLoadOptions_disabledSkipsServiceNameCheck(t *testing.T) {
	// t.Setenv is incompatible with t.Parallel()
	t.Setenv("TEST_OTEL2_OTEL_ENABLED", "false")
	cfg, err := config.New(config.Options{EnvPrefix: "TEST_OTEL2_"})
	if err != nil {
		t.Fatal(err)
	}
	opts, err := loadOptions(cfg)
	if err != nil {
		t.Fatalf("loadOptions() with enabled=false should not require service name: %v", err)
	}
	if opts.Enabled {
		t.Error("Enabled = true, want false")
	}
}

func TestPrometheusReaderShutDownWhenOTLPMetricExporterFails(t *testing.T) { //nolint:paralleltest // Swaps the global OTel error handler.
	var handled atomic.Int32
	prev := otelapi.GetErrorHandler()
	otelapi.SetErrorHandler(otelapi.ErrorHandlerFunc(func(error) { handled.Add(1) }))
	t.Cleanup(func() { otelapi.SetErrorHandler(prev) })

	reg := prometheus.NewRegistry()
	opts := Options{Insecure: true, Endpoint: "bad\x00host", Export: ExportOptions{Metrics: true, Prometheus: true}}
	providers := &Providers{}
	if err := buildMeter(context.Background(), resource.Empty(), opts, true, reg, providers); err == nil {
		t.Fatal("buildMeter: expected invalid endpoint error")
	}
	if providers.Meter != nil {
		t.Fatal("meter provider published after a failed build")
	}
	if _, err := reg.Gather(); err != nil {
		t.Fatalf("gather: %v", err)
	}
	if n := handled.Load(); n != 0 {
		t.Fatalf("orphaned OTel collector reported %d errors on one scrape", n)
	}
}
