package openapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	slsgateway "github.com/alibabacloud-go/alibabacloud-gateway-sls/client"
	openapiClient "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	openapiutil "github.com/alibabacloud-go/darabonba-openapi/v2/utils"
	"github.com/alibabacloud-go/tea/dara"
	"github.com/alibabacloud-go/tea/tea"
	"github.com/aliyun/aliyun-cli/v3/canonicalmeta"
	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/aliyun/aliyun-cli/v3/meta"
	"github.com/aliyun/aliyun-cli/v3/sls"
	"github.com/gogo/protobuf/proto"
	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestShouldUseOpenapi(t *testing.T) {
	t.Run("SLSProduct", func(t *testing.T) {
		product := &meta.Product{Code: "SLS"}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		result := ShouldUseOpenapi(ctx, product)
		assert.True(t, result)
	})

	t.Run("NonSLSProduct", func(t *testing.T) {
		product := &meta.Product{Code: "ECS", RegionalEndpoints: map[string]string{"cn-hangzhou": "ecs.cn-hangzhou.aliyuncs.com"}}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		result := ShouldUseOpenapi(ctx, product)
		assert.False(t, result)
	})

	t.Run("LowercaseSLSProduct", func(t *testing.T) {
		product := &meta.Product{Code: "sls", Version: "2020-03-31"}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		result := ShouldUseOpenapi(ctx, product)
		assert.True(t, result)
	})

	t.Run("DASProduct", func(t *testing.T) {
		product := &meta.Product{Code: "DAS", Version: "2020-01-16"}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		result := ShouldUseOpenapi(ctx, product)
		assert.False(t, result)
	})

	t.Run("LowercaseDASProduct", func(t *testing.T) {
		product := &meta.Product{Code: "das", Version: "2020-01-16"}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		result := ShouldUseOpenapi(ctx, product)
		assert.False(t, result)
	})
}

func TestBuildDryRunOpenapiMeta(t *testing.T) {
	prof := &config.Profile{RegionId: "cn-hangzhou"}
	sls := &meta.Product{Code: "sls", Version: "2020-03-31"}
	api := &testLegacyAPI{Name: "GetProject", Product: sls}
	h := NewHttpContext(prof)
	h.product = sls
	h.openapiRequest = &openapiutil.OpenApiRequest{
		Query:   map[string]*string{},
		Headers: map[string]*string{},
		HostMap: map[string]*string{},
	}
	o := &OpenapiContext{HttpContext: h, method: "GET", path: "/projects/foo", api: canonicalTestAPI(api)}
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))

	m := buildDryRunOpenapiMeta(ctx, o)
	assert.Equal(t, "sls", m.Product)
	assert.Equal(t, "2020-03-31", m.Version)
	assert.Equal(t, "GetProject", m.API)
	assert.Equal(t, "cn-hangzhou", m.Region)
	assert.Equal(t, "cn-hangzhou.log.aliyuncs.com", m.Endpoint)

	h2 := NewHttpContext(prof)
	h2.product = sls
	h2.openapiRequest = &openapiutil.OpenApiRequest{
		EndpointOverride: tea.String("custom.log.aliyuncs.com"),
		Query:            map[string]*string{},
		Headers:          map[string]*string{},
		HostMap:          map[string]*string{},
	}
	o2 := &OpenapiContext{HttpContext: h2, method: "GET", path: "/", api: canonicalTestAPI(api)}
	m2 := buildDryRunOpenapiMeta(ctx, o2)
	assert.Equal(t, "custom.log.aliyuncs.com", m2.Endpoint)
}

func TestOpenapiContextUsesCanonicalLegacyView(t *testing.T) {
	bodyParams := []canonicalmeta.V1Parameter{
		{Name: "Payload", Position: "body", Type: "string"},
	}
	context := &OpenapiContext{
		HttpContext: &HttpContext{
			product: &meta.Product{Code: "sls", Version: "2020-03-31"},
			openapiRequest: &openapiutil.OpenApiRequest{
				Query:   map[string]*string{},
				Headers: map[string]*string{},
				HostMap: map[string]*string{},
			},
			openapiParams: &openapiClient.Params{},
		},
		method: "POST",
		path:   "/payload",
		api: &canonicalmeta.API{
			Name:             "CreatePayload",
			Protocol:         "HTTPS",
			V1BodyParameters: &bodyParams,
			Parameters: []canonicalmeta.Parameter{
				{RawName: "Payload", Name: "payload", Type: "string", Location: "body"},
			},
		},
	}

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	ctx.UnknownFlags().AddByName("Payload")
	ctx.UnknownFlags().Get("Payload").SetAssigned(true)
	ctx.UnknownFlags().Get("Payload").SetValue("body-value")

	err := context.Prepare(ctx)
	assert.NoError(t, err)
	assert.Equal(t, "body-value", context.openapiRequest.Body.(map[string]interface{})["Payload"])
	assert.Equal(t, "2020-03-31", *context.openapiParams.Version)
}

func TestEffectiveDryRunRegion(t *testing.T) {
	profile := &config.Profile{RegionId: "cn-hangzhou"}

	t.Run("RegionFlag", func(t *testing.T) {
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		regionFlag := config.NewRegionFlag()
		regionFlag.SetAssigned(true)
		regionFlag.SetValue("cn-shanghai")
		ctx.Flags().Add(regionFlag)

		assert.Equal(t, "cn-shanghai", effectiveDryRunRegion(ctx, profile))
	})

	t.Run("RegionIdFlag", func(t *testing.T) {
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		regionIDFlag := config.NewRegionIdFlag()
		regionIDFlag.SetAssigned(true)
		regionIDFlag.SetValue("cn-beijing")
		ctx.Flags().Add(regionIDFlag)

		assert.Equal(t, "cn-beijing", effectiveDryRunRegion(ctx, profile))
	})

	t.Run("RegionFlagPrecedence", func(t *testing.T) {
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		regionFlag := config.NewRegionFlag()
		regionFlag.SetAssigned(true)
		regionFlag.SetValue("cn-shanghai")
		ctx.Flags().Add(regionFlag)
		regionIDFlag := config.NewRegionIdFlag()
		regionIDFlag.SetAssigned(true)
		regionIDFlag.SetValue("cn-beijing")
		ctx.Flags().Add(regionIDFlag)

		assert.Equal(t, "cn-shanghai", effectiveDryRunRegion(ctx, profile))
	})

	t.Run("ProfileFallback", func(t *testing.T) {
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		assert.Equal(t, "cn-hangzhou", effectiveDryRunRegion(ctx, profile))
	})

	t.Run("NilProfile", func(t *testing.T) {
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		assert.Equal(t, "", effectiveDryRunRegion(ctx, nil))
	})
}

func TestMarshalDryRunOpenapiMeta(t *testing.T) {
	prof := &config.Profile{RegionId: "cn-hangzhou"}
	sls := &meta.Product{Code: "sls", Version: "2020-03-31"}
	api := &testLegacyAPI{Name: "GetProject", Product: sls}
	h := NewHttpContext(prof)
	h.product = sls
	h.openapiRequest = &openapiutil.OpenApiRequest{
		Query:   map[string]*string{},
		Headers: map[string]*string{},
		HostMap: map[string]*string{},
	}
	o := &OpenapiContext{HttpContext: h, method: "GET", path: "/projects/foo", api: canonicalTestAPI(api)}
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))

	line, err := marshalDryRunOpenapiMeta(ctx, o)
	assert.NoError(t, err)
	assert.False(t, strings.Contains(line, "\n"), "expected compact single-line JSON, got: %q", line)

	var parsed dryRunInvokeMeta
	assert.NoError(t, json.Unmarshal([]byte(line), &parsed))
	assert.Equal(t, buildDryRunOpenapiMeta(ctx, o), parsed)
}

func TestGetOpenapiClient(t *testing.T) {
	t.Run("EmptyRegionId", func(t *testing.T) {
		profile := &config.Profile{RegionId: ""}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		product := &meta.Product{Code: "SLS"}

		client, err := GetOpenapiClient(profile, ctx, product)
		assert.Error(t, err)
		assert.Nil(t, client)
		assert.Contains(t, err.Error(), "default RegionId is empty")
	})

	t.Run("InValidProfile", func(t *testing.T) {
		profile := &config.Profile{
			RegionId:        "cn-hangzhou",
			AccessKeyId:     "test-access-key-id",
			AccessKeySecret: "test-access-key-secret",
		}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		product := &meta.Product{Code: "ECS", RegionalEndpoints: map[string]string{"cn-hangzhou": "ecs.cn-hangzhou.aliyuncs.com"}}

		client, err := GetOpenapiClient(profile, ctx, product)
		assert.Nil(t, client)
		assert.NotEmpty(t, err.Error(), "empty error message")
	})

	t.Run("ValidProfile", func(t *testing.T) {
		profile := &config.Profile{
			Mode:            "AK",
			RegionId:        "cn-hangzhou",
			AccessKeyId:     "test-access-key-id",
			AccessKeySecret: "test-access-key-secret",
		}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		product := &meta.Product{Code: "ECS", RegionalEndpoints: map[string]string{"cn-hangzhou": "ecs.cn-hangzhou.aliyuncs.com"}}

		client, err := GetOpenapiClient(profile, ctx, product)
		assert.NotNil(t, client)
		assert.Nil(t, err)
	})

	t.Run("SLSProductWithValidProfile", func(t *testing.T) {
		profile := &config.Profile{
			Mode:            "AK",
			RegionId:        "cn-hangzhou",
			AccessKeyId:     "test-access-key-id",
			AccessKeySecret: "test-access-key-secret",
		}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		product := &meta.Product{Code: "SLS"}

		client, err := GetOpenapiClient(profile, ctx, product)
		assert.NotNil(t, client)
		assert.Nil(t, err)
	})

	t.Run("UserAgentWithVendorEnv", func(t *testing.T) {
		os.Setenv("ALIBABA_CLOUD_VENDOR", "test-vendor")
		profile := &config.Profile{
			Mode:            "AK",
			RegionId:        "cn-hangzhou",
			AccessKeyId:     "test-access-key-id",
			AccessKeySecret: "test-access-key-secret",
		}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		product := &meta.Product{Code: "ECS", RegionalEndpoints: map[string]string{"cn-hangzhou": "ecs.cn-hangzhou.aliyuncs.com"}}

		client, err := GetOpenapiClient(profile, ctx, product)
		assert.NotNil(t, client)
		assert.Nil(t, err)

	})

	t.Run("TimeoutConfigurations", func(t *testing.T) {
		profile := &config.Profile{
			Mode:            "AK",
			RegionId:        "cn-hangzhou",
			AccessKeyId:     "test-access-key-id",
			AccessKeySecret: "test-access-key-secret",
			ReadTimeout:     30,
			ConnectTimeout:  10,
		}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		product := &meta.Product{Code: "ECS", RegionalEndpoints: map[string]string{"cn-hangzhou": "ecs.cn-hangzhou.aliyuncs.com"}}

		client, err := GetOpenapiClient(profile, ctx, product)
		assert.NotNil(t, client)
		assert.Nil(t, err)
	})

	t.Run("ZeroTimeoutConfigurations", func(t *testing.T) {
		profile := &config.Profile{
			Mode:            "AK",
			RegionId:        "cn-hangzhou",
			AccessKeyId:     "test-access-key-id",
			AccessKeySecret: "test-access-key-secret",
			ReadTimeout:     0,
			ConnectTimeout:  0,
		}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		product := &meta.Product{Code: "ECS", RegionalEndpoints: map[string]string{"cn-hangzhou": "ecs.cn-hangzhou.aliyuncs.com"}}

		client, err := GetOpenapiClient(profile, ctx, product)
		assert.NotNil(t, client)
		assert.Nil(t, err)
	})

	t.Run("EndpointFromProfile", func(t *testing.T) {
		profile := &config.Profile{
			Mode:            "AK",
			RegionId:        "cn-hangzhou",
			AccessKeyId:     "test-access-key-id",
			AccessKeySecret: "test-access-key-secret",
			Endpoint:        "custom.endpoint.aliyuncs.com",
		}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		product := &meta.Product{Code: "ECS", RegionalEndpoints: map[string]string{"cn-hangzhou": "ecs.cn-hangzhou.aliyuncs.com"}}

		client, err := GetOpenapiClient(profile, ctx, product)
		assert.NotNil(t, client)
		assert.Nil(t, err)
	})

	t.Run("SLSProductAutoGeneratedEndpoint", func(t *testing.T) {
		profile := &config.Profile{
			Mode:            "AK",
			RegionId:        "cn-beijing",
			AccessKeyId:     "test-access-key-id",
			AccessKeySecret: "test-access-key-secret",
		}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		product := &meta.Product{Code: "SLS"}

		client, err := GetOpenapiClient(profile, ctx, product)
		assert.NotNil(t, client)
		assert.Nil(t, err)
	})

	t.Run("SLSProductWithCustomEndpoint", func(t *testing.T) {
		profile := &config.Profile{
			Mode:            "AK",
			RegionId:        "cn-hangzhou",
			AccessKeyId:     "test-access-key-id",
			AccessKeySecret: "test-access-key-secret",
			Endpoint:        "custom-sls.endpoint.aliyuncs.com",
		}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		product := &meta.Product{Code: "SLS"}

		client, err := GetOpenapiClient(profile, ctx, product)
		assert.NotNil(t, client)
		assert.Nil(t, err)
	})

	t.Run("DASProductResolvesRegionalEndpoint", func(t *testing.T) {
		profile := &config.Profile{
			Mode:            "AK",
			RegionId:        "cn-shanghai",
			AccessKeyId:     "test-access-key-id",
			AccessKeySecret: "test-access-key-secret",
		}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		// DAS has no location service, so the endpoint resolves from the static
		// regional endpoint table with a nil sdk client.
		product := &meta.Product{
			Code:                "DAS",
			Version:             "2020-01-16",
			ApiStyle:            "rpc",
			LocationServiceCode: "",
			RegionalEndpoints:   map[string]string{"cn-shanghai": "das.cn-shanghai.aliyuncs.com"},
		}

		client, err := GetOpenapiClient(profile, ctx, product)
		assert.Nil(t, err)
		assert.NotNil(t, client)
		assert.Equal(t, "das.cn-shanghai.aliyuncs.com", tea.StringValue(client.Endpoint))
	})

	t.Run("DASProductWithCustomEndpointOverridesResolution", func(t *testing.T) {
		profile := &config.Profile{
			Mode:            "AK",
			RegionId:        "cn-shanghai",
			AccessKeyId:     "test-access-key-id",
			AccessKeySecret: "test-access-key-secret",
			Endpoint:        "custom-das.endpoint.aliyuncs.com",
		}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		product := &meta.Product{
			Code:              "DAS",
			Version:           "2020-01-16",
			ApiStyle:          "rpc",
			RegionalEndpoints: map[string]string{"cn-shanghai": "das.cn-shanghai.aliyuncs.com"},
		}

		client, err := GetOpenapiClient(profile, ctx, product)
		assert.Nil(t, err)
		assert.NotNil(t, client)
		assert.Equal(t, "custom-das.endpoint.aliyuncs.com", tea.StringValue(client.Endpoint))
	})

	t.Run("DASProductUnresolvableRegionReturnsError", func(t *testing.T) {
		profile := &config.Profile{
			Mode:            "AK",
			RegionId:        "cn-hangzhou",
			AccessKeyId:     "test-access-key-id",
			AccessKeySecret: "test-access-key-secret",
		}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		// The requested region is not in the endpoint table and there is no
		// global endpoint, so resolution must fail loudly rather than produce a
		// client with an empty host.
		product := &meta.Product{
			Code:                "DAS",
			Version:             "2020-01-16",
			ApiStyle:            "rpc",
			LocationServiceCode: "",
			RegionalEndpoints:   map[string]string{"cn-shanghai": "das.cn-shanghai.aliyuncs.com"},
		}

		client, err := GetOpenapiClient(profile, ctx, product)
		assert.Error(t, err)
		assert.Nil(t, client)
		assert.Contains(t, err.Error(), "unknown endpoint for region cn-hangzhou")
		assert.NotContains(t, err.Error(), "xxx.aliyuncs.com")
	})

	t.Run("DASProductUnresolvableRegionRescuedByEndpointFlag", func(t *testing.T) {
		profile := &config.Profile{
			Mode:            "AK",
			RegionId:        "cn-hangzhou",
			AccessKeyId:     "test-access-key-id",
			AccessKeySecret: "test-access-key-secret",
		}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		// An explicit --endpoint override is applied at request time, so a region
		// missing from the table is no longer fatal.
		endpointFlag := config.NewEndpointFlag()
		endpointFlag.SetAssigned(true)
		endpointFlag.SetValue("das.aliyuncs.com")
		ctx.Flags().Add(endpointFlag)
		product := &meta.Product{
			Code:                "DAS",
			Version:             "2020-01-16",
			ApiStyle:            "rpc",
			LocationServiceCode: "",
			RegionalEndpoints:   map[string]string{"cn-shanghai": "das.cn-shanghai.aliyuncs.com"},
		}

		client, err := GetOpenapiClient(profile, ctx, product)
		assert.NoError(t, err)
		assert.NotNil(t, client)
	})
}

func TestGetOpenapiClientSLSAnonymousGuard(t *testing.T) {
	t.Run("AnonymousReturnsErrorWithoutPanic", func(t *testing.T) {
		profile := &config.Profile{Mode: config.Anonymous, RegionId: "cn-hangzhou"}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))

		client, err := GetOpenapiClient(profile, ctx, &meta.Product{Code: "SLS"})

		assert.Nil(t, client)
		assert.Error(t, err)
		// Error must attribute the requirement to the CLI's SLS gateway and
		// tell the user to switch away from Anonymous, not imply SLS as a
		// whole rejects anonymous access.
		assert.Contains(t, err.Error(), "SLS gateway")
		assert.Contains(t, err.Error(), "requires credentials")
		assert.Contains(t, err.Error(), "Anonymous")
		assert.NotContains(t, err.Error(), "does not support Anonymous mode")
	})

	t.Run("BearerTokenCustomHeaderNotBlocked", func(t *testing.T) {
		profile := &config.Profile{
			Mode:                 config.BearerToken,
			BearerTokenValue:     "test-token",
			BearerTokenHeaderKey: "x-custom-token",
			RegionId:             "cn-hangzhou",
		}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))

		client, err := GetOpenapiClient(profile, ctx, &meta.Product{Code: "SLS"})

		assert.NoError(t, err)
		if assert.NotNil(t, client) {
			_, ok := client.Spi.(*slsgateway.Client)
			assert.True(t, ok, "SLS must still use slsgateway.Client when a bearer credential is present")
		}
	})
}

func TestGetContentFromApiResponse(t *testing.T) {
	t.Run("NilResponseBody", func(t *testing.T) {
		response := map[string]any{}
		result := GetContentFromApiResponse(response)
		assert.Equal(t, "", result)
	})

	t.Run("StringResponseBody", func(t *testing.T) {
		response := map[string]any{
			"body": "test response",
		}
		result := GetContentFromApiResponse(response)
		assert.Equal(t, "test response", result)
	})

	t.Run("MapResponseBody", func(t *testing.T) {
		response := map[string]any{
			"body": map[string]any{
				"key": "value",
			},
		}
		result := GetContentFromApiResponse(response)
		assert.Equal(t, `{"key":"value"}`, result)
	})

	t.Run("ByteArrayResponseBody", func(t *testing.T) {
		response := map[string]any{
			"body": []byte("test bytes"),
		}
		result := GetContentFromApiResponse(response)
		assert.Equal(t, "test bytes", result)
	})

	t.Run("ArrayResponseBody", func(t *testing.T) {
		response := map[string]any{
			"body": []any{"item1", "item2", 123},
		}
		result := GetContentFromApiResponse(response)
		// JSON 序列化结果
		assert.Equal(t, `["item1","item2",123]`, result)
	})

	t.Run("ComplexMapResponseBody", func(t *testing.T) {
		response := map[string]any{
			"body": map[string]any{
				"name":   "test",
				"value":  123,
				"nested": map[string]any{"key": "value"},
				"items":  []any{1, 2, 3},
			},
		}
		result := GetContentFromApiResponse(response)
		// 验证是有效的 JSON（虽然顺序可能不同，但应该包含所有字段）
		assert.Contains(t, result, `"name":"test"`)
		assert.Contains(t, result, `"value":123`)
		assert.Contains(t, result, `"key":"value"`)
		assert.Contains(t, result, `"items":[1,2,3]`)
	})

	t.Run("EmptyMapResponseBody", func(t *testing.T) {
		response := map[string]any{
			"body": map[string]any{},
		}
		result := GetContentFromApiResponse(response)
		assert.Equal(t, `{}`, result)
	})

	t.Run("EmptyArrayResponseBody", func(t *testing.T) {
		response := map[string]any{
			"body": []any{},
		}
		result := GetContentFromApiResponse(response)
		assert.Equal(t, `[]`, result)
	})

	t.Run("OtherTypeResponseBody", func(t *testing.T) {
		response := map[string]any{
			"body": 123,
		}
		result := GetContentFromApiResponse(response)
		assert.Equal(t, "123", result)
	})

	t.Run("FloatTypeResponseBody", func(t *testing.T) {
		response := map[string]any{
			"body": 123.456,
		}
		result := GetContentFromApiResponse(response)
		assert.Contains(t, result, "123.456")
	})

	t.Run("BoolTypeResponseBody", func(t *testing.T) {
		response := map[string]any{
			"body": true,
		}
		result := GetContentFromApiResponse(response)
		assert.Equal(t, "true", result)
	})
}

func TestHttpContext(t *testing.T) {
	t.Run("NewHttpContext", func(t *testing.T) {
		profile := &config.Profile{}
		context := NewHttpContext(profile)
		assert.NotNil(t, context)
		assert.Equal(t, profile, context.profile)
	})

	t.Run("GetRequest", func(t *testing.T) {
		context := &HttpContext{}
		request := context.getRequest()
		assert.Nil(t, request)
	})

	t.Run("Init", func(t *testing.T) {
		profile := &config.Profile{
			Mode:            "AK",
			AccessKeyId:     "test-access-key-id",
			AccessKeySecret: "test-access-key-secret",
			RegionId:        "cn-hangzhou",
		}
		context := &HttpContext{profile: profile}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		product := &meta.Product{Code: "ECS", Version: "2014-05-26", RegionalEndpoints: map[string]string{"cn-hangzhou": "ecs.cn-hangzhou.aliyuncs.com"}}

		err := context.Init(ctx, product)
		assert.NoError(t, err)
		assert.NotNil(t, context.openapiRequest)
		assert.NotNil(t, context.openapiParams)
		assert.NotNil(t, context.openapiRuntime)
	})

	t.Run("InitWithRetryCount", func(t *testing.T) {
		profile := &config.Profile{
			Mode:            "AK",
			AccessKeyId:     "test-access-key-id",
			AccessKeySecret: "test-access-key-secret",
			RegionId:        "cn-hangzhou",
			RetryCount:      3,
		}
		context := &HttpContext{profile: profile}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		product := &meta.Product{Code: "ECS", Version: "2014-05-26", RegionalEndpoints: map[string]string{"cn-hangzhou": "ecs.cn-hangzhou.aliyuncs.com"}}

		err := context.Init(ctx, product)
		assert.NoError(t, err)
		assert.NotNil(t, context.openapiRequest)
		assert.NotNil(t, context.openapiParams)
		assert.NotNil(t, context.openapiRuntime)
	})

	t.Run("InitWithHeaders", func(t *testing.T) {
		profile := &config.Profile{
			Mode:            "AK",
			AccessKeyId:     "test-access-key-id",
			AccessKeySecret: "test-access-key-secret",
			RegionId:        "cn-hangzhou",
		}
		context := &HttpContext{profile: profile}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		product := &meta.Product{Code: "ECS", Version: "2014-05-26", RegionalEndpoints: map[string]string{"cn-hangzhou": "ecs.cn-hangzhou.aliyuncs.com"}}
		headerflag := NewHeaderFlag()
		headerflag.SetValues([]string{"Accept=json", "Content-Type=json", "testfail"})
		ctx.Flags().Add(headerflag)
		skipflag := config.NewSkipSecureVerify()
		skipflag.SetAssigned(true)
		ctx.Flags().Add(skipflag)
		err := context.Init(ctx, product)
		assert.Contains(t, err.Error(), "invalid flag --header `testfail`")
		var invalidHeader *InvalidHeaderError
		assert.ErrorAs(t, err, &invalidHeader)
		assert.Equal(t, "testfail", invalidHeader.Input)
	})

	t.Run("InitWithEndpoint", func(t *testing.T) {
		profile := &config.Profile{
			Mode:            "AK",
			AccessKeyId:     "test-access-key-id",
			AccessKeySecret: "test-access-key-secret",
			RegionId:        "cn-hangzhou",
		}
		context := &HttpContext{profile: profile}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		product := &meta.Product{Code: "ECS", Version: "2014-05-26", RegionalEndpoints: map[string]string{"cn-hangzhou": "ecs.cn-hangzhou.aliyuncs.com"}}
		endpointflag := config.NewEndpointFlag()
		endpointflag.SetAssigned(true)
		endpointflag.SetValue("ecs.cn-hangzhou.aliyuncs")
		ctx.Flags().Add(endpointflag)
		err := context.Init(ctx, product)
		assert.Nil(t, err)
		assert.NotNil(t, context.openapiRequest)
		assert.NotNil(t, context.openapiRequest.EndpointOverride)
		assert.Equal(t, "ecs.cn-hangzhou.aliyuncs", *context.openapiRequest.EndpointOverride)
	})

	t.Run("InitWithEmptyRegion", func(t *testing.T) {
		profile := &config.Profile{
			Mode:            "AK",
			AccessKeyId:     "test-access-key-id",
			AccessKeySecret: "test-access-key-secret",
		}
		context := &HttpContext{profile: profile}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		product := &meta.Product{Code: "ECS", Version: "2014-05-26", RegionalEndpoints: map[string]string{"cn-hangzhou": "ecs.cn-hangzhou.aliyuncs.com"}}
		err := context.Init(ctx, product)
		assert.Contains(t, err.Error(), "init openapi client failed")
	})

	t.Run("InitWithOtelHeaders", func(t *testing.T) {
		t.Setenv("ALIBABA_CLOUD_OTEL_TRACEPARENT", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
		t.Setenv("ALIBABA_CLOUD_OTEL_BAGGAGE", "sessionId=abc-123")

		profile := &config.Profile{
			Mode:            "AK",
			AccessKeyId:     "test-access-key-id",
			AccessKeySecret: "test-access-key-secret",
			RegionId:        "cn-hangzhou",
		}
		context := &HttpContext{profile: profile}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		product := &meta.Product{Code: "ECS", Version: "2014-05-26", RegionalEndpoints: map[string]string{"cn-hangzhou": "ecs.cn-hangzhou.aliyuncs.com"}}

		err := context.Init(ctx, product)
		assert.NoError(t, err)
		assert.Equal(t, "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01", *context.openapiRequest.Headers["traceparent"])
		assert.Equal(t, "sessionId=abc-123", *context.openapiRequest.Headers["baggage"])
	})

	t.Run("InitWithOtelDisabled", func(t *testing.T) {
		t.Setenv("ALIBABA_CLOUD_OTEL_ENABLED", "false")
		t.Setenv("ALIBABA_CLOUD_OTEL_TRACEPARENT", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
		t.Setenv("ALIBABA_CLOUD_OTEL_BAGGAGE", "")

		profile := &config.Profile{
			Mode:            "AK",
			AccessKeyId:     "test-access-key-id",
			AccessKeySecret: "test-access-key-secret",
			RegionId:        "cn-hangzhou",
		}
		context := &HttpContext{profile: profile}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		product := &meta.Product{Code: "ECS", Version: "2014-05-26", RegionalEndpoints: map[string]string{"cn-hangzhou": "ecs.cn-hangzhou.aliyuncs.com"}}

		err := context.Init(ctx, product)
		assert.NoError(t, err)
		assert.Nil(t, context.openapiRequest.Headers["traceparent"])
		assert.Nil(t, context.openapiRequest.Headers["baggage"])
	})

}

func TestOpenapiContext(t *testing.T) {
	t.Run("ProcessPullLogsHeaders", func(t *testing.T) {
		httpContext := &HttpContext{}
		context := &OpenapiContext{HttpContext: httpContext}
		context.openapiRequest = &openapiutil.OpenApiRequest{
			Headers: map[string]*string{},
		}
		context.openapiParams = &openapiutil.Params{
			BodyType: tea.String("json"),
		}

		context.ProcessPullLogsHeaders(cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer)))

		assert.Equal(t, "lz4", *context.openapiRequest.Headers["Accept-Encoding"])
		assert.Equal(t, "application/x-protobuf", *context.openapiRequest.Headers["accept"])
		assert.Equal(t, "byte", *context.openapiParams.BodyType)
	})

	t.Run("ProcessPutLogsBodyWithLegacyLogsKey", func(t *testing.T) {
		jsonData := `{
			"Logs": [
				{
					"Time": 1712345678,
					"Contents": [
						{ "Key": "method", "Value": "POST" },
						{ "Key": "path", "Value": "/api/login" }
					]
				}
			],
			"Topic": "web-logs",
			"Source": "192.168.1.100",
			"LogTags": [
				{ "Key": "env", "Value": "prod" }
			]
		}`

		httpContext := &HttpContext{}
		context := &OpenapiContext{HttpContext: httpContext}
		context.openapiRequest = &openapiutil.OpenApiRequest{
			Headers: map[string]*string{},
		}
		context.openapiParams = &openapiClient.Params{
			ReqBodyType: tea.String("json"),
		}
		context.product = &meta.Product{Code: "sls", Version: "2020-12-30"}
		context.api = canonicalTestAPI(&testLegacyAPI{Name: "PutLogs"})

		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		AddFlags(ctx.Flags())
		ctx.SetUnknownFlags(cli.NewFlagSet())
		BodyFlag(ctx.Flags()).SetAssigned(true)
		BodyFlag(ctx.Flags()).SetValue(jsonData)

		err := context.ProcessBody(ctx)
		require.NoError(t, err)

		// CLI delegates PB serialization and compression to the gateway;
		// headers and ReqBodyType stay untouched.
		assert.Equal(t, "json", tea.StringValue(context.openapiParams.ReqBodyType))
		assert.Empty(t, context.openapiRequest.Headers)

		bodyMap, ok := context.openapiRequest.Body.(map[string]interface{})
		require.True(t, ok, "PutLogs body must be decoded to map for gateway")
		_, hasLegacyLogs := bodyMap["Logs"]
		assert.False(t, hasLegacyLogs, "legacy Logs key should be renamed to LogItems")
		logItems, ok := bodyMap["LogItems"].([]interface{})
		require.True(t, ok)
		require.Len(t, logItems, 1)
		firstItem := logItems[0].(map[string]interface{})
		assert.Equal(t, json.Number("1712345678"), firstItem["Time"])
		assert.Equal(t, "web-logs", bodyMap["Topic"])
		assert.Equal(t, "192.168.1.100", bodyMap["Source"])
	})

	t.Run("ProcessPutLogsBodyWithCanonicalLogItemsKey", func(t *testing.T) {
		jsonData := `{"LogItems":[{"Time":1712345678,"TimeNs":123456,"Contents":[{"Key":"k","Value":"v"}]}]}`

		httpContext := &HttpContext{}
		context := &OpenapiContext{HttpContext: httpContext}
		context.openapiRequest = &openapiutil.OpenApiRequest{
			Headers: map[string]*string{},
		}
		context.openapiParams = &openapiClient.Params{ReqBodyType: tea.String("json")}
		context.product = &meta.Product{Code: "sls", Version: "2020-12-30"}
		context.api = canonicalTestAPI(&testLegacyAPI{Name: "PutLogs"})

		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		AddFlags(ctx.Flags())
		ctx.SetUnknownFlags(cli.NewFlagSet())
		BodyFlag(ctx.Flags()).SetAssigned(true)
		BodyFlag(ctx.Flags()).SetValue(jsonData)

		err := context.ProcessBody(ctx)
		require.NoError(t, err)

		bodyMap, ok := context.openapiRequest.Body.(map[string]interface{})
		require.True(t, ok)
		logItems, ok := bodyMap["LogItems"].([]interface{})
		require.True(t, ok)
		require.Len(t, logItems, 1)
		firstItem := logItems[0].(map[string]interface{})
		assert.Equal(t, json.Number("1712345678"), firstItem["Time"])
		assert.Equal(t, json.Number("123456"), firstItem["TimeNs"])
	})

	t.Run("ProcessPutLogsBodyPrefersLogItemsOverLogs", func(t *testing.T) {
		jsonData := `{"LogItems":[{"Time":200,"Contents":[]}],"Logs":[{"Time":100,"Contents":[]}]}`

		httpContext := &HttpContext{}
		context := &OpenapiContext{HttpContext: httpContext}
		context.openapiRequest = &openapiutil.OpenApiRequest{
			Headers: map[string]*string{},
		}
		context.openapiParams = &openapiClient.Params{ReqBodyType: tea.String("json")}
		context.product = &meta.Product{Code: "sls", Version: "2020-12-30"}
		context.api = canonicalTestAPI(&testLegacyAPI{Name: "PutLogs"})

		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		AddFlags(ctx.Flags())
		ctx.SetUnknownFlags(cli.NewFlagSet())
		BodyFlag(ctx.Flags()).SetAssigned(true)
		BodyFlag(ctx.Flags()).SetValue(jsonData)

		err := context.ProcessBody(ctx)
		require.NoError(t, err)

		bodyMap := context.openapiRequest.Body.(map[string]interface{})
		logItems := bodyMap["LogItems"].([]interface{})
		require.Len(t, logItems, 1)
		assert.Equal(t, json.Number("200"), logItems[0].(map[string]interface{})["Time"])
	})

	t.Run("ProcessPutLogsBodyLowercaseAndMixedCaseKeys", func(t *testing.T) {
		jsonData := `{
			"topic": "lower-topic",
			"source": "10.0.0.9",
			"logtags": [{"key": "env", "value": "stg"}],
			"logs": [
				{
					"time": 1712345678,
					"timens": 456789,
					"contents": [{"key": "msg", "value": "hello"}]
				}
			]
		}`

		context := &OpenapiContext{HttpContext: &HttpContext{}}
		context.openapiRequest = &openapiutil.OpenApiRequest{Headers: map[string]*string{}}
		context.openapiParams = &openapiClient.Params{ReqBodyType: tea.String("json")}
		context.product = &meta.Product{Code: "sls", Version: "2020-12-30"}
		context.api = canonicalTestAPI(&testLegacyAPI{Name: "PutLogs"})

		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		AddFlags(ctx.Flags())
		ctx.SetUnknownFlags(cli.NewFlagSet())
		BodyFlag(ctx.Flags()).SetAssigned(true)
		BodyFlag(ctx.Flags()).SetValue(jsonData)

		require.NoError(t, context.ProcessBody(ctx))

		bodyMap, ok := context.openapiRequest.Body.(map[string]interface{})
		require.True(t, ok)
		assert.Equal(t, "lower-topic", bodyMap["Topic"])
		assert.Equal(t, "10.0.0.9", bodyMap["Source"])
		assert.NotContains(t, bodyMap, "topic")
		assert.NotContains(t, bodyMap, "source")
		assert.NotContains(t, bodyMap, "logtags")
		assert.NotContains(t, bodyMap, "logs")

		tags := bodyMap["LogTags"].([]interface{})
		require.Len(t, tags, 1)
		tag0 := tags[0].(map[string]interface{})
		assert.Equal(t, "env", tag0["Key"])
		assert.Equal(t, "stg", tag0["Value"])

		items := bodyMap["LogItems"].([]interface{})
		require.Len(t, items, 1)
		item0 := items[0].(map[string]interface{})
		assert.Equal(t, json.Number("1712345678"), item0["Time"])
		assert.Equal(t, json.Number("456789"), item0["TimeNs"])
		contents := item0["Contents"].([]interface{})
		require.Len(t, contents, 1)
		c0 := contents[0].(map[string]interface{})
		assert.Equal(t, "msg", c0["Key"])
		assert.Equal(t, "hello", c0["Value"])
	})

	t.Run("ProcessPutLogsBodyLowercaseLogItemsPrefersOverLogs", func(t *testing.T) {
		jsonData := `{"logItems":[{"time":200,"contents":[]}],"Logs":[{"time":100,"contents":[]}]}`

		context := &OpenapiContext{HttpContext: &HttpContext{}}
		context.openapiRequest = &openapiutil.OpenApiRequest{Headers: map[string]*string{}}
		context.openapiParams = &openapiClient.Params{ReqBodyType: tea.String("json")}
		context.product = &meta.Product{Code: "sls", Version: "2020-12-30"}
		context.api = canonicalTestAPI(&testLegacyAPI{Name: "PutLogs"})

		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		AddFlags(ctx.Flags())
		ctx.SetUnknownFlags(cli.NewFlagSet())
		BodyFlag(ctx.Flags()).SetAssigned(true)
		BodyFlag(ctx.Flags()).SetValue(jsonData)

		require.NoError(t, context.ProcessBody(ctx))
		bodyMap := context.openapiRequest.Body.(map[string]interface{})
		items := bodyMap["LogItems"].([]interface{})
		require.Len(t, items, 1)
		assert.Equal(t, json.Number("200"), items[0].(map[string]interface{})["Time"])
	})

	t.Run("ProcessPutLogsBodyNullOptionalFields", func(t *testing.T) {
		jsonData := `{
			"topic": null,
			"Source": null,
			"logtags": null,
			"logs": [
				{
					"time": 1712345678,
					"timeNs": null,
					"contents": [{"key": "k", "value": "v"}]
				}
			]
		}`

		context := &OpenapiContext{HttpContext: &HttpContext{}}
		context.openapiRequest = &openapiutil.OpenApiRequest{Headers: map[string]*string{}}
		context.openapiParams = &openapiClient.Params{ReqBodyType: tea.String("json")}
		context.product = &meta.Product{Code: "sls", Version: "2020-12-30"}
		context.api = canonicalTestAPI(&testLegacyAPI{Name: "PutLogs"})

		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		AddFlags(ctx.Flags())
		ctx.SetUnknownFlags(cli.NewFlagSet())
		BodyFlag(ctx.Flags()).SetAssigned(true)
		BodyFlag(ctx.Flags()).SetValue(jsonData)

		require.NoError(t, context.ProcessBody(ctx))
		bodyMap, ok := context.openapiRequest.Body.(map[string]interface{})
		require.True(t, ok)
		assert.NotContains(t, bodyMap, "Topic")
		assert.NotContains(t, bodyMap, "topic")
		assert.NotContains(t, bodyMap, "Source")
		assert.NotContains(t, bodyMap, "LogTags")
		assert.NotContains(t, bodyMap, "logtags")

		items := bodyMap["LogItems"].([]interface{})
		require.Len(t, items, 1)
		item0 := items[0].(map[string]interface{})
		assert.Equal(t, json.Number("1712345678"), item0["Time"])
		assert.NotContains(t, item0, "TimeNs")
		assert.NotContains(t, item0, "timeNs")
	})

	t.Run("ProcessPutLogsBodyPreservesNullRequiredFields", func(t *testing.T) {
		jsonData := `{"logs":[{"time":null,"contents":null}]}`

		context := &OpenapiContext{HttpContext: &HttpContext{}}
		context.openapiRequest = &openapiutil.OpenApiRequest{Headers: map[string]*string{}}
		context.openapiParams = &openapiClient.Params{ReqBodyType: tea.String("json")}
		context.product = &meta.Product{Code: "sls", Version: "2020-12-30"}
		context.api = canonicalTestAPI(&testLegacyAPI{Name: "PutLogs"})

		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		AddFlags(ctx.Flags())
		ctx.SetUnknownFlags(cli.NewFlagSet())
		BodyFlag(ctx.Flags()).SetAssigned(true)
		BodyFlag(ctx.Flags()).SetValue(jsonData)

		require.NoError(t, context.ProcessBody(ctx))
		bodyMap := context.openapiRequest.Body.(map[string]interface{})
		items := bodyMap["LogItems"].([]interface{})
		require.Len(t, items, 1)
		item0 := items[0].(map[string]interface{})
		valTime, hasTime := item0["Time"]
		assert.True(t, hasTime)
		assert.Nil(t, valTime)
		valContents, hasContents := item0["Contents"]
		assert.True(t, hasContents)
		assert.Nil(t, valContents)
	})

	t.Run("ProcessPutLogsBodyMalformedNestedShapesNoPanic", func(t *testing.T) {
		for _, raw := range []string{
			`{"logs":"not-a-slice","logtags":"bad"}`,
			`{"logs":["not-a-map",null,{"time":1,"contents":"bad"}],"logtags":["bad",null]}`,
		} {
			context := &OpenapiContext{HttpContext: &HttpContext{}}
			context.openapiRequest = &openapiutil.OpenApiRequest{Headers: map[string]*string{}}
			context.openapiParams = &openapiClient.Params{ReqBodyType: tea.String("json")}
			context.product = &meta.Product{Code: "sls", Version: "2020-12-30"}
			context.api = canonicalTestAPI(&testLegacyAPI{Name: "PutLogs"})

			ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
			AddFlags(ctx.Flags())
			ctx.SetUnknownFlags(cli.NewFlagSet())
			BodyFlag(ctx.Flags()).SetAssigned(true)
			BodyFlag(ctx.Flags()).SetValue(raw)

			assert.NotPanics(t, func() {
				require.NoError(t, context.ProcessBody(ctx))
			})
		}
	})

	t.Run("ProcessPutLogsBodyNoInput", func(t *testing.T) {
		httpContext := &HttpContext{}
		context := &OpenapiContext{HttpContext: httpContext}
		context.openapiRequest = &openapiutil.OpenApiRequest{
			Headers: map[string]*string{},
		}
		context.product = &meta.Product{Code: "sls", Version: "2020-12-30"}
		context.api = canonicalTestAPI(&testLegacyAPI{Name: "PutLogs"})

		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		AddFlags(ctx.Flags())
		ctx.SetUnknownFlags(cli.NewFlagSet())

		err := context.ProcessBody(ctx)
		assert.NoError(t, err)
		assert.Nil(t, context.openapiRequest.Body)
	})

	t.Run("CheckResponseForPullLogs", func(t *testing.T) {
		// Create a mock LogGroupList for testing
		logGroup := &sls.LogGroup{
			Logs: []*sls.Log{{
				Time: proto.Uint32(1234567890),
			}},
			Topic: proto.String("test-topic"),
		}

		logGroupList := &sls.LogGroupList{
			LogGroups: []*sls.LogGroup{logGroup},
		}

		// Marshal to protobuf bytes
		bodyBytes, err := proto.Marshal(logGroupList)
		assert.NoError(t, err)

		// Base64 encode for the response
		encodedBody := base64.StdEncoding.EncodeToString(bodyBytes)

		httpContext := &HttpContext{}
		context := &OpenapiContext{HttpContext: httpContext}
		context.openapiResponse = map[string]any{
			"body": encodedBody,
			"headers": map[string]any{
				"x-log-count":  "1",
				"x-log-cursor": "test-cursor",
			},
		}
		context.product = &meta.Product{Code: "sls", Version: "2020-03-31"}
		context.api = canonicalTestAPI(&testLegacyAPI{Name: "PullLogs"})

		result, _ := context.CheckResponseForPullLogs(context.openapiResponse)
		assert.NotEmpty(t, result)
	})

	t.Run("CheckResponseForPullLogsBytesAndPointerHeaders", func(t *testing.T) {
		logGroup := &sls.LogGroup{
			Logs: []*sls.Log{{
				Time: proto.Uint32(1234567890),
				Contents: []*sls.LogContent{
					{Key: proto.String("k"), Value: proto.String("v")},
				},
			}},
			Topic: proto.String("byte-topic"),
		}
		bodyBytes, err := proto.Marshal(&sls.LogGroupList{LogGroups: []*sls.LogGroup{logGroup}})
		require.NoError(t, err)

		context := &OpenapiContext{HttpContext: &HttpContext{}}
		context.openapiResponse = map[string]any{
			"body": bodyBytes,
			"headers": map[string]*string{
				"x-log-count":  tea.String("1"),
				"x-log-cursor": tea.String("next-cursor-1"),
			},
		}
		context.product = &meta.Product{Code: "sls", Version: "2020-12-30"}
		context.api = canonicalTestAPI(&testLegacyAPI{Name: "PullLogs"})

		result, err := context.CheckResponseForPullLogs(context.openapiResponse)
		require.NoError(t, err)
		assert.Contains(t, result, `"Topic":"byte-topic"`)
		assert.Contains(t, result, `"Key":"k"`)
		assert.Contains(t, result, `"Value":"v"`)
	})

	t.Run("CheckResponseForPullLogsFail", func(t *testing.T) {
		httpContext := &HttpContext{}
		context := &OpenapiContext{HttpContext: httpContext}
		context.openapiResponse = map[string]any{
			"body": 123,
			"headers": map[string]any{
				"x-log-count":  "1",
				"x-log-cursor": "test-cursor",
			},
		}
		context.product = &meta.Product{Code: "sls", Version: "2020-03-31"}
		context.api = canonicalTestAPI(&testLegacyAPI{Name: "PullLogs"})

		_, err := context.CheckResponseForPullLogs(context.openapiResponse)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid response body for pulllogs parsing, please check")
	})

	t.Run("CheckResponseForPullLogsDecodeFail", func(t *testing.T) {
		logGroup := &sls.LogGroup{
			Logs: []*sls.Log{{
				Time: proto.Uint32(1234567890),
			}},
			Topic: proto.String("test-topic"),
		}

		logGroupList := &sls.LogGroupList{
			LogGroups: []*sls.LogGroup{logGroup},
		}

		bodyBytes, err := proto.Marshal(logGroupList)
		assert.NoError(t, err)

		httpContext := &HttpContext{}
		context := &OpenapiContext{HttpContext: httpContext}
		context.openapiResponse = map[string]any{
			"body": string(bodyBytes),
			"headers": map[string]any{
				"x-log-count":  "1",
				"x-log-cursor": "test-cursor",
			},
		}
		context.product = &meta.Product{Code: "sls", Version: "2020-03-31"}
		context.api = canonicalTestAPI(&testLegacyAPI{Name: "PullLogs"})

		_, err = context.CheckResponseForPullLogs(context.openapiResponse)
		assert.Contains(t, err.Error(), "illegal base64 data")
	})

	t.Run("CheckResponseForPullLogsEmpty", func(t *testing.T) {
		httpContext := &HttpContext{}
		context := &OpenapiContext{HttpContext: httpContext}
		context.openapiResponse = map[string]any{
			"body": "",
			"headers": map[string]any{
				"x-log-count":  "1",
				"x-log-cursor": "test-cursor",
			},
		}
		context.product = &meta.Product{Code: "sls", Version: "2020-03-31"}
		context.api = canonicalTestAPI(&testLegacyAPI{Name: "PullLogs"})

		result, err := context.CheckResponseForPullLogs(context.openapiResponse)
		assert.Nil(t, err)
		assert.Equal(t, result, "")

		context.openapiResponse["body"] = []byte{}
		result, err = context.CheckResponseForPullLogs(context.openapiResponse)
		assert.Nil(t, err)
		assert.Equal(t, result, "")
	})

	t.Run("GetResponseForPullLogs", func(t *testing.T) {
		httpContext := &HttpContext{}
		context := &OpenapiContext{HttpContext: httpContext}
		context.openapiResponse = map[string]any{}
		context.product = &meta.Product{Code: "sls", Version: "2020-03-31"}
		context.api = canonicalTestAPI(&testLegacyAPI{Name: "PullLogs"})

		result, err := context.GetResponse()
		if err != nil {
			assert.Contains(t, err.Error(), "invalid response body")
		} else {
			assert.Equal(t, result, "")
		}
	})

	t.Run("GetResponseForNonPullLogs", func(t *testing.T) {
		httpContext := &HttpContext{}
		context := &OpenapiContext{HttpContext: httpContext}
		context.openapiResponse = map[string]any{
			"body": "test response",
		}
		context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
		context.api = canonicalTestAPI(&testLegacyAPI{Name: "DescribeInstances"})

		result, err := context.GetResponse()
		assert.NoError(t, err)
		assert.Equal(t, "test response", result)
	})
}

func TestNormalizePutLogsBodyInputTypes(t *testing.T) {
	out, err := normalizePutLogsBody(`{"topic":"str-topic","logs":[{"time":1,"contents":[]}]}`)
	require.NoError(t, err)
	outMap, ok := out.(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, "str-topic", outMap["Topic"])
	assert.Contains(t, outMap, "LogItems")

	_, err = normalizePutLogsBody(`{bad json`)
	require.Error(t, err)

	inMap := map[string]interface{}{
		"topic":  nil,
		"source": "127.0.0.1",
		"logs":   []interface{}{map[string]interface{}{"time": 1, "contents": []interface{}{}}},
	}
	out, err = normalizePutLogsBody(inMap)
	require.NoError(t, err)
	outMap = out.(map[string]interface{})
	assert.NotContains(t, outMap, "Topic")
	assert.Equal(t, "127.0.0.1", outMap["Source"])
	assert.Contains(t, outMap, "LogItems")

	passthrough, err := normalizePutLogsBody(123)
	require.NoError(t, err)
	assert.Equal(t, 123, passthrough)
}

func TestGetResponseHeaderString(t *testing.T) {
	assert.Equal(t, "5", getResponseHeaderString(map[string]*string{"x-log-count": tea.String("5")}, "x-log-count"))
	assert.Equal(t, "6", getResponseHeaderString(map[string]*string{"X-Log-Count": tea.String("6")}, "x-log-count"))
	assert.Equal(t, "", getResponseHeaderString(map[string]*string{"x-log-count": nil}, "x-log-count"))
	assert.Equal(t, "", getResponseHeaderString(map[string]*string{"other": tea.String("1")}, "x-log-count"))

	assert.Equal(t, "7", getResponseHeaderString(map[string]string{"x-log-count": "7"}, "x-log-count"))
	assert.Equal(t, "8", getResponseHeaderString(map[string]string{"X-Log-Count": "8"}, "x-log-count"))
	assert.Equal(t, "", getResponseHeaderString(map[string]string{"other": "1"}, "x-log-count"))

	assert.Equal(t, "9", getResponseHeaderString(map[string]any{"x-log-count": "9"}, "x-log-count"))
	assert.Equal(t, "10", getResponseHeaderString(map[string]any{"X-Log-Count": 10}, "x-log-count"))
	assert.Equal(t, "", getResponseHeaderString(map[string]any{"x-log-count": nil}, "x-log-count"))
	assert.Equal(t, "", getResponseHeaderString(nil, "x-log-count"))
}

func TestProcessPutLogsBodyDataFail(t *testing.T) {
	cases := []struct {
		name     string
		jsonData string
	}{
		{
			name: "SyntaxError",
			jsonData: `{
				"Logs": [
					{
						"Time",
						"Contents": [
							{ "Key": "method", "Value": "POST" },
							{ "Key": "path", "Value": "/api/login" }
						]
					}
				]
			}`,
		},
		{name: "JSONNull", jsonData: `null`},
		{name: "JSONArray", jsonData: `[]`},
		{name: "TrailingContent", jsonData: `{"Logs":[]} extra`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			httpContext := &HttpContext{}
			context := &OpenapiContext{HttpContext: httpContext}
			context.openapiRequest = &openapiutil.OpenApiRequest{
				Headers: map[string]*string{},
			}
			context.openapiParams = &openapiClient.Params{}
			context.product = &meta.Product{Code: "sls", Version: "2020-12-30"}
			context.api = canonicalTestAPI(&testLegacyAPI{Name: "PutLogs"})

			ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
			AddFlags(ctx.Flags())
			ctx.SetUnknownFlags(cli.NewFlagSet())
			BodyFlag(ctx.Flags()).SetAssigned(true)
			BodyFlag(ctx.Flags()).SetValue(tc.jsonData)

			err := context.ProcessBody(ctx)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "parse json failed")
		})
	}
}

func TestProcessPutLogsBodyFile(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		Headers: map[string]*string{},
	}
	context.openapiParams = &openapiClient.Params{ReqBodyType: tea.String("json")}
	context.product = &meta.Product{Code: "sls", Version: "2020-12-30"}
	context.api = canonicalTestAPI(&testLegacyAPI{Name: "PutLogs"})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	AddFlags(ctx.Flags())
	ctx.SetUnknownFlags(cli.NewFlagSet())
	BodyFileFlag(ctx.Flags()).SetAssigned(true)
	BodyFileFlag(ctx.Flags()).SetValue("../integration/logexample.json")

	err := context.ProcessBody(ctx)
	require.NoError(t, err)
	bodyMap, ok := context.openapiRequest.Body.(map[string]interface{})
	require.True(t, ok)
	_, hasLegacyLogs := bodyMap["Logs"]
	assert.False(t, hasLegacyLogs)
	assert.Contains(t, bodyMap, "LogItems")
	assert.Equal(t, "cli-logs", bodyMap["Topic"])

	missing := filepath.Join(t.TempDir(), "missing.json")
	BodyFileFlag(ctx.Flags()).SetValue(missing)
	err = context.ProcessBody(ctx)
	var invalidBodyFile *InvalidBodyFileError
	assert.ErrorAs(t, err, &invalidBodyFile)
	assert.Equal(t, missing, invalidBodyFile.Path)
}

func TestSlsPutLogsEndToEndWithGateway(t *testing.T) {
	putLogsAPI := canonicalTestAPI(&testLegacyAPI{
		Name:        "PutLogs",
		Method:      "POST",
		Protocol:    "HTTPS",
		PathPattern: "/logstores/[logstore]/shards/lb",
		Product:     &meta.Product{Code: "sls", Version: "2020-12-30", ApiStyle: "restful"},
		Parameters: []testLegacyParameter{
			{Name: "project", Position: "Host", Required: true},
			{Name: "logstore", Position: "Path", Required: true},
			{Name: "x-log-compresstype", Position: "Header", Required: true},
		},
	})
	product := &meta.Product{Code: "sls", Version: "2020-12-30", ApiStyle: "restful"}

	runPutLogs := func(t *testing.T, bodyFlag, bodyFile string, extraHeaders []string, sigVersion string) (*http.Request, []byte) {
		t.Helper()
		profile := &config.Profile{
			Mode:             config.AK,
			AccessKeyId:      "test-ak",
			AccessKeySecret:  "test-sk",
			RegionId:         "cn-hangzhou",
			SignatureVersion: sigVersion,
		}
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		AddFlags(ctx.Flags())
		config.AddFlags(ctx.Flags())
		ctx.SetUnknownFlags(cli.NewFlagSet())
		for _, kv := range [][2]string{{"project", "my-project"}, {"logstore", "my-store"}} {
			f, err := ctx.UnknownFlags().AddByName(kv[0])
			require.NoError(t, err)
			f.SetAssigned(true)
			f.SetValue(kv[1])
		}
		if bodyFlag != "" {
			BodyFlag(ctx.Flags()).SetAssigned(true)
			BodyFlag(ctx.Flags()).SetValue(bodyFlag)
		}
		if bodyFile != "" {
			BodyFileFlag(ctx.Flags()).SetAssigned(true)
			BodyFileFlag(ctx.Flags()).SetValue(bodyFile)
		}
		if len(extraHeaders) > 0 {
			HeaderFlag(ctx.Flags()).SetAssigned(true)
			HeaderFlag(ctx.Flags()).SetValues(extraHeaders)
		}

		hc := NewHttpContext(profile)
		require.NoError(t, hc.Init(ctx, product))

		var capturedReq *http.Request
		var capturedBody []byte
		hc.openapiClient.HttpClient = boundaryHTTPClient{RoundTripper: boundaryTransport(func(req *http.Request) (*http.Response, error) {
			capturedReq = req
			var err error
			capturedBody, err = io.ReadAll(req.Body)
			require.NoError(t, err)
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"x-log-requestid": []string{"req-123"}},
				Body:       io.NopCloser(strings.NewReader("")),
			}, nil
		})}

		oc := &OpenapiContext{
			HttpContext: hc,
			method:      "POST",
			path:        "/logstores/[logstore]/shards/lb",
			api:         putLogsAPI,
		}
		require.NoError(t, oc.Prepare(ctx))
		require.NoError(t, oc.Call())
		out, err := oc.GetResponse()
		require.NoError(t, err)
		assert.Empty(t, out)
		require.NotNil(t, capturedReq)
		return capturedReq, capturedBody
	}

	decodeZstdProtobuf := func(t *testing.T, compressed []byte, rawSizeHeader string) *sls.LogGroup {
		t.Helper()
		dec, err := zstd.NewReader(nil)
		require.NoError(t, err)
		defer dec.Close()
		rawPB, err := dec.DecodeAll(compressed, nil)
		require.NoError(t, err)
		rawSize, err := strconv.Atoi(rawSizeHeader)
		require.NoError(t, err)
		assert.Equal(t, rawSize, len(rawPB))
		var lg sls.LogGroup
		require.NoError(t, proto.Unmarshal(rawPB, &lg))
		return &lg
	}

	// tea writes lowercase header keys directly into http.Request.Header without
	// MIME canonicalization, so read raw map entries before falling back to Get.
	rawHeader := func(h http.Header, key string) string {
		if vals := h[key]; len(vals) > 0 {
			return vals[0]
		}
		return h.Get(key)
	}

	t.Run("LegacyLogsKeyDefaultCompression", func(t *testing.T) {
		body := `{"Topic":"web-logs","Source":"10.0.0.1","LogTags":[{"Key":"env","Value":"prod"}],"Logs":[{"Time":1712345678,"TimeNs":999,"Contents":[{"Key":"method","Value":"POST"}]}]}`
		req, wireBody := runPutLogs(t, body, "", nil, "")
		assert.Equal(t, "my-project.cn-hangzhou.log.aliyuncs.com", rawHeader(req.Header, "Host"))
		assert.Equal(t, "/logstores/my-store/shards/lb", req.URL.Path)
		assert.Equal(t, "application/x-protobuf", rawHeader(req.Header, "content-type"))
		assert.Equal(t, "zstd", rawHeader(req.Header, "x-log-compresstype"))

		lg := decodeZstdProtobuf(t, wireBody, rawHeader(req.Header, "x-log-bodyrawsize"))
		assert.Equal(t, "web-logs", lg.GetTopic())
		assert.Equal(t, "10.0.0.1", lg.GetSource())
		require.Len(t, lg.LogTags, 1)
		assert.Equal(t, "env", lg.LogTags[0].GetKey())
		assert.Equal(t, "prod", lg.LogTags[0].GetValue())
		require.Len(t, lg.Logs, 1)
		assert.Equal(t, uint32(1712345678), lg.Logs[0].GetTime())
		require.NotNil(t, lg.Logs[0].TimeNs)
		assert.Equal(t, uint32(999), lg.Logs[0].GetTimeNs())
		assert.Empty(t, lg.Logs[0].XXX_unrecognized)
		require.Len(t, lg.Logs[0].Contents, 1)
		assert.Equal(t, "method", lg.Logs[0].Contents[0].GetKey())
		assert.Equal(t, "POST", lg.Logs[0].Contents[0].GetValue())
	})

	t.Run("CanonicalLogItemsKeyWithSignatureV4", func(t *testing.T) {
		body := `{"Topic":"v4-logs","LogItems":[{"Time":1760361897,"Contents":[{"Key":"k","Value":"v"}]}]}`
		req, wireBody := runPutLogs(t, body, "", nil, config.SignatureVersionV4)
		assert.Equal(t, "application/x-protobuf", rawHeader(req.Header, "content-type"))
		assert.Equal(t, "zstd", rawHeader(req.Header, "x-log-compresstype"))
		assert.True(t, strings.HasPrefix(rawHeader(req.Header, "authorization"), "SLS4-HMAC-SHA256 "))

		lg := decodeZstdProtobuf(t, wireBody, rawHeader(req.Header, "x-log-bodyrawsize"))
		assert.Equal(t, "v4-logs", lg.GetTopic())
		require.Len(t, lg.Logs, 1)
		assert.Equal(t, uint32(1760361897), lg.Logs[0].GetTime())
		assert.Equal(t, "k", lg.Logs[0].Contents[0].GetKey())
		assert.Equal(t, "v", lg.Logs[0].Contents[0].GetValue())
	})

	t.Run("BodyFileExample", func(t *testing.T) {
		req, wireBody := runPutLogs(t, "", "../integration/logexample.json", nil, "")
		assert.Equal(t, "application/x-protobuf", rawHeader(req.Header, "content-type"))
		assert.Equal(t, "zstd", rawHeader(req.Header, "x-log-compresstype"))

		lg := decodeZstdProtobuf(t, wireBody, rawHeader(req.Header, "x-log-bodyrawsize"))
		assert.Equal(t, "cli-logs", lg.GetTopic())
		assert.Equal(t, "333.333.333.333", lg.GetSource())
		require.Len(t, lg.Logs, 1)
		assert.Equal(t, uint32(1760361897), lg.Logs[0].GetTime())
		require.Len(t, lg.Logs[0].Contents, 2)
	})

	t.Run("ExplicitLZ4CompressTypeHeader", func(t *testing.T) {
		body := `{"Logs":[{"Time":1760361897,"Contents":[{"Key":"k","Value":"v"}]}]}`
		req, wireBody := runPutLogs(t, body, "", []string{"x-log-compresstype=lz4"}, "")
		assert.Equal(t, "application/x-protobuf", rawHeader(req.Header, "content-type"))
		assert.Equal(t, "lz4", rawHeader(req.Header, "x-log-compresstype"))
		assert.NotEmpty(t, wireBody)
		rawSize, err := strconv.Atoi(rawHeader(req.Header, "x-log-bodyrawsize"))
		require.NoError(t, err)
		assert.Greater(t, rawSize, 0)
	})

	t.Run("LowercaseAllFieldsEndToEnd", func(t *testing.T) {
		body := `{"topic":"lower-topic","source":"10.2.3.4","logtags":[{"key":"env","value":"stg"}],"logs":[{"time":1712345678,"timens":999,"contents":[{"key":"k","value":"v"}]}]}`
		req, wireBody := runPutLogs(t, body, "", nil, "")
		assert.Equal(t, "application/x-protobuf", rawHeader(req.Header, "content-type"))
		assert.Equal(t, "zstd", rawHeader(req.Header, "x-log-compresstype"))

		lg := decodeZstdProtobuf(t, wireBody, rawHeader(req.Header, "x-log-bodyrawsize"))
		assert.Equal(t, "lower-topic", lg.GetTopic())
		assert.Equal(t, "10.2.3.4", lg.GetSource())
		require.Len(t, lg.LogTags, 1)
		assert.Equal(t, "env", lg.LogTags[0].GetKey())
		assert.Equal(t, "stg", lg.LogTags[0].GetValue())
		require.Len(t, lg.Logs, 1)
		assert.Equal(t, uint32(1712345678), lg.Logs[0].GetTime())
		require.NotNil(t, lg.Logs[0].TimeNs)
		assert.Equal(t, uint32(999), lg.Logs[0].GetTimeNs())
		assert.Empty(t, lg.Logs[0].XXX_unrecognized)
		require.Len(t, lg.Logs[0].Contents, 1)
		assert.Equal(t, "k", lg.Logs[0].Contents[0].GetKey())
		assert.Equal(t, "v", lg.Logs[0].Contents[0].GetValue())
	})

	t.Run("NullOptionalFieldsEndToEnd", func(t *testing.T) {
		body := `{"topic":null,"Source":null,"logtags":null,"logs":[{"time":1760361897,"timeNs":null,"contents":[{"key":"k","value":"v"}]}]}`
		req, wireBody := runPutLogs(t, body, "", nil, "")
		assert.Equal(t, "application/x-protobuf", rawHeader(req.Header, "content-type"))
		assert.Equal(t, "zstd", rawHeader(req.Header, "x-log-compresstype"))

		lg := decodeZstdProtobuf(t, wireBody, rawHeader(req.Header, "x-log-bodyrawsize"))
		assert.Nil(t, lg.Topic)
		assert.Nil(t, lg.Source)
		assert.Empty(t, lg.LogTags)
		require.Len(t, lg.Logs, 1)
		assert.Equal(t, uint32(1760361897), lg.Logs[0].GetTime())
		assert.Nil(t, lg.Logs[0].TimeNs)
		require.Len(t, lg.Logs[0].Contents, 1)
		assert.Equal(t, "k", lg.Logs[0].Contents[0].GetKey())
		assert.Equal(t, "v", lg.Logs[0].Contents[0].GetValue())
	})

	t.Run("NullRequiredFieldErrorsInGateway", func(t *testing.T) {
		cases := []struct {
			name    string
			body    string
			wantErr string
		}{
			{
				name:    "NullTime",
				body:    `{"logs":[{"time":null,"contents":[{"key":"k","value":"v"}]}]}`,
				wantErr: "value of Time is not a number",
			},
			{
				name:    "NullContents",
				body:    `{"logs":[{"time":1760361897,"contents":null}]}`,
				wantErr: "logContents is not a slice",
			},
			{
				name:    "NullLogItems",
				body:    `{"logItems":null}`,
				wantErr: "LogItems field is not a slice",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				profile := &config.Profile{
					Mode:            config.AK,
					AccessKeyId:     "test-ak",
					AccessKeySecret: "test-sk",
					RegionId:        "cn-hangzhou",
				}
				ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
				AddFlags(ctx.Flags())
				config.AddFlags(ctx.Flags())
				ctx.SetUnknownFlags(cli.NewFlagSet())
				for _, kv := range [][2]string{{"project", "my-project"}, {"logstore", "my-store"}} {
					f, err := ctx.UnknownFlags().AddByName(kv[0])
					require.NoError(t, err)
					f.SetAssigned(true)
					f.SetValue(kv[1])
				}
				BodyFlag(ctx.Flags()).SetAssigned(true)
				BodyFlag(ctx.Flags()).SetValue(tc.body)

				hc := NewHttpContext(profile)
				require.NoError(t, hc.Init(ctx, product))
				hc.openapiClient.HttpClient = boundaryHTTPClient{RoundTripper: boundaryTransport(func(req *http.Request) (*http.Response, error) {
					t.Fatalf("unexpected HTTP request sent for invalid body: %s", tc.body)
					return nil, nil
				})}

				oc := &OpenapiContext{
					HttpContext: hc,
					method:      "POST",
					path:        "/logstores/[logstore]/shards/lb",
					api:         putLogsAPI,
				}
				require.NoError(t, oc.Prepare(ctx))
				err := oc.Call()
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErr)
			})
		}
	})

	t.Run("ExplicitEmptyCompressTypeUncompressed", func(t *testing.T) {
		body := `{"logs":[{"time":1760361897,"contents":[{"key":"mode","value":"raw"}]}]}`
		req, wireBody := runPutLogs(t, body, "", []string{"x-log-compresstype="}, "")
		assert.Equal(t, "application/x-protobuf", rawHeader(req.Header, "content-type"))
		assert.Equal(t, "", rawHeader(req.Header, "x-log-compresstype"))
		assert.Equal(t, strconv.Itoa(len(wireBody)), rawHeader(req.Header, "x-log-bodyrawsize"))

		var lg sls.LogGroup
		require.NoError(t, proto.Unmarshal(wireBody, &lg))
		require.Len(t, lg.Logs, 1)
		assert.Equal(t, uint32(1760361897), lg.Logs[0].GetTime())
		assert.Equal(t, "mode", lg.Logs[0].Contents[0].GetKey())
		assert.Equal(t, "raw", lg.Logs[0].Contents[0].GetValue())
	})
}

func TestSlsOtherApiUnchangedWithGateway(t *testing.T) {
	product := &meta.Product{Code: "sls", Version: "2020-12-30", ApiStyle: "restful"}
	createProjectAPI := canonicalTestAPI(&testLegacyAPI{
		Name:        "CreateProject",
		Method:      "POST",
		Protocol:    "HTTPS",
		PathPattern: "/",
		Product:     product,
	})
	profile := &config.Profile{
		Mode:            config.AK,
		AccessKeyId:     "test-ak",
		AccessKeySecret: "test-sk",
		RegionId:        "cn-hangzhou",
	}
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	AddFlags(ctx.Flags())
	config.AddFlags(ctx.Flags())
	ctx.SetUnknownFlags(cli.NewFlagSet())
	rawJSON := `{"description":"test","projectName":"demo-proj"}`
	BodyFlag(ctx.Flags()).SetAssigned(true)
	BodyFlag(ctx.Flags()).SetValue(rawJSON)

	hc := NewHttpContext(profile)
	require.NoError(t, hc.Init(ctx, product))

	var capturedReq *http.Request
	var capturedBody []byte
	hc.openapiClient.HttpClient = boundaryHTTPClient{RoundTripper: boundaryTransport(func(req *http.Request) (*http.Response, error) {
		capturedReq = req
		var err error
		capturedBody, err = io.ReadAll(req.Body)
		require.NoError(t, err)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	})}

	oc := &OpenapiContext{HttpContext: hc, method: "POST", path: "/", api: createProjectAPI}
	require.NoError(t, oc.Prepare(ctx))
	// Non-PutLogs SLS API keeps raw []byte body from --body.
	assert.Equal(t, []byte(rawJSON), oc.openapiRequest.Body)
	require.NoError(t, oc.Call())
	require.NotNil(t, capturedReq)
	assert.Equal(t, []string{"application/json"}, capturedReq.Header["content-type"])
	assert.Empty(t, capturedReq.Header["x-log-compresstype"])
	assert.Equal(t, rawJSON, string(capturedBody))
}

func TestSlsPullLogsEndToEndWithGateway(t *testing.T) {
	product := &meta.Product{Code: "sls", Version: "2020-12-30", ApiStyle: "restful"}
	pullLogsAPI := canonicalTestAPI(&testLegacyAPI{
		Name:        "PullLogs",
		Method:      "GET",
		Protocol:    "HTTPS",
		PathPattern: "/logstores/[logStore]/shards/[shardId]?type=log",
		Product:     product,
		Parameters: []testLegacyParameter{
			{Name: "project", Position: "Host", Required: true},
			{Name: "logStore", Position: "Path", Required: true},
			{Name: "shardId", Position: "Path", Required: true},
			{Name: "cursor", Position: "Query", Required: true},
			{Name: "count", Position: "Query", Required: true},
		},
	})
	profile := &config.Profile{
		Mode:            config.AK,
		AccessKeyId:     "test-ak",
		AccessKeySecret: "test-sk",
		RegionId:        "cn-hangzhou",
	}
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	AddFlags(ctx.Flags())
	config.AddFlags(ctx.Flags())
	ctx.SetUnknownFlags(cli.NewFlagSet())
	for _, kv := range [][2]string{
		{"project", "my-project"},
		{"logStore", "my-store"},
		{"shardId", "0"},
		{"cursor", "cur-0"},
		{"count", "10"},
	} {
		f, err := ctx.UnknownFlags().AddByName(kv[0])
		require.NoError(t, err)
		f.SetAssigned(true)
		f.SetValue(kv[1])
	}

	rawPB, err := proto.Marshal(&sls.LogGroupList{
		LogGroups: []*sls.LogGroup{
			{
				Topic:  proto.String("pulled-topic"),
				Source: proto.String("10.0.0.2"),
				Logs: []*sls.Log{
					{
						Time:   proto.Uint32(1760361897),
						TimeNs: proto.Uint32(123456),
						Contents: []*sls.LogContent{
							{Key: proto.String("msg"), Value: proto.String("hello")},
						},
					},
				},
			},
		},
	})
	require.NoError(t, err)
	enc, err := zstd.NewWriter(nil)
	require.NoError(t, err)
	defer enc.Close()
	compressedPB := enc.EncodeAll(rawPB, nil)

	hc := NewHttpContext(profile)
	require.NoError(t, hc.Init(ctx, product))
	hc.openapiClient.HttpClient = boundaryHTTPClient{RoundTripper: boundaryTransport(func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, []string{"lz4"}, req.Header["Accept-Encoding"])
		assert.Equal(t, []string{"application/x-protobuf"}, req.Header["accept"])
		return &http.Response{
			StatusCode: http.StatusOK,
			Header: http.Header{
				"Content-Type":       []string{"application/x-protobuf"},
				"X-Log-Compresstype": []string{"zstd"},
				"X-Log-Bodyrawsize":  []string{strconv.Itoa(len(rawPB))},
				"X-Log-Count":        []string{"1"},
				"X-Log-Cursor":       []string{"cur-1"},
			},
			Body: io.NopCloser(bytes.NewReader(compressedPB)),
		}, nil
	})}

	oc := &OpenapiContext{
		HttpContext: hc,
		method:      "GET",
		path:        "/logstores/[logStore]/shards/[shardId]?type=log",
		api:         pullLogsAPI,
	}
	require.NoError(t, oc.Prepare(ctx))
	require.NoError(t, oc.Call())
	out, err := oc.GetResponse()
	require.NoError(t, err)

	var decoded sls.LogGroupList
	require.NoError(t, json.Unmarshal([]byte(out), &decoded))
	require.Len(t, decoded.LogGroups, 1)
	assert.Equal(t, "pulled-topic", decoded.LogGroups[0].GetTopic())
	assert.Equal(t, "10.0.0.2", decoded.LogGroups[0].GetSource())
	require.Len(t, decoded.LogGroups[0].Logs, 1)
	assert.Equal(t, uint32(1760361897), decoded.LogGroups[0].Logs[0].GetTime())
	require.NotNil(t, decoded.LogGroups[0].Logs[0].TimeNs)
	assert.Equal(t, uint32(123456), decoded.LogGroups[0].Logs[0].GetTimeNs())
	assert.Equal(t, "msg", decoded.LogGroups[0].Logs[0].Contents[0].GetKey())
	assert.Equal(t, "hello", decoded.LogGroups[0].Logs[0].Contents[0].GetValue())
}

func TestSlsGetLogsV2EndToEndWithGateway(t *testing.T) {
	product := &meta.Product{Code: "sls", Version: "2020-12-30", ApiStyle: "restful"}
	getLogsV2API := canonicalTestAPI(&testLegacyAPI{
		Name:        "GetLogsV2",
		Method:      "POST",
		Protocol:    "HTTPS",
		PathPattern: "/logstores/[logstore]/logs",
		Product:     product,
		Parameters: []testLegacyParameter{
			{Name: "project", Position: "Host", Required: true},
			{Name: "logstore", Position: "Path", Required: true},
		},
	})
	rawRespJSON := []byte(`{"data":[{"__time__":"1760361897","case":"ok"}],"meta":{"count":1,"progress":"Complete"}}`)
	enc, err := zstd.NewWriter(nil)
	require.NoError(t, err)
	defer enc.Close()
	compressedResp := enc.EncodeAll(rawRespJSON, nil)

	profile := &config.Profile{
		Mode:            config.AK,
		AccessKeyId:     "test-ak",
		AccessKeySecret: "test-sk",
		RegionId:        "cn-hangzhou",
	}
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	AddFlags(ctx.Flags())
	config.AddFlags(ctx.Flags())
	ctx.SetUnknownFlags(cli.NewFlagSet())
	for _, kv := range [][2]string{{"project", "my-project"}, {"logstore", "my-store"}} {
		f, err := ctx.UnknownFlags().AddByName(kv[0])
		require.NoError(t, err)
		f.SetAssigned(true)
		f.SetValue(kv[1])
	}
	reqBody := `{"from":1760361800,"to":1760361900,"line":10}`
	BodyFlag(ctx.Flags()).SetAssigned(true)
	BodyFlag(ctx.Flags()).SetValue(reqBody)

	hc := NewHttpContext(profile)
	require.NoError(t, hc.Init(ctx, product))
	hc.openapiClient.HttpClient = boundaryHTTPClient{RoundTripper: boundaryTransport(func(req *http.Request) (*http.Response, error) {
		// slsgateway.NewClient() enables automatic zstd negotiation for GetLogsV2.
		assert.Equal(t, []string{"zstd"}, req.Header["Accept-Encoding"])
		assert.Equal(t, []string{"application/json"}, req.Header["content-type"])
		body, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		assert.Equal(t, reqBody, string(body))
		return &http.Response{
			StatusCode: http.StatusOK,
			Header: http.Header{
				"Content-Type":       []string{"application/json"},
				"X-Log-Compresstype": []string{"zstd"},
				"X-Log-Bodyrawsize":  []string{strconv.Itoa(len(rawRespJSON))},
			},
			Body: io.NopCloser(bytes.NewReader(compressedResp)),
		}, nil
	})}

	oc := &OpenapiContext{
		HttpContext: hc,
		method:      "POST",
		path:        "/logstores/[logstore]/logs",
		api:         getLogsV2API,
	}
	require.NoError(t, oc.Prepare(ctx))
	require.NoError(t, oc.Call())
	out, err := oc.GetResponse()
	require.NoError(t, err)

	var decoded map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &decoded))
	metaMap := decoded["meta"].(map[string]any)
	assert.Equal(t, float64(1), metaMap["count"])
	rows := decoded["data"].([]any)
	require.Len(t, rows, 1)
	assert.Equal(t, "ok", rows[0].(map[string]any)["case"])
}

func TestProcessRegularBodyFile(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		Headers: map[string]*string{},
	}
	context.openapiParams = &openapiClient.Params{}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{Name: "TestApi"})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	AddFlags(ctx.Flags())
	ctx.SetUnknownFlags(cli.NewFlagSet())
	BodyFileFlag(ctx.Flags()).SetAssigned(true)
	BodyFileFlag(ctx.Flags()).SetValue("../integration/logexample.json")

	err := context.ProcessBody(ctx)
	assert.Nil(t, err)

	missing := filepath.Join(t.TempDir(), "missing.json")
	BodyFileFlag(ctx.Flags()).SetValue(missing)
	err = context.ProcessBody(ctx)
	var invalidBodyFile *InvalidBodyFileError
	assert.ErrorAs(t, err, &invalidBodyFile)
	assert.Equal(t, missing, invalidBodyFile.Path)
}

func TestRequestProcessors(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		Query:   map[string]*string{},
		Headers: map[string]*string{},
		HostMap: map[string]*string{},
	}
	context.openapiParams = &openapiClient.Params{}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "TestParam",
				Position: "Query",
				Required: true,
			},
		},
	})
	context.method = "GET"
	context.path = "/instances"

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	ctx.UnknownFlags().AddByName("TestParam")
	ctx.UnknownFlags().Get("TestParam").SetAssigned(true)
	ctx.UnknownFlags().Get("TestParam").SetValue("test_value")
	err := context.RequestProcessors(ctx)
	assert.NoError(t, err)
}

func TestRequestProcessorsFail(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		Query:   map[string]*string{},
		Headers: map[string]*string{},
		HostMap: map[string]*string{},
	}
	context.openapiParams = &openapiClient.Params{}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "TestParam",
				Position: "Query",
				Required: true,
			},
		},
	})
	context.method = "GET"
	context.path = "/instances"

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	ctx.UnknownFlags().AddByName("TestParam")
	ctx.UnknownFlags().Get("TestParam").SetAssigned(true)
	err := context.RequestProcessors(ctx)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "required parameter missing")
}

func TestPrepare(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		Query:   map[string]*string{},
		Headers: map[string]*string{},
		HostMap: map[string]*string{},
	}
	context.openapiParams = &openapiClient.Params{}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:     "DescribeInstances",
		Product:  &meta.Product{Version: "2014-05-26"},
		Protocol: "HTTPS",
	})
	context.method = "GET"
	context.path = "/instances"

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	err := context.Prepare(ctx)
	assert.NoError(t, err)
	assert.Equal(t, "DescribeInstances", *context.openapiParams.Action)
	assert.Equal(t, "2014-05-26", *context.openapiParams.Version)
	assert.Equal(t, "GET", *context.openapiParams.Method)
	assert.Equal(t, "https", *context.openapiParams.Protocol)
}

func TestPrepareNoApi(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext, method: "GET", path: "/instances", api: nil}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		Query:   map[string]*string{},
		Headers: map[string]*string{},
		HostMap: map[string]*string{},
	}
	context.openapiParams = &openapiClient.Params{}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	err := context.Prepare(ctx)
	assert.Equal(t, err.Error(), "api not found, should not happen")
}

func TestPrepareMissingArg(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext, method: "GET", path: "/instances", api: nil}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		Query:   map[string]*string{},
		Headers: map[string]*string{},
		HostMap: map[string]*string{},
	}
	context.openapiParams = &openapiClient.Params{}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:     "DescribeInstances",
		Product:  &meta.Product{Version: "2014-05-26"},
		Protocol: "HTTPS",
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	err := context.Prepare(ctx)
	assert.Equal(t, err.Error(), "no parameters provided, please check")
}

func TestPrepareSecureFlag(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext, method: "GET", path: "/instances", api: nil}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		Query:   map[string]*string{},
		Headers: map[string]*string{},
		HostMap: map[string]*string{},
	}
	context.openapiParams = &openapiClient.Params{}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:     "DescribeInstances",
		Product:  &meta.Product{Version: "2014-05-26"},
		Protocol: "HTTPS",
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	secureFlag := NewSecureFlag()
	secureFlag.SetAssigned(true)
	ctx.Flags().Add(secureFlag)
	err := context.Prepare(ctx)
	assert.Equal(t, err.Error(), "no parameters provided, please check")
}

func TestPrepareInSecureFlag(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext, method: "GET", path: "/instances", api: nil}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		Query:   map[string]*string{},
		Headers: map[string]*string{},
		HostMap: map[string]*string{},
	}
	context.openapiParams = &openapiClient.Params{}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:     "DescribeInstances",
		Product:  &meta.Product{Version: "2014-05-26"},
		Protocol: "HTTPS",
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	inSecureFlag := NewInsecureFlag()
	inSecureFlag.SetAssigned(true)
	ctx.Flags().Add(inSecureFlag)
	err := context.Prepare(ctx)
	assert.Equal(t, err.Error(), "no parameters provided, please check")
}

func TestProcessHeadersPreservesLowercaseHeaderBranch(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		Headers: map[string]*string{},
	}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "TestHeader",
				Position: "header",
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	ctx.UnknownFlags().AddByName("TestHeader")
	ctx.UnknownFlags().Get("TestHeader").SetAssigned(true)
	ctx.UnknownFlags().Get("TestHeader").SetValue("test-value")

	err := context.ProcessHeaders(ctx)
	assert.NoError(t, err)
	_, ok := context.openapiRequest.Headers["TestHeader"]
	assert.False(t, ok)
}

func TestProcessHeadersWithInvalidParameter(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		Headers: map[string]*string{},
	}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "TestHeader",
				Position: "header",
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	ctx.UnknownFlags().AddByName("InvalidHeader")
	ctx.UnknownFlags().Get("InvalidHeader").SetAssigned(true)
	ctx.UnknownFlags().Get("InvalidHeader").SetValue("test-value")

	err := context.ProcessHeaders(ctx)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "is not a valid parameter")
}

func TestProcessHeadersWithRequiredParameterMissing(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		Headers: map[string]*string{},
	}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "TestHeader",
				Position: "header",
				Required: true,
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	ctx.UnknownFlags().AddByName("TestHeader")
	// Not assigning a value to simulate missing required parameter

	err := context.ProcessHeaders(ctx)
	assert.NoError(t, err)
}

func TestProcessQueryWithInvalidParameter(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		Query: map[string]*string{},
	}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "TestQueryParam",
				Position: "Query",
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	ctx.UnknownFlags().AddByName("aaa")
	ctx.UnknownFlags().Get("aaa").SetAssigned(true)
	ctx.UnknownFlags().Get("aaa").SetValue("test-value")

	err := context.ProcessQuery(ctx)
	assert.Contains(t, err.Error(), `"--aaa" is not a valid parameter or flag`)
}

func TestProcessQueryMissingParameter(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		Query: map[string]*string{},
	}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "TestQueryParam",
				Position: "Query",
				Required: true,
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	ctx.UnknownFlags().AddByName("TestQueryParam")
	ctx.UnknownFlags().Get("TestQueryParam").SetAssigned(true)

	err := context.ProcessQuery(ctx)
	assert.Contains(t, err.Error(), "required parameter missing")
}

func TestProcessQueryWithValidParameter(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		Query: map[string]*string{},
	}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "TestQueryParam",
				Position: "Query",
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	ctx.UnknownFlags().AddByName("TestQueryParam")
	ctx.UnknownFlags().Get("TestQueryParam").SetAssigned(true)
	ctx.UnknownFlags().Get("TestQueryParam").SetValue("test-value")

	err := context.ProcessQuery(ctx)
	assert.NoError(t, err)
	assert.Equal(t, "test-value", *context.openapiRequest.Query["TestQueryParam"])
}

func TestProcessQueryWithOtherParameter(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		Query: map[string]*string{},
	}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "TestQueryParam",
				Position: "Query",
			},
			{
				Name:     "aaa",
				Position: "Path",
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	ctx.UnknownFlags().AddByName("aaa")
	ctx.UnknownFlags().Get("aaa").SetAssigned(true)
	ctx.UnknownFlags().Get("aaa").SetValue("test-value")

	err := context.ProcessQuery(ctx)
	assert.Nil(t, err)
}

func TestProcessHostWithValidParameter(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		HostMap: map[string]*string{},
	}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "TestHost",
				Position: "Host",
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	ctx.UnknownFlags().AddByName("TestHost")
	ctx.UnknownFlags().Get("TestHost").SetAssigned(true)
	ctx.UnknownFlags().Get("TestHost").SetValue("test-host.aliyuncs.com")

	err := context.ProcessHost(ctx)
	assert.NoError(t, err)
	assert.Equal(t, "test-host.aliyuncs.com", *context.openapiRequest.HostMap["testhost"])
}

func TestProcessHostWithInvalidParameter(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		HostMap: map[string]*string{},
	}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "TestHost",
				Position: "Host",
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	ctx.UnknownFlags().AddByName("aaa")
	ctx.UnknownFlags().Get("aaa").SetAssigned(true)
	err := context.ProcessHost(ctx)
	assert.Contains(t, err.Error(), `"--aaa" is not a valid parameter or flag`)
}

func TestProcessHostMissingRequiredParameter(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		HostMap: map[string]*string{},
	}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "TestHost",
				Position: "Host",
				Required: true,
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	ctx.UnknownFlags().AddByName("TestHost")
	ctx.UnknownFlags().Get("TestHost").SetAssigned(true)
	err := context.ProcessHost(ctx)
	assert.Contains(t, err.Error(), "required parameter missing")
}

func TestProcessHostMissingRequiredParameterNotProvided(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		HostMap: map[string]*string{},
	}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "TestHost",
				Position: "Host",
				Required: true,
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	// 不传入 TestHost 参数，应该报错
	err := context.ProcessHost(ctx)
	assert.NoError(t, err) // ProcessHost 不再立即报错
	// 统一检查时应该报错
	err = context.checkRequiredParameters(ctx)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "required parameters missing")
	assert.Contains(t, err.Error(), "host parameter --TestHost")
}

func TestProcessHostMultipleRequiredParametersMissing(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		HostMap: map[string]*string{},
	}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "Host1",
				Position: "Host",
				Required: true,
			},
			{
				Name:     "Host2",
				Position: "Host",
				Required: true,
			},
			{
				Name:     "Host3",
				Position: "Host",
				Required: false, // 非必需参数
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	// 只传入 Host1，缺少 Host2
	ctx.UnknownFlags().AddByName("Host1")
	ctx.UnknownFlags().Get("Host1").SetAssigned(true)
	ctx.UnknownFlags().Get("Host1").SetValue("host1.example.com")

	err := context.ProcessHost(ctx)
	assert.NoError(t, err) // ProcessHost 不再立即报错
	// 统一检查时应该报错
	err = context.checkRequiredParameters(ctx)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "required parameters missing")
	assert.Contains(t, err.Error(), "host parameter --Host2")
	// Host1 不应该在错误信息中（因为已经提供了）
	assert.NotContains(t, err.Error(), "host parameter --Host1")
}

func TestProcessHostAllRequiredParametersProvided(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		HostMap: map[string]*string{},
	}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "Host1",
				Position: "Host",
				Required: true,
			},
			{
				Name:     "Host2",
				Position: "Host",
				Required: true,
			},
			{
				Name:     "Host3",
				Position: "Host",
				Required: false,
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	// 传入所有 required 参数
	ctx.UnknownFlags().AddByName("Host1")
	ctx.UnknownFlags().Get("Host1").SetAssigned(true)
	ctx.UnknownFlags().Get("Host1").SetValue("host1.example.com")
	ctx.UnknownFlags().AddByName("Host2")
	ctx.UnknownFlags().Get("Host2").SetAssigned(true)
	ctx.UnknownFlags().Get("Host2").SetValue("host2.example.com")

	err := context.ProcessHost(ctx)
	assert.NoError(t, err)
	assert.Equal(t, "host1.example.com", *context.openapiRequest.HostMap["host1"])
	assert.Equal(t, "host2.example.com", *context.openapiRequest.HostMap["host2"])
}

func TestProcessPathWithValidParameter(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.path = "/instances/[InstanceId]"
	context.openapiParams = &openapiClient.Params{}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "InstanceId",
				Position: "Path",
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	ctx.UnknownFlags().AddByName("InstanceId")
	ctx.UnknownFlags().Get("InstanceId").SetAssigned(true)
	ctx.UnknownFlags().Get("InstanceId").SetValue("i-test123")

	err := context.ProcessPath(ctx)
	assert.NoError(t, err)
	assert.Equal(t, "/instances/i-test123", *context.openapiParams.Pathname)
}

func TestProcessPathWithWildcardParameter(t *testing.T) {
	context := &OpenapiContext{HttpContext: &HttpContext{}}
	context.path = "/api/v1/providers/[provider]/products/[product]/resources/*"
	context.openapiParams = &openapiClient.Params{}
	context.product = &meta.Product{Code: "cloudcontrol", Version: "2022-08-30"}
	context.api = &canonicalmeta.API{Parameters: []canonicalmeta.Parameter{{
		Name: "request_path", RawName: "requestPath", Type: "string", Required: true,
		Location: "path", IsWildcard: true,
	}}}

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	ctx.UnknownFlags().AddByName("requestPath")
	ctx.UnknownFlags().Get("requestPath").SetAssigned(true)
	ctx.UnknownFlags().Get("requestPath").SetValue("/api/v1/providers/qqq/products/dd/resources/dddd:4")

	err := context.ProcessPath(ctx)
	assert.NoError(t, err)
	assert.Equal(t, "/api/v1/providers/qqq/products/dd/resources/dddd:4", *context.openapiParams.Pathname)
}

func TestProcessPathWithInvalidParameter(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.path = "/instances/[InstanceId]"
	context.openapiParams = &openapiClient.Params{}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "InstanceId",
				Position: "Path",
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	ctx.UnknownFlags().AddByName("aaa")
	ctx.UnknownFlags().Get("aaa").SetAssigned(true)

	err := context.ProcessPath(ctx)
	assert.Contains(t, err.Error(), `"--aaa" is not a valid parameter or flag`)
}

func TestProcessPathMissingRequiredParameter(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.path = "/instances/[InstanceId]"
	context.openapiParams = &openapiClient.Params{}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "InstanceId",
				Position: "Path",
				Required: true,
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	ctx.UnknownFlags().AddByName("InstanceId")
	ctx.UnknownFlags().Get("InstanceId").SetAssigned(true)

	err := context.ProcessPath(ctx)
	assert.Contains(t, err.Error(), "required parameter missing")
}

func TestProcessPathMissingRequiredParameterNotProvided(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.path = "/instances/[InstanceId]"
	context.openapiParams = &openapiClient.Params{}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "InstanceId",
				Position: "Path",
				Required: true,
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	// 不传入 InstanceId 参数，应该报错
	err := context.ProcessPath(ctx)
	assert.NoError(t, err) // ProcessPath 不再立即报错
	// 统一检查时应该报错
	err = context.checkRequiredParameters(ctx)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "required parameters missing")
	assert.Contains(t, err.Error(), "path parameter --InstanceId")
}

func TestCheckRequiredParametersSortsMissingParameters(t *testing.T) {
	context := &OpenapiContext{HttpContext: &HttpContext{}}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DeleteConfigFromMachineGroup",
		Product: &meta.Product{Version: "2020-12-30"},
		Parameters: []testLegacyParameter{
			{Name: "machineGroup", Position: "Path", Required: true},
			{Name: "configName", Position: "Path", Required: true},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())

	assert.EqualError(
		t,
		context.checkRequiredParameters(ctx),
		"required parameters missing: path parameter --configName, path parameter --machineGroup",
	)
}

func TestProcessPathMultipleRequiredParametersMissing(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.path = "/instances/[InstanceId]/volumes/[VolumeId]"
	context.openapiParams = &openapiClient.Params{}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "InstanceId",
				Position: "Path",
				Required: true,
			},
			{
				Name:     "VolumeId",
				Position: "Path",
				Required: true,
			},
			{
				Name:     "RegionId",
				Position: "Path",
				Required: false, // 非必需参数
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	// 只传入 InstanceId，缺少 VolumeId
	ctx.UnknownFlags().AddByName("InstanceId")
	ctx.UnknownFlags().Get("InstanceId").SetAssigned(true)
	ctx.UnknownFlags().Get("InstanceId").SetValue("i-test123")

	err := context.ProcessPath(ctx)
	assert.NoError(t, err) // ProcessPath 不再立即报错
	// 统一检查时应该报错
	err = context.checkRequiredParameters(ctx)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "required parameters missing")
	assert.Contains(t, err.Error(), "path parameter --VolumeId")
	// InstanceId 不应该在错误信息中（因为已经提供了）
	assert.NotContains(t, err.Error(), "path parameter --InstanceId")
}

func TestProcessPathAllRequiredParametersProvided(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.path = "/instances/[InstanceId]/volumes/[VolumeId]"
	context.openapiParams = &openapiClient.Params{}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "InstanceId",
				Position: "Path",
				Required: true,
			},
			{
				Name:     "VolumeId",
				Position: "Path",
				Required: true,
			},
			{
				Name:     "RegionId",
				Position: "Path",
				Required: false,
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	// 传入所有 required 参数
	ctx.UnknownFlags().AddByName("InstanceId")
	ctx.UnknownFlags().Get("InstanceId").SetAssigned(true)
	ctx.UnknownFlags().Get("InstanceId").SetValue("i-test123")
	ctx.UnknownFlags().AddByName("VolumeId")
	ctx.UnknownFlags().Get("VolumeId").SetAssigned(true)
	ctx.UnknownFlags().Get("VolumeId").SetValue("v-test456")

	err := context.ProcessPath(ctx)
	assert.NoError(t, err)
	assert.Equal(t, "/instances/i-test123/volumes/v-test456", *context.openapiParams.Pathname)
}

func TestProcessPathAndHostMissingParametersUnified(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.path = "/instances/[InstanceId]"
	context.openapiParams = &openapiClient.Params{}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		HostMap: map[string]*string{},
	}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "InstanceId",
				Position: "Path",
				Required: true,
			},
			{
				Name:     "HostName",
				Position: "Host",
				Required: true,
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	// 不传入任何 required 参数

	// 先调用 ProcessPath 和 ProcessHost
	err := context.ProcessPath(ctx)
	assert.NoError(t, err)
	err = context.ProcessHost(ctx)
	assert.NoError(t, err)

	// 统一检查时应该报错，同时包含 Path 和 Host 的缺失参数
	err = context.checkRequiredParameters(ctx)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "required parameters missing")
	assert.Contains(t, err.Error(), "path parameter --InstanceId")
	assert.Contains(t, err.Error(), "host parameter --HostName")
}

func TestProcessPathSingleCharParameter(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.path = "/instances/[I]"
	context.openapiParams = &openapiClient.Params{}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "I",
				Position: "Path",
				Required: true,
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	// 不传入参数，应该报错
	err := context.ProcessPath(ctx)
	assert.NoError(t, err)
	err = context.checkRequiredParameters(ctx)
	assert.Error(t, err)
	// 单个字符参数应该使用单个 - 前缀
	assert.Contains(t, err.Error(), "path parameter -I")
	assert.NotContains(t, err.Error(), "path parameter --I")
}

func TestProcessHostSingleCharParameter(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		HostMap: map[string]*string{},
	}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "H",
				Position: "Host",
				Required: true,
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	// 不传入参数，应该报错
	err := context.ProcessHost(ctx)
	assert.NoError(t, err)
	err = context.checkRequiredParameters(ctx)
	assert.Error(t, err)
	// 单个字符参数应该使用单个 - 前缀
	assert.Contains(t, err.Error(), "host parameter -H")
	assert.NotContains(t, err.Error(), "host parameter --H")
}

func TestProcessBodyWithValidParameter(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		Headers: map[string]*string{},
	}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "TestBodyParam",
				Position: "Body",
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	ctx.UnknownFlags().AddByName("TestBodyParam")
	ctx.UnknownFlags().Get("TestBodyParam").SetAssigned(true)
	ctx.UnknownFlags().Get("TestBodyParam").SetValue("test-value")

	err := context.ProcessBody(ctx)
	assert.NoError(t, err)
	body, ok := context.openapiRequest.Body.(map[string]any)
	assert.True(t, ok)
	assert.Equal(t, "test-value", body["TestBodyParam"])

}
func TestProcessBodyWithNoRequiredParameter(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		Headers: map[string]*string{},
	}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "TestBodyParam",
				Position: "Body",
				Required: true,
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	ctx.UnknownFlags().AddByName("TestBodyParam")
	ctx.UnknownFlags().Get("TestBodyParam").SetAssigned(true)

	err := context.ProcessBody(ctx)
	assert.Contains(t, err.Error(), "required parameter missing")
}

func TestProcessBodyInvalidParameter(t *testing.T) {
	httpContext := &HttpContext{}
	context := &OpenapiContext{HttpContext: httpContext}
	context.openapiRequest = &openapiutil.OpenApiRequest{
		Headers: map[string]*string{},
	}
	context.product = &meta.Product{Code: "ecs", Version: "2014-05-26"}
	context.api = canonicalTestAPI(&testLegacyAPI{
		Name:    "DescribeInstances",
		Product: &meta.Product{Version: "2014-05-26"},
		Parameters: []testLegacyParameter{
			{
				Name:     "TestBodyParam",
				Position: "Body",
				Required: true,
			},
		},
	})

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	ctx.SetUnknownFlags(cli.NewFlagSet())
	ctx.UnknownFlags().AddByName("aaa")
	ctx.UnknownFlags().Get("aaa").SetAssigned(true)

	err := context.ProcessBody(ctx)
	assert.Contains(t, err.Error(), `"--aaa" is not a valid parameter or flag`)
}

func TestOpenapiContextRPCStyleInPrepare(t *testing.T) {
	prof := &config.Profile{RegionId: "cn-shanghai"}

	newContext := func(apiStyle string) *OpenapiContext {
		h := NewHttpContext(prof)
		h.product = &meta.Product{Code: "das", Version: "2020-01-16", ApiStyle: apiStyle}
		h.openapiRequest = &openapiutil.OpenApiRequest{
			Query:   map[string]*string{},
			Headers: map[string]*string{},
			HostMap: map[string]*string{},
		}
		// Init defaults Style to ROA; Prepare should override for rpc products.
		h.openapiParams = &openapiClient.Params{Style: tea.String("ROA")}
		api := canonicalTestAPI(&testLegacyAPI{
			Name:        "GetDasAgentSSE",
			Protocol:    "HTTPS|SSE",
			Method:      "POST",
			PathPattern: "/getDasAgentSSE",
			Parameters: []testLegacyParameter{
				{Name: "Query", Position: "Query", Required: true},
			},
		})
		return &OpenapiContext{HttpContext: h, method: "POST", path: "/getDasAgentSSE", api: api}
	}

	newCtx := func() *cli.Context {
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		ctx.SetUnknownFlags(cli.NewFlagSet())
		ctx.UnknownFlags().AddByName("Query")
		ctx.UnknownFlags().Get("Query").SetAssigned(true)
		ctx.UnknownFlags().Get("Query").SetValue("hi")
		return ctx
	}

	t.Run("RPCStyleSetsRPCAndPath", func(t *testing.T) {
		o := newContext("rpc")
		err := o.Prepare(newCtx())
		assert.NoError(t, err)
		assert.Equal(t, "RPC", tea.StringValue(o.openapiParams.Style))
		assert.Equal(t, "POST", tea.StringValue(o.openapiParams.Method))
		assert.Equal(t, "https", tea.StringValue(o.openapiParams.Protocol))
		assert.Equal(t, "/getDasAgentSSE", tea.StringValue(o.openapiParams.Pathname))
		assert.Equal(t, "hi", tea.StringValue(o.openapiRequest.Query["Query"]))
	})

	t.Run("RestfulStyleKeepsROA", func(t *testing.T) {
		o := newContext("restful")
		err := o.Prepare(newCtx())
		assert.NoError(t, err)
		assert.Equal(t, "ROA", tea.StringValue(o.openapiParams.Style))
	})
}

func TestOpenapiContextIsSSE(t *testing.T) {
	assert.True(t, (&OpenapiContext{api: &canonicalmeta.API{Protocol: "HTTPS|SSE"}}).IsSSE())
	assert.True(t, (&OpenapiContext{api: &canonicalmeta.API{Protocol: "https|sse"}}).IsSSE())
	assert.False(t, (&OpenapiContext{api: &canonicalmeta.API{Protocol: "HTTPS"}}).IsSSE())
	assert.False(t, (&OpenapiContext{api: nil}).IsSSE())
}

func TestCallSSE(t *testing.T) {
	orig := openapiCallSSEFunc
	defer func() { openapiCallSSEFunc = orig }()

	newContext := func() *OpenapiContext {
		return &OpenapiContext{
			HttpContext: &HttpContext{},
			api:         &canonicalmeta.API{Name: "GetDasAgentSSE", Protocol: "HTTPS|SSE"},
		}
	}

	t.Run("StreamsEventData", func(t *testing.T) {
		openapiCallSSEFunc = func(a *OpenapiContext, yield chan *openapiClient.SSEResponse, yieldErr chan error) {
			go func() {
				defer close(yield)
				defer close(yieldErr)
				yield <- &openapiClient.SSEResponse{Event: &dara.SSEEvent{Data: tea.String("hello")}}
				yield <- &openapiClient.SSEResponse{Event: &dara.SSEEvent{Data: tea.String("world")}}
			}()
		}
		var buf bytes.Buffer
		err := newContext().CallSSE(&buf)
		assert.NoError(t, err)
		assert.Equal(t, "hello\nworld\n", buf.String())
	})

	t.Run("ReturnsError", func(t *testing.T) {
		openapiCallSSEFunc = func(a *OpenapiContext, yield chan *openapiClient.SSEResponse, yieldErr chan error) {
			go func() {
				defer close(yield)
				defer close(yieldErr)
				yieldErr <- fmt.Errorf("boom")
			}()
		}
		var buf bytes.Buffer
		err := newContext().CallSSE(&buf)
		assert.Error(t, err)
		assert.Equal(t, "", buf.String())
	})

	t.Run("SkipsNilEvents", func(t *testing.T) {
		openapiCallSSEFunc = func(a *OpenapiContext, yield chan *openapiClient.SSEResponse, yieldErr chan error) {
			go func() {
				defer close(yield)
				defer close(yieldErr)
				yield <- nil
				yield <- &openapiClient.SSEResponse{Event: nil}
				yield <- &openapiClient.SSEResponse{Event: &dara.SSEEvent{Data: nil}}
				yield <- &openapiClient.SSEResponse{Event: &dara.SSEEvent{Data: tea.String("ok")}}
			}()
		}
		var buf bytes.Buffer
		err := newContext().CallSSE(&buf)
		assert.NoError(t, err)
		assert.Equal(t, "ok\n", buf.String())
	})
}
