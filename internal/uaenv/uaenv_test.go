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

package uaenv

import (
	"bytes"
	"os"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/sysconfig"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/aimode"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestContext() *cli.Context {
	return cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
}

func isolateEnv(t *testing.T) {
	t.Helper()
	t.Setenv(sysconfig.EnvUserAgent, "")
	t.Setenv(LegacyEnvUserAgent, "")
	t.Setenv("ALIBABA_CLOUD_VENDOR", "")
	t.Setenv("ALIBABA_CLOUD_CLI_AI_MODE", "")
	t.Setenv("ALIBABA_CLOUD_CLI_AI_USER_AGENT", "")
	t.Setenv("ALIBABA_CLOUD_CLI_AGENT_INTEGRATION", "")
	t.Setenv(MCPCallEnv, "")
	t.Setenv("ALIBABA_CLOUD_INNER_MCP_CALL_ID", "")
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

func withBuildInfo(t *testing.T, info *debug.BuildInfo, ok bool) {
	t.Helper()
	old := ReadBuildInfo
	ReadBuildInfo = func() (*debug.BuildInfo, bool) { return info, ok }
	t.Cleanup(func() { ReadBuildInfo = old })
}

func TestBuildIdentityResolvesReplacementGraphs(t *testing.T) {
	const (
		v2Path   = "github.com/alibabacloud-go/darabonba-openapi/v2"
		noV2Path = "github.com/alibabacloud-go/darabonba-openapi"
	)
	cases := []struct {
		name     string
		info     *debug.BuildInfo
		ok       bool
		wantLang string
		wantSDK  string
		wantSG   string
	}{
		{name: "build info unavailable", ok: false, wantSG: "u"},
		{name: "nil build info", info: nil, ok: true, wantSG: "u"},
		{
			name: "empty go version",
			info: &debug.BuildInfo{Deps: []*debug.Module{{Path: v2Path, Version: "v2.1.0"}}},
			ok:   true, wantSDK: "openapi-core@2.1.0", wantSG: "2",
		},
		{
			name: "nil dependency skipped",
			info: &debug.BuildInfo{GoVersion: "go1.26.11", Deps: []*debug.Module{nil}},
			ok:   true, wantLang: "Go/1.26.11", wantSG: "u",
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
			ok: true, wantLang: "Go/1.26.11", wantSDK: "", wantSG: "u",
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
			ok: true, wantLang: "Go/1.26.11", wantSDK: "openapi-core@2.2.4", wantSG: "2",
		},
		{
			name: "v2 module without replace",
			info: &debug.BuildInfo{
				GoVersion: "go1.26.11",
				Deps:      []*debug.Module{{Path: v2Path, Version: "v2.1.0"}},
			},
			ok: true, wantLang: "Go/1.26.11", wantSDK: "openapi-core@2.1.0", wantSG: "2",
		},
		{
			name: "v2 dependency local replace",
			info: &debug.BuildInfo{
				GoVersion: "go1.26.11",
				Deps: []*debug.Module{{
					Path: v2Path, Version: "v2.2.2",
					Replace: &debug.Module{Path: "../local-sdk"},
				}},
			},
			ok: true, wantLang: "Go/1.26.11", wantSG: "u",
		},
		{
			name: "v2 dependency devel replace",
			info: &debug.BuildInfo{
				GoVersion: "go1.26.11",
				Deps: []*debug.Module{{
					Path: v2Path, Version: "v2.2.2",
					Replace: &debug.Module{Path: v2Path, Version: "(devel)"},
				}},
			},
			ok: true, wantLang: "Go/1.26.11", wantSG: "u",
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
			ok: true, wantLang: "Go/1.26.11", wantSDK: "openapi-core@2.2.4", wantSG: "2",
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
			ok: true, wantLang: "Go/1.26.11", wantSG: "u",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			withBuildInfo(t, c.info, c.ok)
			lang, sdk, sg := BuildIdentity()
			assert.Equal(t, c.wantLang, lang)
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

func TestLoadAIState(t *testing.T) {
	t.Run("nil context defaults", func(t *testing.T) {
		isolateEnv(t)
		assert.Equal(t, AIState{Source: "n"}, LoadAIState(nil, ""))
	})

	t.Run("config file enabled", func(t *testing.T) {
		isolateEnv(t)
		dir := t.TempDir()
		require.NoError(t, aimode.Save(dir, &aimode.AiConfig{Enabled: true, UserAgent: "ai-custom/1"}))
		ctx := newTestContext()
		assert.Equal(t, AIState{Enabled: true, Source: "c", Custom: "ai-custom/1"}, LoadAIState(ctx, dir))
	})

	t.Run("config file read error falls back to default", func(t *testing.T) {
		isolateEnv(t)
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(aimode.GetConfigFilePath(dir), []byte("{"), 0600))
		ctx := newTestContext()
		assert.Equal(t, AIState{Source: "n"}, LoadAIState(ctx, dir))
	})

	t.Run("force flags", func(t *testing.T) {
		isolateEnv(t)
		dir := t.TempDir()
		require.NoError(t, aimode.Save(dir, &aimode.AiConfig{Enabled: true, UserAgent: "ai-custom/1"}))
		ctx := newTestContext()
		ctx.Flags().Add(&cli.Flag{Name: "cli-ai-mode", AssignedMode: cli.AssignedOnce})
		ctx.Flags().Add(&cli.Flag{Name: "no-cli-ai-mode", AssignedMode: cli.AssignedOnce})
		ctx.Flags().Get("cli-ai-mode").SetAssigned(true)
		assert.Equal(t, AIState{Enabled: true, Source: "f", Custom: "ai-custom/1"}, LoadAIState(ctx, dir))
		ctx.Flags().Get("no-cli-ai-mode").SetAssigned(true)
		assert.Equal(t, AIState{Source: "n"}, LoadAIState(ctx, dir))
	})

	t.Run("environment override", func(t *testing.T) {
		isolateEnv(t)
		t.Setenv(aimode.EnvAIMode, "true")
		ctx := newTestContext()
		assert.Equal(t, AIState{Enabled: true, Source: "e"}, LoadAIState(ctx, ""))
		t.Setenv(aimode.EnvAIMode, "false")
		assert.Equal(t, AIState{Source: "n"}, LoadAIState(ctx, ""))
	})

	t.Run("agent integration", func(t *testing.T) {
		isolateEnv(t)
		t.Setenv("CURSOR_AGENT", "1")
		ctx := newTestContext()
		assert.Equal(t, AIState{Enabled: true, Source: "a"}, LoadAIState(ctx, ""))

		isolateEnv(t)
		t.Setenv("AGENT", "1")
		t.Setenv(aimode.EnvAgentIntegration, "disabled")
		assert.Equal(t, AIState{Source: "n"}, LoadAIState(nil, ""))
	})
}

func TestLegacyPrefix(t *testing.T) {
	t.Run("with vendor and agent", func(t *testing.T) {
		isolateEnv(t)
		t.Setenv("ALIBABA_CLOUD_VENDOR", "cli_test_Vendor")
		t.Setenv("CURSOR_AGENT", "1")
		prefix := LegacyPrefix(true)
		assert.True(t, strings.HasPrefix(prefix, "Aliyun-CLI/"))
		assert.Contains(t, prefix, "vendor/cli_test_Vendor")
		assert.Contains(t, prefix, "Agent/cursor")
		assert.Contains(t, prefix, AIModeEnabledMarker)
	})

	t.Run("disabled AI and empty vendor", func(t *testing.T) {
		isolateEnv(t)
		t.Setenv("ALIBABA_CLOUD_VENDOR", "")
		prefix := LegacyPrefix(false)
		assert.True(t, strings.HasPrefix(prefix, "Aliyun-CLI/"))
		assert.NotContains(t, prefix, "vendor/")
		assert.NotContains(t, prefix, AIModeEnabledMarker)
	})
}

func TestAgentAndMCPFields(t *testing.T) {
	isolateEnv(t)
	assert.Equal(t, "u", AgentField())
	assert.Empty(t, AgentSegment())
	assert.Empty(t, MCPCallMarker())

	t.Setenv("CURSOR_AGENT", "1")
	assert.Equal(t, "c", AgentField())
	assert.Equal(t, "Agent/cursor", AgentSegment())

	for _, tc := range []struct {
		name, value, want string
	}{
		{"y", "y", "y"},
		{"uppercase", "Y", ""},
		{"word", "yes", ""},
		{"digit", "1", ""},
		{"space", " y", ""},
		{"unset", "", ""},
	} {
		t.Run("mcp "+tc.name, func(t *testing.T) {
			t.Setenv(MCPCallEnv, tc.value)
			assert.Equal(t, tc.want, MCPCallMarker())
		})
	}
	t.Setenv("ALIBABA_CLOUD_INNER_MCP_CALL_ID", "legacy-call")
	assert.Empty(t, MCPCallMarker())
}

func TestEnvCustomInputs(t *testing.T) {
	isolateEnv(t)
	assert.Empty(t, EnvCustomInputs())

	t.Setenv(LegacyEnvUserAgent, "legacy/blue")
	assert.Equal(t, []string{"legacy/blue"}, EnvCustomInputs())

	t.Setenv(sysconfig.EnvUserAgent, "team/blue")
	assert.Equal(t, []string{"team/blue", "legacy/blue"}, EnvCustomInputs())
}

func TestFlagCustomText(t *testing.T) {
	isolateEnv(t)
	assert.Empty(t, FlagCustomText(nil))

	ctx := newTestContext()
	assert.Empty(t, FlagCustomText(ctx))

	flag := &cli.Flag{Name: "user-agent", AssignedMode: cli.AssignedOnce}
	ctx.Flags().Add(flag)
	assert.Empty(t, FlagCustomText(ctx))

	flag.SetAssigned(true)
	flag.SetValue("team/blue")
	assert.Equal(t, "team/blue", FlagCustomText(ctx))

	flag.SetValue("")
	assert.Empty(t, FlagCustomText(ctx))
}

func TestJoinCustomBoundsEachInput(t *testing.T) {
	isolateEnv(t)
	long := strings.Repeat("a", 300)
	assert.Equal(t, strings.Repeat("a", 256)+" team", JoinCustom(long, "\x01team"))
	assert.Empty(t, JoinCustom("", "   "))
}
