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
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/aliyun/aliyun-cli/v3/canonicalmeta"
	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/aliyun/aliyun-cli/v3/internal/legacyapi"
	"github.com/aliyun/aliyun-cli/v3/meta"
)

func TestBasicInvoker_Init(t *testing.T) {
	cp := &config.Profile{
		Mode:            config.AuthenticateMode("AK"),
		AccessKeyId:     "akid",
		AccessKeySecret: "aksecret",
	}
	invoker := NewBasicInvoker(cp)
	client := invoker.getClient()
	assert.Nil(t, client)

	req := invoker.getRequest()
	assert.Nil(t, req)

	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)

	regionflag := config.NewRegionFlag()
	regionflag.SetAssigned(true)
	regionflag.SetValue("cn-hangzhou")
	ctx.Flags().Add(regionflag)
	ctx.Flags().Add(config.NewRegionIdFlag())

	endpointflag := config.NewEndpointFlag()
	endpointflag.SetAssigned(true)
	endpointflag.SetValue("ecs.cn-hangzhou.aliyuncs")
	ctx.Flags().Add(endpointflag)

	versionflag := NewVersionFlag()
	versionflag.SetAssigned(true)
	versionflag.SetValue("v1.0")
	ctx.Flags().Add(versionflag)

	headerflag := NewHeaderFlag()
	headerflag.SetValues([]string{"Accept=xml", "Accept=json", "Content-Type=json", "testfail"})
	ctx.Flags().Add(headerflag)

	ctx.Flags().Add(config.NewSkipSecureVerify())

	product := &meta.Product{}

	invoker.profile.Mode = config.AuthenticateMode("StsToken")
	err := invoker.Init(ctx, product)
	assert.NotNil(t, err)
	assert.Equal(t, "invalid flag --header `testfail` use `--header HeaderName=Value`", err.Error())
	var invalidHeader *InvalidHeaderError
	assert.ErrorAs(t, err, &invalidHeader)
	assert.Equal(t, "testfail", invalidHeader.Input)
	assert.Equal(t, "HeaderName=Value", invalidHeader.ExpectedFormat)

	regionflag.SetAssigned(false)
	endpointflag.SetAssigned(false)
	versionflag.SetAssigned(false)
	headerflag.SetValues([]string{})
	err = invoker.Init(ctx, product)
	assert.NotNil(t, err)
	assert.Equal(t, "missing version for product ", err.Error())

	invoker.profile.Mode = config.AuthenticateMode("StsToken")
	invoker.profile.StsToken = "ststoken"
	product.Version = "v1.0"
	err = invoker.Init(ctx, product)
	assert.NotNil(t, err)
	assert.Equal(t, "missing region for product ", err.Error())

	invoker.profile.RegionId = "cn-hangzhou"
	err = invoker.Init(ctx, product)
	assert.NotNil(t, err)
	assert.Equal(t, "unknown endpoint for /cn-hangzhou! failed unknown endpoint for region cn-hangzhou", err.Error())

	endpointflag.SetAssigned(true)
	err = invoker.Init(ctx, product)
	assert.Nil(t, err)
}

func TestBasicInvoker_Init_ProfileEndpoint(t *testing.T) {
	cp := &config.Profile{
		Mode:            config.AuthenticateMode("StsToken"),
		AccessKeyId:     "akid",
		AccessKeySecret: "aksecret",
		StsToken:        "ststoken",
		RegionId:        "cn-hangzhou",
		Endpoint:        "custom.endpoint.aliyuncs.com",
	}
	invoker := NewBasicInvoker(cp)

	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)

	ctx.Flags().Add(config.NewRegionFlag())
	ctx.Flags().Add(config.NewRegionIdFlag())

	endpointflag := config.NewEndpointFlag()
	ctx.Flags().Add(endpointflag)

	versionflag := NewVersionFlag()
	ctx.Flags().Add(versionflag)

	ctx.Flags().Add(NewHeaderFlag())
	ctx.Flags().Add(config.NewSkipSecureVerify())

	product := &meta.Product{Version: "v1.0"}

	// When profile.Endpoint is set and no cmd --endpoint flag: should use profile endpoint
	err := invoker.Init(ctx, product)
	assert.Nil(t, err)
	assert.Equal(t, "custom.endpoint.aliyuncs.com", invoker.getRequest().Domain)

	// When both profile.Endpoint and cmd --endpoint flag: cmd flag should win
	endpointflag.SetAssigned(true)
	endpointflag.SetValue("cmd.endpoint.aliyuncs.com")
	invoker2 := NewBasicInvoker(cp)
	err = invoker2.Init(ctx, product)
	assert.Nil(t, err)
	assert.Equal(t, "cmd.endpoint.aliyuncs.com", invoker2.getRequest().Domain)
}

func TestBasicInvoker_Init_BearerToken(t *testing.T) {
	cp := &config.Profile{
		Mode:             config.BearerToken,
		BearerTokenValue: "secret-token",
		RegionId:         "cn-hangzhou",
	}
	invoker := NewBasicInvoker(cp)
	ctx := cli.NewCommandContext(bytes.NewBuffer(nil), bytes.NewBuffer(nil))
	product := &meta.Product{Code: "DevOps", Version: "2021-06-25"}

	err := invoker.Init(ctx, product)
	assert.NotNil(t, err)
	assert.Nil(t, invoker.getClient())
	assert.Nil(t, invoker.getRequest())

	wantErr := config.ErrBearerTokenRequiresPlugin("devops")
	assert.Equal(t, wantErr.Error(), err.Error())

	tipErr, ok := err.(cli.ErrorWithTip)
	assert.True(t, ok)
	assert.Equal(t, "Install the plugin if needed: `aliyun plugin install --name devops`", tipErr.GetTip("en"))
}

func TestBasicInvoker_Init_OtelHeaders(t *testing.T) {
	cp := &config.Profile{
		Mode:            config.AuthenticateMode("StsToken"),
		AccessKeyId:     "akid",
		AccessKeySecret: "aksecret",
		StsToken:        "ststoken",
		RegionId:        "cn-hangzhou",
	}

	setupCtx := func(t *testing.T) *cli.Context {
		t.Helper()
		w := new(bytes.Buffer)
		stderr := new(bytes.Buffer)
		ctx := cli.NewCommandContext(w, stderr)
		ctx.Flags().Add(config.NewRegionFlag())
		ctx.Flags().Add(config.NewRegionIdFlag())
		endpointflag := config.NewEndpointFlag()
		endpointflag.SetAssigned(true)
		endpointflag.SetValue("ecs.cn-hangzhou.aliyuncs.com")
		ctx.Flags().Add(endpointflag)
		versionflag := NewVersionFlag()
		ctx.Flags().Add(versionflag)
		ctx.Flags().Add(NewHeaderFlag())
		ctx.Flags().Add(config.NewSkipSecureVerify())
		return ctx
	}

	t.Run("injects traceparent and baggage", func(t *testing.T) {
		t.Setenv("ALIBABA_CLOUD_OTEL_TRACEPARENT", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
		t.Setenv("ALIBABA_CLOUD_OTEL_BAGGAGE", "sessionId=abc-123")

		invoker := NewBasicInvoker(cp)
		ctx := setupCtx(t)
		product := &meta.Product{Version: "v1.0"}
		err := invoker.Init(ctx, product)
		assert.Nil(t, err)
		assert.Equal(t, "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01", invoker.getRequest().Headers["traceparent"])
		assert.Equal(t, "sessionId=abc-123", invoker.getRequest().Headers["baggage"])
	})

	t.Run("no headers when disabled", func(t *testing.T) {
		t.Setenv("ALIBABA_CLOUD_OTEL_ENABLED", "false")
		t.Setenv("ALIBABA_CLOUD_OTEL_TRACEPARENT", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")

		invoker := NewBasicInvoker(cp)
		ctx := setupCtx(t)
		product := &meta.Product{Version: "v1.0"}
		err := invoker.Init(ctx, product)
		assert.Nil(t, err)
		assert.Empty(t, invoker.getRequest().Headers["traceparent"])
		assert.Empty(t, invoker.getRequest().Headers["baggage"])
	})

	t.Run("no headers when env vars not set", func(t *testing.T) {
		t.Setenv("ALIBABA_CLOUD_OTEL_TRACEPARENT", "")
		t.Setenv("ALIBABA_CLOUD_OTEL_BAGGAGE", "")
		t.Setenv("ALIBABA_CLOUD_OTEL_ENABLED", "")

		invoker := NewBasicInvoker(cp)
		ctx := setupCtx(t)
		product := &meta.Product{Version: "v1.0"}
		err := invoker.Init(ctx, product)
		assert.Nil(t, err)
		assert.Empty(t, invoker.getRequest().Headers["traceparent"])
		assert.Empty(t, invoker.getRequest().Headers["baggage"])
	})
}

func TestBuildDryRunInvokeMeta(t *testing.T) {
	req := legacyapi.NewRequest()
	req.Product = "ecs"
	req.Version = "2014-05-26"
	req.RegionId = "cn-hangzhou"
	req.ApiName = "DescribeRegions"
	req.Domain = "ecs.cn-hangzhou.aliyuncs.com"
	inv := &RpcInvoker{
		BasicInvoker: &BasicInvoker{request: req},
		api:          &canonicalmeta.API{Name: "DescribeRegions"},
	}
	m := buildDryRunInvokeMeta(nil, inv)
	assert.Equal(t, "ecs", m.Product)
	assert.Equal(t, "2014-05-26", m.Version)
	assert.Equal(t, "cn-hangzhou", m.Region)
	assert.Equal(t, "DescribeRegions", m.API)
	assert.Equal(t, "ecs.cn-hangzhou.aliyuncs.com", m.Endpoint)

	// Test with unknown product - should fallback to METHOD/path format
	rest2 := &RestfulInvoker{
		BasicInvoker: &BasicInvoker{request: legacyapi.NewRequest()},
		method:       "GET",
		path:         "/instances",
		api:          nil,
	}
	rest2.request.Product = "unknown"
	rest2.request.Version = "v1"
	m3 := buildDryRunInvokeMeta(nil, rest2)
	assert.Equal(t, "GET /instances", m3.API)
}

func TestBasicInvokerCustomUserAgentHeaderBecomesCustomerText(t *testing.T) {
	cp := &config.Profile{
		Mode:            config.AK,
		AccessKeyId:     "akid",
		AccessKeySecret: "aksecret",
		RegionId:        "cn-hangzhou",
	}
	invoker := NewBasicInvoker(cp)
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.Flags().Add(config.NewRegionFlag())
	ctx.Flags().Add(config.NewRegionIdFlag())
	endpointflag := config.NewEndpointFlag()
	endpointflag.SetAssigned(true)
	endpointflag.SetValue("fixture.invalid")
	ctx.Flags().Add(endpointflag)
	versionflag := NewVersionFlag()
	versionflag.SetAssigned(true)
	versionflag.SetValue("2014-05-26")
	ctx.Flags().Add(versionflag)
	ctx.Flags().Add(NewHeaderFlag())
	ctx.Flags().Add(config.NewSkipSecureVerify())
	HeaderFlag(ctx.Flags()).SetValues([]string{"user-agent=team/blue (x)", "X-Test=1"})

	product := &meta.Product{Code: "Ecs", Version: "2014-05-26"}
	if err := invoker.Init(ctx, product); err != nil {
		t.Fatalf("init: %v", err)
	}

	request := invoker.getRequest()
	assert.Empty(t, request.Headers["User-Agent"])
	assert.Empty(t, request.Headers["user-agent"])
	assert.Equal(t, "1", request.Headers["X-Test"])
	request.Scheme = "https"

	var got string
	invoker.getClient().SetTransport(boundaryTransport(func(r *http.Request) (*http.Response, error) {
		got = r.UserAgent()
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	}))
	if _, err := invoker.getClient().Send(request); err != nil {
		t.Fatalf("send: %v", err)
	}

	assert.Contains(t, got, "acuc/0.1 (team/blue %28x%29)")
	assert.Equal(t, 1, strings.Count(got, "acua/1.0.0 ("))
	assert.NotContains(t, got, "team/blue (x)")
}
