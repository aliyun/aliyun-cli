//go:build linux || darwin || windows

package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/openapi"
	"github.com/stretchr/testify/require"
)

func TestCamelNegativeAPIValueDryRun(t *testing.T) {
	metaDir, err := filepath.Abs("../aliyun-openapi-meta")
	require.NoError(t, err)
	const flag = "--Permissions.5.PortRange"
	base := []string{"ecs", "AuthorizeSecurityGroup", "--SecurityGroupId", "sg-test", "--RegionId", "cn-hangzhou"}
	for i, port := range []string{"22/22", "3389/3389", "80/80", "443/443"} {
		prefix := fmt.Sprintf("--Permissions.%d.", i+1)
		base = append(base, prefix+"IpProtocol", "TCP", prefix+"PortRange", port, prefix+"SourceCidrIp", "192.0.2.1/32")
	}
	base = append(base, "--Permissions.5.IpProtocol", "ICMP", "--Permissions.5.SourceCidrIp", "192.0.2.1/32")
	for _, ai := range []string{"0", "1"} {
		for _, tc := range []struct {
			name string
			tail []string
			hint string
		}{
			{"separate range", []string{flag, "-1/-1"}, flag + "=-1/-1"},
			{"separate integer", []string{flag, "-2"}, flag + "=-2"},
			{"two synthetic digit flags", []string{flag, "-1", "--Description", "-1"}, flag + "=-1"},
			{"force does not send a corrupted request", []string{"--force", flag, "-1/-1"}, flag + "=-1/-1"},
			{"inline range", []string{flag + "=-1/-1"}, ""},
		} {
			t.Run("ai="+ai+"/"+tc.name, func(t *testing.T) {
				args := append(append([]string{}, base...), tc.tail...)
				args = append(args, "--region", "cn-hangzhou", "--endpoint", "127.0.0.1", "--cli-dry-run-json")
				got := runTelemetryPermissionCommand(t, t.TempDir(), true, args, "ALIBABA_CLOUD_CLI_AI_MODE="+ai, "ALIYUN_CLI_META_DIR="+metaDir, "ALIBABA_CLOUD_CLI_NO_UPDATE_NOTIFIER=1")
				if tc.hint != "" {
					require.NotZero(t, got.exitCode, got.stdout)
					require.Empty(t, got.stdout, "an invalid command must not emit a request")
					require.Contains(t, got.stderr, tc.hint)
					if ai == "0" && tc.name == "separate integer" {
						require.Equal(t, 2, got.exitCode, "keep the existing invalid-parameter exit status")
					}
					if tc.name == "two synthetic digit flags" {
						require.Equal(t, 1, got.exitCode, "keep the existing duplicate-shorthand parse status")
					}
					if ai == "1" {
						var reply struct{ Message string }
						require.NoError(t, json.Unmarshal([]byte(got.stderr), &reply))
						require.Contains(t, reply.Message, tc.hint)
					}
					return
				}
				require.Zero(t, got.exitCode, got.stderr)
				var req openapi.CliDryRunOutput
				require.NoError(t, json.Unmarshal([]byte(got.stdout), &req))
				for i, port := range []string{"22/22", "3389/3389", "80/80", "443/443", "-1/-1"} {
					require.Equal(t, port, req.Query[fmt.Sprintf("Permissions.%d.PortRange", i+1)])
				}
			})
		}
	}
}

func TestNegativeValueRouteCompatibility(t *testing.T) {
	metaDir, err := filepath.Abs("../aliyun-openapi-meta")
	require.NoError(t, err)
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"camel bound single digit", []string{"DescribeInstances", "--RegionId", "cn-hangzhou", "--InstanceName=-1"}, "-1"},
		{"camel colon assignment", []string{"DescribeInstances", "--RegionId", "cn-hangzhou", "--InstanceName:-2"}, "-2"},
		{"embedded negative", []string{"DescribeInstances", "--RegionId", "cn-hangzhou", "--InstanceName", "worker-1/-1"}, "worker-1/-1"},
		{"embedded JSON", []string{"DescribeInstances", "--RegionId", "cn-hangzhou", "--InstanceName", `{"count":-2}`}, `{"count":-2}`},
		{"kebab negative integer", []string{"describe-instances", "--biz-region-id", "cn-hangzhou", "--instance-name", "-1"}, "-1"},
		{"kebab negative range", []string{"describe-instances", "--biz-region-id", "cn-hangzhou", "--instance-name", "-1/-1"}, "-1/-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"ecs"}, tc.args...)
			args = append(args, "--region", "cn-hangzhou", "--endpoint", "127.0.0.1", "--cli-dry-run-json")
			got := runTelemetryPermissionCommand(t, t.TempDir(), true, args, "ALIYUN_CLI_META_DIR="+metaDir, "ALIBABA_CLOUD_CLI_NO_UPDATE_NOTIFIER=1")
			require.Zero(t, got.exitCode, got.stderr)
			var req openapi.CliDryRunOutput
			require.NoError(t, json.Unmarshal([]byte(got.stdout), &req))
			require.Equal(t, tc.want, req.Query["InstanceName"])
		})
	}
}
