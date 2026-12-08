package openapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	openapiClient "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	openapiutil "github.com/alibabacloud-go/darabonba-openapi/v2/utils"
	"github.com/alibabacloud-go/tea/tea"
	"github.com/aliyun/aliyun-cli/v3/canonicalmeta"
	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/aliyun/aliyun-cli/v3/internal/legacyapi"
	"github.com/aliyun/aliyun-cli/v3/meta"
	"github.com/stretchr/testify/assert"
)

func TestIsSensitiveHeader(t *testing.T) {
	assert.True(t, isSensitiveHeader("Authorization"))
	assert.True(t, isSensitiveHeader("authorization"))
	assert.True(t, isSensitiveHeader("AUTHORIZATION"))
	assert.True(t, isSensitiveHeader("x-acs-accesskey-id"))
	assert.True(t, isSensitiveHeader("X-Acs-Accesskey-Id"))
	assert.True(t, isSensitiveHeader("x-acs-security-token"))
	assert.True(t, isSensitiveHeader("x-acs-signature"))
	assert.False(t, isSensitiveHeader("Content-Type"))
	assert.False(t, isSensitiveHeader("x-acs-region-id"))
	assert.False(t, isSensitiveHeader("Host"))
}

func TestMaskValue(t *testing.T) {
	assert.Equal(t, "", maskValue(""))
	assert.Equal(t, "***", maskValue("ab"))
	assert.Equal(t, "***", maskValue("abcd"))
	assert.Equal(t, "abcd***", maskValue("abcde"))
	assert.Equal(t, "Bear***", maskValue("Bearer token-value-here"))
}

func TestSanitizeHeaders(t *testing.T) {
	headers := map[string]string{
		"Authorization":        "Bearer sk-abcdefg12345",
		"Content-Type":         "application/json",
		"x-acs-accesskey-id":   "LTAI5tAbcDefGhi",
		"x-acs-security-token": "SecurityTokenValue123",
		"x-acs-signature":      "SignatureValue456",
		"x-acs-region-id":      "cn-hangzhou",
	}

	result := sanitizeHeaders(headers)
	assert.Equal(t, "Bear***", result["Authorization"])
	assert.Equal(t, "application/json", result["Content-Type"])
	assert.Equal(t, "LTAI***", result["x-acs-accesskey-id"])
	assert.Equal(t, "Secu***", result["x-acs-security-token"])
	assert.Equal(t, "Sign***", result["x-acs-signature"])
	assert.Equal(t, "cn-hangzhou", result["x-acs-region-id"])
}

func TestSanitizeHeaders_Empty(t *testing.T) {
	result := sanitizeHeaders(map[string]string{})
	assert.NotNil(t, result)
	assert.Len(t, result, 0)
}

func TestBuildActualPath(t *testing.T) {
	t.Run("no params", func(t *testing.T) {
		assert.Equal(t, "/2023-03-30/functions", buildActualPath("/2023-03-30/functions", nil))
	})

	t.Run("single param", func(t *testing.T) {
		params := map[string]string{"functionName": "my-func"}
		assert.Equal(t, "/2023-03-30/functions/my-func",
			buildActualPath("/2023-03-30/functions/[functionName]", params))
	})

	t.Run("multiple params", func(t *testing.T) {
		params := map[string]string{
			"functionName": "my-func",
			"aliasName":    "prod",
		}
		assert.Equal(t, "/2023-03-30/functions/my-func/aliases/prod",
			buildActualPath("/2023-03-30/functions/[functionName]/aliases/[aliasName]", params))
	})
}

func TestCopyMap(t *testing.T) {
	original := map[string]string{"a": "1", "b": "2"}
	copied := copyMap(original)
	assert.Equal(t, original, copied)

	copied["a"] = "modified"
	assert.Equal(t, "1", original["a"])
}

func TestMergeInto(t *testing.T) {
	t.Run("both nil", func(t *testing.T) {
		assert.Nil(t, mergeInto(nil, nil))
	})

	t.Run("dst nil src non-nil", func(t *testing.T) {
		src := map[string]string{"a": "1"}
		result := mergeInto(nil, src)
		assert.Equal(t, map[string]string{"a": "1"}, result)
	})

	t.Run("merge", func(t *testing.T) {
		dst := map[string]string{"a": "1"}
		src := map[string]string{"b": "2"}
		result := mergeInto(dst, src)
		assert.Equal(t, map[string]string{"a": "1", "b": "2"}, result)
	})
}

func TestBuildCliDryRunFromInvoker_RPC(t *testing.T) {
	req := legacyapi.NewRequest()
	req.Domain = "ecs.cn-hangzhou.aliyuncs.com"
	req.Method = "POST"
	req.ApiName = "DescribeInstances"
	req.Version = "2014-05-26"
	req.Product = "Ecs"
	req.Headers["Content-Type"] = "application/json"
	req.Headers["Authorization"] = "Bearer secret-token"
	req.QueryParams["RegionId"] = "cn-hangzhou"
	req.QueryParams["PageSize"] = "10"
	req.QueryParams["Password"] = "query-secret-value"

	invoker := &ForceRpcInvoker{
		BasicInvoker: &BasicInvoker{
			request: req,
		},
		method: "DescribeInstances",
	}

	out := buildCliDryRunFromInvoker(invoker)
	assert.Equal(t, "RPC", out.Style)
	assert.Equal(t, "ecs.cn-hangzhou.aliyuncs.com", out.Endpoint)
	assert.Equal(t, "POST", out.Method)
	assert.Equal(t, "DescribeInstances", out.Action)
	assert.Equal(t, "2014-05-26", out.Version)
	assert.Equal(t, "cn-hangzhou", out.Query["RegionId"])
	assert.Equal(t, "10", out.Query["PageSize"])
	assert.Equal(t, "quer***", out.Query["Password"])
	assert.Equal(t, "application/json", out.Headers["Content-Type"])
	assert.Equal(t, "Bear***", out.Headers["Authorization"])
	assert.Empty(t, out.PathPattern)
	assert.Empty(t, out.Pathname)
	assert.Nil(t, out.PathParams)
}

func TestBuildCliDryRunFromInvoker_ROA(t *testing.T) {
	req := legacyapi.NewRequest()
	req.Domain = "cs.cn-hangzhou.aliyuncs.com"
	req.Method = "GET"
	req.PathPattern = "/clusters/[ClusterId]/nodepools"
	req.PathParams["ClusterId"] = "c12345"
	req.Version = "2015-12-15"
	req.Product = "CS"
	req.Headers["Content-Type"] = "application/json"
	req.QueryParams["pageSize"] = "20"

	invoker := &RestfulInvoker{
		BasicInvoker: &BasicInvoker{
			request: req,
		},
		method: "GET",
		path:   "/clusters/[ClusterId]/nodepools",
	}

	out := buildCliDryRunFromInvoker(invoker)
	assert.Equal(t, "ROA", out.Style)
	assert.Equal(t, "cs.cn-hangzhou.aliyuncs.com", out.Endpoint)
	assert.Equal(t, "GET", out.Method)
	assert.Equal(t, "/clusters/[ClusterId]/nodepools", out.PathPattern)
	assert.Equal(t, "/clusters/c12345/nodepools", out.Pathname)
	assert.Equal(t, "c12345", out.PathParams["ClusterId"])
	assert.Equal(t, "20", out.Query["pageSize"])
	assert.Empty(t, out.Action)
	assert.Empty(t, out.Version)
}

func TestBuildCliDryRunFromInvoker_MasksPathSecret(t *testing.T) {
	req := legacyapi.NewRequest()
	req.Domain = "example.cn-hangzhou.aliyuncs.com"
	req.Method = "GET"
	req.PathPattern = "/sessions/[Token]"
	req.PathParams["Token"] = "path-secret-value"

	invoker := &RestfulInvoker{BasicInvoker: &BasicInvoker{request: req}}
	out := buildCliDryRunFromInvoker(invoker)

	assert.Equal(t, "path***", out.PathParams["Token"])
	assert.Equal(t, "/sessions/path***", out.Pathname)
	assert.NotContains(t, out.Pathname, "path-secret-value")
}

func TestCliDryRunPreservesLongBodyAndRedaction(t *testing.T) {
	const secret = "FAKE_SECRET_123"
	text := strings.Repeat("流水线", 450) + "正文末尾"
	omitted := func(body string) string {
		return fmt.Sprintf("(body omitted: %d bytes of unparseable content)", len(body))
	}
	xmlBody := "<Name>" + text + "</Name><Password>" + secret + "</Password>"
	rawBody := "name: " + text + "\npassword: " + secret
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{
			"form",
			"name=" + text + "&password=" + secret,
			"name=" + text + "&password=FAKE***",
		},
		{
			"xml",
			xmlBody,
			omitted(xmlBody),
		},
		{"raw", rawBody, omitted(rawBody)},
		{
			"json",
			`{"content":"` + text + `","password":"` + secret + `"}`,
			`{"content":"` + text + `","password":"FAKE***"}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := legacyapi.NewRequest()
			req.SetContent([]byte(tc.body))
			contentType := map[string]string{"form": "application/x-www-form-urlencoded", "json": "application/json", "xml": "application/xml"}[tc.name]
			req.Headers["Content-Type"] = contentType
			headers := map[string]*string{"Content-Type": tea.String(contentType)}
			stream := []byte(tc.body)
			classic := buildCliDryRunFromInvoker(&RestfulInvoker{BasicInvoker: &BasicInvoker{request: req}})
			openapi := buildCliDryRunFromOpenapi(&OpenapiContext{HttpContext: &HttpContext{
				openapiRequest: &openapiutil.OpenApiRequest{Body: stream, Headers: headers},
				openapiParams:  &openapiClient.Params{ReqBodyType: tea.String(tc.name)},
			}})
			textBody := buildCliDryRunFromOpenapi(&OpenapiContext{HttpContext: &HttpContext{openapiRequest: &openapiutil.OpenApiRequest{Body: tc.body, Headers: headers}}})
			for _, out := range []*CliDryRunOutput{classic, openapi, textBody} {
				assert.Equal(t, tc.want, out.Body)
				human := formatCliDryRunHuman(out)
				assert.Contains(t, human, tc.want)
				assert.NotContains(t, human, secret)
				encoded, err := marshalCliDryRunOutput(out)
				assert.NoError(t, err)
				assert.NotContains(t, encoded, secret)
				var decoded CliDryRunOutput
				assert.NoError(t, json.Unmarshal([]byte(encoded), &decoded))
				assert.Equal(t, tc.want, decoded.Body)
			}
			assert.Equal(t, tc.body, string(req.Content), "dry-run must not mutate the request")
			assert.Equal(t, tc.body, string(stream), "dry-run must not mutate the OpenAPI body")
		})
	}
}

func TestBuildCliDryRunFromInvoker_WithBody(t *testing.T) {
	req := legacyapi.NewRequest()
	req.Domain = "ecs.cn-hangzhou.aliyuncs.com"
	req.Method = "POST"
	req.ApiName = "RunInstances"
	req.Version = "2014-05-26"
	req.Product = "Ecs"
	req.SetContent([]byte(`{"InstanceType":"ecs.g6.large","Password":"body-secret-value"}`))

	invoker := &ForceRpcInvoker{
		BasicInvoker: &BasicInvoker{
			request: req,
		},
		method: "RunInstances",
	}

	out := buildCliDryRunFromInvoker(invoker)
	assert.Equal(t, `{"InstanceType":"ecs.g6.large","Password":"body***"}`, out.Body)
	assert.Equal(t, "raw", out.BodyFormat)
}

func TestBuildCliDryRunFromInvoker_WithFormParams(t *testing.T) {
	req := legacyapi.NewRequest()
	req.Domain = "ecs.cn-hangzhou.aliyuncs.com"
	req.Method = "POST"
	req.ApiName = "CreateInstance"
	req.Version = "2014-05-26"
	req.Product = "Ecs"
	req.FormParams["InstanceType"] = "ecs.g6.large"
	req.FormParams["RegionId"] = "cn-hangzhou"
	req.FormParams["Password"] = "form-secret-value"
	req.FormParams["Description"] = strings.Repeat("中文", 600)

	invoker := &ForceRpcInvoker{
		BasicInvoker: &BasicInvoker{
			request: req,
		},
		method: "CreateInstance",
	}

	out := buildCliDryRunFromInvoker(invoker)
	assert.Equal(t, "form", out.BodyFormat)
	assert.Contains(t, out.Body, req.FormParams["Description"])
	assert.Contains(t, out.Body, "InstanceType")
	assert.Contains(t, out.Body, "ecs.g6.large")
	assert.Contains(t, out.Body, `"Password":"form***"`)
	assert.NotContains(t, out.Body, "form-secret-value")
}

func TestCliDryRunNestedForm(t *testing.T) {
	const secret = "FAKE_SECRET_123"
	fields := map[string]string{
		"user.password.1": secret,
		"user.2.password": secret,
		"user.name":       "alice",
		"config":          `{"name":"alice","password":"FAKE_SECRET_123"}`,
	}
	req := legacyapi.NewRequest()
	req.FormParams = fields
	classic := buildCliDryRunFromInvoker(&RestfulInvoker{BasicInvoker: &BasicInvoker{request: req}})
	oc := &OpenapiContext{HttpContext: &HttpContext{
		openapiRequest: &openapiutil.OpenApiRequest{Body: fields},
		openapiParams:  &openapiClient.Params{ReqBodyType: tea.String("formData")},
	}}
	for _, out := range []*CliDryRunOutput{classic, buildCliDryRunFromOpenapi(oc)} {
		var body map[string]string
		assert.NoError(t, json.Unmarshal([]byte(out.Body), &body))
		assert.Equal(t, "FAKE***", body["user.password.1"])
		assert.Equal(t, "FAKE***", body["user.2.password"])
		assert.Equal(t, "alice", body["user.name"])
		assert.Equal(t, `{"name":"alice","password":"FAKE***"}`, body["config"])
		assert.NotContains(t, formatCliDryRunHuman(out), secret)
		encoded, err := marshalCliDryRunOutput(out)
		assert.NoError(t, err)
		assert.NotContains(t, encoded, secret)
	}
	assert.Equal(t, secret, fields["user.password.1"])
	assert.Equal(t, `{"name":"alice","password":"FAKE_SECRET_123"}`, fields["config"])
}

func TestBuildCliDryRunFromOpenapi(t *testing.T) {
	product := &meta.Product{
		Code:    "sls",
		Version: "2020-12-30",
	}
	api := &testLegacyAPI{
		Name:    "GetLogStore",
		Product: product,
	}
	profile := &config.Profile{
		RegionId: "cn-hangzhou",
		Endpoint: "cn-hangzhou.log.aliyuncs.com",
	}

	oc := &OpenapiContext{
		HttpContext: &HttpContext{
			profile: profile,
			product: product,
			openapiRequest: &openapiutil.OpenApiRequest{
				Headers: map[string]*string{
					"Content-Type":         tea.String("application/json"),
					"x-acs-security-token": tea.String("token-value-here"),
				},
				Query: map[string]*string{
					"logstoreName": tea.String("my-store"),
					"Password":     tea.String("query-secret-value"),
				},
			},
			openapiParams: newOpenapiParams("GET", "/logstores/my-store", "GetLogStore", "2020-12-30"),
		},
		method: "GET",
		path:   "/logstores/[logstoreName]",
		api:    canonicalTestAPI(api),
	}

	out := buildCliDryRunFromOpenapi(oc)
	assert.Equal(t, "ROA", out.Style)
	assert.Equal(t, "cn-hangzhou.log.aliyuncs.com", out.Endpoint)
	assert.Equal(t, "GET", out.Method)
	assert.Equal(t, "/logstores/[logstoreName]", out.PathPattern)
	assert.Equal(t, "/logstores/my-store", out.Pathname)
	assert.Equal(t, "my-store", out.Query["logstoreName"])
	assert.Equal(t, "quer***", out.Query["Password"])
	assert.Equal(t, "application/json", out.Headers["Content-Type"])
	assert.Equal(t, "toke***", out.Headers["x-acs-security-token"])
	assert.Equal(t, "GetLogStore", out.Action)
	assert.Equal(t, "2020-12-30", out.Version)
}

func TestBuildCliDryRunFromOpenapi_MasksPathSecret(t *testing.T) {
	product := &meta.Product{Code: "demo", Version: "2026-01-01"}
	api := &testLegacyAPI{Name: "GetSession", Product: product}
	profile := &config.Profile{RegionId: "cn-hangzhou", Endpoint: "example.com"}
	oc := &OpenapiContext{
		HttpContext: &HttpContext{
			profile: profile,
			product: product,
			openapiRequest: &openapiutil.OpenApiRequest{
				Headers: map[string]*string{},
				Query:   map[string]*string{},
			},
			openapiParams: newOpenapiParams("GET", "/sessions/path-secret-value/details", "GetSession", product.Version),
		},
		method:     "GET",
		path:       "/sessions/[Token]/details",
		api:        canonicalTestAPI(api),
		pathParams: map[string]string{"Token": "path-secret-value"},
	}

	out := buildCliDryRunFromOpenapi(oc)
	assert.Equal(t, "path***", out.PathParams["Token"])
	assert.Equal(t, "/sessions/path***/details", out.Pathname)
	assert.NotContains(t, out.Pathname, "path-secret-value")
}

func TestBuildCliDryRunFromOpenapi_RPCStyle(t *testing.T) {
	// RPC-style products routed through the openapi channel (e.g. DAS) have
	// their style overridden to "RPC" in Prepare; the dry-run JSON must report
	// that instead of the hardcoded ROA default. Regression for DAS showing ROA.
	product := &meta.Product{Code: "das", Version: "2020-01-16"}
	api := &testLegacyAPI{Name: "AddHDMInstance", Product: product}
	profile := &config.Profile{RegionId: "cn-hangzhou", Endpoint: "example.com"}

	params := newOpenapiParams("POST", "/", "AddHDMInstance", "2020-01-16")
	params.Style = tea.String("RPC")

	oc := &OpenapiContext{
		HttpContext: &HttpContext{
			profile: profile,
			product: product,
			openapiRequest: &openapiutil.OpenApiRequest{
				Headers: map[string]*string{},
				Query:   map[string]*string{"InstanceArea": tea.String("test-value")},
			},
			openapiParams: params,
		},
		method: "POST",
		path:   "/",
		api:    canonicalTestAPI(api),
	}

	out := buildCliDryRunFromOpenapi(oc)
	assert.Equal(t, "RPC", out.Style)
	assert.Equal(t, "POST", out.Method)
	assert.Equal(t, "test-value", out.Query["InstanceArea"])
	assert.Equal(t, "AddHDMInstance", out.Action)
	assert.Equal(t, "2020-01-16", out.Version)
	// Path fields are ROA-only; an RPC request must not carry them, matching
	// the classic invoker (and the online SDK output).
	assert.Empty(t, out.PathPattern)
	assert.Empty(t, out.Pathname)
	// Headers stay empty (the CLI added none), but the note must explain that
	// the SDK runtime adds signing/transport headers at send time — so an empty
	// map is not read as "no headers on the wire".
	assert.Empty(t, out.Headers)
	assert.Equal(t, cliDryRunHeaderNote, out.Note)
}

func TestBuildCliDryRunFromOpenapi_EndpointOverride(t *testing.T) {
	product := &meta.Product{Code: "sls", Version: "2020-12-30"}
	api := &testLegacyAPI{Name: "ListProject", Product: product}
	profile := &config.Profile{RegionId: "cn-hangzhou"}

	oc := &OpenapiContext{
		HttpContext: &HttpContext{
			profile: profile,
			product: product,
			openapiRequest: &openapiutil.OpenApiRequest{
				Headers:          map[string]*string{},
				Query:            map[string]*string{},
				EndpointOverride: tea.String("custom.endpoint.com"),
			},
			openapiParams: newOpenapiParams("GET", "/", "ListProject", "2020-12-30"),
		},
		method: "GET",
		path:   "/",
		api:    canonicalTestAPI(api),
	}

	out := buildCliDryRunFromOpenapi(oc)
	assert.Equal(t, "custom.endpoint.com", out.Endpoint)
}

func TestBuildCliDryRunFromOpenapi_SLSEndpointFallback(t *testing.T) {
	product := &meta.Product{Code: "sls", Version: "2020-12-30"}
	api := &testLegacyAPI{Name: "ListProject", Product: product}
	profile := &config.Profile{RegionId: "cn-shanghai"}

	oc := &OpenapiContext{
		HttpContext: &HttpContext{
			profile: profile,
			product: product,
			openapiRequest: &openapiutil.OpenApiRequest{
				Headers: map[string]*string{},
				Query:   map[string]*string{},
			},
			openapiParams: newOpenapiParams("GET", "/", "ListProject", "2020-12-30"),
		},
		method: "GET",
		path:   "/",
		api:    canonicalTestAPI(api),
	}

	out := buildCliDryRunFromOpenapi(oc)
	assert.Equal(t, "cn-shanghai.log.aliyuncs.com", out.Endpoint)
}

func TestBuildCliDryRunFromOpenapi_WithBody(t *testing.T) {
	product := &meta.Product{Code: "sls", Version: "2020-12-30"}
	api := &testLegacyAPI{Name: "CreateLogStore", Product: product}
	profile := &config.Profile{RegionId: "cn-hangzhou", Endpoint: "cn-hangzhou.log.aliyuncs.com"}

	bodyContent := map[string]interface{}{
		"logstoreName": "test-store",
		"ttl":          30,
		"password":     "body-secret-value",
		"description":  strings.Repeat("中文", 600),
	}
	oc := &OpenapiContext{
		HttpContext: &HttpContext{
			profile: profile,
			product: product,
			openapiRequest: &openapiutil.OpenApiRequest{
				Headers: map[string]*string{},
				Query:   map[string]*string{},
				Body:    bodyContent,
			},
			openapiParams: newOpenapiParams("POST", "/logstores", "CreateLogStore", "2020-12-30"),
		},
		method: "POST",
		path:   "/logstores",
		api:    canonicalTestAPI(api),
	}

	out := buildCliDryRunFromOpenapi(oc)
	assert.Equal(t, "json", out.BodyFormat)
	assert.Contains(t, out.Body, bodyContent["description"])
	assert.Contains(t, out.Body, "logstoreName")
	assert.Contains(t, out.Body, "test-store")
	assert.Contains(t, out.Body, `"password":"body***"`)
	assert.NotContains(t, out.Body, "body-secret-value")
}

func TestBuildCliDryRunFromOpenapi_WithBinaryBody(t *testing.T) {
	product := &meta.Product{Code: "sls", Version: "2020-12-30"}
	api := &testLegacyAPI{Name: "PutLogs", Product: product}
	profile := &config.Profile{RegionId: "cn-hangzhou", Endpoint: "cn-hangzhou.log.aliyuncs.com"}

	binaryData := []byte(`{"password":"FAKE_SECRET_123"}`)
	oc := &OpenapiContext{
		HttpContext: &HttpContext{
			profile: profile,
			product: product,
			openapiRequest: &openapiutil.OpenApiRequest{
				Headers: map[string]*string{},
				Query:   map[string]*string{},
				Body:    binaryData,
			},
			openapiParams: newOpenapiParams("POST", "/logstores/store/shards", "PutLogs", "2020-12-30"),
		},
		method: "POST",
		path:   "/logstores/store/shards",
		api:    canonicalTestAPI(api),
	}
	oc.openapiParams.ReqBodyType = tea.String("binary")

	out := buildCliDryRunFromOpenapi(oc)
	assert.Equal(t, "binary", out.BodyFormat)
	assert.Equal(t, `{"password":"FAKE***"}`, out.Body)
	assert.Equal(t, `{"password":"FAKE_SECRET_123"}`, string(binaryData), "dry-run must not mutate binary data")
}

func TestBuildCliDryRunFromOpenapi_NilHeaders(t *testing.T) {
	product := &meta.Product{Code: "sls", Version: "2020-12-30"}
	api := &testLegacyAPI{Name: "ListProject", Product: product}
	profile := &config.Profile{RegionId: "cn-hangzhou", Endpoint: "cn-hangzhou.log.aliyuncs.com"}

	oc := &OpenapiContext{
		HttpContext: &HttpContext{
			profile: profile,
			product: product,
			openapiRequest: &openapiutil.OpenApiRequest{
				Query: map[string]*string{},
			},
			openapiParams: newOpenapiParams("GET", "/", "ListProject", "2020-12-30"),
		},
		method: "GET",
		path:   "/",
		api:    canonicalTestAPI(api),
	}

	out := buildCliDryRunFromOpenapi(oc)
	assert.Nil(t, out.Headers)
}

func TestMarshalCliDryRunOutput(t *testing.T) {
	out := &CliDryRunOutput{
		Style:    "RPC",
		Endpoint: "ecs.cn-hangzhou.aliyuncs.com",
		Method:   "POST",
		Headers:  map[string]string{"Content-Type": "application/json"},
		Action:   "DescribeInstances",
		Version:  "2014-05-26",
		Query:    map[string]string{"RegionId": "cn-hangzhou"},
	}

	s, err := marshalCliDryRunOutput(out)
	assert.Nil(t, err)
	assert.Contains(t, s, "\"style\": \"RPC\"")
	assert.Contains(t, s, "\"action\": \"DescribeInstances\"")
	assert.Contains(t, s, "\"version\": \"2014-05-26\"")

	var parsed CliDryRunOutput
	err = json.Unmarshal([]byte(s), &parsed)
	assert.Nil(t, err)
	assert.Equal(t, "RPC", parsed.Style)
	assert.Equal(t, "DescribeInstances", parsed.Action)
}

func TestMarshalCliDryRunOutput_ROA(t *testing.T) {
	out := &CliDryRunOutput{
		Style:       "ROA",
		Endpoint:    "cs.cn-hangzhou.aliyuncs.com",
		Method:      "GET",
		Headers:     map[string]string{},
		PathPattern: "/clusters/[ClusterId]",
		Pathname:    "/clusters/c123",
		PathParams:  map[string]string{"ClusterId": "c123"},
	}

	s, err := marshalCliDryRunOutput(out)
	assert.Nil(t, err)
	assert.Contains(t, s, "\"style\": \"ROA\"")
	assert.Contains(t, s, "\"pathPattern\": \"/clusters/[ClusterId]\"")
	assert.Contains(t, s, "\"pathname\": \"/clusters/c123\"")

	var parsed CliDryRunOutput
	err = json.Unmarshal([]byte(s), &parsed)
	assert.Nil(t, err)
	assert.Equal(t, "ROA", parsed.Style)
	assert.Equal(t, "/clusters/[ClusterId]", parsed.PathPattern)
}

func TestMarshalCliDryRunOutput_OmitsEmpty(t *testing.T) {
	out := &CliDryRunOutput{
		Style:    "RPC",
		Endpoint: "ecs.cn-hangzhou.aliyuncs.com",
		Method:   "GET",
		Headers:  map[string]string{},
		Action:   "DescribeRegions",
		Version:  "2014-05-26",
	}

	s, err := marshalCliDryRunOutput(out)
	assert.Nil(t, err)
	assert.NotContains(t, s, "pathPattern")
	assert.NotContains(t, s, "pathname")
	assert.NotContains(t, s, "pathParams")
	assert.NotContains(t, s, "body")
	assert.NotContains(t, s, "bodyFormat")
	assert.NotContains(t, s, "query")
}

func TestProcessCliDryRun(t *testing.T) {
	stdout := new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, new(bytes.Buffer))
	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)

	req := legacyapi.NewRequest()
	req.Domain = "ecs.cn-hangzhou.aliyuncs.com"
	req.Method = "POST"
	req.ApiName = "DescribeInstances"
	req.Version = "2014-05-26"
	req.Product = "Ecs"
	req.QueryParams["RegionId"] = "cn-hangzhou"

	invoker := &ForceRpcInvoker{
		BasicInvoker: &BasicInvoker{request: req},
		method:       "DescribeInstances",
	}

	err := processCliDryRun(ctx, invoker)
	assert.Nil(t, err)

	output := stdout.String()
	assert.Contains(t, output, "Style:    RPC")
	assert.Contains(t, output, "Endpoint: ecs.cn-hangzhou.aliyuncs.com")
	assert.Contains(t, output, "Action:   DescribeInstances")
	assert.Contains(t, output, "Version:  2014-05-26")
	assert.Contains(t, output, "RegionId = cn-hangzhou")
}

func TestProcessCliDryRunJson(t *testing.T) {
	stdout := new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, new(bytes.Buffer))
	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)

	req := legacyapi.NewRequest()
	req.Domain = "ecs.cn-hangzhou.aliyuncs.com"
	req.Method = "POST"
	req.ApiName = "DescribeInstances"
	req.Version = "2014-05-26"
	req.Product = "Ecs"
	req.QueryParams["RegionId"] = "cn-hangzhou"

	invoker := &ForceRpcInvoker{
		BasicInvoker: &BasicInvoker{request: req},
		method:       "DescribeInstances",
	}

	err := processCliDryRunJson(ctx, invoker)
	assert.Nil(t, err)

	output := stdout.String()
	assert.Contains(t, output, "\"style\": \"RPC\"")
	assert.Contains(t, output, "\"action\": \"DescribeInstances\"")

	var parsed CliDryRunOutput
	err = json.Unmarshal([]byte(strings.TrimSpace(output)), &parsed)
	assert.Nil(t, err)
	assert.Equal(t, "RPC", parsed.Style)
	assert.Equal(t, "ecs.cn-hangzhou.aliyuncs.com", parsed.Endpoint)
}

func TestProcessCliDryRunRedactsFormBodyInStdoutAndStderr(t *testing.T) {
	const secret = "FAKE_SECRET_123"
	// Serializers always emit key=value; a bare segment is treated as free
	// text and now forces the whole body to be omitted, so the long value
	// under test must belong to a real field.
	body := "note=" + strings.Repeat("x", 1100) + "&password=" + secret
	want := "note=" + strings.Repeat("x", 1100) + "&password=FAKE***"

	for _, jsonOutput := range []bool{false, true} {
		name := "human"
		if jsonOutput {
			name = "json"
		}
		t.Run(name, func(t *testing.T) {
			stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
			ctx := cli.NewCommandContext(stdout, stderr)
			cmd := &cli.Command{}
			cmd.EnableUnknownFlag = true
			AddFlags(cmd.Flags())
			ctx.EnterCommand(cmd)

			req := legacyapi.NewRequest()
			req.Method = "POST"
			req.SetContent([]byte(body))
			req.Headers["Content-Type"] = "application/x-www-form-urlencoded"
			invoker := &RestfulInvoker{BasicInvoker: &BasicInvoker{request: req}}

			var err error
			if jsonOutput {
				err = processCliDryRunJson(ctx, invoker)
			} else {
				err = processCliDryRun(ctx, invoker)
			}
			assert.NoError(t, err)
			if jsonOutput {
				var decoded CliDryRunOutput
				assert.NoError(t, json.Unmarshal(stdout.Bytes(), &decoded))
				assert.Equal(t, want, decoded.Body)
			} else {
				assert.Contains(t, stdout.String(), want)
			}
			assert.NotContains(t, stdout.String(), secret)
			assert.NotContains(t, stderr.String(), secret)
			assert.Empty(t, stderr.String())
			assert.Equal(t, body, string(req.Content), "dry-run must not mutate the request")
		})
	}
}

func TestProcessCliDryRunOmitsBareFormSegmentAndJSONScalar(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"bare segment", "FAKE_SECRET_123&name=example"},
		{"json string scalar", `"FAKE_SECRET_123"`},
	}
	for _, tc := range cases {
		want := fmt.Sprintf("(body omitted: %d bytes of unparseable content)", len(tc.body))
		for _, jsonOutput := range []bool{false, true} {
			name := tc.name + "/human"
			if jsonOutput {
				name = tc.name + "/json"
			}
			t.Run(name, func(t *testing.T) {
				stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
				ctx := cli.NewCommandContext(stdout, stderr)
				cmd := &cli.Command{}
				cmd.EnableUnknownFlag = true
				AddFlags(cmd.Flags())
				ctx.EnterCommand(cmd)

				req := legacyapi.NewRequest()
				req.Method = "POST"
				req.SetContent([]byte(tc.body))
				req.Headers["Content-Type"] = "application/x-www-form-urlencoded"
				invoker := &RestfulInvoker{BasicInvoker: &BasicInvoker{request: req}}

				var err error
				if jsonOutput {
					err = processCliDryRunJson(ctx, invoker)
				} else {
					err = processCliDryRun(ctx, invoker)
				}
				assert.NoError(t, err)
				if jsonOutput {
					var decoded CliDryRunOutput
					assert.NoError(t, json.Unmarshal(stdout.Bytes(), &decoded))
					assert.Equal(t, want, decoded.Body)
				} else {
					assert.Contains(t, stdout.String(), want)
				}
				assert.NotContains(t, stdout.String(), "FAKE_SECRET_123")
				assert.NotContains(t, stderr.String(), "FAKE_SECRET_123")
				assert.NotContains(t, stderr.String(), tc.body)
				assert.Empty(t, stderr.String())
				assert.Equal(t, tc.body, string(req.Content), "dry-run must not mutate the request")
			})
		}
	}
}

func TestProcessCliDryRunOpenapi(t *testing.T) {
	stdout := new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, new(bytes.Buffer))
	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)

	product := &meta.Product{Code: "sls", Version: "2020-12-30"}
	api := &testLegacyAPI{Name: "GetLogStore", Product: product}
	profile := &config.Profile{RegionId: "cn-hangzhou", Endpoint: "cn-hangzhou.log.aliyuncs.com"}

	oc := &OpenapiContext{
		HttpContext: &HttpContext{
			profile: profile,
			product: product,
			openapiRequest: &openapiutil.OpenApiRequest{
				Headers: map[string]*string{
					"Content-Type": tea.String("application/json"),
				},
				Query: map[string]*string{},
			},
			openapiParams: newOpenapiParams("GET", "/logstores/my-store", "GetLogStore", "2020-12-30"),
		},
		method: "GET",
		path:   "/logstores/[logstoreName]",
		api:    canonicalTestAPI(api),
	}

	err := processCliDryRunOpenapi(ctx, oc)
	assert.Nil(t, err)

	output := stdout.String()
	assert.Contains(t, output, "Style:    ROA")
	assert.Contains(t, output, "Endpoint: cn-hangzhou.log.aliyuncs.com")
	assert.Contains(t, output, "Action:   GetLogStore")
}

func TestProcessCliDryRunOpenapiJson(t *testing.T) {
	stdout := new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, new(bytes.Buffer))
	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)

	product := &meta.Product{Code: "sls", Version: "2020-12-30"}
	api := &testLegacyAPI{Name: "GetLogStore", Product: product}
	profile := &config.Profile{RegionId: "cn-hangzhou", Endpoint: "cn-hangzhou.log.aliyuncs.com"}

	oc := &OpenapiContext{
		HttpContext: &HttpContext{
			profile: profile,
			product: product,
			openapiRequest: &openapiutil.OpenApiRequest{
				Headers: map[string]*string{
					"Content-Type": tea.String("application/json"),
				},
				Query: map[string]*string{},
			},
			openapiParams: newOpenapiParams("GET", "/logstores/my-store", "GetLogStore", "2020-12-30"),
		},
		method: "GET",
		path:   "/logstores/[logstoreName]",
		api:    canonicalTestAPI(api),
	}

	err := processCliDryRunOpenapiJson(ctx, oc)
	assert.Nil(t, err)

	output := stdout.String()
	assert.Contains(t, output, "\"style\": \"ROA\"")
	assert.Contains(t, output, "GetLogStore")

	var parsed CliDryRunOutput
	err = json.Unmarshal([]byte(strings.TrimSpace(output)), &parsed)
	assert.Nil(t, err)
	assert.Equal(t, "ROA", parsed.Style)
	assert.Equal(t, "cn-hangzhou.log.aliyuncs.com", parsed.Endpoint)
}

func TestProcessInvoke_CliDryRun_RPC(t *testing.T) {
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, stderr)
	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)

	skipflag := config.NewSkipSecureVerify()
	skipflag.SetAssigned(true)
	ctx.Flags().Add(skipflag)

	regionflag := config.NewRegionFlag()
	regionflag.SetAssigned(true)
	regionflag.SetValue("cn-hangzhou")
	ctx.Flags().Add(regionflag)

	endpointflag := config.NewEndpointFlag()
	endpointflag.SetAssigned(true)
	endpointflag.SetValue("ecs.cn-hangzhou.aliyuncs.com")
	ctx.Flags().Add(endpointflag)

	VersionFlag(ctx.Flags()).SetAssigned(true)
	VersionFlag(ctx.Flags()).SetValue("2014-05-26")

	ForceFlag(ctx.Flags()).SetAssigned(true)
	CliDryRunFlag(ctx.Flags()).SetAssigned(true)

	profile := config.Profile{
		Language:        "en",
		Mode:            "AK",
		AccessKeyId:     "accesskeyid",
		AccessKeySecret: "accesskeysecret",
		RegionId:        "cn-hangzhou",
	}
	command := NewCommando(stdout, profile)

	err := command.processInvoke(ctx, "ecs", "DescribeRegions", "")
	assert.Nil(t, err)

	output := stdout.String()
	assert.Contains(t, output, "Style:    RPC")
	assert.Contains(t, output, "Action:   DescribeRegions")
	assert.Contains(t, output, "Version:  2014-05-26")
	assert.Contains(t, output, "Endpoint: ecs.cn-hangzhou.aliyuncs.com")
}

func TestProcessInvoke_CliDryRunJson_RPC(t *testing.T) {
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, stderr)
	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)

	skipflag := config.NewSkipSecureVerify()
	skipflag.SetAssigned(true)
	ctx.Flags().Add(skipflag)

	regionflag := config.NewRegionFlag()
	regionflag.SetAssigned(true)
	regionflag.SetValue("cn-hangzhou")
	ctx.Flags().Add(regionflag)

	endpointflag := config.NewEndpointFlag()
	endpointflag.SetAssigned(true)
	endpointflag.SetValue("ecs.cn-hangzhou.aliyuncs.com")
	ctx.Flags().Add(endpointflag)

	VersionFlag(ctx.Flags()).SetAssigned(true)
	VersionFlag(ctx.Flags()).SetValue("2014-05-26")

	ForceFlag(ctx.Flags()).SetAssigned(true)
	DryRunJsonFlag(ctx.Flags()).SetAssigned(true)

	profile := config.Profile{
		Language:        "en",
		Mode:            "AK",
		AccessKeyId:     "accesskeyid",
		AccessKeySecret: "accesskeysecret",
		RegionId:        "cn-hangzhou",
	}
	command := NewCommando(stdout, profile)

	err := command.processInvoke(ctx, "ecs", "DescribeRegions", "")
	assert.Nil(t, err)

	output := strings.TrimSpace(stdout.String())
	var parsed CliDryRunOutput
	err = json.Unmarshal([]byte(output), &parsed)
	assert.Nil(t, err)
	assert.Equal(t, "RPC", parsed.Style)
	assert.Equal(t, "DescribeRegions", parsed.Action)
	assert.Equal(t, "2014-05-26", parsed.Version)
	assert.Equal(t, "ecs.cn-hangzhou.aliyuncs.com", parsed.Endpoint)
}

func newLegacyDryRunInvoker(t *testing.T, headerValues ...string) (*cli.Context, *bytes.Buffer, Invoker) {
	t.Helper()
	cp := &config.Profile{
		Mode:            config.AuthenticateMode("AK"),
		AccessKeyId:     "akid",
		AccessKeySecret: "aksecret",
		RegionId:        "cn-hangzhou",
	}
	inv := NewBasicInvoker(cp)
	stdout := new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, new(bytes.Buffer))

	skip := config.NewSkipSecureVerify()
	skip.SetAssigned(true)
	ctx.Flags().Add(skip)

	region := config.NewRegionFlag()
	region.SetAssigned(true)
	region.SetValue("cn-hangzhou")
	ctx.Flags().Add(region)
	ctx.Flags().Add(config.NewRegionIdFlag())

	endpoint := config.NewEndpointFlag()
	endpoint.SetAssigned(true)
	endpoint.SetValue("ecs.cn-hangzhou.aliyuncs.com")
	ctx.Flags().Add(endpoint)

	version := NewVersionFlag()
	version.SetAssigned(true)
	version.SetValue("2014-05-26")
	ctx.Flags().Add(version)

	header := NewHeaderFlag()
	header.SetValues(headerValues)
	ctx.Flags().Add(header)

	dry := NewCliDryRunFlag()
	dry.SetAssigned(true)
	ctx.Flags().Add(dry)

	product := &meta.Product{Code: "Ecs", Version: "2014-05-26", ApiStyle: "rpc"}
	if err := inv.Init(ctx, product); err != nil {
		t.Fatalf("init: %v", err)
	}
	return ctx, stdout, &RpcInvoker{BasicInvoker: inv}
}

func TestLegacyDryRunPreviewKeepsExplicitUserAgent(t *testing.T) {
	for _, tc := range []struct {
		name   string
		header string
	}{
		{name: "canonical", header: "User-Agent=review-marker"},
		{name: "lowercase", header: "user-agent=review-marker"},
		{name: "padded name", header: " User-Agent =review-marker"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := strings.TrimSpace(strings.SplitN(tc.header, "=", 2)[0])

			ctx, stdout, inv := newLegacyDryRunInvoker(t, tc.header)
			assert.NoError(t, processCliDryRun(ctx, inv))
			assert.Contains(t, stdout.String(), "Headers:")
			assert.Contains(t, stdout.String(), key+": review-marker")

			ctx, stdout, inv = newLegacyDryRunInvoker(t, tc.header)
			assert.NoError(t, processCliDryRunJson(ctx, inv))
			var parsed CliDryRunOutput
			assert.Nil(t, json.Unmarshal([]byte(strings.TrimSpace(stdout.String())), &parsed))
			assert.Equal(t, "review-marker", parsed.Headers[key])
		})
	}
}

func TestLegacyDryRunPreviewKeepsOtherHeaders(t *testing.T) {
	ctx, stdout, inv := newLegacyDryRunInvoker(t, "X-Custom=kept")
	assert.NoError(t, processCliDryRun(ctx, inv))
	assert.Contains(t, stdout.String(), "X-Custom: kept")

	ctx, stdout, inv = newLegacyDryRunInvoker(t, "X-Custom=kept")
	assert.NoError(t, processCliDryRunJson(ctx, inv))
	var parsed CliDryRunOutput
	assert.Nil(t, json.Unmarshal([]byte(strings.TrimSpace(stdout.String())), &parsed))
	assert.Equal(t, "kept", parsed.Headers["X-Custom"])
}

func TestClientDryRunJSONWithoutCredentialsMasksRequestSecrets(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_IGNORE_PROFILE", "TRUE")

	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, stderr)
	cmd := &cli.Command{Name: "aliyun", EnableUnknownFlag: true}
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	DryRunJsonFlag(ctx.Flags()).SetAssigned(true)

	password := &cli.Flag{Name: "Password"}
	password.SetAssigned(true)
	password.SetValue("request-secret-value")
	ctx.UnknownFlags().Add(password)

	product := meta.Product{
		Code:     "demo",
		Version:  "2026-01-01",
		ApiStyle: "rpc",
		ApiNames: []string{"CreateThing"},
		RegionalEndpoints: map[string]string{
			"cn-hangzhou": "demo.cn-hangzhou.aliyuncs.com",
		},
	}
	repo, err := meta.MockLoadRepository([]meta.Product{product})
	assert.NoError(t, err)
	canonicalRepo := newFakeCanonicalRepo()
	canonicalRepo.AddAPI("demo", product.Version, &canonicalmeta.API{
		Name:     "CreateThing",
		Protocol: "HTTPS",
		Method:   "POST",
		Parameters: []canonicalmeta.Parameter{
			{Name: "password", RawName: "Password", Type: "string", Required: true, Location: "query"},
		},
	})

	command := NewCommando(stdout, config.NewProfile("default"))
	command.library = &Library{builtinRepo: repo, canonicalRepo: canonicalRepo}

	err = command.main(ctx, []string{"demo", "CreateThing"})
	assert.NoError(t, err)
	assert.Empty(t, stderr.String())

	var output CliDryRunOutput
	assert.NoError(t, json.Unmarshal([]byte(strings.TrimSpace(stdout.String())), &output))
	assert.Equal(t, "demo.cn-hangzhou.aliyuncs.com", output.Endpoint)
	assert.Equal(t, "requ***", output.Query["Password"])
	assert.NotContains(t, stdout.String(), "request-secret-value")
}

func TestClientDryRunDoesNotResolveDynamicCredential(t *testing.T) {
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, stderr)
	cmd := &cli.Command{Name: "aliyun", EnableUnknownFlag: true}
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	DryRunJsonFlag(ctx.Flags()).SetAssigned(true)
	ForceFlag(ctx.Flags()).SetAssigned(true)

	profile := config.Profile{
		Mode:           config.CredentialsURI,
		CredentialsURI: "://must-not-be-resolved",
		RegionId:       "cn-hangzhou",
	}
	command := NewCommando(stdout, profile)
	repo, err := meta.MockLoadRepository([]meta.Product{{
		Code:     "demo",
		Version:  "2026-01-01",
		ApiStyle: "rpc",
		RegionalEndpoints: map[string]string{
			"cn-hangzhou": "demo.cn-hangzhou.aliyuncs.com",
		},
	}})
	assert.NoError(t, err)
	command.library.builtinRepo = repo

	err = command.processInvoke(ctx, "demo", "DescribeThings", "")
	assert.NoError(t, err)
	assert.Contains(t, stdout.String(), `"endpoint": "demo.cn-hangzhou.aliyuncs.com"`)
}

func TestProcessInvoke_CliDryRunJson_UsesProductRegionalEndpointWithoutAPIEndpointMap(t *testing.T) {
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, stderr)
	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)

	DryRunJsonFlag(ctx.Flags()).SetAssigned(true)

	profile := config.Profile{
		Language:        "en",
		Mode:            "AK",
		AccessKeyId:     "accesskeyid",
		AccessKeySecret: "accesskeysecret",
		RegionId:        "cn-hangzhou",
	}
	command := NewCommando(stdout, profile)
	repo, err := meta.MockLoadRepository([]meta.Product{
		{
			Code:     "demo",
			Version:  "2026-01-01",
			ApiStyle: "rpc",
			ApiNames: []string{"DescribeThings"},
			RegionalEndpoints: map[string]string{
				"cn-hangzhou": "demo.cn-hangzhou.aliyuncs.com",
			},
		},
	})
	assert.Nil(t, err)
	command.library.builtinRepo = repo
	canonicalRepo := newFakeCanonicalRepo()
	canonicalRepo.AddAPI("demo", "2026-01-01", &canonicalmeta.API{
		Name:       "DescribeThings",
		Protocol:   "HTTPS",
		Method:     "POST",
		Parameters: []canonicalmeta.Parameter{},
	})
	command.library.canonicalRepo = canonicalRepo

	err = command.processInvoke(ctx, "demo", "DescribeThings", "")
	assert.Nil(t, err)

	output := strings.TrimSpace(stdout.String())
	var parsed CliDryRunOutput
	err = json.Unmarshal([]byte(output), &parsed)
	assert.Nil(t, err)
	assert.Equal(t, "RPC", parsed.Style)
	assert.Equal(t, "DescribeThings", parsed.Action)
	assert.Equal(t, "demo.cn-hangzhou.aliyuncs.com", parsed.Endpoint)
}

func TestProcessInvoke_CliDryRunJson_UsesProductRegionalVpcEndpointWithoutAPIEndpointMap(t *testing.T) {
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, stderr)
	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)

	DryRunJsonFlag(ctx.Flags()).SetAssigned(true)

	profile := config.Profile{
		Language:        "en",
		Mode:            "AK",
		AccessKeyId:     "accesskeyid",
		AccessKeySecret: "accesskeysecret",
		RegionId:        "cn-hangzhou",
		EndpointType:    "vpc",
	}
	command := NewCommando(stdout, profile)
	repo, err := meta.MockLoadRepository([]meta.Product{
		{
			Code:     "demo",
			Version:  "2026-01-01",
			ApiStyle: "rpc",
			ApiNames: []string{"DescribeThings"},
			RegionalEndpoints: map[string]string{
				"cn-hangzhou": "demo.cn-hangzhou.aliyuncs.com",
			},
			RegionalVpcEndpoints: map[string]string{
				"cn-hangzhou": "demo-vpc.cn-hangzhou.aliyuncs.com",
			},
		},
	})
	assert.Nil(t, err)
	command.library.builtinRepo = repo
	canonicalRepo := newFakeCanonicalRepo()
	canonicalRepo.AddAPI("demo", "2026-01-01", &canonicalmeta.API{
		Name:       "DescribeThings",
		Protocol:   "HTTPS",
		Method:     "POST",
		Parameters: []canonicalmeta.Parameter{},
	})
	command.library.canonicalRepo = canonicalRepo

	err = command.processInvoke(ctx, "demo", "DescribeThings", "")
	assert.Nil(t, err)

	output := strings.TrimSpace(stdout.String())
	var parsed CliDryRunOutput
	err = json.Unmarshal([]byte(output), &parsed)
	assert.Nil(t, err)
	assert.Equal(t, "RPC", parsed.Style)
	assert.Equal(t, "DescribeThings", parsed.Action)
	assert.Equal(t, "demo-vpc.cn-hangzhou.aliyuncs.com", parsed.Endpoint)
}

func TestProcessInvoke_CliDryRun_ROA(t *testing.T) {
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, stderr)
	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)

	skipflag := config.NewSkipSecureVerify()
	skipflag.SetAssigned(true)
	ctx.Flags().Add(skipflag)

	regionflag := config.NewRegionFlag()
	regionflag.SetAssigned(true)
	regionflag.SetValue("cn-hangzhou")
	ctx.Flags().Add(regionflag)

	endpointflag := config.NewEndpointFlag()
	endpointflag.SetAssigned(true)
	endpointflag.SetValue("cs.cn-hangzhou.aliyuncs.com")
	ctx.Flags().Add(endpointflag)

	ForceFlag(ctx.Flags()).SetAssigned(true)
	CliDryRunFlag(ctx.Flags()).SetAssigned(true)

	profile := config.Profile{
		Language:        "en",
		Mode:            "AK",
		AccessKeyId:     "accesskeyid",
		AccessKeySecret: "accesskeysecret",
		RegionId:        "cn-hangzhou",
	}
	command := NewCommando(stdout, profile)
	repo, err := meta.MockLoadRepository([]meta.Product{
		{Code: "cs", Version: "2015-12-15", ApiStyle: "restful"},
	})
	assert.Nil(t, err)
	command.library.builtinRepo = repo

	err = command.processInvoke(ctx, "cs", "GET", "/clusters")
	assert.Nil(t, err)

	output := stdout.String()
	assert.Contains(t, output, "Style:    ROA")
	assert.Contains(t, output, "Method:   GET")
	assert.Contains(t, output, "Pathname: /clusters")
	assert.Contains(t, output, "Endpoint: cs.cn-hangzhou.aliyuncs.com")
}

func TestProcessInvoke_CliDryRunJson_ROA(t *testing.T) {
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, stderr)
	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)

	skipflag := config.NewSkipSecureVerify()
	skipflag.SetAssigned(true)
	ctx.Flags().Add(skipflag)

	regionflag := config.NewRegionFlag()
	regionflag.SetAssigned(true)
	regionflag.SetValue("cn-hangzhou")
	ctx.Flags().Add(regionflag)

	endpointflag := config.NewEndpointFlag()
	endpointflag.SetAssigned(true)
	endpointflag.SetValue("cs.cn-hangzhou.aliyuncs.com")
	ctx.Flags().Add(endpointflag)

	ForceFlag(ctx.Flags()).SetAssigned(true)
	DryRunJsonFlag(ctx.Flags()).SetAssigned(true)

	profile := config.Profile{
		Language:        "en",
		Mode:            "AK",
		AccessKeyId:     "accesskeyid",
		AccessKeySecret: "accesskeysecret",
		RegionId:        "cn-hangzhou",
	}
	command := NewCommando(stdout, profile)
	repo, err := meta.MockLoadRepository([]meta.Product{
		{Code: "cs", Version: "2015-12-15", ApiStyle: "restful"},
	})
	assert.Nil(t, err)
	command.library.builtinRepo = repo

	err = command.processInvoke(ctx, "cs", "GET", "/clusters")
	assert.Nil(t, err)

	output := strings.TrimSpace(stdout.String())
	var parsed CliDryRunOutput
	err = json.Unmarshal([]byte(output), &parsed)
	assert.Nil(t, err)
	assert.Equal(t, "ROA", parsed.Style)
	assert.Equal(t, "GET", parsed.Method)
	assert.Equal(t, "/clusters", parsed.Pathname)
	assert.Equal(t, "cs.cn-hangzhou.aliyuncs.com", parsed.Endpoint)
}

func TestFormatCliDryRunHuman_RPC(t *testing.T) {
	out := &CliDryRunOutput{
		Style:    "RPC",
		Endpoint: "ecs.cn-hangzhou.aliyuncs.com",
		Method:   "POST",
		Headers:  map[string]string{"Content-Type": "application/json"},
		Action:   "DescribeInstances",
		Version:  "2014-05-26",
		Query:    map[string]string{"RegionId": "cn-hangzhou"},
	}

	s := formatCliDryRunHuman(out)
	assert.Contains(t, s, "Style:    RPC")
	assert.Contains(t, s, "Endpoint: ecs.cn-hangzhou.aliyuncs.com")
	assert.Contains(t, s, "Method:   POST")
	assert.Contains(t, s, "Action:   DescribeInstances")
	assert.Contains(t, s, "Version:  2014-05-26")
	assert.Contains(t, s, "Content-Type: application/json")
	assert.Contains(t, s, "RegionId = cn-hangzhou")
	assert.True(t, strings.HasPrefix(s, "---\n"))
	assert.True(t, strings.HasSuffix(s, "---"))
}

func TestFormatCliDryRunHuman_ROA(t *testing.T) {
	out := &CliDryRunOutput{
		Style:       "ROA",
		Endpoint:    "cs.cn-hangzhou.aliyuncs.com",
		Method:      "GET",
		Headers:     map[string]string{},
		PathPattern: "/clusters/[ClusterId]",
		Pathname:    "/clusters/c123",
		PathParams:  map[string]string{"ClusterId": "c123"},
	}

	s := formatCliDryRunHuman(out)
	assert.Contains(t, s, "Style:    ROA")
	assert.Contains(t, s, "PathPattern: /clusters/[ClusterId]")
	assert.Contains(t, s, "Pathname: /clusters/c123")
	assert.Contains(t, s, "ClusterId = c123")
	assert.NotContains(t, s, "Action:")
	assert.NotContains(t, s, "Version:")
}

func TestFormatCliDryRunHuman_WithBody(t *testing.T) {
	out := &CliDryRunOutput{
		Style:      "RPC",
		Endpoint:   "ecs.cn-hangzhou.aliyuncs.com",
		Method:     "POST",
		Headers:    map[string]string{},
		Action:     "RunInstances",
		Version:    "2014-05-26",
		Body:       `{"InstanceType":"ecs.g6.large"}`,
		BodyFormat: "raw",
	}

	s := formatCliDryRunHuman(out)
	assert.Contains(t, s, "Body[raw]:")
	assert.Contains(t, s, `{"InstanceType":"ecs.g6.large"}`)
}

func TestFormatCliDryRunHuman_Minimal(t *testing.T) {
	out := &CliDryRunOutput{
		Style:    "RPC",
		Endpoint: "ecs.cn-hangzhou.aliyuncs.com",
		Method:   "GET",
		Headers:  map[string]string{},
		Action:   "DescribeRegions",
		Version:  "2014-05-26",
	}

	s := formatCliDryRunHuman(out)
	assert.NotContains(t, s, "PathPattern:")
	assert.NotContains(t, s, "Pathname:")
	assert.NotContains(t, s, "PathParams:")
	assert.NotContains(t, s, "Query:")
	assert.NotContains(t, s, "Body[")
}

func TestCliDryRunFlag_Definition(t *testing.T) {
	flag := NewCliDryRunFlag()
	assert.Equal(t, "cli-dry-run", flag.Name)
	assert.Equal(t, cli.AssignedNone, flag.AssignedMode)
	assert.Contains(t, flag.ExcludeWith, DryRunFlagName)
	assert.Contains(t, flag.ExcludeWith, CliDryRunJsonFlagName)
}

func TestCliDryRunFlag_Accessor(t *testing.T) {
	fs := cli.NewFlagSet()
	fs.Add(NewCliDryRunFlag())
	f := CliDryRunFlag(fs)
	assert.NotNil(t, f)
	assert.Equal(t, CliDryRunFlagName, f.Name)
}

func TestDryRunFlag_ExcludesCliDryRun(t *testing.T) {
	flag := NewDryRunFlag()
	assert.Contains(t, flag.ExcludeWith, CliDryRunFlagName)
}

func TestDryRunJsonFlag_ExcludesCliDryRun(t *testing.T) {
	flag := NewDryRunJsonFlag()
	assert.Contains(t, flag.ExcludeWith, CliDryRunFlagName)
}

func TestEstimateCostFlag_ExcludesCliDryRun(t *testing.T) {
	flag := NewEstimateCostFlag()
	assert.Contains(t, flag.ExcludeWith, CliDryRunFlagName)
}

func TestQuietFlag_ExcludesCliDryRun(t *testing.T) {
	flag := NewQuietFlag()
	assert.Contains(t, flag.ExcludeWith, CliDryRunFlagName)
}

func TestBuildCliDryRunFromInvoker_NoQuery(t *testing.T) {
	req := legacyapi.NewRequest()
	req.Domain = "ecs.cn-hangzhou.aliyuncs.com"
	req.Method = "GET"
	req.ApiName = "DescribeRegions"
	req.Version = "2014-05-26"
	req.Product = "Ecs"

	invoker := &ForceRpcInvoker{
		BasicInvoker: &BasicInvoker{request: req},
		method:       "DescribeRegions",
	}

	out := buildCliDryRunFromInvoker(invoker)
	assert.Nil(t, out.Query)
}

func TestBuildCliDryRunFromOpenapi_EmptyQuery(t *testing.T) {
	product := &meta.Product{Code: "sls", Version: "2020-12-30"}
	api := &testLegacyAPI{Name: "ListProject", Product: product}
	profile := &config.Profile{RegionId: "cn-hangzhou", Endpoint: "cn-hangzhou.log.aliyuncs.com"}

	oc := &OpenapiContext{
		HttpContext: &HttpContext{
			profile: profile,
			product: product,
			openapiRequest: &openapiutil.OpenApiRequest{
				Headers: map[string]*string{},
				Query:   map[string]*string{},
			},
			openapiParams: newOpenapiParams("GET", "/", "ListProject", "2020-12-30"),
		},
		method: "GET",
		path:   "/",
		api:    canonicalTestAPI(api),
	}

	out := buildCliDryRunFromOpenapi(oc)
	assert.Nil(t, out.Query)
}

// helper to build openapiParams for tests
func newOpenapiParams(method, pathname, action, version string) *openapiClient.Params {
	return &openapiClient.Params{
		Method:   tea.String(method),
		Pathname: tea.String(pathname),
		Action:   tea.String(action),
		Version:  tea.String(version),
	}
}

func TestCliDryRunExplicitContentTypes(t *testing.T) {
	const body = `<Name>visible</Name><Password>FAKE_SECRET_123</Password>`
	omitted := fmt.Sprintf("(body omitted: %d bytes of unparseable content)", len(body))
	for _, tc := range []struct{ contentType, want string }{
		{"application/xml", omitted},
		{"application/octet-stream", omitted},
		{"application/x-custom-format", omitted},
	} {
		t.Run(tc.contentType, func(t *testing.T) {
			req := legacyapi.NewRequest()
			req.Content = []byte(body)
			req.Headers["cOnTeNt-TyPe"] = tc.contentType
			classic := buildCliDryRunFromInvoker(&RestfulInvoker{BasicInvoker: &BasicInvoker{request: req}})
			oc := &OpenapiContext{
				HttpContext: &HttpContext{openapiRequest: &openapiutil.OpenApiRequest{Body: []byte(body)}},
				api:         &canonicalmeta.API{Operation: &canonicalmeta.Operation{ContentType: tc.contentType}},
			}
			for _, out := range []*CliDryRunOutput{classic, buildCliDryRunFromOpenapi(oc)} {
				assert.Equal(t, tc.want, out.Body)
				assert.NotContains(t, out.Body, "FAKE_SECRET_123")
				assert.Contains(t, formatCliDryRunHuman(out), tc.want)
				encoded, err := marshalCliDryRunOutput(out)
				assert.NoError(t, err)
				assert.NotContains(t, encoded, "FAKE_SECRET_123")
				var decoded CliDryRunOutput
				assert.NoError(t, json.Unmarshal([]byte(encoded), &decoded))
				assert.Equal(t, tc.want, decoded.Body)
			}
			assert.Equal(t, body, string(req.Content))
			assert.Equal(t, body, string(oc.openapiRequest.Body.([]byte)))
		})
	}
}

func TestCliDryRunDetectsFormRegardlessOfContentType(t *testing.T) {
	const body = `password=example-secret&note=hello%20world&ext_params={key=example-string}`
	const want = `password=exam***&note=hello%20world&ext_params={key=example-string}`
	for _, contentType := range []string{"", "application/json", "application/x-www-form-urlencoded", "application/octet-stream"} {
		t.Run(contentType, func(t *testing.T) {
			req := legacyapi.NewRequest()
			req.Content = []byte(body)
			req.Headers["Content-Type"] = contentType
			classic := buildCliDryRunFromInvoker(&RestfulInvoker{BasicInvoker: &BasicInvoker{request: req}})
			oc := &OpenapiContext{HttpContext: &HttpContext{
				openapiRequest: &openapiutil.OpenApiRequest{Body: body, Headers: map[string]*string{"Content-Type": tea.String(contentType)}},
				openapiParams:  &openapiClient.Params{ReqBodyType: tea.String("raw")},
			}}
			assert.Equal(t, want, classic.Body)
			assert.Equal(t, want, buildCliDryRunFromOpenapi(oc).Body)
			assert.Equal(t, body, string(req.Content))
			assert.Equal(t, body, oc.openapiRequest.Body)
		})
	}
}
