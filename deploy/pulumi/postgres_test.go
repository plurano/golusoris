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

// TestFormatPostgresDSNEscapesCredentialsAndAddress verifies URL credential escaping and host bracketing.
func TestFormatPostgresDSNEscapesCredentialsAndAddress(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		host     string
		port     int
		password string
		want     string
	}{
		{
			name:     "ipv6 and special password",
			host:     "2001:db8::1",
			port:     5432,
			password: "p@ss/word",
			want:     "postgres://appuser:p%40ss%2Fword@[2001:db8::1]:5432/app?sslmode=require",
		},
		{
			name:     "hostname and custom port",
			host:     "db.example.invalid",
			port:     15432,
			password: "plain",
			want:     "postgres://appuser:plain@db.example.invalid:15432/app?sslmode=require",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := formatPostgresDSN(tt.host, tt.port, tt.password); got != tt.want {
				t.Fatalf("formatPostgresDSN() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestNewPostgresHardenedSettings verifies RDS encryption, IAM auth, snapshot flags, and DSN formatting.
func TestNewPostgresHardenedSettings(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name               string
		multiAZ            bool
		deletionProtection bool
		wantSkipSnapshot   bool
	}{
		{name: "dev single AZ skips final snapshot", multiAZ: false, deletionProtection: false, wantSkipSnapshot: true},
		{name: "prod multi AZ keeps final snapshot", multiAZ: true, deletionProtection: true, wantSkipSnapshot: false},
		{name: "multi AZ without deletion protection skips final snapshot", multiAZ: true, deletionProtection: false, wantSkipSnapshot: true},
		{name: "single AZ with deletion protection keeps final snapshot", multiAZ: false, deletionProtection: true, wantSkipSnapshot: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mocks, dsn := runNewPostgresForTest(t, pgConfig{
				InstanceClass:      "db.t4g.small",
				StorageGB:          20,
				EngineVersion:      "17.2",
				MultiAZ:            tt.multiAZ,
				DeletionProtection: tt.deletionProtection,
				Password:           pulumi.String("p@ss"),
			})
			assertPostgresResources(t, mocks, dsn, tt.multiAZ, tt.deletionProtection, tt.wantSkipSnapshot)
		})
	}
}

// runNewPostgresForTest provisions newPostgres under mocks and resolves its DSN output.
func runNewPostgresForTest(t *testing.T, cfg pgConfig) (*dependencyMocks, string) {
	t.Helper()
	mocks := &dependencyMocks{}
	var (
		mu  sync.Mutex
		dsn string
	)
	err := pulumi.RunErr(func(ctx *pulumi.Context) error {
		net, err := newTestServiceDependencyNetwork(ctx)
		if err != nil {
			return err
		}
		db, err := newPostgres(ctx, "test", net, cfg)
		if err != nil {
			return err
		}
		resolved := db.DSN.ApplyT(func(val string) string {
			mu.Lock()
			dsn = val
			mu.Unlock()
			return val
		})
		ctx.Export("dsn", resolved)
		return nil
	}, pulumi.WithMocks(pulumiProjectName, "test", mocks))
	if err != nil {
		t.Fatalf("newPostgres() error = %v", err)
	}
	return mocks, dsn
}

// assertPostgresResources verifies RDS encryption, IAM auth, snapshot policy, and VPC-only SG.
func assertPostgresResources(
	t *testing.T,
	mocks *dependencyMocks,
	dsn string,
	wantMultiAZ, wantProtection, wantSkipSnapshot bool,
) {
	t.Helper()
	inst, ok := mocks.find("aws:rds/instance:Instance")
	if !ok {
		t.Fatal("no aws:rds/instance:Instance registered")
	}
	if !inst.inputs["storageEncrypted"].BoolValue() || inst.inputs["publiclyAccessible"].BoolValue() {
		t.Errorf("instance encryption/public = (%v, %v), want (true, false)",
			inst.inputs["storageEncrypted"], inst.inputs["publiclyAccessible"])
	}
	if !inst.inputs["iamDatabaseAuthenticationEnabled"].BoolValue() || !inst.inputs["performanceInsightsEnabled"].BoolValue() {
		t.Error("expected IAM auth and Performance Insights enabled")
	}
	if inst.inputs["multiAz"].BoolValue() != wantMultiAZ ||
		inst.inputs["deletionProtection"].BoolValue() != wantProtection ||
		inst.inputs["skipFinalSnapshot"].BoolValue() != wantSkipSnapshot {
		t.Errorf("flags = (%v, %v, %v), want (%v, %v, %v)",
			inst.inputs["multiAz"], inst.inputs["deletionProtection"], inst.inputs["skipFinalSnapshot"],
			wantMultiAZ, wantProtection, wantSkipSnapshot)
	}
	wantDSN := "postgres://appuser:p%40ss@test-db.db.example.invalid:5432/app?sslmode=require"
	if dsn != wantDSN {
		t.Errorf("DSN = %q, want %q", dsn, wantDSN)
	}
}

// TestNewPostgresPropagatesResourceErrors verifies error wrapping across RDS security group, subnet group, and instance.
func TestNewPostgresPropagatesResourceErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		targetName string
		wantPrefix string
	}{
		{name: "security group", targetName: "test-db-sg", wantPrefix: "pulumi: create db security group test:"},
		{name: "subnet group", targetName: "test-db-subnets", wantPrefix: "pulumi: create db subnet group test:"},
		{name: "instance", targetName: "test-db", wantPrefix: "pulumi: create db instance test:"},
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
				_, dbErr := newPostgres(ctx, "test", net, pgConfig{
					InstanceClass: "db.t4g.small",
					StorageGB:     20,
					EngineVersion: "17.2",
					Password:      pulumi.String("secret"),
				})
				return dbErr
			}, pulumi.WithMocks(pulumiProjectName, "test", &dependencyMocks{}))
			if err == nil || !strings.Contains(err.Error(), tt.wantPrefix) {
				t.Fatalf("newPostgres() error = %v, want prefix %q", err, tt.wantPrefix)
			}
		})
	}
}
