// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package main

import (
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"sync"
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

const (
	pulumiProjectName = "golusoris-app"
	validAppImageRef  = "example.invalid/app@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

// withConfig returns a parallel-safe RunOption setting RunInfo.Config without process env mutation.
func withConfig(values map[string]string) pulumi.RunOption {
	copied := maps.Clone(values)
	return func(info *pulumi.RunInfo) {
		info.Config = maps.Clone(copied)
	}
}

// validStackConfigMap returns minimal valid stack configuration keys for golusoris-app.
func validStackConfigMap() map[string]string {
	return map[string]string{
		pulumiProjectName + ":appImage":       validAppImageRef,
		pulumiProjectName + ":domain":         "app.example.com",
		pulumiProjectName + ":hostedZoneId":   "ZCALLER",
		pulumiProjectName + ":certificateArn": "arn:aws:acm:us-east-1:123456789012:certificate/test",
		pulumiProjectName + ":dbPassword":     "s3cr3t!pass",
	}
}

// runCatchingConfigPanic converts RequireSecret's error panic into a returned error.
func runCatchingConfigPanic(body pulumi.RunFunc) pulumi.RunFunc {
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
		{name: "set overrides fallback", value: "eu-central-1", fallback: "us-east-1", want: "eu-central-1"},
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
		{name: "zero uses fallback", value: 0, fallback: 20, want: 20},
		{name: "positive overrides fallback", value: 100, fallback: 20, want: 100},
		{name: "negative preserved", value: -1, fallback: 20, want: -1},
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

type loadConfigCase struct {
	name      string
	overrides map[string]string
	want      stackConfig
}

// loadConfigTestCases returns default and explicit-override cases for loadConfig.
func loadConfigTestCases() []loadConfigCase {
	base := stackConfig{
		Region:          "us-east-1",
		DBInstanceClass: "db.t4g.small",
		DBStorageGB:     20,
		DBEngineVersion: "17.2",
		RedisNodeType:   "cache.t3.micro",
		AppImage:        validAppImageRef,
		AppReplicas:     2,
		AppPort:         8080,
		Domain:          "app.example.com",
		HostedZoneID:    "ZCALLER",
		CertificateARN:  "arn:aws:acm:us-east-1:123456789012:certificate/test",
	}
	overridden := base
	overridden.Region = "eu-west-1"
	overridden.DBInstanceClass = "db.m6g.large"
	overridden.DBStorageGB = 100
	overridden.DBEngineVersion = "17.4"
	overridden.RedisNodeType = "cache.m6g.large"
	overridden.AppReplicas = 4
	overridden.AppPort = 9090
	overridden.MultiAZ = true
	overridden.DeletionProtection = true
	return []loadConfigCase{
		{name: "defaults when optional keys absent", want: base},
		{
			name: "explicit optional overrides",
			overrides: map[string]string{
				pulumiProjectName + ":region":             "eu-west-1",
				pulumiProjectName + ":dbInstanceClass":    "db.m6g.large",
				pulumiProjectName + ":dbStorageGB":        "100",
				pulumiProjectName + ":dbEngineVersion":    "17.4",
				pulumiProjectName + ":redisNodeType":      "cache.m6g.large",
				pulumiProjectName + ":appReplicas":        "4",
				pulumiProjectName + ":appPort":            "9090",
				pulumiProjectName + ":multiAZ":            "true",
				pulumiProjectName + ":deletionProtection": "true",
			},
			want: overridden,
		},
	}
}

// TestLoadConfigDefaultsAndOverrides verifies optional config defaults and explicit overrides.
func TestLoadConfigDefaultsAndOverrides(t *testing.T) {
	t.Parallel()
	for _, tt := range loadConfigTestCases() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfgMap := validStackConfigMap()
			maps.Copy(cfgMap, tt.overrides)
			got, password := runLoadConfigForTest(t, cfgMap)
			got.DBPassword = nil
			if got != tt.want {
				t.Errorf("loadConfig() = %+v, want %+v", got, tt.want)
			}
			if password != "s3cr3t!pass" {
				t.Errorf("DBPassword = %q, want s3cr3t!pass", password)
			}
		})
	}
}

// runLoadConfigForTest executes loadConfig inside pulumi.RunErr and resolves DBPassword.
func runLoadConfigForTest(t *testing.T, cfgMap map[string]string) (stackConfig, string) {
	t.Helper()
	var (
		mu       sync.Mutex
		loaded   stackConfig
		password string
	)
	mocks := &dependencyMocks{}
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
	}, pulumi.WithMocks(pulumiProjectName, "test", mocks), withConfig(cfgMap))
	if err != nil {
		t.Fatalf("loadConfig() error = %v", err)
	}
	return loaded, password
}

// TestRunRejectsInvalidConfig verifies run fails when required keys are missing or appImage is mutable.
func TestRunRejectsInvalidConfig(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		mutate  func(map[string]string)
		wantSub string
	}{
		{
			name:    "missing appImage",
			mutate:  func(m map[string]string) { delete(m, pulumiProjectName+":appImage") },
			wantSub: "golusoris-app:appImage is required",
		},
		{
			name:    "mutable tag appImage",
			mutate:  func(m map[string]string) { m[pulumiProjectName+":appImage"] = "example.invalid/app:latest" },
			wantSub: "pulumi: validate appImage: appImage must be repository@sha256:",
		},
		{
			name:    "missing domain",
			mutate:  func(m map[string]string) { delete(m, pulumiProjectName+":domain") },
			wantSub: "golusoris-app:domain is required",
		},
		{
			name:    "missing hostedZoneId",
			mutate:  func(m map[string]string) { delete(m, pulumiProjectName+":hostedZoneId") },
			wantSub: "golusoris-app:hostedZoneId is required",
		},
		{
			name:    "missing certificateArn",
			mutate:  func(m map[string]string) { delete(m, pulumiProjectName+":certificateArn") },
			wantSub: "golusoris-app:certificateArn is required",
		},
		{
			name:    "missing dbPassword",
			mutate:  func(m map[string]string) { delete(m, pulumiProjectName+":dbPassword") },
			wantSub: "golusoris-app:dbPassword",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := validStackConfigMap()
			tt.mutate(cfg)
			err := pulumi.RunErr(
				runCatchingConfigPanic(run),
				pulumi.WithMocks(pulumiProjectName, "test", &dependencyMocks{}),
				withConfig(cfg),
			)
			if err == nil || !strings.Contains(err.Error(), tt.wantSub) {
				t.Fatalf("run() error = %v, want substring %q", err, tt.wantSub)
			}
		})
	}
}

type runExpectedWiring struct {
	region             string
	dbStorageGB        float64
	dbInstanceClass    string
	dbEngineVersion    string
	multiAZ            bool
	deletionProtection bool
	skipFinalSnapshot  bool
	redisNodeType      string
	appReplicas        float64
	httpAddr           string
	certificateARN     string
}

type runStackTestCase struct {
	name      string
	overrides map[string]string
	want      runExpectedWiring
}

// customRunStackTestCase returns an end-to-end case setting every optional config key to a non-default value.
func customRunStackTestCase() runStackTestCase {
	const customCert = "arn:aws:acm:eu-central-1:123456789012:certificate/custom"
	return runStackTestCase{
		name: "non-default optional overrides",
		overrides: map[string]string{
			pulumiProjectName + ":region":             "eu-central-1",
			pulumiProjectName + ":dbStorageGB":        "50",
			pulumiProjectName + ":dbInstanceClass":    "db.m6g.large",
			pulumiProjectName + ":dbEngineVersion":    "17.4",
			pulumiProjectName + ":redisNodeType":      "cache.r6g.large",
			pulumiProjectName + ":appReplicas":        "3",
			pulumiProjectName + ":appPort":            "9000",
			pulumiProjectName + ":multiAZ":            "true",
			pulumiProjectName + ":deletionProtection": "true",
			pulumiProjectName + ":certificateArn":     customCert,
		},
		want: runExpectedWiring{
			region:             "eu-central-1",
			dbStorageGB:        50,
			dbInstanceClass:    "db.m6g.large",
			dbEngineVersion:    "17.4",
			multiAZ:            true,
			deletionProtection: true,
			skipFinalSnapshot:  false,
			redisNodeType:      "cache.r6g.large",
			appReplicas:        3,
			httpAddr:           ":9000",
			certificateARN:     customCert,
		},
	}
}

// defaultRunExpectedWiring returns the expected resource inputs when optional stack keys use defaults.
func defaultRunExpectedWiring() runExpectedWiring {
	return runExpectedWiring{
		region:             "us-east-1",
		dbStorageGB:        20,
		dbInstanceClass:    "db.t4g.small",
		dbEngineVersion:    "17.2",
		multiAZ:            false,
		deletionProtection: false,
		skipFinalSnapshot:  true,
		redisNodeType:      "cache.t3.micro",
		appReplicas:        2,
		httpAddr:           ":8080",
		certificateARN:     "arn:aws:acm:us-east-1:123456789012:certificate/test",
	}
}

// mixedFlagsRunStackTestCase returns an end-to-end case with multiAZ enabled and deletionProtection disabled.
func mixedFlagsRunStackTestCase() runStackTestCase {
	want := defaultRunExpectedWiring()
	want.multiAZ = true
	want.deletionProtection = false
	want.skipFinalSnapshot = true
	return runStackTestCase{
		name: "multiAZ without deletion protection",
		overrides: map[string]string{
			pulumiProjectName + ":multiAZ":            "true",
			pulumiProjectName + ":deletionProtection": "false",
		},
		want: want,
	}
}

// runStackTestCases returns default, full-override, and mixed-protection end-to-end cases.
func runStackTestCases() []runStackTestCase {
	return []runStackTestCase{
		{
			name: "default config",
			want: defaultRunExpectedWiring(),
		},
		customRunStackTestCase(),
		mixedFlagsRunStackTestCase(),
	}
}

// runStackForTest executes run under mocks with cfgMap and resolves all four stack exports.
func runStackForTest(t *testing.T, cfgMap map[string]string) (*dependencyMocks, map[string]string) {
	t.Helper()
	mocks := &dependencyMocks{}
	var (
		mu       sync.Mutex
		exported map[string]string
	)
	err := pulumi.RunErr(func(ctx *pulumi.Context) error {
		if runErr := run(ctx); runErr != nil {
			return runErr
		}
		rawExports := ctx.GetCurrentExportMap()
		if len(rawExports) != 4 {
			return errors.New("unexpected stack export count")
		}
		resolved := pulumi.All(
			rawExports["dsn"],
			rawExports["redisAddress"],
			rawExports["redisURL"],
			rawExports["appURL"],
		).ApplyT(func(vals []any) string {
			mu.Lock()
			exported = map[string]string{
				"dsn":          vals[0].(string),
				"redisAddress": vals[1].(string),
				"redisURL":     vals[2].(string),
				"appURL":       vals[3].(string),
			}
			mu.Unlock()
			return "ok"
		})
		ctx.Export("verified", resolved)
		return nil
	}, pulumi.WithMocks(pulumiProjectName, "test", mocks), withConfig(cfgMap))
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}
	return mocks, exported
}

// TestRunRegistersStackAndExportsOutputs verifies end-to-end resource wiring and stack exports.
func TestRunRegistersStackAndExportsOutputs(t *testing.T) {
	t.Parallel()
	for _, tt := range runStackTestCases() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfgMap := validStackConfigMap()
			maps.Copy(cfgMap, tt.overrides)
			mocks, exported := runStackForTest(t, cfgMap)
			assertRunResourceTokens(t, mocks)
			assertRunExportValues(t, exported)
			assertRunPostgresInputs(t, mocks, tt.want)
			assertRunRedisInputs(t, mocks, tt.want)
			assertRunAppEdgeAndServiceInputs(t, mocks, tt.want)
			assertRunTaskContainerInputs(t, mocks, tt.want)
		})
	}
}

// assertRunPostgresInputs verifies RDS storage, class, engine, Multi-AZ, and snapshot protection inputs.
func assertRunPostgresInputs(t *testing.T, mocks *dependencyMocks, want runExpectedWiring) {
	t.Helper()
	inst, ok := mocks.find("aws:rds/instance:Instance")
	if !ok {
		t.Fatal("missing aws:rds/instance:Instance")
	}
	if got := inst.inputs["allocatedStorage"].NumberValue(); got != want.dbStorageGB {
		t.Errorf("rds allocatedStorage = %v, want %v", got, want.dbStorageGB)
	}
	if got := inst.inputs["instanceClass"].StringValue(); got != want.dbInstanceClass {
		t.Errorf("rds instanceClass = %q, want %q", got, want.dbInstanceClass)
	}
	if got := inst.inputs["engineVersion"].StringValue(); got != want.dbEngineVersion {
		t.Errorf("rds engineVersion = %q, want %q", got, want.dbEngineVersion)
	}
	assertRunPostgresProtection(t, inst, want)
}

// assertRunPostgresProtection verifies RDS Multi-AZ, deletionProtection, and skipFinalSnapshot inputs.
func assertRunPostgresProtection(t *testing.T, inst dependencyCall, want runExpectedWiring) {
	t.Helper()
	if got := inst.inputs["multiAz"].BoolValue(); got != want.multiAZ {
		t.Errorf("rds multiAz = %v, want %v", got, want.multiAZ)
	}
	if got := inst.inputs["deletionProtection"].BoolValue(); got != want.deletionProtection {
		t.Errorf("rds deletionProtection = %v, want %v", got, want.deletionProtection)
	}
	if got := inst.inputs["skipFinalSnapshot"].BoolValue(); got != want.skipFinalSnapshot {
		t.Errorf("rds skipFinalSnapshot = %v, want %v", got, want.skipFinalSnapshot)
	}
}

// assertRunRedisInputs verifies ElastiCache nodeType, multiAzEnabled, and automaticFailoverEnabled inputs.
func assertRunRedisInputs(t *testing.T, mocks *dependencyMocks, want runExpectedWiring) {
	t.Helper()
	group, ok := mocks.find("aws:elasticache/replicationGroup:ReplicationGroup")
	if !ok {
		t.Fatal("missing aws:elasticache/replicationGroup:ReplicationGroup")
	}
	if got := group.inputs["nodeType"].StringValue(); got != want.redisNodeType {
		t.Errorf("redis nodeType = %q, want %q", got, want.redisNodeType)
	}
	if got := group.inputs["multiAzEnabled"].BoolValue(); got != want.multiAZ {
		t.Errorf("redis multiAzEnabled = %v, want %v", got, want.multiAZ)
	}
	if got := group.inputs["automaticFailoverEnabled"].BoolValue(); got != want.multiAZ {
		t.Errorf("redis automaticFailoverEnabled = %v, want %v", got, want.multiAZ)
	}
}

// assertRunAppEdgeAndServiceInputs verifies ECS service desiredCount and HTTPS listener certificateArn.
func assertRunAppEdgeAndServiceInputs(t *testing.T, mocks *dependencyMocks, want runExpectedWiring) {
	t.Helper()
	svc, ok := mocks.find("aws:ecs/service:Service")
	if !ok {
		t.Fatal("missing aws:ecs/service:Service")
	}
	if got := svc.inputs["desiredCount"].NumberValue(); got != want.appReplicas {
		t.Errorf("ecs desiredCount = %v, want %v", got, want.appReplicas)
	}
	listener, ok := mocks.find("aws:lb/listener:Listener")
	if !ok {
		t.Fatal("missing aws:lb/listener:Listener")
	}
	if got := listener.inputs["certificateArn"].StringValue(); got != want.certificateARN {
		t.Errorf("listener certificateArn = %q, want %q", got, want.certificateARN)
	}
}

// parseContainerLogAndHTTPAddr extracts awslogs-region and APP_HTTP_ADDR from containerDefinitions JSON.
func parseContainerLogAndHTTPAddr(t *testing.T, rendered string) (string, string) {
	t.Helper()
	var defs []map[string]any
	if err := json.Unmarshal([]byte(rendered), &defs); err != nil {
		t.Fatalf("unmarshal containerDefinitions: %v", err)
	}
	if len(defs) != 1 {
		t.Fatalf("container count = %d, want 1", len(defs))
	}
	logCfg, _ := defs[0]["logConfiguration"].(map[string]any)
	options, _ := logCfg["options"].(map[string]any)
	logRegion, _ := options["awslogs-region"].(string)
	envList, _ := defs[0]["environment"].([]any)
	var httpAddr string
	for _, raw := range envList {
		entry, _ := raw.(map[string]any)
		if entry["name"] == "APP_HTTP_ADDR" {
			httpAddr, _ = entry["value"].(string)
		}
	}
	return logRegion, httpAddr
}

// assertRunTaskContainerInputs verifies task definition awslogs-region and APP_HTTP_ADDR values.
func assertRunTaskContainerInputs(t *testing.T, mocks *dependencyMocks, want runExpectedWiring) {
	t.Helper()
	taskDef, ok := mocks.find("aws:ecs/taskDefinition:TaskDefinition")
	if !ok {
		t.Fatal("missing aws:ecs/taskDefinition:TaskDefinition")
	}
	gotLogRegion, gotHTTPAddr := parseContainerLogAndHTTPAddr(t, taskDef.inputs["containerDefinitions"].StringValue())
	if gotLogRegion != want.region {
		t.Errorf("container awslogs-region = %q, want %q", gotLogRegion, want.region)
	}
	if gotHTTPAddr != want.httpAddr {
		t.Errorf("container APP_HTTP_ADDR = %q, want %q", gotHTTPAddr, want.httpAddr)
	}
}

// assertRunResourceTokens checks that run registers every expected AWS resource type token.
func assertRunResourceTokens(t *testing.T, mocks *dependencyMocks) {
	t.Helper()
	wantTokens := []string{
		"aws:ec2/vpc:Vpc",
		"aws:ec2/internetGateway:InternetGateway",
		"aws:ec2/subnet:Subnet",
		"aws:ec2/routeTable:RouteTable",
		"aws:ec2/routeTableAssociation:RouteTableAssociation",
		"aws:ec2/eip:Eip",
		"aws:ec2/natGateway:NatGateway",
		"aws:ec2/securityGroup:SecurityGroup",
		"aws:rds/subnetGroup:SubnetGroup",
		"aws:rds/instance:Instance",
		"aws:elasticache/subnetGroup:SubnetGroup",
		"aws:elasticache/replicationGroup:ReplicationGroup",
		"aws:lb/loadBalancer:LoadBalancer",
		"aws:lb/targetGroup:TargetGroup",
		"aws:lb/listener:Listener",
		"aws:route53/record:Record",
		"aws:iam/role:Role",
		"aws:iam/rolePolicyAttachment:RolePolicyAttachment",
		"aws:iam/rolePolicy:RolePolicy",
		"aws:secretsmanager/secret:Secret",
		"aws:secretsmanager/secretVersion:SecretVersion",
		"aws:cloudwatch/logGroup:LogGroup",
		"aws:ecs/taskDefinition:TaskDefinition",
		"aws:ecs/cluster:Cluster",
		"aws:ecs/service:Service",
	}
	for _, token := range wantTokens {
		if _, ok := mocks.find(token); !ok {
			t.Errorf("missing registered resource token %q", token)
		}
	}
}

// assertRunExportValues checks the four exported stack outputs documented in AGENTS.md.
func assertRunExportValues(t *testing.T, exported map[string]string) {
	t.Helper()
	want := map[string]string{
		"dsn":          "postgres://appuser:s3cr3t%21pass@golusoris-db.db.example.invalid:5432/app?sslmode=require",
		"redisAddress": "golusoris-cache.cache.example.invalid:6379",
		"redisURL":     "rediss://golusoris-cache.cache.example.invalid:6379",
		"appURL":       "https://app.example.com",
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
		{name: "vpc failure", typeToken: "aws:ec2/vpc:Vpc", errText: "mock vpc boom"},
		{name: "rds failure", typeToken: "aws:rds/instance:Instance", errText: "mock rds boom"},
		{name: "redis failure", typeToken: "aws:elasticache/replicationGroup:ReplicationGroup", errText: "mock redis boom"},
		{name: "ecs service failure", typeToken: "aws:ecs/service:Service", errText: "mock ecs boom"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mocks := &dependencyMocks{
				fail: map[string]error{tt.typeToken: errors.New(tt.errText)},
			}
			err := pulumi.RunErr(
				run,
				pulumi.WithMocks(pulumiProjectName, "test", mocks),
				withConfig(validStackConfigMap()),
			)
			if err == nil || !strings.Contains(err.Error(), "waiting for RPCs:") || !strings.Contains(err.Error(), tt.errText) {
				t.Fatalf("run() error = %v, want wrapped RPC error containing %q", err, tt.errText)
			}
		})
	}
}

// TestRunPropagatesSynchronousStageErrors verifies run propagates errors from each provisioning stage.
func TestRunPropagatesSynchronousStageErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		targetName string
		wantPrefix string
	}{
		{name: "network stage", targetName: "golusoris-vpc", wantPrefix: "pulumi: create vpc golusoris:"},
		{name: "postgres stage", targetName: "golusoris-db", wantPrefix: "pulumi: create db instance golusoris:"},
		{name: "redis stage", targetName: "golusoris-cache", wantPrefix: "pulumi: create cache replication group golusoris:"},
		{name: "app stage", targetName: "golusoris-alb", wantPrefix: "pulumi: create alb golusoris:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := pulumi.RunErr(func(ctx *pulumi.Context) error {
				if faultErr := injectResourceFault(ctx, func(args *pulumi.ResourceTransformationArgs) bool {
					return args.Name == tt.targetName
				}); faultErr != nil {
					return faultErr
				}
				return run(ctx)
			}, pulumi.WithMocks(pulumiProjectName, "test", &dependencyMocks{}), withConfig(validStackConfigMap()))
			if err == nil || !strings.Contains(err.Error(), tt.wantPrefix) {
				t.Fatalf("run() error = %v, want prefix %q", err, tt.wantPrefix)
			}
		})
	}
}
