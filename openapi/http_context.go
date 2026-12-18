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
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	popgateway "github.com/alibabacloud-go/alibabacloud-gateway-pop/client"
	slsgateway "github.com/alibabacloud-go/alibabacloud-gateway-sls/client"
	openapiClient "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	openapiutil "github.com/alibabacloud-go/darabonba-openapi/v2/utils"
	openapiTeaUtils "github.com/alibabacloud-go/tea-utils/v2/service"
	"github.com/alibabacloud-go/tea/dara"
	"github.com/alibabacloud-go/tea/tea"
	"github.com/aliyun/aliyun-cli/v3/canonicalmeta"
	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/aliyun/aliyun-cli/v3/meta"
	slsUtils "github.com/aliyun/aliyun-cli/v3/sls"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/otel"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/throttlingretry"
	"github.com/aliyun/aliyun-cli/v3/uahost"
	"github.com/aliyun/aliyun-openapi-runtime/endpoint"
	runtimemeta "github.com/aliyun/aliyun-openapi-runtime/meta"
)

func ShouldUseOpenapi(ctx *cli.Context, product *meta.Product) bool {
	// SLS is routed through the darabonba-openapi/v2 channel (v3 signature).
	// Should be applied to all products later.
	switch strings.ToLower(product.Code) {
	case "sls":
		return true
	}
	return false
}

var hookHttpContextCall = func(fn func() error) func() error {
	return fn
}

var hookHttpContextGetResponse = func(fn func() (string, error)) func() (string, error) {
	return fn
}

func GetOpenapiClient(cp *config.Profile, ctx *cli.Context, product *meta.Product) (client *openapiClient.Client, err error) {
	if cp.RegionId == "" {
		err = fmt.Errorf("default RegionId is empty! run `aliyun configure` first")
		return
	}
	credential, err := cp.GetCredential(ctx, nil)
	if err != nil {
		return
	}
	// Resolve provenance on the materialized profile: an external provider can
	// write cp.Endpoint, and the client below then dials that explicit endpoint,
	// so `ep` must follow the post-resolution value.
	endpointSource := uahost.EndpointSource(ctx, cp, product)
	// Read the chain after materialization so the recorded env-filled and
	// external-output types are used, not a pre-resolution guess.
	credentialPath := cp.CredentialPath()
	if err = cp.ValidateSignatureVersion(); err != nil {
		return nil, err
	}
	conf := openapiClient.Config{
		Credential: credential,
		RegionId:   tea.String(cp.RegionId),
		// AccessKeyId:     tea.String(cp.AccessKeyId),
		// AccessKeySecret: tea.String(cp.AccessKeySecret),
	}
	// Product legacy SignatureAlgorithm=v2 (e.g. FNF) outranks configured V4.
	useV4 := false
	legacy := strings.EqualFold(product.Code, "fnf") || strings.EqualFold(product.GetLowerCode(), "fnf")
	if legacy {
		conf.SignatureAlgorithm = tea.String("v2")
	} else if cp.SignatureVersion == config.SignatureVersionV4 {
		conf.SignatureVersion = tea.String(config.SignatureVersionV4)
		useV4 = true
	}
	if cp.Endpoint != "" {
		conf.Endpoint = tea.String(cp.Endpoint)
	} else if strings.ToLower(product.Code) == "sls" {
		conf.Endpoint = tea.String(cp.RegionId + ".log.aliyuncs.com") // should apply product template
	} else if product.LocationServiceCode == "" {
		// Products without a location service resolve their endpoint from the
		// static regional endpoint table.
		ep, e := product.GetEndpointWithType(cp.RegionId, cp.EndpointType)
		if e != nil {
			// An explicit --endpoint is applied as a request-time override, so a
			// failed table lookup is only fatal when no override is present.
			// Otherwise surface the resolution error (e.g. region not in the
			// table and no global endpoint) instead of sending a request with no host.
			if _, ok := config.EndpointFlag(ctx.Flags()).GetValue(); !ok {
				return nil, e
			}
		} else {
			conf.Endpoint = tea.String(ep)
		}
	}

	conf.SetUserAgent(uahost.BuildFull(ctx, cp, uahost.Options{
		Route:          uahost.RouteInner,
		EndpointSource: endpointSource,
		Features:       uahost.Features(ctx),
		MetadataSource: "b",
		CredentialPath: credentialPath,
	}))

	if cp.ReadTimeout > 0 {
		conf.SetReadTimeout(cp.ReadTimeout * 1000)
	}
	if cp.ConnectTimeout > 0 {
		conf.SetConnectTimeout(cp.ConnectTimeout * 1000)
	}
	if conf.Endpoint != nil {
		conf.Endpoint = tea.String(endpoint.WithSuffix(tea.StringValue(conf.Endpoint)))
	}
	client, err = openapiClient.NewClient(&conf)
	if err != nil {
		return
	}
	client.DisableSDKError = tea.Bool(true)
	isSls := strings.EqualFold(product.Code, "sls")
	if isSls {
		// The SLS gateway dereferences the credential while signing, so an
		// Anonymous profile (nil credential) would panic before any request.
		// Key on the actual profile mode: BearerToken with a custom header also
		// reports AuthType "Anonymous" but resolves a non-nil credential.
		if cp.Mode == config.Anonymous && credential == nil {
			return nil, fmt.Errorf("the SLS gateway used by aliyun CLI requires credentials for this request. Please switch from Anonymous mode to a profile with credentials (e.g. run `aliyun configure`)")
		}
		// SLS gateway handles host management, PutLogs protobuf/compression, and
		// implements ACS4 when SignatureVersion=v4 (see alibabacloud-gateway-sls);
		// do not swap in POP.
		gateway, gerr := slsgateway.NewClient()
		if gerr != nil {
			return nil, fmt.Errorf("init sls gateway failed, %s", gerr)
		}
		client.Spi = gateway
		return client, nil
	}
	if useV4 {
		// Generic OpenAPI products sign ACS4 through the POP gateway SPI.
		productId := strings.TrimSpace(product.Code)
		if productId == "" {
			productId = product.GetLowerCode()
		}
		client.ProductId = tea.String(productId)
		gateway, gerr := popgateway.NewClient()
		if gerr != nil {
			return nil, fmt.Errorf("init signature v4 gateway failed, %s", gerr)
		}
		if err = client.SetGatewayClient(gateway); err != nil {
			return nil, fmt.Errorf("set signature v4 gateway failed, %s", err)
		}
	}
	return client, err
}

// initClientError marks a client-initialization failure at the v1/camel
// HttpContext boundary. It preserves the original message and unwrap chain for
// telemetry and transport sanitization, while letting the error normalizer keep
// this boundary's plain text output instead of the OAuth re-authentication
// envelope used by already-JSON OAuth paths.
type initClientError struct {
	cause error
}

func newInitClientError(cause error) *initClientError {
	return &initClientError{cause: cause}
}

func (e *initClientError) Error() string {
	return "init openapi client failed, " + e.cause.Error()
}

func (e *initClientError) Unwrap() error {
	return e.cause
}

func openapiThrottlingRetryConfig(ctx *cli.Context) *throttlingretry.Config {
	cfg, err := throttlingretry.LoadEffective(config.GetConfigDir(ctx))
	if err != nil {
		return throttlingretry.Default()
	}
	return cfg
}

func openapiThrottlingRetryEnabled(cfg *throttlingretry.Config) bool {
	if cfg.Enabled != nil && !*cfg.Enabled {
		return false
	}
	return true
}

func openapiThrottlingRetryMaxAttempts(cfg *throttlingretry.Config) int {
	maxAttempts := cfg.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = defaultThrottlingRetryMaxAttempts
	}
	return maxAttempts
}

func openapiThrottlingRetryMaxDelayMS(cfg *throttlingretry.Config) int64 {
	maxDelay := cfg.MaxDelayMS
	if maxDelay <= 0 {
		maxDelay = defaultThrottlingRetryMaxDelayMS
	}
	return maxDelay
}

func openapiThrottlingRetryDelay(err error, cfg *throttlingretry.Config) (int64, bool) {
	if !openapiThrottlingRetryEnabled(cfg) {
		return 0, false
	}

	var throttlingErr *openapiClient.ThrottlingError
	if !errors.As(err, &throttlingErr) {
		return 0, false
	}

	retryAfter := throttlingErr.GetRetryAfter()
	if retryAfter == nil || *retryAfter < 0 {
		return 0, false
	}

	delayMS := *retryAfter
	if maxDelay := openapiThrottlingRetryMaxDelayMS(cfg); maxDelay > 0 && delayMS > maxDelay {
		delayMS = maxDelay
	}
	return delayMS, true
}

func applyOpenAPIRetryHeaders(headers map[string]*string, retryAttempt int, delayMS int64) {
	if retryAttempt <= 0 || headers == nil {
		return
	}
	headers["x-acs-retry-attempts"] = tea.String(fmt.Sprintf("%d", retryAttempt))
	headers["x-acs-retry-delay"] = tea.String(fmt.Sprintf("%d", delayMS))
}

func GetContentFromApiResponse(response map[string]any) string {
	out := ""
	responseBody := response["body"]
	if responseBody == nil {
		return out
	}
	switch v := responseBody.(type) {
	case string:
		out = v
	case map[string]any, []any:
		jsonData, _ := json.Marshal(v)
		out = string(jsonData)
	case []byte:
		out = string(v)
	default:
		out = fmt.Sprintf("%v", v)
	}
	return out
}

type HttpInvoker interface {
	getRequest() *openapiutil.OpenApiRequest
	Prepare(ctx *cli.Context) error
	Call() error
	GetResponse() (string, error)
}

type HttpContext struct {
	profile         *config.Profile
	openapiClient   *openapiClient.Client
	openapiRequest  *openapiutil.OpenApiRequest
	openapiRuntime  *openapiTeaUtils.RuntimeOptions
	openapiParams   *openapiClient.Params
	openapiResponse map[string]any
	product         *meta.Product
	uaBuilder       func() string
	endpointSource  string
	credentialPath  []string

	throttlingRetryConfig *throttlingretry.Config
}

func NewHttpContext(cp *config.Profile) *HttpContext {
	return &HttpContext{profile: cp}
}

func (a *HttpContext) getRequest() *openapiutil.OpenApiRequest {
	return a.openapiRequest
}

func (a *HttpContext) Init(ctx *cli.Context, product *meta.Product) error {
	if err := endpoint.Validate(); err != nil {
		return err
	}
	var err error
	dryRun := clientDryRunAssigned(ctx)
	if !dryRun {
		initThrottlingLog(ctx)
	}
	a.product = product
	a.openapiRequest = &openapiutil.OpenApiRequest{
		Query:   map[string]*string{},
		Headers: map[string]*string{},
		HostMap: map[string]*string{},
	}
	a.openapiParams = &openapiClient.Params{}
	a.openapiParams.AuthType = tea.String(a.profile.OpenAPIAuthType())
	a.openapiParams.Style = tea.String("ROA")
	a.openapiParams.ReqBodyType = tea.String("json")
	a.openapiParams.BodyType = tea.String("json")
	a.openapiParams.Protocol = tea.String("HTTPS")

	a.openapiRuntime = &openapiTeaUtils.RuntimeOptions{}
	if config.SkipSecureVerify(ctx.Flags()).IsAssigned() {
		a.openapiRuntime.SetIgnoreSSL(true)
	}
	if !dryRun {
		a.throttlingRetryConfig = openapiThrottlingRetryConfig(ctx)
	}

	if v, ok := config.EndpointFlag(ctx.Flags()).GetValue(); ok {
		a.openapiRequest.EndpointOverride = tea.String(endpoint.WithSuffix(v))
	}
	var headerCustom []string
	if ctx.Flags() != nil && HeaderFlag(ctx.Flags()) != nil {
		for _, s := range HeaderFlag(ctx.Flags()).GetValues() {
			if k, v, ok := cli.SplitStringWithPrefix(s, "="); ok {
				if strings.EqualFold(k, "user-agent") {
					// A custom User-Agent is customer text, never an override of
					// the generated official block.
					headerCustom = append(headerCustom, v)
					if dryRun {
						// Dry-run renders the assembled request without a client,
						// so keep the explicit header visible instead of dropping
						// what the user asked for.
						a.openapiRequest.Headers[k] = tea.String(v)
					}
					continue
				}
				a.openapiRequest.Headers[k] = tea.String(v)
			} else {
				return &InvalidHeaderError{
					Input:          s,
					ExpectedFormat: "HeaderName=Value",
					Err:            fmt.Errorf("invalid flag --header `%s` use `--header HeaderName=Value`", s),
				}
			}
		}
	}

	if dryRun {
		return nil
	}

	a.openapiClient, err = GetOpenapiClient(a.profile, ctx, product)
	if err != nil {
		return newInitClientError(err)
	}
	// GetOpenapiClient resolves credentials, so read the endpoint provenance
	// after it: an External provider may have supplied the endpoint this
	// client actually dials, which makes `ep` explicit.
	a.endpointSource = uahost.EndpointSource(ctx, a.profile, product)
	a.credentialPath = a.profile.CredentialPath()
	uaOptions := uahost.Options{
		Route:          uahost.RouteInner,
		EndpointSource: a.endpointSource,
		Features:       uahost.Features(ctx),
		MetadataSource: "b",
		CredentialPath: a.credentialPath,
	}
	if len(headerCustom) > 0 {
		uaOptions.ExtraCustomTexts = headerCustom
	}
	a.uaBuilder = func() string {
		return uahost.BuildFull(ctx, a.profile, uaOptions)
	}
	a.profile.InjectBearerTokenHeader(a.openapiRequest.Headers)
	otel.InjectTeaHeaders(a.openapiRequest.Headers)
	// 注：sls 等自建网关产品已在 selfBuiltGatewayProducts 中，下面的调用对它会直接跳过。
	applyCallContextTeaHeaders(product.Code, a.openapiRequest.Headers)

	// a.openapiRequest.Headers["x-acs-region-id"] = tea.String(a.profile.RegionId)
	return nil
}

func (a *HttpContext) Call() error {
	a.refreshUserAgent()
	cfg := a.throttlingRetryConfig
	if cfg == nil {
		cfg = throttlingretry.Default()
	}
	retried := false
	retryDelayMS := int64(0)
	maxAttempts := openapiThrottlingRetryMaxAttempts(cfg)
	for retryAttempt := 0; ; retryAttempt++ {
		if retryAttempt > 0 {
			applyOpenAPIRetryHeaders(a.openapiRequest.Headers, retryAttempt, retryDelayMS)
		}
		resp, err := httpContextExecuteFunc(a)
		a.openapiResponse = resp
		if err == nil {
			return nil
		}

		delayMS, ok := openapiThrottlingRetryDelay(err, cfg)
		if !ok || retryAttempt >= maxAttempts {
			if ok && retried {
				printThrottlingRetryExhausted(maxAttempts)
			}
			return dara.TeaSDKError(err)
		}

		printThrottlingRetryNotice(delayMS, retryAttempt+1, maxAttempts)
		retryDelayMS = delayMS
		time.Sleep(time.Duration(delayMS) * time.Millisecond)
		retried = true
	}
}

// refreshUserAgent rebuilds the official block for this invocation.
func (a *HttpContext) refreshUserAgent() {
	if a.openapiClient == nil || a.uaBuilder == nil {
		return
	}
	a.openapiClient.UserAgent = tea.String(a.uaBuilder())
}

var httpContextExecuteFunc = func(a *HttpContext) (map[string]interface{}, error) {
	// Products with a self-built gateway (e.g. sls) plug in a Spi that handles
	// host/endpoint management, so they go through Execute. Products without a
	// gateway use CallApi, which signs and sends the request directly
	// with the v3 (ACS3-HMAC-SHA256) algorithm and no Spi dependency.
	if a.openapiClient.Spi != nil {
		return a.openapiClient.Execute(a.openapiParams, a.openapiRequest, a.openapiRuntime)
	}
	return a.openapiClient.CallApi(a.openapiParams, a.openapiRequest, a.openapiRuntime)
}

// openapiCallSSEFunc launches the underlying SSE call in a goroutine. It is a
// package-level variable so tests can substitute a fake event producer.
var openapiCallSSEFunc = func(a *OpenapiContext, yield chan *openapiClient.SSEResponse, yieldErr chan error) {
	go a.openapiClient.CallSSEApi(a.openapiParams, a.openapiRequest, a.openapiRuntime, yield, yieldErr)
}

type OpenapiContext struct {
	*HttpContext
	method string
	path   string
	api    *canonicalmeta.API

	pathParams map[string]string
}

func (a *OpenapiContext) ProcessPullLogsHeaders(ctx *cli.Context) {
	a.openapiRequest.Headers["Accept-Encoding"] = tea.String("lz4")
	a.openapiRequest.Headers["accept"] = tea.String("application/x-protobuf")
	a.openapiParams.BodyType = tea.String("byte")
}

func (a *OpenapiContext) ProcessHeaders(ctx *cli.Context) error {
	for _, f := range ctx.UnknownFlags().Flags() {
		param := a.api.FindLegacyParameter(f.Name)
		if param == nil {
			return NewInvalidParameterErrorFromCanonical(f.Name, a.api, a.product.GetLowerCode(), ctx.Flags())
		}
		if param.LegacyPosition() != "header" {
			continue
		}
		value, _ := f.GetValue()
		if param.LegacyRequired() && value == "" {
			return fmt.Errorf("required parameter missing; %s is required", param.LegacyName())
		}
		a.openapiRequest.Headers[f.Name] = &value
	}
	if a.product.GetLowerCode() == "sls" && a.api.Name == "PullLogs" {
		a.ProcessPullLogsHeaders(ctx)
	}
	return nil
}

func decodePutLogsJSONObject(data []byte) (map[string]interface{}, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var obj map[string]interface{}
	if err := dec.Decode(&obj); err != nil {
		return nil, fmt.Errorf("parse json failed: %v", err)
	}
	if obj == nil {
		return nil, fmt.Errorf("parse json failed: body must be a JSON object")
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return nil, fmt.Errorf("parse json failed: unexpected trailing content")
	}
	return obj, nil
}

func canonicalizeMapKey(m map[string]interface{}, target string, aliases ...string) {
	if _, ok := m[target]; ok || len(m) == 0 {
		return
	}
	var sortedKeys []string
	candidates := make([]string, 0, 1+len(aliases))
	candidates = append(candidates, target)
	candidates = append(candidates, aliases...)
	for _, name := range candidates {
		if v, ok := m[name]; ok {
			m[target] = v
			delete(m, name)
			return
		}
		if sortedKeys == nil {
			sortedKeys = make([]string, 0, len(m))
			for k := range m {
				sortedKeys = append(sortedKeys, k)
			}
			sort.Strings(sortedKeys)
		}
		for _, k := range sortedKeys {
			if strings.EqualFold(k, name) {
				m[target] = m[k]
				delete(m, k)
				return
			}
		}
	}
}

func deleteIfNil(m map[string]interface{}, key string) {
	if v, ok := m[key]; ok && v == nil {
		delete(m, key)
	}
}

func normalizePutLogsKeyValueList(raw any) {
	items, ok := raw.([]interface{})
	if !ok {
		return
	}
	for _, item := range items {
		kv, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		canonicalizeMapKey(kv, "Key")
		canonicalizeMapKey(kv, "Value")
	}
}

// normalizePutLogsBody prepares a PutLogs JSON body for alibabacloud-gateway-sls,
// which serializes a map[string]interface{} (with json.Number timestamps) to
// protobuf and handles compression. Legacy CLI input used "Logs" instead of
// "LogItems", matched field names case-insensitively, and ignored explicit JSON
// null on optional fields (Topic, Source, LogTags, TimeNs), so normalize those
// before delegating to the gateway.
func normalizePutLogsBody(body any) (any, error) {
	if body == nil {
		return nil, nil
	}

	var logGroup map[string]interface{}
	switch v := body.(type) {
	case []byte:
		var err error
		logGroup, err = decodePutLogsJSONObject(v)
		if err != nil {
			return nil, err
		}
	case string:
		var err error
		logGroup, err = decodePutLogsJSONObject([]byte(v))
		if err != nil {
			return nil, err
		}
	case map[string]interface{}:
		logGroup = v
	default:
		return body, nil
	}

	canonicalizeMapKey(logGroup, "Topic")
	deleteIfNil(logGroup, "Topic")
	canonicalizeMapKey(logGroup, "Source")
	deleteIfNil(logGroup, "Source")
	canonicalizeMapKey(logGroup, "LogTags")
	deleteIfNil(logGroup, "LogTags")
	if tags, ok := logGroup["LogTags"]; ok {
		normalizePutLogsKeyValueList(tags)
	}
	canonicalizeMapKey(logGroup, "LogItems", "Logs")
	if logItems, ok := logGroup["LogItems"].([]interface{}); ok {
		for _, rawItem := range logItems {
			item, ok := rawItem.(map[string]interface{})
			if !ok {
				continue
			}
			canonicalizeMapKey(item, "Time")
			canonicalizeMapKey(item, "TimeNs")
			deleteIfNil(item, "TimeNs")
			canonicalizeMapKey(item, "Contents")
			if contents, ok := item["Contents"]; ok {
				normalizePutLogsKeyValueList(contents)
			}
		}
	}
	return logGroup, nil
}

func (a *OpenapiContext) ProcessBody(ctx *cli.Context) error {
	if v, ok := BodyFlag(ctx.Flags()).GetValue(); ok {
		a.openapiRequest.SetBody([]byte(v))
	}

	if v, ok := BodyFileFlag(ctx.Flags()).GetValue(); ok && strings.TrimSpace(v) != "" {
		buf, err := os.ReadFile(v)
		if err != nil {
			return &InvalidBodyFileError{Path: v, Err: fmt.Errorf("--body-file: %w", err)}
		}
		a.openapiRequest.SetBody(buf)
	}

	body := map[string]interface{}{}
	for _, f := range ctx.UnknownFlags().Flags() {
		param := a.api.FindLegacyParameter(f.Name)
		if param == nil {
			return NewInvalidParameterErrorFromCanonical(f.Name, a.api, a.product.GetLowerCode(), ctx.Flags())
		}
		if param.LegacyPosition() != "Body" {
			continue
		}
		value, _ := f.GetValue()
		if param.LegacyRequired() && value == "" {
			return fmt.Errorf("required parameter missing; %s is required", param.LegacyName())
		}
		body[f.Name] = value
	}
	if len(body) > 0 {
		a.openapiRequest.Body = body
		// RPC-style products (e.g. DAS) carry their body-position params as
		// formData: the classic RPC channel sends them as form fields
		// (application/x-www-form-urlencoded), so switch ReqBodyType away from
		// the JSON default set in Init. ROA products keep the JSON body.
		if a.openapiParams != nil && tea.StringValue(a.openapiParams.Style) == "RPC" {
			a.openapiParams.ReqBodyType = tea.String("formData")
		}
	}

	// for sls PutLogs
	if a.product != nil && a.product.GetLowerCode() == "sls" && a.api != nil && a.api.Name == "PutLogs" && a.openapiRequest != nil {
		normalized, err := normalizePutLogsBody(a.openapiRequest.Body)
		if err != nil {
			return err
		}
		a.openapiRequest.Body = normalized
	}

	return nil
}

func (a *OpenapiContext) ProcessPath(ctx *cli.Context) error {
	pathParams := make(map[string]string)
	pathname := a.path
	for _, f := range ctx.UnknownFlags().Flags() {
		param := a.api.FindLegacyParameter(f.Name)
		if param == nil {
			return NewInvalidParameterErrorFromCanonical(f.Name, a.api, a.product.GetLowerCode(), ctx.Flags())
		}
		if param.LegacyPosition() != "Path" {
			continue
		}
		value, _ := f.GetValue()
		if param.LegacyRequired() && value == "" {
			return fmt.Errorf("required parameter missing; %s is required", param.LegacyName())
		}
		if param.IsWildcard() {
			pathParams[f.Name] = value
			pathname = value
			continue
		}
		pathParams[f.Name] = value
	}
	if len(pathParams) > 0 {
		for key, value := range pathParams {
			placeholder := "[" + key + "]"
			pathname = strings.ReplaceAll(pathname, placeholder, value)
		}
	}
	a.pathParams = pathParams
	a.openapiParams.Pathname = tea.String(pathname)
	return nil
}

func (a *OpenapiContext) ProcessHost(ctx *cli.Context) error {
	for _, f := range ctx.UnknownFlags().Flags() {
		param := a.api.FindLegacyParameter(f.Name)
		if param == nil {
			return NewInvalidParameterErrorFromCanonical(f.Name, a.api, a.product.GetLowerCode(), ctx.Flags())
		}
		if param.LegacyPosition() != "Host" {
			continue
		}
		value, _ := f.GetValue()
		if param.LegacyRequired() && value == "" {
			return fmt.Errorf("required parameter missing; %s is required", param.LegacyName())
		}
		a.openapiRequest.HostMap[strings.ToLower(f.Name)] = tea.String(value)
	}
	return nil
}

func (a *OpenapiContext) ProcessQuery(ctx *cli.Context) error {
	for _, f := range ctx.UnknownFlags().Flags() {
		param := a.api.FindLegacyParameter(f.Name)
		if param == nil {
			return NewInvalidParameterErrorFromCanonical(f.Name, a.api, a.product.GetLowerCode(), ctx.Flags())
		}
		if param.LegacyPosition() != "Query" {
			continue
		}
		value, _ := f.GetValue()
		if param.LegacyRequired() && value == "" {
			return fmt.Errorf("required parameter missing; %s is required", param.LegacyName())
		}
		a.openapiRequest.Query[f.Name] = &value
	}
	return nil
}

type Processor func(ctx *cli.Context) error

func (a *OpenapiContext) Prepare(ctx *cli.Context) error {
	if a.api == nil {
		return fmt.Errorf("api not found, should not happen")
	}
	oaParams := a.openapiParams
	oaParams.Action = tea.String(a.api.Name)
	oaParams.Version = &a.product.Version
	oaParams.Method = &a.method
	if a.openapiClient != nil && (a.profile == nil || a.profile.ReadTimeout <= 0) && (a.api.Operation == nil || !a.api.Operation.IsSSE) {
		if timeout := runtimemeta.MetadataReadTimeout(a.api.TimeoutMS); timeout > 0 {
			a.openapiClient.ReadTimeout = tea.Int(int(timeout / time.Millisecond))
		}
	}

	// Style defaults to ROA (set in Init); RPC-style products override it here so
	// the darabonba channel adds the RPC-specific request headers.
	if strings.ToLower(a.product.ApiStyle) == "rpc" {
		oaParams.Style = tea.String("RPC")
	}

	oaParams.Protocol = tea.String(a.api.GetProtocol())
	if _, ok := InsecureFlag(ctx.Flags()).GetValue(); ok {
		oaParams.Protocol = tea.String("http")
	}

	if _, ok := SecureFlag(ctx.Flags()).GetValue(); ok {
		oaParams.Protocol = tea.String("https")
	}
	if ctx.UnknownFlags() == nil {
		return fmt.Errorf("no parameters provided, please check")
	}

	return a.RequestProcessors(ctx)
}

func (a *OpenapiContext) checkRequiredParameters(ctx *cli.Context) error {
	// 收集所有 required 的 Path 和 Host 参数
	requiredPathParams := make(map[string]bool)
	requiredHostParams := make(map[string]bool)

	for _, param := range a.api.LegacyTopLevelParameters() {
		if param.LegacyPosition() == "Host" && param.LegacyRequired() {
			requiredHostParams[param.LegacyName()] = false
		}
		if param.LegacyPosition() == "Path" && param.LegacyRequired() {
			requiredPathParams[param.LegacyName()] = false
		}
	}

	for _, f := range ctx.UnknownFlags().Flags() {
		param := a.api.FindLegacyParameter(f.Name)
		if param == nil {
			continue
		}
		if param.LegacyPosition() == "Host" && param.LegacyRequired() {
			value, _ := f.GetValue()
			if value != "" {
				requiredHostParams[param.LegacyName()] = true
			}
		}
		if param.LegacyPosition() == "Path" && param.LegacyRequired() {
			value, _ := f.GetValue()
			if value != "" {
				requiredPathParams[param.LegacyName()] = true
			}
		}
	}

	allMissing := make([]string, 0)
	for paramName, filled := range requiredHostParams {
		if !filled {
			prefix := "--"
			if len(paramName) == 1 {
				prefix = "-"
			}
			allMissing = append(allMissing, fmt.Sprintf("host parameter %s%s", prefix, paramName))
		}
	}
	for paramName, filled := range requiredPathParams {
		if !filled {
			prefix := "--"
			if len(paramName) == 1 {
				prefix = "-"
			}
			allMissing = append(allMissing, fmt.Sprintf("path parameter %s%s", prefix, paramName))
		}
	}

	if len(allMissing) > 0 {
		sort.Strings(allMissing)
		return fmt.Errorf("required parameters missing: %s", strings.Join(allMissing, ", "))
	}

	return nil
}

func (a *OpenapiContext) RequestProcessors(ctx *cli.Context) error {
	processors := []Processor{
		a.ProcessHeaders,
		a.ProcessBody,
		a.ProcessPath,
		a.ProcessHost,
		a.ProcessQuery,
	}

	for _, p := range processors {
		if err := p(ctx); err != nil {
			return err
		}
	}
	return a.checkRequiredParameters(ctx)
}

func getResponseHeaderString(headers any, key string) string {
	switch h := headers.(type) {
	case map[string]*string:
		if v, ok := h[key]; ok {
			return tea.StringValue(v)
		}
		for k, v := range h {
			if strings.EqualFold(k, key) {
				return tea.StringValue(v)
			}
		}
	case map[string]string:
		if v, ok := h[key]; ok {
			return v
		}
		for k, v := range h {
			if strings.EqualFold(k, key) {
				return v
			}
		}
	case map[string]any:
		if v, ok := h[key]; ok && v != nil {
			return fmt.Sprintf("%v", v)
		}
		for k, v := range h {
			if strings.EqualFold(k, key) && v != nil {
				return fmt.Sprintf("%v", v)
			}
		}
	}
	return ""
}

func (a *OpenapiContext) CheckResponseForPullLogs(response map[string]any) (string, error) {
	var bodyBytes []byte
	switch v := response["body"].(type) {
	case []byte:
		bodyBytes = v
	case string:
		var err error
		bodyBytes, err = base64.StdEncoding.DecodeString(v)
		if err != nil {
			return "", err
		}
	default:
		return "", fmt.Errorf("invalid response body for pulllogs parsing, please check")
	}
	if len(bodyBytes) == 0 {
		return "", nil
	}
	result, err := slsUtils.ProcessPullLogsResponse(bodyBytes)
	if err != nil {
		return "", err
	}
	// extract count and next cursor from headers
	fmt.Printf("count: %s\n", getResponseHeaderString(response["headers"], "x-log-count"))
	fmt.Printf("next_cursor: %s\n", getResponseHeaderString(response["headers"], "x-log-cursor"))

	return string(result), nil
}

func (a *OpenapiContext) GetResponse() (string, error) {
	if a.product.GetLowerCode() == "sls" && a.api.Name == "PullLogs" {
		return a.CheckResponseForPullLogs(a.openapiResponse)
	}
	out := GetContentFromApiResponse(a.openapiResponse)

	return out, nil
}

// IsSSE reports whether the API streams Server-Sent Events, detected from the
// protocol candidate string (e.g. "HTTPS|SSE").
func (a *OpenapiContext) IsSSE() bool {
	if a.api == nil {
		return false
	}
	return strings.Contains(strings.ToUpper(a.api.Protocol), "SSE")
}

// CallSSE invokes an SSE API and streams each event's data to w as it arrives.
// It returns once the stream ends or on the first transport/server error.
func (a *OpenapiContext) CallSSE(w io.Writer) error {
	a.refreshUserAgent()
	yield := make(chan *openapiClient.SSEResponse)
	// buffered so the producer can report a terminal error without blocking on
	// an unbuffered send while we are still draining events.
	yieldErr := make(chan error, 1)
	openapiCallSSEFunc(a, yield, yieldErr)

	flush := func() {
		if f, ok := w.(interface{ Flush() }); ok {
			f.Flush()
		}
	}

	var callErr error
	// Both channels are closed by the producer when it finishes; select on both
	// so an error sent before close cannot deadlock the drain loop.
	for yield != nil || yieldErr != nil {
		select {
		case resp, ok := <-yield:
			if !ok {
				yield = nil
				continue
			}
			if resp == nil || resp.Event == nil || resp.Event.Data == nil {
				continue
			}
			if _, err := io.WriteString(w, tea.StringValue(resp.Event.Data)+"\n"); err != nil {
				return err
			}
			flush()
		case err, ok := <-yieldErr:
			if !ok {
				yieldErr = nil
				continue
			}
			if err != nil {
				callErr = err
			}
		}
	}
	if callErr != nil {
		return dara.TeaSDKError(callErr)
	}
	return nil
}
