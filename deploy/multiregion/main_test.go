// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package main

import (
	"errors"
	"maps"
	"strings"
	"sync"
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

const multiregionProjectName = "golusoris-multiregion"

// withMultiRegionConfig returns a parallel-safe RunOption setting RunInfo.Config.
func withMultiRegionConfig(values map[string]string) pulumi.RunOption {
	copied := maps.Clone(values)
	return func(info *pulumi.RunInfo) {
		info.Config = maps.Clone(copied)
	}
}

// validMultiRegionConfigMap returns minimal valid stack config keys for golusoris-multiregion.
func validMultiRegionConfigMap() map[string]string {
	return map[string]string{
		multiregionProjectName + ":domain":                  "app.example.com",
		multiregionProjectName + ":hostedZoneId":            "ZCALLER",
		multiregionProjectName + ":primaryCertificateArn":   "arn:aws:acm:us-east-1:123456789012:certificate/primary",
		multiregionProjectName + ":secondaryCertificateArn": "arn:aws:acm:us-west-2:123456789012:certificate/secondary",
		multiregionProjectName + ":appImage":                testAppImage,
		multiregionProjectName + ":dbPassword":              "s3cr3t!pass",
	}
}

// runCatchingRequirePanic converts RequireSecret's error panic into a returned error.
func runCatchingRequirePanic(body pulumi.RunFunc) pulumi.RunFunc {
	return func(ctx *pulumi.Context) (err error) {
		defer func() {
			if recovered := recover(); recovered != nil {
				panicErr, ok := recovered.(error)
				if !ok {
					panic(recovered)
				}
				err = panicErr
			}
		}()
		return body(ctx)
	}
}

// TestOrDefault verifies string fallback selection for empty and populated inputs.
func TestOrDefault(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		value    string
		fallback string
		want     string
	}{
		{name: "empty uses fallback", value: "", fallback: "us-east-1", want: "us-east-1"},
		{name: "set overrides fallback", value: "eu-west-1", fallback: "us-east-1", want: "eu-west-1"},
		{name: "both empty", value: "", fallback: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := orDefault(tt.value, tt.fallback); got != tt.want {
				t.Errorf("orDefault(%q, %q) = %q, want %q", tt.value, tt.fallback, got, tt.want)
			}
		})
	}
}

// TestOrDefaultInt verifies integer fallback selection for zero, positive, and negative inputs.
func TestOrDefaultInt(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		value    int
		fallback int
		want     int
	}{
		{name: "zero uses fallback", value: 0, fallback: 8080, want: 8080},
		{name: "positive overrides fallback", value: 9090, fallback: 8080, want: 9090},
		{name: "negative preserved", value: -1, fallback: 8080, want: -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := orDefaultInt(tt.value, tt.fallback); got != tt.want {
				t.Errorf("orDefaultInt(%d, %d) = %d, want %d", tt.value, tt.fallback, got, tt.want)
			}
		})
	}
}

// TestErrorsWrap verifies provider creation error wrapping preserves errors.Is and names the region role.
func TestErrorsWrap(t *testing.T) {
	t.Parallel()
	sentinel := errors.New("provider init failed")
	for _, role := range []string{"primary", "secondary"} {
		t.Run(role, func(t *testing.T) {
			t.Parallel()
			wrapped := errorsWrap(role, sentinel)
			if !errors.Is(wrapped, sentinel) {
				t.Fatalf("errorsWrap(%q) did not wrap sentinel: %v", role, wrapped)
			}
			wantPrefix := "pulumi: create " + role + " provider:"
			if !strings.HasPrefix(wrapped.Error(), wantPrefix) {
				t.Errorf("errorsWrap(%q) = %q, want prefix %q", role, wrapped.Error(), wantPrefix)
			}
		})
	}
}

type multiRegionLoadConfigCase struct {
	name          string
	overrides     map[string]string
	wantPrimary   string
	wantSecondary string
	wantClass     string
	wantEngine    string
	wantPort      int
}

// multiRegionLoadConfigCases returns default and explicit-override cases for loadConfig.
func multiRegionLoadConfigCases() []multiRegionLoadConfigCase {
	return []multiRegionLoadConfigCase{
		{
			name:          "defaults when optional keys absent",
			wantPrimary:   "us-east-1",
			wantSecondary: "us-west-2",
			wantClass:     "db.r6g.large",
			wantEngine:    "16.6",
			wantPort:      8080,
		},
		{
			name: "explicit optional overrides",
			overrides: map[string]string{
				multiregionProjectName + ":primaryRegion":   "eu-central-1",
				multiregionProjectName + ":secondaryRegion": "eu-west-1",
				multiregionProjectName + ":dbInstanceClass": "db.r6g.xlarge",
				multiregionProjectName + ":dbEngineVersion": "16.8",
				multiregionProjectName + ":appPort":         "9000",
			},
			wantPrimary:   "eu-central-1",
			wantSecondary: "eu-west-1",
			wantClass:     "db.r6g.xlarge",
			wantEngine:    "16.8",
			wantPort:      9000,
		},
	}
}

// TestLoadConfigDefaultsAndOverrides verifies optional multiregion config defaults and explicit overrides.
func TestLoadConfigDefaultsAndOverrides(t *testing.T) {
	t.Parallel()
	for _, tt := range multiRegionLoadConfigCases() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfgMap := validMultiRegionConfigMap()
			maps.Copy(cfgMap, tt.overrides)
			got, password := runMultiRegionLoadConfig(t, cfgMap)
			if got.PrimaryRegion != tt.wantPrimary || got.SecondaryRegion != tt.wantSecondary {
				t.Errorf("regions = (%q, %q), want (%q, %q)",
					got.PrimaryRegion, got.SecondaryRegion, tt.wantPrimary, tt.wantSecondary)
			}
			if got.DBInstanceClass != tt.wantClass || got.DBEngineVersion != tt.wantEngine || got.AppPort != tt.wantPort {
				t.Errorf("db/port = (%q, %q, %d), want (%q, %q, %d)",
					got.DBInstanceClass, got.DBEngineVersion, got.AppPort, tt.wantClass, tt.wantEngine, tt.wantPort)
			}
			if password != "s3cr3t!pass" {
				t.Errorf("password = %q, want s3cr3t!pass", password)
			}
		})
	}
}

// runMultiRegionLoadConfig runs loadConfig inside pulumi.RunErr and resolves DBPassword.
func runMultiRegionLoadConfig(t *testing.T, cfgMap map[string]string) (stackConfig, string) {
	t.Helper()
	var (
		mu       sync.Mutex
		loaded   stackConfig
		password string
	)
	err := pulumi.RunErr(func(ctx *pulumi.Context) error {
		cfg, err := loadConfig(ctx)
		if err != nil {
			return err
		}
		mu.Lock()
		loaded = cfg
		mu.Unlock()
		resolved := cfg.DBPassword.ToStringOutput().ApplyT(func(val string) string {
			mu.Lock()
			password = val
			mu.Unlock()
			return val
		})
		ctx.Export("resolvedPassword", resolved)
		return nil
	}, pulumi.WithMocks(multiregionProjectName, "test", &stackMocks{}), withMultiRegionConfig(cfgMap))
	if err != nil {
		t.Fatalf("loadConfig() error = %v", err)
	}
	return loaded, password
}

// invalidMultiRegionConfigCases returns missing and malformed config key mutations.
func invalidMultiRegionConfigCases() []struct {
	name    string
	mutate  func(map[string]string)
	wantSub string
} {
	return []struct {
		name    string
		mutate  func(map[string]string)
		wantSub string
	}{
		{
			name:    "missing domain",
			mutate:  func(m map[string]string) { delete(m, multiregionProjectName+":domain") },
			wantSub: "golusoris-multiregion:domain is required",
		},
		{
			name:    "missing hostedZoneId",
			mutate:  func(m map[string]string) { delete(m, multiregionProjectName+":hostedZoneId") },
			wantSub: "golusoris-multiregion:hostedZoneId is required",
		},
		{
			name:    "missing primaryCertificateArn",
			mutate:  func(m map[string]string) { delete(m, multiregionProjectName+":primaryCertificateArn") },
			wantSub: "golusoris-multiregion:primaryCertificateArn is required",
		},
		{
			name:    "missing secondaryCertificateArn",
			mutate:  func(m map[string]string) { delete(m, multiregionProjectName+":secondaryCertificateArn") },
			wantSub: "golusoris-multiregion:secondaryCertificateArn is required",
		},
		{
			name:    "missing appImage",
			mutate:  func(m map[string]string) { delete(m, multiregionProjectName+":appImage") },
			wantSub: "golusoris-multiregion:appImage is required",
		},
		{
			name:    "mutable tag appImage",
			mutate:  func(m map[string]string) { m[multiregionProjectName+":appImage"] = "example.invalid/app:latest" },
			wantSub: "pulumi: validate appImage: appImage must be repository@sha256:",
		},
		{
			name:    "missing dbPassword",
			mutate:  func(m map[string]string) { delete(m, multiregionProjectName+":dbPassword") },
			wantSub: "golusoris-multiregion:dbPassword",
		},
	}
}

// TestRunRejectsInvalidConfig verifies run fails when required multiregion keys are missing or invalid.
func TestRunRejectsInvalidConfig(t *testing.T) {
	t.Parallel()
	for _, tt := range invalidMultiRegionConfigCases() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := validMultiRegionConfigMap()
			tt.mutate(cfg)
			err := pulumi.RunErr(
				runCatchingRequirePanic(run),
				pulumi.WithMocks(multiregionProjectName, "test", &stackMocks{}),
				withMultiRegionConfig(cfg),
			)
			if err == nil || !strings.Contains(err.Error(), tt.wantSub) {
				t.Fatalf("run() error = %v, want substring %q", err, tt.wantSub)
			}
		})
	}
}

// TestRunRegistersMultiRegionStackAndExportsOutputs verifies multi-region resource counts and exported outputs.
func TestRunRegistersMultiRegionStackAndExportsOutputs(t *testing.T) {
	t.Parallel()
	mocks := &stackMocks{}
	var (
		mu       sync.Mutex
		exported map[string]string
	)
	err := pulumi.RunErr(func(ctx *pulumi.Context) error {
		if runErr := run(ctx); runErr != nil {
			return runErr
		}
		rawExports := ctx.GetCurrentExportMap()
		if len(rawExports) != 3 {
			return errors.New("unexpected multiregion export count")
		}
		resolved := pulumi.All(
			rawExports["primaryALBDNS"],
			rawExports["secondaryALBDNS"],
			rawExports["globalURL"],
		).ApplyT(func(vals []any) string {
			mu.Lock()
			exported = map[string]string{
				"primaryALBDNS":   vals[0].(string),
				"secondaryALBDNS": vals[1].(string),
				"globalURL":       vals[2].(string),
			}
			mu.Unlock()
			return "ok"
		})
		ctx.Export("verified", resolved)
		return nil
	}, pulumi.WithMocks(multiregionProjectName, "test", mocks), withMultiRegionConfig(validMultiRegionConfigMap()))
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}
	assertMultiRegionResourceCounts(t, mocks)
	assertMultiRegionExports(t, exported)
}

// assertMultiRegionResourceCounts checks providers, VPCs, global DB, regional services, and DNS records.
func assertMultiRegionResourceCounts(t *testing.T, mocks *stackMocks) {
	t.Helper()
	wantCounts := map[string]int{
		"pulumi:providers:aws":                    2,
		"aws:ec2/vpc:Vpc":                         2,
		"aws:rds/globalCluster:GlobalCluster":     1,
		"aws:rds/cluster:Cluster":                 2,
		"aws:rds/clusterInstance:ClusterInstance": 2,
		"aws:lb/loadBalancer:LoadBalancer":        2,
		"aws:ecs/service:Service":                 2,
		"aws:route53/record:Record":               2,
	}
	for token, want := range wantCounts {
		if got := len(mocks.findAll(token)); got != want {
			t.Errorf("resource %q count = %d, want %d", token, got, want)
		}
	}
}

// assertMultiRegionExports checks primaryALBDNS, secondaryALBDNS, and globalURL outputs.
func assertMultiRegionExports(t *testing.T, exported map[string]string) {
	t.Helper()
	want := map[string]string{
		"primaryALBDNS":   "golusoris-primary-alb.lb.example.invalid",
		"secondaryALBDNS": "golusoris-secondary-alb.lb.example.invalid",
		"globalURL":       "https://app.example.com",
	}
	for key, wantVal := range want {
		if got := exported[key]; got != wantVal {
			t.Errorf("export %q = %q, want %q", key, got, wantVal)
		}
	}
}

// TestRunFailsOnMockMonitorErrors verifies run surfaces wrapped RPC errors from the mock monitor.
func TestRunFailsOnMockMonitorErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		typeToken string
		errText   string
	}{
		{name: "global cluster", typeToken: "aws:rds/globalCluster:GlobalCluster", errText: "mock global db boom"},
		{name: "ecs service", typeToken: "aws:ecs/service:Service", errText: "mock region svc boom"},
		{name: "route53 record", typeToken: "aws:route53/record:Record", errText: "mock dns boom"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mocks := &stackMocks{
				fail: map[string]error{tt.typeToken: errors.New(tt.errText)},
			}
			err := pulumi.RunErr(
				run,
				pulumi.WithMocks(multiregionProjectName, "test", mocks),
				withMultiRegionConfig(validMultiRegionConfigMap()),
			)
			if err == nil || !strings.Contains(err.Error(), "waiting for RPCs:") || !strings.Contains(err.Error(), tt.errText) {
				t.Fatalf("run() error = %v, want wrapped RPC error containing %q", err, tt.errText)
			}
		})
	}
}

// multiRegionStageErrorCases returns fault-injection targets across every stage of run.
func multiRegionStageErrorCases() []struct {
	name       string
	targetName string
	wantPrefix string
} {
	return []struct {
		name       string
		targetName string
		wantPrefix string
	}{
		{name: "primary provider", targetName: "primary", wantPrefix: "pulumi: create primary provider:"},
		{name: "secondary provider", targetName: "secondary", wantPrefix: "pulumi: create secondary provider:"},
		{name: "primary network", targetName: "golusoris-primary-vpc", wantPrefix: "pulumi: create vpc golusoris-primary:"},
		{name: "secondary network", targetName: "golusoris-secondary-vpc", wantPrefix: "pulumi: create vpc golusoris-secondary:"},
		{name: "global db", targetName: "golusoris-global", wantPrefix: "pulumi: create global cluster:"},
		{name: "primary stack", targetName: "golusoris-primary-alb", wantPrefix: "pulumi: create alb golusoris-primary:"},
		{name: "secondary stack", targetName: "golusoris-secondary-alb", wantPrefix: "pulumi: create alb golusoris-secondary:"},
		{name: "global dns", targetName: "golusoris-record-primary", wantPrefix: "pulumi: create failover record primary:"},
	}
}

// TestRunPropagatesSynchronousStageErrors verifies run propagates errors from each multiregion stage.
func TestRunPropagatesSynchronousStageErrors(t *testing.T) {
	t.Parallel()
	for _, tt := range multiRegionStageErrorCases() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := pulumi.RunErr(func(ctx *pulumi.Context) error {
				if faultErr := injectStackResourceFault(ctx, func(args *pulumi.ResourceTransformationArgs) bool {
					return args.Name == tt.targetName
				}); faultErr != nil {
					return faultErr
				}
				return run(ctx)
			}, pulumi.WithMocks(multiregionProjectName, "test", &stackMocks{}), withMultiRegionConfig(validMultiRegionConfigMap()))
			if err == nil || !strings.Contains(err.Error(), tt.wantPrefix) {
				t.Fatalf("run() error = %v, want prefix %q", err, tt.wantPrefix)
			}
		})
	}
}
