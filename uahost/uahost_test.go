// Copyright (c) 2009-present, Alibaba Cloud All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package uahost

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/aliyun/aliyun-cli/v3/meta"
	"github.com/aliyun/aliyun-cli/v3/sysconfig"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func isolateUA(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv(sysconfig.EnvUserAgent, "")
	t.Setenv("ALIBABA_CLOUD_VENDOR", "")
	t.Setenv("ALIBABA_CLOUD_CLI_AI_MODE", "false")
	for _, env := range []string{
		"AGENT", "CURSOR_AGENT", "CLAUDECODE", "CLAUDE_CODE", "GEMINI_CLI",
		"AUGMENT_AGENT", "OPENCODE", "OPENCODE_CLIENT", "CLINE_ACTIVE",
		"CODEX_SHELL", "CODEX_SANDBOX", "QODER_AGENT", "QODER_CLI",
		"QODERCN_CLI", "WORKBUDDY_APP_NAME", "TRAE_BRAND_NAME", "HERMES_AGENT",
		"PI_CODING_AGENT", "KIRO_SESSION_ID", "ANTIGRAVITY_AGENT",
		"AMP_CURRENT_THREAD_ID", "COPILOT_CLI", "QWENWORK_BASE_URL",
		"QODERWORK_EXECUTION_ENV", "QODER_WORK_INTEGRATION_PRODUCT",
		"QWENPAW_LOG_LEVEL", "DSH_SHELL", "MAVIS_SESSION_TRANSFER_CLIENT",
		"KIMI_AGENT_CLIENT_ID", "ZCODE_APP_VERSION", "ALIBABA_CLOUD_OPEN_AGENT",
		"ALIBABA_CLOUD_SAFETY_SKIP_CONFIRM",
	} {
		t.Setenv(env, "")
	}
}

func newTestContext(t *testing.T) *cli.Context {
	t.Helper()
	return cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
}

func newConfigContext(t *testing.T) *cli.Context {
	t.Helper()
	ctx := newTestContext(t)
	config.AddFlags(ctx.Flags())
	return ctx
}

func withSDKBuildInfo(t *testing.T) {
	t.Helper()
	old := readBuildInfo
	readBuildInfo = func() (*debug.BuildInfo, bool) {
		return &debug.BuildInfo{
			GoVersion: "go1.26.11",
			Deps: []*debug.Module{{
				Path:    "github.com/alibabacloud-go/darabonba-openapi/v2",
				Version: "v2.1.0",
			}},
		}, true
	}
	t.Cleanup(func() { readBuildInfo = old })
}

func TestBuildBlockRouteAndFields(t *testing.T) {
	isolateUA(t)
	withSDKBuildInfo(t)
	ctx := newTestContext(t)
	profile := config.NewProfile("default")
	profile.Mode = config.AK
	profile.AccessKeyId = "id"
	profile.AccessKeySecret = "secret"

	block := BuildBlock(ctx, &profile, Options{
		Route:          RouteInner,
		Features:       []string{"p", "w", "p"},
		EndpointSource: "p",
	})

	assert.True(t, strings.HasPrefix(block, "acua/1.0.0 ("))
	assert.Contains(t, block, "r=i")
	assert.Contains(t, block, "l=Go/")
	assert.Contains(t, block, "d=openapi-core@")
	assert.NotContains(t, block, "darabonba-openapi")
	assert.Contains(t, block, "sg=2")
	assert.Contains(t, block, "pv=n")
	assert.Contains(t, block, "a=u")
	assert.Contains(t, block, "cp=c,a")
	assert.Contains(t, block, "f=p,w")
	assert.Contains(t, block, "ep=p")
	assert.Contains(t, block, "as=n")
	assert.Contains(t, block, "ac=n")
	assert.NotContains(t, block, "rv=")
	assert.NotContains(t, block, ";g=")
	assert.NotContains(t, block, "ms=")
}

func TestBuildBlockOpenAgentEnv(t *testing.T) {
	isolateUA(t)
	t.Setenv("ALIBABA_CLOUD_OPEN_AGENT", "1")
	ctx := newTestContext(t)
	prefix := LegacyPrefix(ctx)
	block := BuildBlock(ctx, nil, Options{
		Route: RouteInner,
	})
	assert.Contains(t, prefix, "Agent/openagent")
	assert.Contains(t, block, "a=n")
}

func TestBuildBlockQwenWorkEnv(t *testing.T) {
	for _, env := range []string{"QWENWORK_BASE_URL", "QODERWORK_EXECUTION_ENV"} {
		t.Run(env, func(t *testing.T) {
			isolateUA(t)
			t.Setenv(env, "1")
			ctx := newTestContext(t)
			prefix := LegacyPrefix(ctx)
			block := BuildBlock(ctx, nil, Options{
				Route: RouteInner,
			})
			assert.Contains(t, prefix, "Agent/qwenwork")
			assert.Contains(t, block, "a=y")
		})
	}
}

func TestBuildBlockMetadataRouteAddsRuntimeAndPlugin(t *testing.T) {
	isolateUA(t)
	ctx := newTestContext(t)
	block := BuildBlock(ctx, nil, Options{
		Route:          RouteMetadata,
		RuntimeVersion: "1.2.3",
		MetadataSource: "p",
		PluginName:     "foo",
		PluginVersion:  "2.0.0",
	})

	assert.Contains(t, block, "r=m")
	assert.Contains(t, block, "g=foo")
	assert.Contains(t, block, "gv=2.0.0")
	assert.Contains(t, block, "rv=1.2.3")
	assert.Contains(t, block, "ms=p")
}

func TestBuildBlockPluginRouteSkipsRuntimeVersion(t *testing.T) {
	isolateUA(t)
	block := BuildBlock(nil, nil, Options{
		Route:          RoutePlugin,
		RuntimeVersion: "1.2.3",
		PluginName:     "foo",
		PluginVersion:  "2.0.0",
	})

	assert.NotContains(t, block, "rv=")
	assert.Contains(t, block, "r=x")
	assert.Contains(t, block, "g=foo;gv=2.0.0")
}

func TestBuildBlockRequiresBothPluginFields(t *testing.T) {
	isolateUA(t)
	block := BuildBlock(nil, nil, Options{Route: RouteInner, PluginName: "foo"})
	assert.NotContains(t, block, ";g=")
	assert.NotContains(t, block, "gv=")
}

func TestBuildBlockStableWithoutRequestState(t *testing.T) {
	isolateUA(t)
	first := BuildBlock(nil, nil, Options{Route: RouteInner})
	second := BuildBlock(nil, nil, Options{Route: RouteInner})
	assert.Equal(t, first, second)
	assert.NotContains(t, first, "invid=")
	assert.NotContains(t, first, "mcid=")
}

func TestBuildBlockCustomMovesToCustomerBlock(t *testing.T) {
	isolateUA(t)
	ctx := newTestContext(t)
	userAgent := &cli.Flag{Name: "user-agent", AssignedMode: cli.AssignedOnce}
	ctx.Flags().Add(userAgent)
	userAgent.SetAssigned(true)
	userAgent.SetValue("team/blue (test)")

	block := BuildBlock(ctx, nil, Options{Route: RouteInner})
	assert.Contains(t, block, "acuc/0.1 (team/blue %28test%29)")
	assert.Equal(t, 1, strings.Count(block, "acua/1.0.0 ("))
	assert.Equal(t, 1, strings.Count(block, "acuc/0.1 ("))
}

func TestBuildBlockCustomCannotInjectSecondBlock(t *testing.T) {
	isolateUA(t)
	ctx := newTestContext(t)
	userAgent := &cli.Flag{Name: "user-agent", AssignedMode: cli.AssignedOnce}
	ctx.Flags().Add(userAgent)
	userAgent.SetAssigned(true)
	userAgent.SetValue("x) acua/1.0.0 (a=d")

	block := BuildBlock(ctx, nil, Options{Route: RouteInner})
	assert.Equal(t, 1, strings.Count(block, "acua/1.0.0 ("))
	assert.Contains(t, block, "%29 acua/1.0.0 %28a=d")
}

func TestBuildBlockMCPCallMarker(t *testing.T) {
	// Only the exact lowercase "y" confirms an official MCP Server call.
	for _, tc := range []struct {
		name, value string
		want        bool
	}{
		{"y", "y", true},
		{"uppercase", "Y", false},
		{"word", "yes", false},
		{"digit", "1", false},
		{"leading space", " y", false},
		{"trailing space", "y ", false},
		{"unset", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolateUA(t)
			if tc.value != "" {
				t.Setenv(MCPCallEnv, tc.value)
			}
			block := BuildBlock(nil, nil, Options{Route: RouteInner})
			if tc.want {
				assert.Contains(t, block, ";amcp=y")
			} else {
				assert.NotContains(t, block, "amcp=")
			}
			assert.Contains(t, block, "r=i")
		})
	}
}

func TestBuildBlockIgnoresLegacyMCPCallIDEnv(t *testing.T) {
	isolateUA(t)
	t.Setenv("ALIBABA_CLOUD_INNER_MCP_CALL_ID", "tool-call-1")
	block := BuildBlock(nil, nil, Options{Route: RouteInner})
	assert.NotContains(t, block, "amcp=")
	assert.NotContains(t, block, "mcid=")
}

func TestLegacyVendorCannotInjectSecondBlock(t *testing.T) {
	isolateUA(t)
	t.Setenv("ALIBABA_CLOUD_VENDOR", "x acua/1.0.0 (a=d)")
	full := BuildFull(nil, nil, Options{Route: RouteInner})
	assert.Equal(t, 1, strings.Count(full, "acua/1.0.0 ("))
	assert.Contains(t, full, "vendor/x%20acua%2F1.0.0%20%28a%3Dd%29")
}

func TestBuildBlockAgentCodes(t *testing.T) {
	isolateUA(t)
	t.Setenv("CURSOR_AGENT", "1")
	t.Setenv("QODER_CLI", "1")
	block := BuildBlock(nil, nil, Options{Route: RouteInner})
	assert.Contains(t, block, ";a=c,r;")
}

func TestBuildBlockNilContextAndProfile(t *testing.T) {
	isolateUA(t)
	block := BuildBlock(nil, nil, Options{})
	assert.Contains(t, block, "r=i")
	assert.Contains(t, block, "cp=u")
	assert.Contains(t, block, "as=n")
}

func TestLegacyPrefixAndSuffix(t *testing.T) {
	isolateUA(t)
	t.Setenv("ALIBABA_CLOUD_VENDOR", "acme\ncorp")
	t.Setenv("CURSOR_AGENT", "1")
	prefix := LegacyPrefix(nil)
	assert.Contains(t, prefix, "Aliyun-CLI/")
	assert.Contains(t, prefix, "vendor/acme%0Acorp")
	assert.NotContains(t, prefix, "\n")
	assert.Contains(t, prefix, "Agent/cursor")

	suffix := LegacySuffix(nil)
	assert.NotContains(t, suffix, "Aliyun-CLI/")
	assert.Contains(t, suffix, "vendor/acme%0Acorp")

	full := BuildFull(nil, nil, Options{Route: RouteInner})
	assert.True(t, strings.HasPrefix(full, prefix+" acua/1.0.0 ("))
}

func TestBuildFullLegacyProductToken(t *testing.T) {
	isolateUA(t)
	full := BuildFull(nil, nil, Options{Route: RouteDedicated, EndpointSource: "p", LegacyProduct: "aliyun-cli-mcp-proxy"})
	assert.True(t, strings.HasPrefix(full, "Aliyun-CLI/"))
	assert.Contains(t, full, "/aliyun-cli-mcp-proxy ")
	assert.Contains(t, full, "r=d")
}

func TestBuildFullEmptyPrefixWouldOnlyBlock(t *testing.T) {
	isolateUA(t)
	full := BuildFull(nil, nil, Options{Route: RouteInner})
	assert.Contains(t, full, "Aliyun-CLI/")
	assert.Contains(t, full, "acua/1.0.0 (")
}

func writeTestConfig(t *testing.T, conf *config.Configuration) string {
	t.Helper()
	data, err := json.Marshal(conf)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "config.json")
	require.NoError(t, os.WriteFile(path, data, 0600))
	return path
}

func TestCredentialPathChains(t *testing.T) {
	isolateUA(t)
	path := writeTestConfig(t, &config.Configuration{
		CurrentProfile: "base",
		Profiles: []config.Profile{
			{Name: "base", Mode: config.AK, AccessKeyId: "id", AccessKeySecret: "secret"},
			{Name: "assume", Mode: config.RamRoleArn, StsToken: "token", RamRoleArn: "role"},
			{Name: "chain", Mode: config.ChainableRamRoleArn, SourceProfile: "assume"},
			{Name: "broken", Mode: config.ChainableRamRoleArn, SourceProfile: "missing"},
		},
	})
	cases := map[string]string{
		"base":   "c,a",
		"assume": "c,t,r,t",
		"chain":  "c,t,r,t,r,t",
		"broken": "u,r,t",
	}
	for name, want := range cases {
		profile, err := config.LoadProfile(path, name)
		require.NoError(t, err)
		assert.Equal(t, want, strings.Join(credentialPath(&profile, nil), ","), name)
	}
	assert.Equal(t, "k,q,a", strings.Join(credentialPath(&config.Profile{Mode: config.RsaKeyPair}, nil), ","))
	assert.Equal(t, "n", strings.Join(credentialPath(&config.Profile{Mode: config.Anonymous}, nil), ","))
	assert.Equal(t, "u", strings.Join(credentialPath(&config.Profile{Mode: config.AuthenticateMode("magic")}, nil), ","))
	assert.Equal(t, "c,l,t", strings.Join(credentialPath(&config.Profile{Mode: config.CloudSSO}, nil), ","))
	assert.Equal(t, "c,w,t", strings.Join(credentialPath(&config.Profile{Mode: config.OIDC, OIDCToken: "tok"}, nil), ","))
	assert.Equal(t, "c,o,w,t", strings.Join(credentialPath(&config.Profile{Mode: config.OIDC, OIDCTokenFile: "/tmp/t"}, nil), ","))
	assert.Equal(t, "i,f,t", strings.Join(credentialPath(&config.Profile{Mode: config.EcsRamRole}, nil), ","))
	assert.Equal(t, "i,f,t,r,t", strings.Join(credentialPath(&config.Profile{Mode: config.RamRoleArnWithEcs}, nil), ","))
	assert.Equal(t, "h,t", strings.Join(credentialPath(&config.Profile{Mode: config.CredentialsURI}, nil), ","))
	assert.Equal(t, "x,t", strings.Join(credentialPath(&config.Profile{Mode: config.External}, nil), ","))
	assert.Equal(t, "c,v,t", strings.Join(credentialPath(&config.Profile{Mode: config.OAuth}, nil), ","))
	assert.Equal(t, "c,b", strings.Join(credentialPath(&config.Profile{Mode: config.BearerToken, BearerTokenValue: "b"}, nil), ","))
	assert.Equal(t, "c,a,r,t", strings.Join(credentialPath(&config.Profile{Mode: config.RamRoleArn, AccessKeyId: "id", AccessKeySecret: "secret", RamRoleArn: "role"}, nil), ","))
	assert.Equal(t, "explicit", strings.Join(credentialPath(&config.Profile{Mode: config.AK}, []string{"explicit"}), ","))
}

func TestCredentialPathCycleGuard(t *testing.T) {
	isolateUA(t)
	path := writeTestConfig(t, &config.Configuration{
		CurrentProfile: "a",
		Profiles: []config.Profile{
			{Name: "a", Mode: config.ChainableRamRoleArn, SourceProfile: "b"},
			{Name: "b", Mode: config.ChainableRamRoleArn, SourceProfile: "a"},
		},
	})
	profile, err := config.LoadProfile(path, "a")
	require.NoError(t, err)
	assert.Equal(t, "u,r,t,r,t", strings.Join(credentialPath(&profile, nil), ","))
}

func TestCredentialPathSources(t *testing.T) {
	isolateUA(t)
	ctx := newConfigContext(t)
	profile := config.Profile{Mode: config.AK, AccessKeyId: "id", AccessKeySecret: "secret"}
	profile.OverwriteWithFlags(ctx)
	assert.Equal(t, "c,a", strings.Join(credentialPath(&profile, nil), ","))

	config.AccessKeyIdFlag(ctx.Flags()).SetAssigned(true)
	config.AccessKeyIdFlag(ctx.Flags()).SetValue("id")
	config.AccessKeySecretFlag(ctx.Flags()).SetAssigned(true)
	config.AccessKeySecretFlag(ctx.Flags()).SetValue("secret")
	profile.OverwriteWithFlags(ctx)
	assert.Equal(t, "p,a", strings.Join(credentialPath(&profile, nil), ","))

	envProfile := config.Profile{Mode: config.AK}
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_ID", "id")
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_SECRET", "secret")
	envProfile.OverwriteWithFlags(newConfigContext(t))
	assert.Equal(t, "e,a", strings.Join(credentialPath(&envProfile, nil), ","))

	mixed := config.Profile{Mode: config.AK, AccessKeyId: "id", AccessKeySecret: "secret"}
	mixedCtx := newConfigContext(t)
	config.AccessKeySecretFlag(mixedCtx.Flags()).SetAssigned(true)
	config.AccessKeySecretFlag(mixedCtx.Flags()).SetValue("other")
	mixed.OverwriteWithFlags(mixedCtx)
	assert.Equal(t, "m,a", strings.Join(credentialPath(&mixed, nil), ","))

	sts := config.Profile{Mode: config.StsToken, AccessKeyId: "id", AccessKeySecret: "secret", StsToken: "t"}
	sts.OverwriteWithFlags(newConfigContext(t))
	assert.Equal(t, "c,t", strings.Join(credentialPath(&sts, nil), ","))

	bearer := config.Profile{Mode: config.BearerToken}
	t.Setenv("ALIBABA_CLOUD_BEARER_TOKEN", "b")
	bearer.OverwriteWithFlags(newConfigContext(t))
	assert.Equal(t, "e,b", strings.Join(credentialPath(&bearer, nil), ","))

	oidc := config.Profile{Mode: config.OIDC, RamRoleArn: "role", OIDCToken: "tok"}
	t.Setenv("ALIBABA_CLOUD_OIDC_TOKEN", "")
	t.Setenv("ALIBABA_CLOUD_OIDC_TOKEN_FILE", "/tmp/unused")
	oidc.OverwriteWithFlags(newConfigContext(t))
	assert.Equal(t, "c,w,t", strings.Join(credentialPath(&oidc, nil), ","),
		"an unused token file must not contribute o")
}

func TestEndpointSource(t *testing.T) {
	isolateUA(t)
	ctx := newTestContext(t)
	ctx.Flags().Add(config.NewEndpointFlag())
	assert.Equal(t, "u", EndpointSource(ctx, nil, nil))
	assert.Equal(t, "p", EndpointSource(ctx, &config.Profile{Endpoint: "ecs.example.com"}, nil))

	flag := config.EndpointFlag(ctx.Flags())
	flag.SetAssigned(true)
	flag.SetValue("custom.example.com")
	assert.Equal(t, "p", EndpointSource(ctx, nil, nil))

	assert.Equal(t, "u", EndpointSource(nil, nil, nil))
	assert.Equal(t, "l", EndpointSource(nil, nil, &meta.Product{LocationServiceCode: "ecs"}))
	assert.Equal(t, "l", EndpointSource(nil, nil, &meta.Product{}))
}

func TestFeatures(t *testing.T) {
	isolateUA(t)
	ctx := newTestContext(t)
	assert.Nil(t, Features(ctx))

	pager := &cli.Flag{Name: "pager", AssignedMode: cli.AssignedOnce}
	waiter := &cli.Flag{Name: "waiter", AssignedMode: cli.AssignedOnce}
	ctx.Flags().Add(pager)
	ctx.Flags().Add(waiter)
	assert.Nil(t, Features(ctx))

	pager.SetAssigned(true)
	waiter.SetAssigned(true)
	assert.Equal(t, []string{"p", "w"}, Features(ctx))
}

func TestAISourceVariants(t *testing.T) {
	isolateUA(t)
	ctx := newTestContext(t)
	forceOff := &cli.Flag{Name: "no-cli-ai-mode", AssignedMode: cli.AssignedOnce}
	forceOn := &cli.Flag{Name: "cli-ai-mode", AssignedMode: cli.AssignedOnce}
	ctx.Flags().Add(forceOff)
	ctx.Flags().Add(forceOn)

	assert.Equal(t, "n", AISource(ctx))
	forceOn.SetAssigned(true)
	assert.Equal(t, "f", AISource(ctx))
	forceOff.SetAssigned(true)
	assert.Equal(t, "n", AISource(ctx))
}

func TestAISourceAgentAndEnv(t *testing.T) {
	isolateUA(t)
	t.Setenv("ALIBABA_CLOUD_CLI_AI_MODE", "")
	t.Setenv("AGENT", "1")
	assert.Equal(t, "a", AISource(nil))

	isolateUA(t)
	t.Setenv("ALIBABA_CLOUD_CLI_AI_MODE", "true")
	assert.Equal(t, "e", AISource(nil))
}

func TestPluginContextJSON(t *testing.T) {
	isolateUA(t)
	t.Setenv("CURSOR_AGENT", "1")
	ctx := newTestContext(t)
	userAgent := &cli.Flag{Name: "user-agent", AssignedMode: cli.AssignedOnce}
	ctx.Flags().Add(userAgent)
	userAgent.SetAssigned(true)
	userAgent.SetValue("team (x)")

	raw := PluginContextJSON(ctx, &config.Profile{Mode: config.AK, AccessKeyId: "id", AccessKeySecret: "secret", Endpoint: "e"}, nil)
	var pc PluginContext
	require.NoError(t, json.Unmarshal([]byte(raw), &pc))
	assert.Equal(t, PluginContextVersion, pc.Version)
	assert.Equal(t, RoutePlugin, pc.Route)
	assert.NotEmpty(t, pc.CLIVersion)
	assert.Equal(t, "c", pc.Agent)
	assert.Equal(t, []string{"c", "a"}, pc.CredentialPath)
	assert.Equal(t, "p", pc.EndpointSource)
	assert.Equal(t, "team (x)", pc.Customer.Flag)
	assert.Empty(t, pc.AIMarker)
}

func withBuildInfo(t *testing.T, info *debug.BuildInfo) {
	t.Helper()
	old := readBuildInfo
	readBuildInfo = func() (*debug.BuildInfo, bool) { return info, true }
	t.Cleanup(func() { readBuildInfo = old })
}

func TestBuildIdentityUsesReplacedSDKRelease(t *testing.T) {
	isolateUA(t)
	withBuildInfo(t, &debug.BuildInfo{
		GoVersion: "go1.26.11",
		Deps: []*debug.Module{{
			Path:    "github.com/alibabacloud-go/darabonba-openapi/v2",
			Version: "v2.2.2",
			Replace: &debug.Module{
				Path:    "github.com/alibabacloud-go/darabonba-openapi/v2",
				Version: "v2.2.4",
			},
		}},
	})
	block := BuildBlock(nil, nil, Options{Route: RouteInner})
	assert.Contains(t, block, "d=openapi-core@2.2.4")
	assert.NotContains(t, block, "openapi-core@v")
	assert.NotContains(t, block, "darabonba-openapi")
	assert.NotContains(t, block, "v2.2.2")
	assert.Contains(t, block, "sg=2")
}

func TestBuildIdentityLocalReplaceReportsUnknown(t *testing.T) {
	isolateUA(t)
	withBuildInfo(t, &debug.BuildInfo{
		GoVersion: "go1.26.11",
		Deps: []*debug.Module{{
			Path:    "github.com/alibabacloud-go/darabonba-openapi/v2",
			Version: "v2.2.2",
			Replace: &debug.Module{Path: "../local-sdk"},
		}},
	})
	block := BuildBlock(nil, nil, Options{Route: RouteInner})
	assert.NotContains(t, block, "d=openapi-core")
	assert.NotContains(t, block, "v2.2.2")
	assert.Contains(t, block, "sg=u")
}

func TestBuildIdentityResolvesReplacementGraphs(t *testing.T) {
	const (
		v2Path   = "github.com/alibabacloud-go/darabonba-openapi/v2"
		noV2Path = "github.com/alibabacloud-go/darabonba-openapi"
	)
	cases := []struct {
		name    string
		info    *debug.BuildInfo
		ok      bool
		wantSDK string
		wantSG  string
	}{
		{name: "build info unavailable", ok: false, wantSG: "u"},
		{
			name: "nil dependency skipped",
			info: &debug.BuildInfo{GoVersion: "go1.26.11", Deps: []*debug.Module{nil}},
			ok:   true, wantSG: "u",
		},
		{
			name: "module without /v2 is not SDK V1",
			info: &debug.BuildInfo{
				GoVersion: "go1.26.11",
				Deps: []*debug.Module{{
					Path: noV2Path, Version: "v1.3.0",
					Replace: &debug.Module{Path: noV2Path, Version: "v1.3.5"},
				}},
			},
			ok: true, wantSDK: "", wantSG: "u",
		},
		{
			name: "v2 module wins over module without /v2",
			info: &debug.BuildInfo{
				GoVersion: "go1.26.11",
				Deps: []*debug.Module{
					{Path: noV2Path, Version: "v1.3.0"},
					{Path: v2Path, Version: "v2.2.2", Replace: &debug.Module{Path: v2Path, Version: "v2.2.4"}},
				},
			},
			ok: true, wantSDK: "openapi-core@2.2.4", wantSG: "2",
		},
		{
			name: "main module is v2 with replacement",
			info: &debug.BuildInfo{
				GoVersion: "go1.26.11",
				Main: debug.Module{
					Path: v2Path, Version: "v2.0.1",
					Replace: &debug.Module{Path: v2Path, Version: "v2.2.4"},
				},
			},
			ok: true, wantSDK: "openapi-core@2.2.4", wantSG: "2",
		},
		{
			name: "main module is v2 local replace",
			info: &debug.BuildInfo{
				GoVersion: "go1.26.11",
				Main: debug.Module{
					Path: v2Path, Version: "v2.0.1",
					Replace: &debug.Module{Path: "../local-sdk"},
				},
			},
			ok: true, wantSG: "u",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			old := readBuildInfo
			readBuildInfo = func() (*debug.BuildInfo, bool) { return c.info, c.ok }
			t.Cleanup(func() { readBuildInfo = old })
			_, sdk, sg := buildIdentity()
			assert.Equal(t, c.wantSDK, sdk)
			assert.Equal(t, c.wantSG, sg)
		})
	}
	sdk, ok := moduleRelease(nil)
	assert.False(t, ok)
	assert.Empty(t, sdk)
}

func TestSDKDisplay(t *testing.T) {
	assert.Equal(t, "openapi-core@2.2.4", sdkDisplay("github.com/alibabacloud-go/darabonba-openapi/v2@v2.2.4"))
	assert.Equal(t, "openapi-core@1.0.2", sdkDisplay("example.com/fork@v1.0.2"))
	assert.Equal(t, "openapi-core", sdkDisplay("no-release"))
}

func TestBuildBlockOmitSDKIdentity(t *testing.T) {
	isolateUA(t)
	withSDKBuildInfo(t)
	block := BuildBlock(nil, nil, Options{
		Route:           RoutePlugin,
		OmitSDKIdentity: true,
	})
	assert.NotContains(t, block, ";l=")
	assert.NotContains(t, block, ";d=")
	assert.NotContains(t, block, ";sg=")
	assert.NotContains(t, block, ";pv=")
	assert.Contains(t, block, "r=x")
}

func headerContext(t *testing.T, values ...string) *cli.Context {
	t.Helper()
	ctx := newTestContext(t)
	ctx.Flags().Add(&cli.Flag{Name: "header", AssignedMode: cli.AssignedRepeatable})
	ctx.Flags().Get("header").SetValues(values)
	return ctx
}

func TestHeaderCustomTextsCollectsUserAgentValues(t *testing.T) {
	ctx := headerContext(t,
		"Content-Type=json",
		"user-agent=team/blue",
		"User-Agent=edge/1",
		" User-Agent =space/1",
		"user-agent=",
	)
	// Values are returned as supplied; the final join drops empty/blank inputs.
	assert.Equal(t, []string{"team/blue", "edge/1", "space/1", ""}, HeaderCustomTexts(ctx))
	assert.Empty(t, HeaderCustomTexts(nil))
	assert.Empty(t, HeaderCustomTexts(newTestContext(t)))
}

func TestCustomTextSanitizesAndTruncatesEachHeaderValue(t *testing.T) {
	ctx := headerContext(t, "user-agent="+strings.Repeat("a", 300), "user-agent=\x01team")
	assert.Equal(t, strings.Repeat("a", 256)+" team", customText(ctx, HeaderCustomTexts(ctx)))
}

func TestCustomTextKeepsEveryLongHeaderValue(t *testing.T) {
	long := strings.Repeat("a", 256)
	ctx := headerContext(t, "user-agent="+long, "user-agent=team/blue")
	assert.Equal(t, long+" team/blue", customText(ctx, HeaderCustomTexts(ctx)),
		"each --header User-Agent value is bounded once; the second value must survive")
}

func TestBuildBlockKeepsEveryLongHeaderValue(t *testing.T) {
	isolateUA(t)
	long := strings.Repeat("a", 256)
	ctx := headerContext(t, "user-agent="+long, "user-agent=team/blue")
	block := BuildBlock(ctx, nil, Options{
		Route:            RouteInner,
		ExtraCustomTexts: HeaderCustomTexts(ctx),
	})
	assert.Contains(t, block, "acuc/0.1 ("+long+" team/blue)")
}

func TestPluginContextJSONBoundsLargeEnvInput(t *testing.T) {
	isolateUA(t)
	t.Setenv(sysconfig.EnvUserAgent, strings.Repeat("\x01", 200000))
	raw := PluginContextJSON(newTestContext(t), nil, nil)
	require.NotEmpty(t, raw)
	assert.Less(t, len(raw), 4096, "sanitized input must not inflate the exec environment")
	assert.NotContains(t, raw, `\u0001`)
	var pc PluginContext
	require.NoError(t, json.Unmarshal([]byte(raw), &pc))
	assert.Empty(t, pc.Customer.Env)
}

func TestPluginContextJSONTruncatesEachCustomerInput(t *testing.T) {
	isolateUA(t)
	t.Setenv(sysconfig.EnvUserAgent, "team\nblue")
	ctx := newTestContext(t)
	userAgent := &cli.Flag{Name: "user-agent", AssignedMode: cli.AssignedOnce}
	ctx.Flags().Add(userAgent)
	userAgent.SetAssigned(true)
	userAgent.SetValue(strings.Repeat("b", 300))

	raw := PluginContextJSON(ctx, nil, nil)
	var pc PluginContext
	require.NoError(t, json.Unmarshal([]byte(raw), &pc))
	assert.Equal(t, []string{"teamblue"}, pc.Customer.Env)
	assert.Equal(t, strings.Repeat("b", 256), pc.Customer.Flag)
}

func TestCustomTextLegacyAliasFallback(t *testing.T) {
	t.Setenv(sysconfig.EnvUserAgent, "")
	t.Setenv(legacyEnvUserAgent, "legacy/blue")
	assert.Equal(t, "legacy/blue", customText(nil, nil),
		"ALIYUN_USER_AGENT remains a fallback alias for the 1.0.0 custom block")
}

func TestCustomTextCurrentAndLegacyEnvAreBothKept(t *testing.T) {
	t.Setenv(sysconfig.EnvUserAgent, "team/blue")
	t.Setenv(legacyEnvUserAgent, "legacy/blue")
	assert.Equal(t, "team/blue legacy/blue", customText(nil, nil))
}

func TestPluginContextJSONForDeliveryFallback(t *testing.T) {
	isolateUA(t)
	ctx := newConfigContext(t)
	for _, ep := range []string{"u", "p", "l"} {
		var pc PluginContext
		require.NoError(t, json.Unmarshal([]byte(PluginContextJSONForDelivery(ctx, nil, ep)), &pc))
		assert.Empty(t, pc.CredentialPath, "the fallback env carries no credential material")
		assert.Equal(t, ep, pc.EndpointSource)
	}
}
