// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package main

import (
	"strings"
	"sync"
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

// TestFormatRedisConnectionUsesAddressAndTLSURL verifies bare host:port and rediss:// URL formatting.
func TestFormatRedisConnectionUsesAddressAndTLSURL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		host        string
		wantAddress string
		wantURL     string
	}{
		{
			name:        "hostname",
			host:        "cache.example.invalid",
			wantAddress: "cache.example.invalid:6379",
			wantURL:     "rediss://cache.example.invalid:6379",
		},
		{
			name:        "ipv6 literal",
			host:        "2001:db8::2",
			wantAddress: "[2001:db8::2]:6379",
			wantURL:     "rediss://[2001:db8::2]:6379",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			address, connectionURL := formatRedisConnection(tt.host)
			if address != tt.wantAddress || connectionURL != tt.wantURL {
				t.Errorf("formatRedisConnection(%q) = (%q, %q), want (%q, %q)",
					tt.host, address, connectionURL, tt.wantAddress, tt.wantURL)
			}
		})
	}
}

// TestNewRedisSingleAndMultiAZ verifies ElastiCache TLS encryption, cluster counts, and connection outputs.
func TestNewRedisSingleAndMultiAZ(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		multiAZ      bool
		wantClusters float64
	}{
		{name: "single AZ", multiAZ: false, wantClusters: 1},
		{name: "multi AZ", multiAZ: true, wantClusters: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mocks, addr, redisURL := runNewRedisForTest(t, redisConfig{
				NodeType: "cache.t3.micro",
				MultiAZ:  tt.multiAZ,
			})
			assertRedisResources(t, mocks, addr, redisURL, tt.multiAZ, tt.wantClusters)
		})
	}
}

// runNewRedisForTest provisions newRedis under mocks and resolves Address and URL outputs.
func runNewRedisForTest(t *testing.T, cfg redisConfig) (*dependencyMocks, string, string) {
	t.Helper()
	mocks := &dependencyMocks{}
	var (
		mu       sync.Mutex
		addr     string
		redisURL string
	)
	err := pulumi.RunErr(func(ctx *pulumi.Context) error {
		net, err := newTestServiceDependencyNetwork(ctx)
		if err != nil {
			return err
		}
		cache, err := newRedis(ctx, "test", net, cfg)
		if err != nil {
			return err
		}
		resolved := pulumi.All(cache.Address, cache.URL).ApplyT(func(vals []any) string {
			mu.Lock()
			addr = vals[0].(string)
			redisURL = vals[1].(string)
			mu.Unlock()
			return "ok"
		})
		ctx.Export("redisCheck", resolved)
		return nil
	}, pulumi.WithMocks(pulumiProjectName, "test", mocks))
	if err != nil {
		t.Fatalf("newRedis() error = %v", err)
	}
	return mocks, addr, redisURL
}

// assertRedisResources checks TLS, cluster count, failover flags, and connection outputs.
func assertRedisResources(
	t *testing.T,
	mocks *dependencyMocks,
	addr, redisURL string,
	wantMultiAZ bool,
	wantClusters float64,
) {
	t.Helper()
	group, ok := mocks.find("aws:elasticache/replicationGroup:ReplicationGroup")
	if !ok {
		t.Fatal("no aws:elasticache/replicationGroup:ReplicationGroup registered")
	}
	if !group.inputs["transitEncryptionEnabled"].BoolValue() || !group.inputs["atRestEncryptionEnabled"].BoolValue() {
		t.Error("expected transit and at-rest encryption enabled")
	}
	if group.inputs["numCacheClusters"].NumberValue() != wantClusters ||
		group.inputs["automaticFailoverEnabled"].BoolValue() != wantMultiAZ ||
		group.inputs["multiAzEnabled"].BoolValue() != wantMultiAZ {
		t.Errorf("cluster/failover = (%v, %v, %v), want (%v, %v, %v)",
			group.inputs["numCacheClusters"], group.inputs["automaticFailoverEnabled"], group.inputs["multiAzEnabled"],
			wantClusters, wantMultiAZ, wantMultiAZ)
	}
	if addr != "test-cache.cache.example.invalid:6379" || redisURL != "rediss://test-cache.cache.example.invalid:6379" {
		t.Errorf("redis outputs = (%q, %q)", addr, redisURL)
	}
}

// TestNewRedisPropagatesResourceErrors verifies error wrapping across cache security group, subnet group, and replication group.
func TestNewRedisPropagatesResourceErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		targetName string
		wantPrefix string
	}{
		{name: "security group", targetName: "test-cache-sg", wantPrefix: "pulumi: create cache security group test:"},
		{name: "subnet group", targetName: "test-cache-subnets", wantPrefix: "pulumi: create cache subnet group test:"},
		{name: "replication group", targetName: "test-cache", wantPrefix: "pulumi: create cache replication group test:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := pulumi.RunErr(func(ctx *pulumi.Context) error {
				net, netErr := newTestServiceDependencyNetwork(ctx)
				if netErr != nil {
					return netErr
				}
				if faultErr := injectResourceFault(ctx, func(args *pulumi.ResourceTransformationArgs) bool {
					return args.Name == tt.targetName
				}); faultErr != nil {
					return faultErr
				}
				_, cacheErr := newRedis(ctx, "test", net, redisConfig{NodeType: "cache.t3.micro"})
				return cacheErr
			}, pulumi.WithMocks(pulumiProjectName, "test", &dependencyMocks{}))
			if err == nil || !strings.Contains(err.Error(), tt.wantPrefix) {
				t.Fatalf("newRedis() error = %v, want prefix %q", err, tt.wantPrefix)
			}
		})
	}
}
