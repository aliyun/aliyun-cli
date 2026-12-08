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

package runtimehost

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/aliyun/aliyun-cli/v3/uahost"
	"github.com/aliyun/aliyun-openapi-runtime/source"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSettingsUserAgentFuncRebuildsOneBlock(t *testing.T) {
	ctx := cli.NewCommandContext(io.Discard, io.Discard)
	config.AddFlags(ctx.Flags())
	path := filepath.Join(t.TempDir(), "config.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"current":"test","profiles":[{"name":"test","mode":"AK","access_key_id":"id","access_key_secret":"secret","region_id":"cn-hangzhou"}]}`), 0600))
	config.ConfigurePathFlag(ctx.Flags()).SetAssigned(true)
	config.ConfigurePathFlag(ctx.Flags()).SetValue(path)

	settings := (&cliHost{ctx: ctx}).Settings()
	require.NotNil(t, settings.UserAgentFunc, "host must expose a UA rebuild hook for pager/waiter calls")
	first, second := settings.UserAgentFunc(), settings.UserAgentFunc()
	require.Contains(t, first, "acua/1.0.0 (")
	require.Contains(t, first, "r=m")
	require.NotContains(t, first, "invid=")
	require.NotContains(t, first, "mcid=")
	require.Equal(t, first, second, "every request of one process reports the same block")
}

func TestSettingsUserAgentFuncReportsMCPCallMarker(t *testing.T) {
	t.Setenv(uahost.MCPCallEnv, "y")
	ctx := cli.NewCommandContext(io.Discard, io.Discard)
	config.AddFlags(ctx.Flags())
	path := filepath.Join(t.TempDir(), "config.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"current":"test","profiles":[{"name":"test","mode":"AK","access_key_id":"id","access_key_secret":"secret","region_id":"cn-hangzhou"}]}`), 0600))
	config.ConfigurePathFlag(ctx.Flags()).SetAssigned(true)
	config.ConfigurePathFlag(ctx.Flags()).SetValue(path)

	settings := (&cliHost{ctx: ctx}).Settings()
	require.NotNil(t, settings.UserAgentFunc)
	require.Contains(t, settings.UserAgentFunc(), ";amcp=y")

	t.Setenv(uahost.MCPCallEnv, "Y")
	require.NotContains(t, settings.UserAgentFunc(), ";amcp=")
}

func TestSettingsUserAgentFuncPinsEndpointSourceBeforeCredential(t *testing.T) {
	ctx := cli.NewCommandContext(io.Discard, io.Discard)
	config.AddFlags(ctx.Flags())
	path := filepath.Join(t.TempDir(), "config.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"current":"test","profiles":[{"name":"test","mode":"AK","access_key_id":"id","access_key_secret":"secret","region_id":"cn-hangzhou"}]}`), 0600))
	config.ConfigurePathFlag(ctx.Flags()).SetAssigned(true)
	config.ConfigurePathFlag(ctx.Flags()).SetValue(path)

	h := &cliHost{ctx: ctx, product: "ecs"}
	settings := h.Settings()
	require.NotNil(t, settings.UserAgentFunc)
	require.Contains(t, settings.UserAgentFunc(), ";ep=l")

	// An External provider materializes profile.Endpoint during Credential(),
	// after Settings() has already fixed the request endpoint. The rebuilt UA
	// must keep reporting the endpoint actually dialed.
	h.profile.Endpoint = "external.example.com"
	rebuilt := settings.UserAgentFunc()
	require.Contains(t, rebuilt, ";ep=l")
	require.NotContains(t, rebuilt, ";ep=p")
}

func addHeaderFlag(ctx *cli.Context, values ...string) {
	ctx.Flags().Add(&cli.Flag{Name: "header", AssignedMode: cli.AssignedRepeatable})
	ctx.Flags().Get("header").SetValues(values)
}

func TestBuildUserAgentSuffixMovesHeaderUserAgentToCustomer(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_CLI_AI_MODE", "false")
	ctx := cli.NewCommandContext(io.Discard, io.Discard)
	config.AddFlags(ctx.Flags())
	addHeaderFlag(ctx, "user-agent=team/blue", "X-Test=1")
	profile := config.Profile{Mode: config.AK, AccessKeyId: "id", AccessKeySecret: "secret", RegionId: "cn-hangzhou"}

	suffix := buildUserAgentSuffix(ctx, profile, "ecs")
	require.Contains(t, suffix, "r=m")
	require.Contains(t, suffix, "ms=b")
	require.Contains(t, suffix, "acuc/0.1 (team/blue)")
	require.NotContains(t, suffix, "X-Test")
}

func TestMetadataUserAgentRefreshKeepsHeaderCustomer(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_CLI_AI_MODE", "false")
	ctx := cli.NewCommandContext(io.Discard, io.Discard)
	config.AddFlags(ctx.Flags())
	addHeaderFlag(ctx, "user-agent=team/blue")
	path := filepath.Join(t.TempDir(), "config.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"current":"test","profiles":[{"name":"test","mode":"AK","access_key_id":"id","access_key_secret":"secret","region_id":"cn-hangzhou"}]}`), 0600))
	config.ConfigurePathFlag(ctx.Flags()).SetAssigned(true)
	config.ConfigurePathFlag(ctx.Flags()).SetValue(path)

	settings := (&cliHost{ctx: ctx}).Settings()
	require.NotNil(t, settings.UserAgentFunc)
	// pager/waiter refresh the block per call and must keep the same input
	// without duplicating it.
	for _, ua := range []string{settings.UserAgentFunc(), settings.UserAgentFunc()} {
		require.Contains(t, ua, "r=m")
		require.Contains(t, ua, "acuc/0.1 (team/blue)")
		require.Equal(t, 1, strings.Count(ua, "team/blue"))
	}
}

func TestApplyProvenanceOptions(t *testing.T) {
	cases := []struct {
		name     string
		product  string
		prov     *source.Provenance
		wantMS   string
		wantName string
		wantVer  string
	}{
		{name: "baseline product", product: "ecs", wantMS: "b"},
		{name: "user plugin", product: "ecs", prov: &source.Provenance{Kind: source.KindUser, PluginName: "aliyun-cli-meta-ecs", PluginVersion: "1.2.0"}, wantMS: "p", wantName: "aliyun-cli-meta-ecs", wantVer: "1.2.0"},
		{name: "override plugin", product: "ecs", prov: &source.Provenance{Kind: source.KindOverride, PluginName: "ecs-override", PluginVersion: "0.9.1"}, wantMS: "o", wantName: "ecs-override", wantVer: "0.9.1"},
		{name: "no product", wantMS: ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			opts := uahost.Options{}
			applyProvenanceOptions(&opts, c.product, c.prov)
			assert.Equal(t, c.wantMS, opts.MetadataSource)
			assert.Equal(t, c.wantName, opts.PluginName)
			assert.Equal(t, c.wantVer, opts.PluginVersion)
		})
	}
}

func TestSettingsUserAgentForEndpointStatesEP(t *testing.T) {
	ctx := cli.NewCommandContext(io.Discard, io.Discard)
	config.AddFlags(ctx.Flags())
	path := filepath.Join(t.TempDir(), "config.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"current":"test","profiles":[{"name":"test","mode":"AK","access_key_id":"id","access_key_secret":"secret","region_id":"cn-hangzhou"}]}`), 0600))
	config.ConfigurePathFlag(ctx.Flags()).SetAssigned(true)
	config.ConfigurePathFlag(ctx.Flags()).SetValue(path)

	settings := (&cliHost{ctx: ctx}).Settings()
	require.NotNil(t, settings.UserAgentForEndpoint, "pricing calls need their own endpoint source")
	for _, tc := range []struct{ source, want string }{
		{"p", ";ep=p"},
		{"l", ";ep=l"},
	} {
		ua := settings.UserAgentForEndpoint(tc.source)
		require.Contains(t, ua, tc.want, ua)
		require.Contains(t, ua, "acua/1.0.0 (", ua)
	}
}
