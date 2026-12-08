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

package openapi

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	openapiClient "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	openapiutil "github.com/alibabacloud-go/darabonba-openapi/v2/utils"
	"github.com/alibabacloud-go/tea/tea"
	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/aliyun/aliyun-cli/v3/meta"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/throttlingretry"
	"github.com/aliyun/aliyun-cli/v3/uahost"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newUAHttpContext(mode config.AuthenticateMode) *HttpContext {
	profile := &config.Profile{Mode: mode}
	options := uahost.Options{
		Route:          uahost.RouteInner,
		EndpointSource: "p",
		CredentialPath: []string{"c", "a"},
	}
	return &HttpContext{
		profile:       profile,
		openapiClient: &openapiClient.Client{UserAgent: tea.String("seed")},
		uaBuilder: func() string {
			return uahost.BuildFull(nil, profile, options)
		},
		throttlingRetryConfig: &throttlingretry.Config{MaxAttempts: 2, MaxDelayMS: 1},
	}
}

func uaBlock(t *testing.T, a *HttpContext) string {
	t.Helper()
	ua := tea.StringValue(a.openapiClient.UserAgent)
	require.Equal(t, 1, strings.Count(ua, "acua/1.0.0 ("), "ua=%s", ua)
	assert.Contains(t, ua, "r=i")
	assert.NotContains(t, ua, "invid=")
	assert.NotContains(t, ua, "mcid=")
	return ua
}

func TestHttpContextRefreshUserAgentRebuildsSameBlock(t *testing.T) {
	a := newUAHttpContext(config.AK)

	a.refreshUserAgent()
	first := uaBlock(t, a)

	a.refreshUserAgent()
	second := uaBlock(t, a)

	assert.Equal(t, first, second, "the official block no longer carries a per-call id")
}

func TestHttpContextRefreshUserAgentReportsMCPCallMarker(t *testing.T) {
	t.Setenv(uahost.MCPCallEnv, "y")
	a := newUAHttpContext(config.AK)
	a.refreshUserAgent()
	assert.Contains(t, uaBlock(t, a), ";amcp=y")
}

func TestHttpContextRefreshUserAgentSkipsWithoutBuilder(t *testing.T) {
	a := &HttpContext{openapiClient: &openapiClient.Client{UserAgent: tea.String("seed")}}
	a.refreshUserAgent()
	assert.Equal(t, "seed", tea.StringValue(a.openapiClient.UserAgent))

	withBuilder := &HttpContext{
		openapiClient: &openapiClient.Client{UserAgent: tea.String("seed")},
		uaBuilder:     func() string { return "" },
	}
	withBuilder.refreshUserAgent()
	assert.Equal(t, "", tea.StringValue(withBuilder.openapiClient.UserAgent))
}

func TestHttpContextCallKeepsOneBlockAcrossRetries(t *testing.T) {
	origExecute := httpContextExecuteFunc
	t.Cleanup(func() { httpContextExecuteFunc = origExecute })

	a := newUAHttpContext(config.AK)
	a.openapiRequest = &openapiutil.OpenApiRequest{Headers: map[string]*string{}}

	var observed []string
	calls := 0
	httpContextExecuteFunc = func(ctx *HttpContext) (map[string]interface{}, error) {
		calls++
		observed = append(observed, uaBlock(t, ctx))
		if calls == 1 {
			return nil, newOpenAPThrottlingError("Throttling.User", 1)
		}
		return map[string]interface{}{"body": "ok"}, nil
	}

	require.NoError(t, a.Call())
	require.Len(t, observed, 2)
	assert.Equal(t, observed[0], observed[1], "retry keeps one official block")

	require.NoError(t, a.Call())
	require.Len(t, observed, 3)
	assert.Equal(t, observed[1], observed[2], "a new call reports the same process-level block")
}

func TestHttpContextInitBuildsUserAgentBlock(t *testing.T) {
	profile := &config.Profile{
		Mode:            config.AK,
		AccessKeyId:     "test-access-key-id",
		AccessKeySecret: "test-access-key-secret",
		RegionId:        "cn-hangzhou",
	}
	a := NewHttpContext(profile)
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	product := &meta.Product{Code: "ECS", Version: "2014-05-26", RegionalEndpoints: map[string]string{"cn-hangzhou": "ecs.cn-hangzhou.aliyuncs.com"}}
	require.NoError(t, a.Init(ctx, product))
	require.NotNil(t, a.uaBuilder)

	a.refreshUserAgent()
	first := uaBlock(t, a)
	a.refreshUserAgent()
	second := uaBlock(t, a)
	assert.Equal(t, first, second)
}

func TestOpenapiExternalEndpointHelper(t *testing.T) {
	if os.Getenv("OPENAPI_EXTERNAL_ENDPOINT_HELPER") != "1" {
		return
	}
	data, err := os.ReadFile(os.Args[len(os.Args)-1])
	if err != nil {
		os.Exit(1)
	}
	_, _ = os.Stdout.Write(data)
	os.Exit(0)
}

func TestHttpContextEndpointSourceFollowsExternalEndpoint(t *testing.T) {
	t.Setenv("OPENAPI_EXTERNAL_ENDPOINT_HELPER", "1")
	fixture := filepath.Join(t.TempDir(), "credential.json")
	require.NoError(t, os.WriteFile(fixture, []byte(
		`{"mode":"AK","access_key_id":"id","access_key_secret":"secret","region_id":"cn-hangzhou","endpoint":"external.example.com"}`), 0600))

	profile := &config.Profile{
		Mode:           config.External,
		RegionId:       "cn-hangzhou",
		ProcessCommand: strconv.Quote(os.Args[0]) + " -test.run=^TestOpenapiExternalEndpointHelper$ -- " + strconv.Quote(fixture),
	}
	a := NewHttpContext(profile)
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	product := &meta.Product{Code: "ECS", Version: "2014-05-26", RegionalEndpoints: map[string]string{"cn-hangzhou": "ecs.cn-hangzhou.aliyuncs.com"}}
	require.NoError(t, a.Init(ctx, product))

	// The External provider supplied the endpoint the client actually dials,
	// so provenance must be explicit, not the pre-credential local resolution.
	assert.Equal(t, "p", a.endpointSource)
	assert.Contains(t, a.uaBuilder(), ";ep=p")
}

func TestHttpContextCustomUserAgentHeaderBecomesCustomerText(t *testing.T) {
	profile := &config.Profile{
		Mode:            config.AK,
		AccessKeyId:     "test-access-key-id",
		AccessKeySecret: "test-access-key-secret",
		RegionId:        "cn-hangzhou",
	}
	a := NewHttpContext(profile)
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.Flags().Add(NewHeaderFlag())
	HeaderFlag(ctx.Flags()).SetValues([]string{"User-Agent=team/blue (x)", "X-Test=1"})
	product := &meta.Product{Code: "ECS", Version: "2014-05-26", RegionalEndpoints: map[string]string{"cn-hangzhou": "ecs.cn-hangzhou.aliyuncs.com"}}
	require.NoError(t, a.Init(ctx, product))

	ua := a.uaBuilder()
	assert.Contains(t, ua, "acuc/0.1 (team/blue %28x%29)")
	assert.Equal(t, 1, strings.Count(ua, "acua/1.0.0 ("))
	assert.NotContains(t, a.openapiRequest.Headers, "user-agent")
	assert.NotContains(t, a.openapiRequest.Headers, "User-Agent")
	require.Contains(t, a.openapiRequest.Headers, "X-Test")
	assert.Equal(t, "1", tea.StringValue(a.openapiRequest.Headers["X-Test"]))
}

func TestHttpContextDryRunKeepsExplicitUserAgentHeader(t *testing.T) {
	profile := &config.Profile{
		Mode:            config.AK,
		AccessKeyId:     "test-access-key-id",
		AccessKeySecret: "test-access-key-secret",
		RegionId:        "cn-hangzhou",
	}
	a := NewHttpContext(profile)
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.Flags().Add(NewCliDryRunFlag())
	CliDryRunFlag(ctx.Flags()).SetAssigned(true)
	ctx.Flags().Add(NewHeaderFlag())
	HeaderFlag(ctx.Flags()).SetValues([]string{"User-Agent=review-marker", "X-Test=1"})
	product := &meta.Product{Code: "ECS", Version: "2014-05-26", RegionalEndpoints: map[string]string{"cn-hangzhou": "ecs.cn-hangzhou.aliyuncs.com"}}
	require.NoError(t, a.Init(ctx, product))

	assert.Equal(t, "review-marker", tea.StringValue(a.openapiRequest.Headers["User-Agent"]))
	assert.Equal(t, "1", tea.StringValue(a.openapiRequest.Headers["X-Test"]))
}
