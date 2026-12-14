// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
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

type multiRegionRunCase struct {
	name              string
	overrides         map[string]string
	wantPrimaryRegion string
	wantSecondaryReg  string
	wantPrimaryCert   string
	wantSecondaryCert string
}

// multiRegionRunCases returns default and non-default region stack configurations for run.
func multiRegionRunCases() []multiRegionRunCase {
	return []multiRegionRunCase{
		{
			name:              "default regions",
			wantPrimaryRegion: "us-east-1",
			wantSecondaryReg:  "us-west-2",
			wantPrimaryCert:   "arn:aws:acm:us-east-1:123456789012:certificate/primary",
			wantSecondaryCert: "arn:aws:acm:us-west-2:123456789012:certificate/secondary",
		},
		{
			name: "configured non-default regions",
			overrides: map[string]string{
				multiregionProjectName + ":primaryRegion":           "eu-central-1",
				multiregionProjectName + ":secondaryRegion":         "ap-northeast-1",
				multiregionProjectName + ":primaryCertificateArn":   "arn:aws:acm:eu-central-1:123456789012:certificate/primary-eu",
				multiregionProjectName + ":secondaryCertificateArn": "arn:aws:acm:ap-northeast-1:123456789012:certificate/secondary-ap",
			},
			wantPrimaryRegion: "eu-central-1",
			wantSecondaryReg:  "ap-northeast-1",
			wantPrimaryCert:   "arn:aws:acm:eu-central-1:123456789012:certificate/primary-eu",
			wantSecondaryCert: "arn:aws:acm:ap-northeast-1:123456789012:certificate/secondary-ap",
		},
	}
}

// runMultiRegionStackForTest executes run under mocks and resolves the three stack exports.
func runMultiRegionStackForTest(t *testing.T, cfgMap map[string]string) (*stackMocks, map[string]string) {
	t.Helper()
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
	}, pulumi.WithMocks(multiregionProjectName, "test", mocks), withMultiRegionConfig(cfgMap))
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}
	return mocks, exported
}

// TestRunRegistersMultiRegionStackAndExportsOutputs verifies multi-region resource wiring and exported outputs.
func TestRunRegistersMultiRegionStackAndExportsOutputs(t *testing.T) {
	t.Parallel()
	for _, tt := range multiRegionRunCases() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfgMap := validMultiRegionConfigMap()
			maps.Copy(cfgMap, tt.overrides)
			mocks, exported := runMultiRegionStackForTest(t, cfgMap)
			assertMultiRegionResourceCounts(t, mocks)
			assertMultiRegionExports(t, exported)
			assertMultiRegionProviderRegions(t, mocks, tt.wantPrimaryRegion, tt.wantSecondaryReg)
			assertMultiRegionResourceProviders(t, mocks)
			assertMultiRegionNetworkPlacement(t, mocks)
			assertMultiRegionSubnetAZs(t, mocks, tt.wantPrimaryRegion, tt.wantSecondaryReg)
			assertMultiRegionListenerCerts(t, mocks, tt.wantPrimaryCert, tt.wantSecondaryCert)
			assertMultiRegionTaskDSNs(t, mocks)
		})
	}
}

// assertMultiRegionProviderRegions verifies primary and secondary AWS provider region inputs.
func assertMultiRegionProviderRegions(t *testing.T, mocks *stackMocks, wantPrimary, wantSecondary string) {
	t.Helper()
	providers := mocks.findAll("pulumi:providers:aws")
	if len(providers) != 2 {
		t.Fatalf("provider count = %d, want 2", len(providers))
	}
	byName := make(map[string]string, len(providers))
	for _, prov := range providers {
		byName[prov.name] = prov.inputs["region"].StringValue()
	}
	if byName["primary"] != wantPrimary {
		t.Errorf("primary provider region = %q, want %q", byName["primary"], wantPrimary)
	}
	if byName["secondary"] != wantSecondary {
		t.Errorf("secondary provider region = %q, want %q", byName["secondary"], wantSecondary)
	}
}

// resourceRegionRole maps exact or hyphen-prefixed golusoris-primary and golusoris-secondary names to their region role.
func resourceRegionRole(name string) (string, bool) {
	if name == "golusoris-primary" || strings.HasPrefix(name, "golusoris-primary-") {
		return "primary", true
	}
	if name == "golusoris-secondary" || strings.HasPrefix(name, "golusoris-secondary-") {
		return "secondary", true
	}
	return "", false
}

// assertMultiRegionResourceProviders verifies regional resources, RDS clusters, and the global cluster use expected AWS providers.
func assertMultiRegionResourceProviders(t *testing.T, mocks *stackMocks) {
	t.Helper()
	counts := make(map[string]int, 2)
	for _, call := range mocks.allCalls() {
		role, ok := resourceRegionRole(call.name)
		if !ok {
			continue
		}
		counts[role]++
		if !strings.Contains(call.provider, "pulumi:providers:aws::"+role) {
			t.Errorf("resource %s provider = %q, want %s provider", call.name, call.provider, role)
		}
	}
	if counts["primary"] == 0 || counts["secondary"] == 0 {
		t.Fatalf("regional resource counts = (%d, %d), want both > 0", counts["primary"], counts["secondary"])
	}
	assertMultiRegionRDSClustersRecorded(t, mocks)
	assertMultiRegionGlobalClusterProvider(t, mocks)
}

// assertMultiRegionRDSClustersRecorded verifies writer and replica RDS clusters are recorded with exact regional names.
func assertMultiRegionRDSClustersRecorded(t *testing.T, mocks *stackMocks) {
	t.Helper()
	clusters := mocks.findAll("aws:rds/cluster:Cluster")
	if len(clusters) != 2 {
		t.Fatalf("rds cluster count = %d, want 2", len(clusters))
	}
	byName := make(map[string]recordedCall, len(clusters))
	for _, cluster := range clusters {
		byName[cluster.name] = cluster
	}
	for _, wantName := range []string{"golusoris-primary", "golusoris-secondary"} {
		cluster, ok := byName[wantName]
		if !ok {
			t.Errorf("rds cluster %q not recorded", wantName)
			continue
		}
		if gotID := propertyStringValue(cluster.inputs["clusterIdentifier"]); gotID != wantName {
			t.Errorf("rds cluster %q clusterIdentifier = %q, want %q", wantName, gotID, wantName)
		}
	}
}

// assertMultiRegionGlobalClusterProvider verifies golusoris-global is registered with the primary AWS provider.
func assertMultiRegionGlobalClusterProvider(t *testing.T, mocks *stackMocks) {
	t.Helper()
	globals := mocks.findAll("aws:rds/globalCluster:GlobalCluster")
	if len(globals) != 1 {
		t.Fatalf("global cluster count = %d, want 1", len(globals))
	}
	global := globals[0]
	if global.name != "golusoris-global" {
		t.Fatalf("global cluster name = %q, want %q", global.name, "golusoris-global")
	}
	if gotID := propertyStringValue(global.inputs["globalClusterIdentifier"]); gotID != "golusoris-global" {
		t.Errorf("global cluster identifier = %q, want %q", gotID, "golusoris-global")
	}
	if !strings.Contains(global.provider, "pulumi:providers:aws::primary") {
		t.Errorf("resource %s provider = %q, want primary provider", global.name, global.provider)
	}
}

// subnetExpectedRegion maps a regional resource name to primaryRegion or secondaryRegion via resourceRegionRole.
func subnetExpectedRegion(name, primaryRegion, secondaryRegion string) (string, bool) {
	role, ok := resourceRegionRole(name)
	if !ok {
		return "", false
	}
	if role == "primary" {
		return primaryRegion, true
	}
	return secondaryRegion, true
}

// regionNameCase holds one input and expected classification for regional resource names.
type regionNameCase struct {
	name       string
	wantRole   string
	wantRegion string
	wantOK     bool
}

// regionNameCases returns exact, hyphen-prefixed, and non-matching resource name cases.
func regionNameCases() []regionNameCase {
	return []regionNameCase{
		{name: "golusoris-primary", wantRole: "primary", wantRegion: "us-east-1", wantOK: true},
		{name: "golusoris-primary-public-a", wantRole: "primary", wantRegion: "us-east-1", wantOK: true},
		{name: "golusoris-secondary", wantRole: "secondary", wantRegion: "us-west-2", wantOK: true},
		{name: "golusoris-secondary-private-b", wantRole: "secondary", wantRegion: "us-west-2", wantOK: true},
		{name: "golusoris-primaryextra", wantOK: false},
		{name: "golusoris-secondaryextra", wantOK: false},
		{name: "golusoris-global", wantOK: false},
		{name: "golusoris-record-primary", wantOK: false},
		{name: "golusoris-record-secondary", wantOK: false},
	}
}

// TestResourceRegionRoleAndSubnetExpectedRegion verifies exact, prefixed, and boundary regional name classification.
func TestResourceRegionRoleAndSubnetExpectedRegion(t *testing.T) {
	t.Parallel()
	for _, tt := range regionNameCases() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			gotRole, gotOK := resourceRegionRole(tt.name)
			if gotOK != tt.wantOK || gotRole != tt.wantRole {
				t.Errorf("resourceRegionRole(%q) = (%q, %v), want (%q, %v)", tt.name, gotRole, gotOK, tt.wantRole, tt.wantOK)
			}
			gotRegion, gotRegOK := subnetExpectedRegion(tt.name, "us-east-1", "us-west-2")
			if gotRegOK != tt.wantOK || gotRegion != tt.wantRegion {
				t.Errorf("subnetExpectedRegion(%q) = (%q, %v), want (%q, %v)", tt.name, gotRegion, gotRegOK, tt.wantRegion, tt.wantOK)
			}
		})
	}
}

// assertMultiRegionSubnetAZs verifies every subnet availabilityZone starts with and matches its region AZ.
func assertMultiRegionSubnetAZs(t *testing.T, mocks *stackMocks, primaryRegion, secondaryRegion string) {
	t.Helper()
	subnets := mocks.findAll("aws:ec2/subnet:Subnet")
	if len(subnets) != 8 {
		t.Fatalf("subnet count = %d, want 8", len(subnets))
	}
	for _, subnet := range subnets {
		wantRegion, ok := subnetExpectedRegion(subnet.name, primaryRegion, secondaryRegion)
		if !ok {
			t.Fatalf("unexpected subnet name %q", subnet.name)
		}
		gotAZ := subnet.inputs["availabilityZone"].StringValue()
		wantAZ := wantRegion + subnet.name[len(subnet.name)-1:]
		if !strings.HasPrefix(gotAZ, wantRegion) || gotAZ != wantAZ {
			t.Errorf("subnet %s availabilityZone = %q, want %q", subnet.name, gotAZ, wantAZ)
		}
	}
}

// assertMultiRegionListenerCerts verifies each region's HTTPS listener carries its regional ACM certificate.
func assertMultiRegionListenerCerts(t *testing.T, mocks *stackMocks, wantPrimaryCert, wantSecondaryCert string) {
	t.Helper()
	listeners := mocks.findAll("aws:lb/listener:Listener")
	if len(listeners) != 2 {
		t.Fatalf("listener count = %d, want 2", len(listeners))
	}
	byName := make(map[string]string, len(listeners))
	for _, listener := range listeners {
		byName[listener.name] = listener.inputs["certificateArn"].StringValue()
	}
	if byName["golusoris-primary-listener"] != wantPrimaryCert {
		t.Errorf("primary listener cert = %q, want %q", byName["golusoris-primary-listener"], wantPrimaryCert)
	}
	if byName["golusoris-secondary-listener"] != wantSecondaryCert {
		t.Errorf("secondary listener cert = %q, want %q", byName["golusoris-secondary-listener"], wantSecondaryCert)
	}
}

// propertyStringValue unwraps an optional Pulumi secret wrapper and returns its string value.
func propertyStringValue(prop resource.PropertyValue) string {
	if prop.IsSecret() {
		prop = prop.SecretValue().Element
	}
	if !prop.IsString() {
		return ""
	}
	return prop.StringValue()
}

// propertyStringSlice converts an array PropertyValue into its string elements.
func propertyStringSlice(prop resource.PropertyValue) []string {
	if !prop.IsArray() {
		return nil
	}
	arr := prop.ArrayValue()
	out := make([]string, 0, len(arr))
	for _, elem := range arr {
		out = append(out, propertyStringValue(elem))
	}
	return out
}

// serviceSubnetIDs extracts networkConfiguration.subnets from an ECS service call.
func serviceSubnetIDs(call recordedCall) []string {
	netCfg, ok := call.inputs["networkConfiguration"]
	if !ok || !netCfg.IsObject() {
		return nil
	}
	return propertyStringSlice(netCfg.ObjectValue()["subnets"])
}

// checkCallPublicSubnets verifies ALB and ECS service public subnet IDs for role and returns checks performed.
func checkCallPublicSubnets(t *testing.T, call recordedCall, role string, want []string) int {
	t.Helper()
	switch call.typeToken {
	case "aws:lb/loadBalancer:LoadBalancer":
		wantName := "golusoris-" + role + "-alb"
		if got := propertyStringSlice(call.inputs["subnets"]); call.name != wantName || !slices.Equal(got, want) {
			t.Errorf("alb %s subnets = %v, want %s %v", call.name, got, wantName, want)
		}
		return 1
	case "aws:ecs/service:Service":
		wantName := "golusoris-" + role + "-svc"
		if got := serviceSubnetIDs(call); call.name != wantName || !slices.Equal(got, want) {
			t.Errorf("service %s networkConfiguration.subnets = %v, want %s %v", call.name, got, wantName, want)
		}
		return 1
	default:
		return 0
	}
}

// expectedRegionVPCResourceNames returns the ordered logical names of VPC-bound resources for role.
func expectedRegionVPCResourceNames(role string) []string {
	return []string{
		"golusoris-" + role + "-igw",
		"golusoris-" + role + "-public-rt",
		"golusoris-" + role + "-private-rt",
		"golusoris-" + role + "-public-a",
		"golusoris-" + role + "-public-b",
		"golusoris-" + role + "-private-a",
		"golusoris-" + role + "-private-b",
		"golusoris-" + role + "-alb-sg",
		"golusoris-" + role + "-task-sg",
		"golusoris-" + role + "-tg",
		"golusoris-" + role + "-db-sg",
	}
}

// indexCallsByName indexes recorded calls by logical resource name and flags duplicate registrations.
func indexCallsByName(tb testing.TB, calls []recordedCall) map[string]recordedCall {
	tb.Helper()
	byName := make(map[string]recordedCall, len(calls))
	for _, call := range calls {
		if _, exists := byName[call.name]; exists {
			tb.Errorf("duplicate regional resource %s recorded", call.name)
			continue
		}
		byName[call.name] = call
	}
	return byName
}

// checkExpectedVPCResource verifies name was recorded and carries vpcId equal to wantVPC.
func checkExpectedVPCResource(tb testing.TB, byName map[string]recordedCall, name, wantVPC string) {
	tb.Helper()
	call, recorded := byName[name]
	if !recorded {
		tb.Errorf("expected VPC resource %s was not recorded", name)
		return
	}
	vpcProp, hasVPC := call.inputs["vpcId"]
	if !hasVPC {
		tb.Errorf("resource %s missing vpcId input, want %q", name, wantVPC)
		return
	}
	if got := propertyStringValue(vpcProp); got != wantVPC {
		tb.Errorf("resource %s vpcId = %q, want %q", name, got, wantVPC)
	}
}

// checkUnexpectedVPCResources fails when a regional resource outside expectedSet carries a vpcId input.
func checkUnexpectedVPCResources(tb testing.TB, calls []recordedCall, expectedSet map[string]struct{}) {
	tb.Helper()
	var unexpected []string
	for _, call := range calls {
		if _, hasVPC := call.inputs["vpcId"]; !hasVPC {
			continue
		}
		if _, expected := expectedSet[call.name]; !expected {
			unexpected = append(unexpected, call.name)
		}
	}
	slices.Sort(unexpected)
	for _, name := range unexpected {
		tb.Errorf("unexpected resource %s carries vpcId input", name)
	}
}

// assertRegionRoleVPCPlacement verifies the exact set of VPC-bound resources and their vpcId inputs for role.
func assertRegionRoleVPCPlacement(tb testing.TB, calls []recordedCall, role string) {
	tb.Helper()
	wantVPC := "golusoris-" + role + "-vpc-id"
	expectedNames := expectedRegionVPCResourceNames(role)
	expectedSet := make(map[string]struct{}, len(expectedNames))
	for _, name := range expectedNames {
		expectedSet[name] = struct{}{}
	}
	byName := indexCallsByName(tb, calls)
	for _, name := range expectedNames {
		checkExpectedVPCResource(tb, byName, name, wantVPC)
	}
	checkUnexpectedVPCResources(tb, calls, expectedSet)
}

// assertRegionRoleNetworkPlacement verifies exact vpcId resource wiring and public subnet placement for role.
func assertRegionRoleNetworkPlacement(t *testing.T, calls []recordedCall, role string) {
	t.Helper()
	assertRegionRoleVPCPlacement(t, calls, role)
	wantSubnets := []string{
		"golusoris-" + role + "-public-a-id",
		"golusoris-" + role + "-public-b-id",
	}
	subnetsChecked := 0
	for _, call := range calls {
		subnetsChecked += checkCallPublicSubnets(t, call, role, wantSubnets)
	}
	if subnetsChecked < 2 {
		t.Fatalf("%s public subnet checks = %d, want >= 2", role, subnetsChecked)
	}
}

// vpcPlacementSpyTB captures Errorf messages while delegating testing.TB methods.
type vpcPlacementSpyTB struct {
	testing.TB
	errors []string
}

// Errorf records formatted assertion failures without failing the parent test.
func (s *vpcPlacementSpyTB) Errorf(format string, args ...any) {
	s.errors = append(s.errors, fmt.Sprintf(format, args...))
}

// validPrimaryVPCPlacementCalls builds a baseline regional call slice with VPC and non-VPC resources.
func validPrimaryVPCPlacementCalls() []recordedCall {
	wantVPC := resource.NewStringProperty("golusoris-primary-vpc-id")
	expected := expectedRegionVPCResourceNames("primary")
	calls := make([]recordedCall, 0, len(expected)+3)
	calls = append(calls,
		recordedCall{name: "golusoris-primary-vpc", inputs: resource.PropertyMap{}},
		recordedCall{name: "golusoris-primary-alb", inputs: resource.PropertyMap{}},
		recordedCall{name: "golusoris-primary", inputs: resource.PropertyMap{}},
	)
	for _, name := range expected {
		calls = append(calls, recordedCall{
			name:   name,
			inputs: resource.PropertyMap{"vpcId": wantVPC},
		})
	}
	return calls
}

// vpcPlacementCase defines one input mutation and exact expected failure list for assertRegionRoleVPCPlacement.
type vpcPlacementCase struct {
	name       string
	mutate     func([]recordedCall) []recordedCall
	wantErrors []string
}

// dropRecordedCallByName returns calls without entries matching target.
func dropRecordedCallByName(calls []recordedCall, target string) []recordedCall {
	filtered := make([]recordedCall, 0, len(calls))
	for _, call := range calls {
		if call.name != target {
			filtered = append(filtered, call)
		}
	}
	return filtered
}

// setRecordedCallInputs replaces inputs on the named recordedCall.
func setRecordedCallInputs(calls []recordedCall, target string, inputs resource.PropertyMap) []recordedCall {
	for i := range calls {
		if calls[i].name == target {
			calls[i].inputs = inputs
		}
	}
	return calls
}

// vpcPlacementMissingAndMismatchCases returns positive, missing-resource, missing-input, and mismatch cases.
func vpcPlacementMissingAndMismatchCases() []vpcPlacementCase {
	wrongVPC := resource.PropertyMap{"vpcId": resource.NewStringProperty("golusoris-secondary-vpc-id")}
	return []vpcPlacementCase{
		{
			name:   "valid expected set with non-VPC resources",
			mutate: func(c []recordedCall) []recordedCall { return c },
		},
		{
			name:       "missing expected resource",
			mutate:     func(c []recordedCall) []recordedCall { return dropRecordedCallByName(c, "golusoris-primary-igw") },
			wantErrors: []string{"expected VPC resource golusoris-primary-igw was not recorded"},
		},
		{
			name: "missing vpcId input",
			mutate: func(c []recordedCall) []recordedCall {
				return setRecordedCallInputs(c, "golusoris-primary-tg", resource.PropertyMap{})
			},
			wantErrors: []string{`resource golusoris-primary-tg missing vpcId input, want "golusoris-primary-vpc-id"`},
		},
		{
			name: "wrong vpcId input value",
			mutate: func(c []recordedCall) []recordedCall {
				return setRecordedCallInputs(c, "golusoris-primary-db-sg", wrongVPC)
			},
			wantErrors: []string{`resource golusoris-primary-db-sg vpcId = "golusoris-secondary-vpc-id", want "golusoris-primary-vpc-id"`},
		},
	}
}

// vpcPlacementSetBoundaryCases returns unexpected-VPC, deterministic-order, and duplicate-resource cases.
func vpcPlacementSetBoundaryCases() []vpcPlacementCase {
	vpcProp := resource.PropertyMap{"vpcId": resource.NewStringProperty("golusoris-primary-vpc-id")}
	return []vpcPlacementCase{
		{
			name: "unexpected VPC-bearing resources sorted",
			mutate: func(c []recordedCall) []recordedCall {
				return append(c,
					recordedCall{name: "golusoris-primary-z-sg", inputs: vpcProp},
					recordedCall{name: "golusoris-primary-a-sg", inputs: vpcProp},
				)
			},
			wantErrors: []string{
				"unexpected resource golusoris-primary-a-sg carries vpcId input",
				"unexpected resource golusoris-primary-z-sg carries vpcId input",
			},
		},
		{
			name: "deterministic expected order on missing resources",
			mutate: func(c []recordedCall) []recordedCall {
				return dropRecordedCallByName(dropRecordedCallByName(c, "golusoris-primary-db-sg"), "golusoris-primary-igw")
			},
			wantErrors: []string{
				"expected VPC resource golusoris-primary-igw was not recorded",
				"expected VPC resource golusoris-primary-db-sg was not recorded",
			},
		},
		{
			name:       "duplicate regional resource",
			mutate:     func(c []recordedCall) []recordedCall { return append(c, recordedCall{name: "golusoris-primary-vpc"}) },
			wantErrors: []string{"duplicate regional resource golusoris-primary-vpc recorded"},
		},
	}
}

// TestAssertRegionRoleVPCPlacement verifies exact-set, missing-input, unexpected-input, and ordering checks.
func TestAssertRegionRoleVPCPlacement(t *testing.T) {
	t.Parallel()
	cases := slices.Concat(vpcPlacementMissingAndMismatchCases(), vpcPlacementSetBoundaryCases())
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			spy := &vpcPlacementSpyTB{TB: t}
			calls := tt.mutate(validPrimaryVPCPlacementCalls())
			assertRegionRoleVPCPlacement(spy, calls, "primary")
			if !slices.Equal(spy.errors, tt.wantErrors) {
				t.Errorf("errors = %q, want %q", spy.errors, tt.wantErrors)
			}
		})
	}
}

// assertMultiRegionNetworkPlacement verifies each regional stack consumes its own VPC and public subnets.
func assertMultiRegionNetworkPlacement(t *testing.T, mocks *stackMocks) {
	t.Helper()
	byRole := make(map[string][]recordedCall, 2)
	for _, call := range mocks.allCalls() {
		if role, ok := resourceRegionRole(call.name); ok {
			byRole[role] = append(byRole[role], call)
		}
	}
	for _, role := range []string{"primary", "secondary"} {
		assertRegionRoleNetworkPlacement(t, byRole[role], role)
	}
}

// taskAppDBDSNRef returns the APP_DB_DSN secret ARN referenced in a task definition's container JSON.
func taskAppDBDSNRef(t *testing.T, taskDef recordedCall) string {
	t.Helper()
	var defs []map[string]any
	rendered := taskDef.inputs["containerDefinitions"].StringValue()
	if err := json.Unmarshal([]byte(rendered), &defs); err != nil {
		t.Fatalf("unmarshal %s containerDefinitions: %v", taskDef.name, err)
	}
	if len(defs) != 1 {
		t.Fatalf("%s container count = %d, want 1", taskDef.name, len(defs))
	}
	secrets, _ := defs[0]["secrets"].([]any)
	for _, raw := range secrets {
		entry, _ := raw.(map[string]any)
		if entry["name"] == "APP_DB_DSN" {
			ref, _ := entry["valueFrom"].(string)
			return ref
		}
	}
	return ""
}

// secretDSNByARN maps each Secrets Manager secret's mock ARN to its SecretVersion secretString.
func secretDSNByARN(mocks *stackMocks) map[string]string {
	versions := mocks.findAll("aws:secretsmanager/secretVersion:SecretVersion")
	byID := make(map[string]string, len(versions))
	for _, ver := range versions {
		byID[ver.inputs["secretId"].StringValue()] = propertyStringValue(ver.inputs["secretString"])
	}
	secrets := mocks.findAll("aws:secretsmanager/secret:Secret")
	byARN := make(map[string]string, len(secrets))
	for _, sec := range secrets {
		arn := "arn:aws:mock:" + sec.typeToken + ":" + sec.name
		byARN[arn] = byID[sec.name+"-id"]
	}
	return byARN
}

// assertMultiRegionTaskDSNs verifies primary and secondary task definitions resolve writer and replica DSNs.
func assertMultiRegionTaskDSNs(t *testing.T, mocks *stackMocks) {
	t.Helper()
	dsnByARN := secretDSNByARN(mocks)
	tasks := mocks.findAll("aws:ecs/taskDefinition:TaskDefinition")
	if len(tasks) != 2 {
		t.Fatalf("task definition count = %d, want 2", len(tasks))
	}
	gotByTask := make(map[string]string, len(tasks))
	for _, task := range tasks {
		gotByTask[task.name] = dsnByARN[taskAppDBDSNRef(t, task)]
	}
	const wantPrimary = "postgres://appuser:s3cr3t%21pass@golusoris-primary.example.invalid:5432/app?sslmode=require"
	const wantSecondary = "postgres://appuser:s3cr3t%21pass@golusoris-secondary.example.invalid:5432/app?sslmode=require"
	if gotByTask["golusoris-primary-task"] != wantPrimary {
		t.Errorf("primary task DSN = %q, want %q", gotByTask["golusoris-primary-task"], wantPrimary)
	}
	if gotByTask["golusoris-secondary-task"] != wantSecondary {
		t.Errorf("secondary task DSN = %q, want %q", gotByTask["golusoris-secondary-task"], wantSecondary)
	}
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
