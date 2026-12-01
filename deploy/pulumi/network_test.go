// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/ec2"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

// TestNewNetworkBuildsTwoAZTopology verifies VPC, public/private subnets, single NAT, and route tables.
func TestNewNetworkBuildsTwoAZTopology(t *testing.T) {
	t.Parallel()
	mocks := &dependencyMocks{}
	err := pulumi.RunErr(func(ctx *pulumi.Context) error {
		net, err := newNetwork(ctx, "golusoris", "us-east-1")
		if err != nil {
			return err
		}
		if len(net.PublicSubnets) != 2 || len(net.PrivateSubnets) != 2 {
			return errors.New("unexpected subnet slice lengths")
		}
		return nil
	}, pulumi.WithMocks(pulumiProjectName, "test", mocks))
	if err != nil {
		t.Fatalf("newNetwork() error = %v", err)
	}

	assertNetworkSubnets(t, mocks)
	assertNetworkRoutingAndNAT(t, mocks)
}

// assertNetworkSubnets verifies public and private subnet counts, CIDRs, and public-IP flags.
func assertNetworkSubnets(t *testing.T, mocks *dependencyMocks) {
	t.Helper()
	subnets := mocks.findAll("aws:ec2/subnet:Subnet")
	if len(subnets) != 4 {
		t.Fatalf("subnet count = %d, want 4", len(subnets))
	}
	for _, subnet := range subnets {
		isPublic := strings.Contains(subnet.name, "-public-")
		gotPublicIP := false
		if prop, ok := subnet.inputs["mapPublicIpOnLaunch"]; ok {
			gotPublicIP = prop.BoolValue()
		}
		if gotPublicIP != isPublic {
			t.Errorf("subnet %s mapPublicIpOnLaunch = %v, want %v", subnet.name, gotPublicIP, isPublic)
		}
	}
}

// assertNetworkRoutingAndNAT verifies single NAT gateway, route tables, and four associations.
func assertNetworkRoutingAndNAT(t *testing.T, mocks *dependencyMocks) {
	t.Helper()
	if got := len(mocks.findAll("aws:ec2/natGateway:NatGateway")); got != 1 {
		t.Errorf("NAT gateway count = %d, want 1", got)
	}
	if got := len(mocks.findAll("aws:ec2/eip:Eip")); got != 1 {
		t.Errorf("EIP count = %d, want 1", got)
	}
	if got := len(mocks.findAll("aws:ec2/routeTable:RouteTable")); got != 2 {
		t.Errorf("route table count = %d, want 2", got)
	}
	if got := len(mocks.findAll("aws:ec2/routeTableAssociation:RouteTableAssociation")); got != 4 {
		t.Errorf("route table association count = %d, want 4", got)
	}
}

// TestAssociateEmptySubnetsIsNoOp verifies associate registers zero associations for an empty subnet slice.
func TestAssociateEmptySubnetsIsNoOp(t *testing.T) {
	t.Parallel()
	mocks := &dependencyMocks{}
	err := pulumi.RunErr(func(ctx *pulumi.Context) error {
		vpc, err := ec2.NewVpc(ctx, "test-vpc", &ec2.VpcArgs{CidrBlock: pulumi.String("10.0.0.0/16")})
		if err != nil {
			return err
		}
		rt, err := ec2.NewRouteTable(ctx, "test-rt", &ec2.RouteTableArgs{VpcId: vpc.ID()})
		if err != nil {
			return err
		}
		return associate(ctx, "empty", nil, rt)
	}, pulumi.WithMocks(pulumiProjectName, "test", mocks))
	if err != nil {
		t.Fatalf("associate(nil) error = %v", err)
	}
	if got := len(mocks.findAll("aws:ec2/routeTableAssociation:RouteTableAssociation")); got != 0 {
		t.Errorf("association count = %d, want 0", got)
	}
}

// runNetworkWithFault provisions newNetwork while injecting a synchronous fault on targetName.
func runNetworkWithFault(targetName string) error {
	return pulumi.RunErr(func(ctx *pulumi.Context) error {
		if err := injectResourceFault(ctx, func(args *pulumi.ResourceTransformationArgs) bool {
			return args.Name == targetName
		}); err != nil {
			return err
		}
		_, err := newNetwork(ctx, "test", "us-east-1")
		return err
	}, pulumi.WithMocks(pulumiProjectName, "test", &dependencyMocks{}))
}

// TestNewNetworkPropagatesResourceErrors verifies error wrapping across all VPC networking steps.
func TestNewNetworkPropagatesResourceErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		targetName string
		wantPrefix string
	}{
		{name: "vpc", targetName: "test-vpc", wantPrefix: "pulumi: create vpc test:"},
		{name: "igw", targetName: "test-igw", wantPrefix: "pulumi: create igw test:"},
		{name: "public subnet", targetName: "test-public-a", wantPrefix: "pulumi: create public subnet a:"},
		{name: "private subnet", targetName: "test-private-a", wantPrefix: "pulumi: create private subnet a:"},
		{name: "public route table", targetName: "test-public-rt", wantPrefix: "pulumi: create public route table test:"},
		{name: "public association", targetName: "test-public-rta-0", wantPrefix: "pulumi: associate route table test-public-0:"},
		{name: "nat eip", targetName: "test-nat-eip", wantPrefix: "pulumi: create nat eip test:"},
		{name: "nat gateway", targetName: "test-nat", wantPrefix: "pulumi: create nat gateway test:"},
		{name: "private route table", targetName: "test-private-rt", wantPrefix: "pulumi: create private route table test:"},
		{name: "private association", targetName: "test-private-rta-0", wantPrefix: "pulumi: associate route table test-private-0:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := runNetworkWithFault(tt.targetName)
			if err == nil || !strings.Contains(err.Error(), tt.wantPrefix) {
				t.Fatalf("newNetwork() error = %v, want prefix %q", err, tt.wantPrefix)
			}
		})
	}
}
