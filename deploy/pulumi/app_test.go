// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package main

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

// TestValidateStackConfigRequiresPublicTLSInputs verifies required image, domain, zone, and certificate validation.
func TestValidateStackConfigRequiresPublicTLSInputs(t *testing.T) {
	t.Parallel()
	valid := stackConfig{
		AppImage:       "example.invalid/app@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Domain:         "app.example.com",
		HostedZoneID:   "ZCALLER",
		CertificateARN: "arn:aws:acm:us-east-1:123456789012:certificate/test",
	}
	if err := validateStackConfig(valid); err != nil {
		t.Fatalf("validateStackConfig(valid) error = %v", err)
	}
	for _, test := range []struct {
		name   string
		field  string
		mutate func(*stackConfig)
	}{
		{name: "missing image", field: "appImage", mutate: func(cfg *stackConfig) { cfg.AppImage = "" }},
		{name: "mutable image", field: "validate appImage", mutate: func(cfg *stackConfig) { cfg.AppImage = "example.invalid/app:v1" }},
		{name: "domain", field: "domain", mutate: func(cfg *stackConfig) { cfg.Domain = "" }},
		{name: "hosted zone", field: "hostedZoneId", mutate: func(cfg *stackConfig) { cfg.HostedZoneID = "" }},
		{name: "certificate", field: "certificateArn", mutate: func(cfg *stackConfig) { cfg.CertificateARN = "" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			cfg := valid
			test.mutate(&cfg)
			err := validateStackConfig(cfg)
			if err == nil || !strings.Contains(err.Error(), test.field) {
				t.Fatalf("validateStackConfig() error = %v, want required %s", err, test.field)
			}
		})
	}
}

func TestRenderContainerUsesRuntimeConfigKeys(t *testing.T) {
	t.Parallel()
	rendered, err := renderContainer(
		"app",
		appConfig{Image: "example.invalid/app@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Port: 8080, Region: "us-east-1"},
		"arn:db",
		"arn:redis",
		"logs",
	)
	if err != nil {
		t.Fatalf("renderContainer() error = %v", err)
	}

	var definitions []struct {
		Environment []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"environment"`
		Secrets []struct {
			Name      string `json:"name"`
			ValueFrom string `json:"valueFrom"` //nolint:tagliatelle // ECS JSON uses AWS's camelCase field.
		} `json:"secrets"`
	}
	if err = json.Unmarshal([]byte(rendered), &definitions); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	if len(definitions) != 1 {
		t.Fatalf("container count = %d, want 1", len(definitions))
	}

	got := make(map[string]string, len(definitions[0].Secrets))
	for _, secret := range definitions[0].Secrets {
		got[secret.Name] = secret.ValueFrom
	}
	if got["APP_DB_DSN"] != "arn:db" {
		t.Errorf("APP_DB_DSN = %q, want arn:db", got["APP_DB_DSN"])
	}
	if got["APP_CACHE_REDIS_ADDR"] != "arn:redis" {
		t.Errorf("APP_CACHE_REDIS_ADDR = %q, want arn:redis", got["APP_CACHE_REDIS_ADDR"])
	}
	if _, exists := got["APP_CACHE_ADDR"]; exists {
		t.Error("obsolete APP_CACHE_ADDR secret is present")
	}
	environment := make(map[string]string, len(definitions[0].Environment))
	for _, variable := range definitions[0].Environment {
		environment[variable.Name] = variable.Value
	}
	if environment["APP_CACHE_REDIS_TLS"] != "true" {
		t.Errorf("APP_CACHE_REDIS_TLS = %q, want true", environment["APP_CACHE_REDIS_TLS"])
	}
}

// TestNewAppWiresResourcesAndURL verifies end-to-end Fargate service wiring and public HTTPS URL output.
func TestNewAppWiresResourcesAndURL(t *testing.T) {
	t.Parallel()
	mocks := &dependencyMocks{}
	var (
		mu     sync.Mutex
		appURL string
	)
	err := pulumi.RunErr(func(ctx *pulumi.Context) error {
		net, err := newTestServiceDependencyNetwork(ctx)
		if err != nil {
			return err
		}
		db := &postgres{DSN: pulumi.String("postgres://appuser:secret@db:5432/app").ToStringOutput()}
		cache := &redis{Address: pulumi.String("cache:6379").ToStringOutput()}
		deployed, err := newApp(ctx, "test", net, db, cache, testAppConfig())
		if err != nil {
			return err
		}
		resolved := deployed.URL.ApplyT(func(val string) string {
			mu.Lock()
			appURL = val
			mu.Unlock()
			return val
		})
		ctx.Export("appURL", resolved)
		return nil
	}, pulumi.WithMocks(pulumiProjectName, "test", mocks))
	if err != nil {
		t.Fatalf("newApp() error = %v", err)
	}
	if appURL != "https://app.example.com" {
		t.Errorf("app.URL = %q, want https://app.example.com", appURL)
	}
}

// testAppConfig returns valid application parameters for newApp unit tests.
func testAppConfig() appConfig {
	return appConfig{
		Image:          validAppImageRef,
		Replicas:       3,
		Port:           9000,
		Region:         "us-east-1",
		Domain:         "app.example.com",
		HostedZoneID:   "ZCALLER",
		CertificateARN: "arn:aws:acm:us-east-1:123456789012:certificate/test",
	}
}

// newAppErrorCases returns fault-injection targets across every step of newApp.
func newAppErrorCases() []struct {
	name       string
	targetName string
	wantPrefix string
} {
	return []struct {
		name       string
		targetName string
		wantPrefix string
	}{
		{name: "alb sg", targetName: "test-alb-sg", wantPrefix: "pulumi: create alb security group test:"},
		{name: "task sg", targetName: "test-task-sg", wantPrefix: "pulumi: create task security group test:"},
		{name: "alb", targetName: "test-alb", wantPrefix: "pulumi: create alb test:"},
		{name: "target group", targetName: "test-tg", wantPrefix: "pulumi: create target group test:"},
		{name: "listener", targetName: "test-listener", wantPrefix: "pulumi: create listener test:"},
		{name: "alias", targetName: "test-alias", wantPrefix: "pulumi: create app alias app.example.com:"},
		{name: "exec role", targetName: "test-exec-role", wantPrefix: "pulumi: create execution role test:"},
		{name: "exec policy", targetName: "test-exec-attach", wantPrefix: "pulumi: attach execution policy test:"},
		{name: "dsn secret", targetName: "test-dsn", wantPrefix: "pulumi: create secret test-dsn:"},
		{name: "dsn version", targetName: "test-dsn-v", wantPrefix: "pulumi: create secret version test-dsn:"},
		{name: "redis secret", targetName: "test-redis", wantPrefix: "pulumi: create secret test-redis:"},
		{name: "secret read", targetName: "test-secret-read", wantPrefix: "pulumi: attach secret-read policy test:"},
		{name: "log group", targetName: "test-logs", wantPrefix: "pulumi: create log group test:"},
		{name: "task definition", targetName: "test-task", wantPrefix: "pulumi: create task definition test:"},
		{name: "ecs cluster", targetName: "test-cluster", wantPrefix: "pulumi: create ecs cluster test:"},
		{name: "ecs service", targetName: "test-svc", wantPrefix: "pulumi: create ecs service test:"},
	}
}

// TestNewAppPropagatesResourceErrors verifies error wrapping across every step of newApp and newAppTaskResources.
func TestNewAppPropagatesResourceErrors(t *testing.T) {
	t.Parallel()
	for _, tt := range newAppErrorCases() {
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
				db := &postgres{DSN: pulumi.String("postgres://appuser:secret@db:5432/app").ToStringOutput()}
				cache := &redis{Address: pulumi.String("cache:6379").ToStringOutput()}
				_, appErr := newApp(ctx, "test", net, db, cache, testAppConfig())
				return appErr
			}, pulumi.WithMocks(pulumiProjectName, "test", &dependencyMocks{}))
			if err == nil || !strings.Contains(err.Error(), tt.wantPrefix) {
				t.Fatalf("newApp() error = %v, want prefix %q", err, tt.wantPrefix)
			}
		})
	}
}
