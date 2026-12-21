package openapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/aliyun/aliyun-cli/v3/mcpproxy"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/aimode"
	"github.com/stretchr/testify/require"
)

func TestMCPProxyAuthenticationErrorOutput(t *testing.T) {
	cli.DisableExitCode()
	t.Cleanup(cli.EnableExitCode)
	t.Cleanup(func() { cli.SetNoColorOverride(false) })
	t.Setenv("NO_COLOR", "1")
	for _, key := range []string{
		"ALIBABA_CLOUD_IGNORE_PROFILE", "ALIBABACLOUD_IGNORE_PROFILE",
		"ALIBABA_CLOUD_PROFILE", "ALIBABACLOUD_PROFILE", "ALICLOUD_PROFILE",
		"ALIBABA_CLOUD_ACCESS_KEY_ID", "ALIBABACLOUD_ACCESS_KEY_ID", "ALICLOUD_ACCESS_KEY_ID", "ACCESS_KEY_ID",
		"ALIBABA_CLOUD_ACCESS_KEY_SECRET", "ALIBABACLOUD_ACCESS_KEY_SECRET", "ALICLOUD_ACCESS_KEY_SECRET", "ACCESS_KEY_SECRET",
		"ALIBABA_CLOUD_SECURITY_TOKEN", "ALIBABACLOUD_SECURITY_TOKEN", "ALICLOUD_SECURITY_TOKEN", "SECURITY_TOKEN",
		"ALIBABA_CLOUD_CREDENTIALS_URI", "ALIBABA_CLOUD_STS_ENDPOINT", "ALIBABA_CLOUD_PROFILE_MODE",
		"ALIBABA_CLOUD_OIDC_PROVIDER_ARN", "ALIBABACLOUD_OIDC_PROVIDER_ARN",
		"ALIBABA_CLOUD_OIDC_TOKEN_FILE", "ALIBABACLOUD_OIDC_TOKEN_FILE",
		"ALIBABA_CLOUD_ROLE_ARN", "ALIBABACLOUD_ROLE_ARN", "ALIBABA_CLOUD_BEARER_TOKEN",
		"ALIBABA_CLOUD_ECS_METADATA_DISABLED", "HTTPS_PROXY", "https_proxy", config.EnvDisableExternalProcess,
	} {
		t.Setenv(key, "")
	}
	for _, tc := range []struct {
		name, message, action, hint string
		mode                        config.AuthenticateMode
		options                     []string
		missing, invalid, exchange  bool
	}{
		{name: "missing profile", missing: true, message: "profile configuration failed", action: "check_configuration", hint: "aliyun configure list"},
		{name: "invalid profile", invalid: true, message: "profile configuration failed", action: "check_configuration", hint: "aliyun configure list"},
		{name: "unknown mode", mode: "unknown-sensitive-mode", message: "profile configuration failed", action: "check_configuration", hint: "aliyun configure list"},
		{name: "BearerToken", mode: config.BearerToken, message: `profile mode "BearerToken" is not supported for MCP credential authentication`, action: "check_configuration", hint: "--profile"},
		{name: "Anonymous", mode: config.Anonymous, message: `profile mode "Anonymous" is not supported for MCP credential authentication`, action: "check_configuration", hint: "--profile"},
		{name: "invalid skip value", options: []string{"--skip-mcp-oauth", "invalid"}, message: "--skip-mcp-oauth must be true or false", action: "inspect_command_help", hint: "true or false"},
		{name: "OAuth application conflict", options: []string{"--skip-mcp-oauth", "--oauth-app-name", "test-app"}, message: "--oauth-app-name and --scope apply to MCP OAuth; omit --skip-mcp-oauth to use that flow", action: "fix_option_combination", hint: "Remove --oauth-app-name and --scope"},
		{name: "OAuth scope conflict", options: []string{"--skip-mcp-oauth", "--scope", "custom-scope"}, message: "--oauth-app-name and --scope apply to MCP OAuth; omit --skip-mcp-oauth to use that flow", action: "fix_option_combination", hint: "Remove --oauth-app-name and --scope"},
		{name: "token exchange failure", exchange: true, message: "failed to authenticate MCP with CLI credentials: GenerateAccessToken failed; verify CLI credentials, AliyunOpenAPIMCPServerStaticCredentialAccess permission, and the account's MCP static-credential pre-check", action: "check_mcp_authentication", hint: "AliyunOpenAPIMCPServerStaticCredentialAccess"},
	} {
		for _, mode := range []string{"0", "1"} {
			t.Run(tc.name+"/ai="+mode, func(t *testing.T) {
				t.Setenv(aimode.EnvAIMode, mode)
				t.Cleanup(setTestHomeDir(t, t.TempDir()))
				profile := config.Profile{
					Name: "selected", Mode: config.AK, RegionId: "cn-hangzhou",
					AccessKeyId: "test-key", AccessKeySecret: "test-secret",
				}
				fallback := profile
				fallback.Name = "default"
				fallback.AccessKeyId = "fallback-key"
				if tc.mode != "" {
					profile.Mode = tc.mode
				}
				profile.BearerTokenValue = "sensitive-bearer"
				if tc.invalid {
					profile.AccessKeySecret = ""
				}
				require.NoError(t, config.SaveConfiguration(&config.Configuration{
					CurrentProfile: fallback.Name,
					Profiles:       []config.Profile{fallback, profile},
				}))
				previousTransport := http.DefaultTransport
				t.Cleanup(func() { http.DefaultTransport = previousTransport })
				calls := 0
				http.DefaultTransport = boundaryTransport(func(req *http.Request) (*http.Response, error) {
					calls++
					require.True(t, tc.exchange, "invalid authentication options must not make a request")
					require.Equal(t, "GenerateAccessToken", req.URL.Query().Get("Action"))
					return &http.Response{
						StatusCode: http.StatusForbidden,
						Header:     http.Header{"Content-Type": {"application/json"}},
						Body:       io.NopCloser(strings.NewReader(`{"Code":"Forbidden","Message":"sensitive-response"}`)),
					}, nil
				})
				stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
				root := &cli.Command{Name: "aliyun"}
				config.AddFlags(root.Flags())
				AddFlags(root.Flags())
				NewCommando(stdout, profile).InitWithCommand(root)
				utils := &cli.Command{Name: "utils"}
				utils.AddSubCommand(mcpproxy.NewMCPProxyCommand())
				root.AddSubCommand(utils)
				ctx := cli.NewCommandContext(stdout, stderr)
				ctx.EnterCommand(root)
				profileName := "selected"
				if tc.missing {
					profileName = "missing"
				}
				args := []string{"utils", "mcp-proxy", "--profile", profileName}
				if tc.options == nil {
					args = append(args, "--skip-mcp-oauth")
				} else {
					args = append(args, tc.options...)
				}

				root.Execute(ctx, args)

				require.Empty(t, stdout.String())
				if mode == "0" {
					require.Equal(t, "ERROR: "+tc.message+"\n", stderr.String())
				} else {
					var envelope map[string]json.RawMessage
					require.NoError(t, json.Unmarshal(stderr.Bytes(), &envelope), "%s", stderr.String())
					require.Len(t, envelope, 3)
					require.JSONEq(t, `"v1"`, string(envelope["schemaVersion"]))
					var message string
					require.NoError(t, json.Unmarshal(envelope["message"], &message))
					require.Equal(t, tc.message, message)
					var recovery map[string]string
					require.NoError(t, json.Unmarshal(envelope["recovery"], &recovery))
					require.Len(t, recovery, 2)
					require.Equal(t, tc.action, recovery["action"])
					require.NotEmpty(t, strings.TrimSpace(recovery["hint"]))
					require.Contains(t, recovery["hint"], tc.hint)
				}
				for _, secret := range []string{"test-secret", "test-key", "fallback-key", "sensitive-bearer", "sensitive-response", "unknown-sensitive-mode"} {
					require.NotContains(t, stderr.String(), secret)
				}
				if tc.exchange {
					require.Equal(t, 1, calls)
				} else {
					require.Zero(t, calls)
				}
			})
		}
	}
}

func TestMCPProxyDefaultOAuthCredentialServiceFailure(t *testing.T) {
	cli.DisableExitCode()
	t.Cleanup(cli.EnableExitCode)
	t.Cleanup(func() { cli.SetNoColorOverride(false) })
	t.Setenv("NO_COLOR", "1")
	for _, key := range []string{
		"ALIBABA_CLOUD_IGNORE_PROFILE", "ALIBABACLOUD_IGNORE_PROFILE",
		"ALIBABA_CLOUD_PROFILE", "ALIBABACLOUD_PROFILE", "ALICLOUD_PROFILE",
		"ALIBABA_CLOUD_ACCESS_KEY_ID", "ALIBABACLOUD_ACCESS_KEY_ID", "ALICLOUD_ACCESS_KEY_ID", "ACCESS_KEY_ID",
		"ALIBABA_CLOUD_ACCESS_KEY_SECRET", "ALIBABACLOUD_ACCESS_KEY_SECRET", "ALICLOUD_ACCESS_KEY_SECRET", "ACCESS_KEY_SECRET",
		"ALIBABA_CLOUD_SECURITY_TOKEN", "ALIBABACLOUD_SECURITY_TOKEN", "ALICLOUD_SECURITY_TOKEN", "SECURITY_TOKEN",
		"ALIBABA_CLOUD_CREDENTIALS_URI", "ALIBABA_CLOUD_STS_ENDPOINT", "ALIBABA_CLOUD_STS_REGION", "ALIBABA_CLOUD_PROFILE_MODE",
		"ALIBABA_CLOUD_OIDC_PROVIDER_ARN", "ALIBABACLOUD_OIDC_PROVIDER_ARN",
		"ALIBABA_CLOUD_OIDC_TOKEN", "ALIBABA_CLOUD_OIDC_TOKEN_FILE", "ALIBABACLOUD_OIDC_TOKEN_FILE",
		"ALIBABA_CLOUD_ROLE_ARN", "ALIBABACLOUD_ROLE_ARN", "ALIBABA_CLOUD_BEARER_TOKEN",
		"ALIBABA_CLOUD_ECS_METADATA_DISABLED", "ALIBABA_CLOUD_ENDPOINT_SUFFIX",
		"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", config.EnvDisableExternalProcess,
	} {
		t.Setenv(key, "")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	stsHost := ln.Addr().String()
	require.NoError(t, ln.Close())
	for _, profileMode := range []config.AuthenticateMode{config.RamRoleArn, config.OIDC} {
		for _, aiMode := range []string{"0", "1"} {
			t.Run(string(profileMode)+"/ai="+aiMode, func(t *testing.T) {
				t.Setenv(aimode.EnvAIMode, aiMode)
				t.Cleanup(setTestHomeDir(t, t.TempDir()))
				tokenFile := filepath.Join(t.TempDir(), "oidc-token")
				require.NoError(t, os.WriteFile(tokenFile, []byte("sensitive-oidc-token"), 0600))
				profile := config.Profile{
					Name: "selected", Mode: profileMode, RegionId: "cn-hangzhou",
					AccessKeyId: "test-key", AccessKeySecret: "test-secret",
					RamRoleArn: "acs:ram::1234567890:role/test", RoleSessionName: "session",
					StsEndpoint: stsHost,
				}
				if profileMode == config.OIDC {
					profile.AccessKeyId, profile.AccessKeySecret = "", ""
					profile.OIDCProviderARN = "acs:ram::1234567890:oidc-provider/test"
					profile.OIDCTokenFile = tokenFile
				}
				fallback := config.Profile{
					Name: "default", Mode: config.AK, RegionId: "cn-hangzhou",
					AccessKeyId: "fallback-key", AccessKeySecret: "fallback-secret",
				}
				require.NoError(t, config.SaveConfiguration(&config.Configuration{
					CurrentProfile: fallback.Name,
					Profiles:       []config.Profile{fallback, profile},
				}))
				stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
				root := &cli.Command{Name: "aliyun"}
				config.AddFlags(root.Flags())
				AddFlags(root.Flags())
				NewCommando(stdout, profile).InitWithCommand(root)
				utils := &cli.Command{Name: "utils"}
				utils.AddSubCommand(mcpproxy.NewMCPProxyCommand())
				root.AddSubCommand(utils)
				var normalized error
				normalize := root.NormalizeError
				root.NormalizeError = func(ctx *cli.Context, args []string, err error) error {
					normalized = normalize(ctx, args, err)
					return normalized
				}
				ctx := cli.NewCommandContext(stdout, stderr)
				ctx.EnterCommand(root)
				root.Execute(ctx, []string{"utils", "mcp-proxy", "--profile", "selected"})

				require.Empty(t, stdout.String())
				require.NotNil(t, normalized)
				if exitErr, ok := normalized.(interface{ ExitCode() int }); ok {
					require.Equal(t, 1, exitErr.ExitCode())
				}
				if aiMode == "0" {
					require.True(t, strings.HasPrefix(stderr.String(), "ERROR: request to "+stsHost+" failed:"), stderr.String())
				} else {
					var envelope map[string]json.RawMessage
					require.NoError(t, json.Unmarshal(stderr.Bytes(), &envelope), "%s", stderr.String())
					require.Len(t, envelope, 3)
					require.JSONEq(t, `"v1"`, string(envelope["schemaVersion"]))
					var message string
					require.NoError(t, json.Unmarshal(envelope["message"], &message))
					require.True(t, strings.HasPrefix(message, "request to "+stsHost+" failed:"), message)
					var recovery map[string]string
					require.NoError(t, json.Unmarshal(envelope["recovery"], &recovery))
					require.Len(t, recovery, 2)
					require.Equal(t, "check_credential_service", recovery["action"])
					require.Contains(t, recovery["hint"], "credential service")
				}
				for _, secret := range []string{"test-secret", "test-key", "fallback-key", "fallback-secret", "sensitive-oidc-token"} {
					require.NotContains(t, stderr.String(), secret)
				}
			})
		}
	}
}
