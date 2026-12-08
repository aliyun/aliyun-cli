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

// Package runtime is the L5 execution layer of aliyun-openapi-runtime. It
// turns a resolved (meta.API, argument values) tuple into a real
// HTTP request against Alibaba Cloud and materialises the response.
//
// The layer is split into two concerns:
//
//   - Assemble: pure, side-effect-free translation of meta.API +
//     args into an AssembledRequest (wire params, no network). This is
//     what --dry-run surfaces and what the unit tests pin down.
//   - Execute:  Assemble + credential/endpoint resolution + the actual
//     darabonba-openapi CallApi, decoding the response with UseNumber
//     to preserve int64 / large-number precision.
package runtime

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	popgateway "github.com/alibabacloud-go/alibabacloud-gateway-pop/client"
	slsgateway "github.com/alibabacloud-go/alibabacloud-gateway-sls/client"
	openapiClient "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	openapiutil "github.com/alibabacloud-go/darabonba-openapi/v2/utils"
	"github.com/alibabacloud-go/tea/dara"
	"github.com/alibabacloud-go/tea/tea"
	credentialsv2 "github.com/aliyun/credentials-go/credentials"

	"github.com/aliyun/aliyun-openapi-runtime/endpoint"
	"github.com/aliyun/aliyun-openapi-runtime/meta"
)

// SignatureVersionV4 enables ACS4-HMAC-SHA256 via the POP gateway SPI.
// Empty keeps the default signing path. Other values are rejected.
const SignatureVersionV4 = "v4"

func normalizeSignatureVersion(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	if strings.EqualFold(v, SignatureVersionV4) {
		return SignatureVersionV4, nil
	}
	return "", fmt.Errorf("runtime: unsupported signature_version %q; only %q is supported (set empty to clear and use default)",
		v, SignatureVersionV4)
}

// Executor runs one API call end-to-end.
type Executor interface {
	Execute(ec *ExecContext) (*Response, error)
}

// SSEExecutor is an optional capability implemented by executors that can
// consume Server-Sent Events without buffering the HTTP response. Each event
// is delivered as one normalized JSON object.
type SSEExecutor interface {
	ExecuteSSE(ec *ExecContext, yield func(SSEEvent)) error
}

// ExecContext bundles everything the Executor needs to make a call.
// It is populated by the L6 Builder just before invocation.
type ExecContext struct {
	API     *meta.API
	Product *meta.Product

	// Args is the parsed argument set keyed by parameter snake_case
	// Name. Values are produced by the argparser: string / json.Number
	// / bool for scalars, []any for arrays, map[string]any for
	// objects and maps.
	Args map[string]any

	// Language selects local user-facing messages ("zh" / "en"); empty uses English.
	Language string

	// Wire-time knobs.
	Region         string
	Endpoint       string // if non-empty, overrides Endpoints.Resolve
	Version        string // if non-empty, overrides API.Version
	UseVPC         bool
	ReadTimeout    time.Duration
	ConnectTimeout time.Duration
	RetryCount     int
	Credential     credentialsv2.Credential
	Transport      TransportOptions

	// ExtraQuery is merged into the assembled request's Query after
	// schema args are serialized. Used by --pager to inject NextToken /
	// PageNumber on subsequent pages without mutating Args.
	ExtraQuery map[string]string

	// ExtraHeaders are merged into the assembled request Headers after
	// schema params (from --header Name=Value).
	ExtraHeaders map[string]string

	// RawBody, when set, replaces the schema-derived body (from --body
	// / --body-file). JSON text stays raw; only formData needs to decode a
	// JSON object before the SDK performs form serialization. No metadata
	// field conversion is applied.
	RawBody any

	// ForceHTTPS / ForceHTTP override AssembledRequest.Protocol
	// (--secure / --insecure).
	ForceHTTPS bool
	ForceHTTP  bool

	// SkipSecureVerify / CLIVersion / UserAgent / SignatureVersion come from Host.Settings.
	SkipSecureVerify bool
	CLIVersion       string
	UserAgent        string // host suffixes only; composed with base in send
	// UserAgentFunc rebuilds UserAgent for the next request. Pager pages and
	// waiter polls call RefreshUserAgent between requests; the block stays
	// consistent because it no longer carries a per-call id.
	UserAgentFunc func() string
	// UserAgentForEndpoint rebuilds UserAgent with an explicit endpoint source
	// for calls that use a different endpoint than the product API.
	UserAgentForEndpoint func(endpointSource string) string
	// HostManagesUserAgentHeader mirrors Settings.HostManagesUserAgentHeader:
	// when set, a raw User-Agent supplied through ExtraHeaders is dropped because
	// the host already folded those values into the composed block. When unset,
	// the raw header is preserved for independent hosts that do not compose it.
	HostManagesUserAgentHeader bool
	// SignatureVersion is "v4" or empty for the default signing path.
	SignatureVersion string

	// MetadataPluginName and MetadataPluginVersion identify the user/override metadata package that supplied this API.
	// Baseline metadata leaves both empty.
	MetadataPluginName    string
	MetadataPluginVersion string

	// DryRun assembles the request and returns it without sending.
	DryRun bool
}

// AssembledRequest is the fully-resolved wire request, independent of any HTTP client.
// It is returned verbatim on --dry-run and is the unit-testable output of Assemble.
type AssembledRequest struct {
	Action   string `json:"action"`
	Version  string `json:"version"`
	Method   string `json:"method"`
	Protocol string `json:"protocol"`
	Style    string `json:"style"`
	// PathPattern and PathParams retain the metadata-level ROA route alongside Pathname, which is the substituted and encoded wire path.
	// They let host tooling (notably --cli-dry-run-json) expose the same request view as the legacy aliyun-cli OpenAPI path.
	PathPattern string            `json:"path_pattern,omitempty"`
	Pathname    string            `json:"pathname,omitempty"`
	PathParams  map[string]string `json:"path_params,omitempty"`
	Query       map[string]string `json:"query,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	Body        any               `json:"body,omitempty"`
	// ReqBodyType is the request body encoding: "json" (default) or "formData".
	// Empty and all non-formData metadata values are treated as "json" to match aliyun-cli-runtime.
	ReqBodyType string `json:"req_body_type,omitempty"`
	// DeclaredReqBodyType retains the metadata body type for dry-run display.
	// Sending continues to use ReqBodyType above.
	DeclaredReqBodyType string `json:"-"`
	Endpoint            string `json:"endpoint,omitempty"`
	Region              string `json:"region,omitempty"`
}

// Response is what Execute returns.
type Response struct {
	StatusCode int
	Headers    map[string][]string
	Raw        []byte
	// Parsed carries the response decoded with UseNumber() so int64 IDs survive as json.Number rather than being routed through float64.
	// Populated on structured output.
	Parsed any
	// Assembled is set on dry-run so callers can inspect / print the request that would have been sent.
	Assembled *AssembledRequest
}

// ErrUnimplemented is retained for callers that still probe for it
// during the transition. The DefaultExecutor no longer returns it.
var ErrUnimplemented = errors.New("runtime: executor not yet implemented")

// DefaultExecutor is the production Executor. It handles RPC and,
// minimally, RESTful (ROA) styles.
type DefaultExecutor struct{}

// NewExecutor returns the default executor. It is stateless and safe
// to reuse across goroutines.
func NewExecutor() *DefaultExecutor { return &DefaultExecutor{} }

// Execute assembles the request and, unless DryRun, sends it.
// On a dry run it returns the AssembledRequest untouched;
// how it is rendered (human dump vs one-line full request JSON) is the caller's concern.
func (e *DefaultExecutor) Execute(ec *ExecContext) (*Response, error) {
	req, err := Assemble(ec)
	if err != nil {
		return nil, err
	}
	if ec.DryRun {
		return &Response{StatusCode: 0, Assembled: req}, nil
	}
	return send(ec, req)
}

func (e *DefaultExecutor) ExecuteSSE(ec *ExecContext, yield func(SSEEvent)) error {
	req, err := Assemble(ec)
	if err != nil {
		return err
	}
	if ec.DryRun {
		return errors.New("runtime: SSE execution cannot run in dry-run mode")
	}
	return sendSSE(ec, req, yield)
}

// RefreshUserAgent rebuilds the host UA suffix for the next request. It
// is a no-op when the host did not supply UserAgentFunc, so hosts without UA
// 1.0.0 keep their static suffix.
func (ec *ExecContext) RefreshUserAgent() {
	if ec == nil || ec.UserAgentFunc == nil {
		return
	}
	if ua := ec.UserAgentFunc(); ua != "" {
		ec.UserAgent = ua
	}
}

// RefreshUserAgentForEndpoint rebuilds the UA suffix with an explicit endpoint
// source. Hosts that only implement UserAgentFunc fall back to the default
// endpoint classification.
func (ec *ExecContext) RefreshUserAgentForEndpoint(endpointSource string) {
	if ec == nil {
		return
	}
	if ec.UserAgentForEndpoint != nil {
		if ua := ec.UserAgentForEndpoint(endpointSource); ua != "" {
			ec.UserAgent = ua
		}
		return
	}
	ec.RefreshUserAgent()
}

// Assemble is the pure translation from meta + args to wire request.
func Assemble(ec *ExecContext) (*AssembledRequest, error) {
	if ec == nil || ec.API == nil {
		return nil, errors.New("runtime: nil API in ExecContext")
	}
	req := newAssembledRequest(ec.API)
	if err := assembleArgs(req, ec.API, ec.Args); err != nil {
		return nil, err
	}
	if err := applyReservedOptions(req, ec); err != nil {
		return nil, err
	}
	if err := assemblePath(req, ec); err != nil {
		return nil, err
	}
	return req, nil
}

func newAssembledRequest(api *meta.API) *AssembledRequest {
	style := string(api.Style)
	if style == "" {
		style = string(meta.StyleRPC)
	}
	req := &AssembledRequest{
		Action:   api.Name,
		Version:  api.Version,
		Method:   defaultMethod(api.Method, style),
		Protocol: defaultProtocol(api.Protocol),
		Style:    style,
		Pathname: api.URL,
		Query:    map[string]string{},
		Headers:  map[string]string{},
		// aliyun-cli-runtime defaults every operation to json and only generated formData APIs call SetReqBodyType("formData").
		ReqBodyType:         resolveReqBodyType(api),
		DeclaredReqBodyType: strings.TrimSpace(api.ReqBodyType),
	}
	if !strings.EqualFold(style, string(meta.StyleRPC)) {
		req.PathPattern = api.URL
	}
	return req
}

func assembleArgs(req *AssembledRequest, api *meta.API, args map[string]any) error {
	isRPC := strings.EqualFold(req.Style, string(meta.StyleRPC))
	var bodyParts map[string]any // JSON body (RPC and ROA; plugin SetContent parity)
	var formParts map[string]any // formData body (RPC and ROA; plugin SetReqBodyType parity)
	var directBody any           // a schema parameter named "body" is the whole JSON body
	var directBodySet bool

	for name, val := range args {
		p := api.FindParameter(name)
		if p == nil {
			// Unknown args should have been rejected by the parser;
			// tolerate by treating as a raw query key.
			req.Query[name] = fmt.Sprintf("%v", val)
			continue
		}
		// Args are keyed by RawName; wire name must come from metadata.
		if p.RawName == "" {
			return fmt.Errorf("parameter %q is missing raw_name in metadata", p.Name)
		}
		wire := p.RawName
		// JSON null has a meaningful representation only in a JSON body.
		// Query/header/path/formData encodings have no portable null token;
		// omitting it also matches the generated Go plugin's nil guard.
		if val == nil && p.Position != meta.PosBody {
			continue
		}

		switch p.Position {
		case meta.PosPath:
			if req.PathParams == nil {
				req.PathParams = map[string]string{}
			}
			req.PathParams[wire] = scalarString(val)

		case meta.PosHeader:
			req.Headers[wire] = scalarString(val)

		case meta.PosFormData:
			// Form parameters go into the request body for RPC and ROA.
			// Apply the formData-specific param style before the SDK performs
			// the outer application/x-www-form-urlencoded serialization.
			if formParts == nil {
				formParts = map[string]any{}
			}
			serialized, err := serializeFormParameter(wire, val, p.ParamStyle)
			if err != nil {
				return err
			}
			for key, value := range serialized {
				formParts[key] = value
			}

		case meta.PosBody:
			if isDirectBodyParameter(p) {
				// A top-level parameter whose schema identity is "body" is the complete request body, not a property named "body".
				// This is how generator direct-body APIs (notably type=any) are defined.
				directBody = val
				directBodySet = true
			} else {
				// Match generated plugins: named body params always go into the
				// JSON request body (default ReqBodyType=json), for RPC and ROA.
				if bodyParts == nil {
					bodyParts = map[string]any{}
				}
				bodyParts[wire] = val
			}

		default: // query / host
			kv, err := serializeQuery(wire, val, isRPC, p.ParamStyle)
			if err != nil {
				return err
			}
			mergeFlat(req.Query, kv)
		}
	}

	switch {
	case directBodySet:
		if directBody == nil {
			// Keep an explicit Any `null` distinct from an absent body. A
			// RawMessage marshals and is sent as the JSON literal null.
			req.Body = json.RawMessage("null")
		} else {
			req.Body = directBody
		}
	case formParts != nil:
		for key, value := range bodyParts {
			formParts[key] = value
		}
		req.Body = formParts
	case bodyParts != nil:
		req.Body = bodyParts
	}
	return nil
}

func applyReservedOptions(req *AssembledRequest, ec *ExecContext) error {
	if err := endpoint.Validate(); err != nil {
		return err
	}
	if v := ec.Version; v != "" {
		req.Version = v
	}
	req.Region = ec.Region
	req.Endpoint = ec.Endpoint
	if req.Endpoint == "" {
		req.Endpoint = ec.API.Endpoints.Resolve(ec.Region, ec.UseVPC)
	}
	req.Endpoint = endpoint.WithSuffix(req.Endpoint)
	for k, v := range ec.ExtraQuery {
		req.Query[k] = v
	}
	for k, v := range ec.ExtraHeaders {
		if ec.HostManagesUserAgentHeader && strings.EqualFold(k, "user-agent") {
			// The host folds a custom User-Agent into the acuc block and owns the
			// header; a raw header here would overwrite the whole generated
			// official block. Hosts that do not manage it (e.g. StaticHost
			// embedders) keep the header so the customer text is not lost.
			continue
		}
		req.Headers[k] = v
	}
	if ec.RawBody != nil {
		body, err := normalizeRawBody(ec.RawBody, req.ReqBodyType)
		if err != nil {
			return err
		}
		req.Body = body
	}
	if req.ReqBodyType == "formData" {
		if req.Body == nil {
			// Generated Go plugins call SetContent with the form builder's empty map even when the user supplied no optional form arguments.
			req.Body = map[string]any{}
		}
	}
	switch {
	case ec.ForceHTTP:
		req.Protocol = "HTTP"
	case ec.ForceHTTPS:
		req.Protocol = "HTTPS"
	}
	applyTransportOptions(req, ec.API.ProductCode, ec.Transport)
	return nil
}

// substituteRouteArgs replaces {RawName} and [RawName] placeholders from parsed API arguments, regardless of parameter position.
// Composite values are rejected because path placeholders must resolve to scalars.
func substituteRouteArgs(path string, api *meta.API, args map[string]any, escape func(string) string) (string, error) {
	if path == "" || api == nil || len(args) == 0 {
		return path, nil
	}

	for i := range api.Parameters {
		rawName := api.Parameters[i].RawName
		if rawName == "" {
			continue
		}
		bracePlaceholder := "{" + rawName + "}"
		bracketPlaceholder := "[" + rawName + "]"
		if !strings.Contains(path, bracePlaceholder) && !strings.Contains(path, bracketPlaceholder) {
			continue
		}
		value, ok := args[rawName]
		if !ok {
			continue
		}
		formatted, ok := scalarPathTemplateValue(value)
		if !ok {
			if value == nil {
				continue
			}
			return "", fmt.Errorf("path placeholder %q requires a scalar value, got %T", rawName, value)
		}
		if escape != nil {
			formatted = escape(formatted)
		}
		path = strings.ReplaceAll(path, bracePlaceholder, formatted)
		path = strings.ReplaceAll(path, bracketPlaceholder, formatted)
	}
	return path, nil
}

func scalarPathTemplateValue(value any) (string, bool) {
	switch value.(type) {
	case nil, []any, map[string]any:
		return "", false
	default:
		return scalarString(value), true
	}
}

// resolveReqBodyType matches aliyun-cli-runtime: json is the operation default, and formData is the only metadata value that changes the SDK serializer.
// Until every metadata artifact exports req_body_type, formData parameters are used as a compatibility fallback only when the operation field is absent.
func resolveReqBodyType(api *meta.API) string {
	if api == nil {
		return "json"
	}
	if value := strings.TrimSpace(api.ReqBodyType); value != "" {
		if strings.EqualFold(value, "formData") {
			return "formData"
		}
		return "json"
	}
	for i := range api.Parameters {
		if api.Parameters[i].Position == meta.PosFormData {
			return "formData"
		}
	}
	return "json"
}

// normalizeRawBody preserves --body as a schema escape hatch while adapting its representation to the serializer selected for the API.
// In particular, darabonba's formData path expects a map, not a Go string. The legacy runtime accepts a JSON object for this purpose and then lets the SDK form-encode it.
func normalizeRawBody(raw any, reqBodyType string) (any, error) {
	switch strings.ToLower(strings.TrimSpace(reqBodyType)) {
	case "formdata":
		switch body := raw.(type) {
		case map[string]any:
			return body, nil
		case string:
			return decodeRawFormBody([]byte(body))
		case []byte:
			return decodeRawFormBody(body)
		case json.RawMessage:
			return decodeRawFormBody([]byte(body))
		default:
			return nil, fmt.Errorf("raw body for formData must be a JSON object, got %T", raw)
		}
	default: // json (and the SDK's default)
		return raw, nil
	}
}

func decodeRawFormBody(data []byte) (map[string]any, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return map[string]any{}, nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var body map[string]any
	if err := dec.Decode(&body); err != nil {
		return nil, fmt.Errorf("raw body for formData must be a JSON object: %w", err)
	}
	if body == nil {
		return nil, errors.New("raw body for formData must be a JSON object, got null")
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return nil, errors.New("raw body for formData must contain exactly one JSON object")
	}
	return body, nil
}

func setOpenAPIRequestBody(req *openapiutil.OpenApiRequest, body any) {
	if req == nil {
		return
	}
	switch value := body.(type) {
	case string:
		req.SetBody([]byte(value))
	case []byte:
		req.SetBody(value)
	case map[string]any:
		req.Body = value
	case []any:
		req.Body = value
	case []map[string]any:
		req.Body = value
	default:
		req.Body = value
	}
}

func send(ec *ExecContext, req *AssembledRequest) (*Response, error) {
	call, err := prepareCall(ec, req)
	if err != nil {
		return nil, err
	}
	LogRequest(req)
	raw, err := callWithThrottlingRetry(ec.Transport.ThrottlingRetry, call)
	if err != nil {
		return nil, fmt.Errorf("runtime: call failed: %w", dara.TeaSDKError(err))
	}

	resp := buildResponse(raw)
	LogResponse(resp)
	return resp, nil
}

type preparedCall struct {
	client  *openapiClient.Client
	params  *openapiClient.Params
	request *openapiutil.OpenApiRequest
	runtime *dara.RuntimeOptions
}

// Built-in fallbacks kept in sync with the camel-case SDK v1 path and the
// documented CLI defaults. Explicit profile/flag values and API metadata
// timeouts take precedence. For SSE the connect (dial) and read (response
// header) timeouts still apply, but no total deadline is installed, so a
// long-lived stream is never truncated mid-body.
const (
	defaultConnectTimeout = 5 * time.Second
	defaultReadTimeout    = 10 * time.Second
)

func usesLegacySignature(product string) bool {
	// FNF endpoints require legacy RPC signing.
	switch strings.ToLower(product) {
	case "fnf":
		return true
	}
	return false
}

func (ec *ExecContext) productCode() string {
	code := strings.TrimSpace(ec.API.ProductCode)
	if code == "" && ec.Product != nil {
		return strings.TrimSpace(ec.Product.Code)
	}
	return code
}

func prepareCall(ec *ExecContext, req *AssembledRequest) (*preparedCall, error) {
	if ec.Credential == nil {
		return nil, errors.New("runtime: no credential resolved; run `aliyun configure` or pass --dry-run")
	}
	if req.Endpoint == "" {
		return nil, &EndpointNotResolvedError{Product: ec.API.ProductCode, Region: ec.Region}
	}

	conf := &openapiClient.Config{Credential: ec.Credential}
	signVersion, err := normalizeSignatureVersion(ec.SignatureVersion)
	if err != nil {
		return nil, err
	}
	// Legacy RPC signing (e.g. FNF) takes precedence over signature V4: CallApi
	// routes on SignatureVersion first, so never set v4 for these products.
	useV4 := false
	legacy := usesLegacySignature(ec.API.ProductCode)
	if legacy {
		conf.SignatureAlgorithm = tea.String("v2")
	} else if signVersion == SignatureVersionV4 {
		conf.SignatureVersion = tea.String(SignatureVersionV4)
		useV4 = true
	}
	if ec.Region != "" {
		conf.RegionId = tea.String(ec.Region)
	}
	conf.Endpoint = tea.String(stripScheme(req.Endpoint))
	// Always stamp engine + CLI version, append the metadata plugin identity when present,
	// then append host suffixes (--user-agent / AI mode).
	conf.UserAgent = tea.String(ComposeUserAgentWithPlugin(
		ec.CLIVersion,
		ec.MetadataPluginName,
		ec.MetadataPluginVersion,
		ec.UserAgent,
	))
	if ec.ReadTimeout > 0 {
		conf.ReadTimeout = tea.Int(int(ec.ReadTimeout / time.Millisecond))
	} else if !ec.API.IsSSE {
		// API metadata refines the default for normal calls only.
		if timeout := meta.MetadataReadTimeout(ec.API.TimeoutMS); timeout > 0 {
			conf.ReadTimeout = tea.Int(int(timeout / time.Millisecond))
		} else {
			conf.ReadTimeout = tea.Int(int(defaultReadTimeout / time.Millisecond))
		}
	} else {
		// SSE: metadata must not shorten the response-header wait; the read
		// timeout only bounds header arrival, never the streamed body.
		conf.ReadTimeout = tea.Int(int(defaultReadTimeout / time.Millisecond))
	}
	if ec.ConnectTimeout > 0 {
		conf.ConnectTimeout = tea.Int(int(ec.ConnectTimeout / time.Millisecond))
	} else {
		conf.ConnectTimeout = tea.Int(int(defaultConnectTimeout / time.Millisecond))
	}
	if ec.API.IsSSE && conf.HttpClient == nil {
		// The v2 SDK default client folds ReadTimeout+ConnectTimeout into one
		// http.Client.Timeout, truncating long streams. A custom dara.HttpClient
		// receives the SDK-built transport (dial/response-header settings) and
		// adds no total deadline. A product-supplied client is kept as is.
		conf.HttpClient = newStreamHTTPClient()
	}
	// Throttling retry owns the call loop when enabled, matching
	// aliyun-cli-runtime and avoiding multiplied SDK/runtime retries.
	if ec.RetryCount > 0 && !ec.Transport.ThrottlingRetry.IsEnabled() {
		conf.RetryOptions = &dara.RetryOptions{
			Retryable: true,
			RetryCondition: []*dara.RetryCondition{
				{MaxAttempts: ec.RetryCount},
			},
		}
	}

	client, err := openapiClient.NewClient(conf)
	if err != nil {
		return nil, fmt.Errorf("runtime: create client: %w", err)
	}
	client.DisableSDKError = tea.Bool(true)
	productCode := ec.productCode()
	if strings.EqualFold(productCode, "sls") {
		// SLS gateway implements ACS4 when SignatureVersion=v4; do not swap in POP.
		client.Spi = &slsgateway.Client{}
	} else if useV4 {
		if productCode == "" {
			return nil, errors.New("runtime: signature version v4 requires a product id")
		}
		client.ProductId = tea.String(productCode)
		gateway, gerr := popgateway.NewClient()
		if gerr != nil {
			return nil, fmt.Errorf("runtime: init signature v4 gateway: %w", gerr)
		}
		if err = client.SetGatewayClient(gateway); err != nil {
			return nil, fmt.Errorf("runtime: set signature v4 gateway: %w", err)
		}
	}

	params := &openapiClient.Params{
		Action:      tea.String(req.Action),
		Version:     tea.String(req.Version),
		Protocol:    tea.String(req.Protocol),
		Method:      tea.String(req.Method),
		AuthType:    tea.String("AK"),
		Style:       tea.String(darabonbaStyle(req.Style)),
		Pathname:    tea.String(orSlash(req.Pathname)),
		ReqBodyType: tea.String(reqBodyType(req.ReqBodyType)),
		// Request the body as a raw string so WE decode it with
		// UseNumber(); letting the SDK parse to map[string]interface{}
		// would route large integers through float64 and lose
		// precision before we ever see them.
		BodyType: tea.String("string"),
	}

	oaReq := &openapiutil.OpenApiRequest{
		Query:   toStrPtrMap(req.Query),
		Headers: toStrPtrMap(req.Headers),
		HostMap: map[string]*string{},
	}
	if req.Body != nil {
		setOpenAPIRequestBody(oaReq, req.Body)
	}

	runtimeOpts := &dara.RuntimeOptions{}
	if ec.SkipSecureVerify {
		runtimeOpts.IgnoreSSL = tea.Bool(true)
	}
	return &preparedCall{
		client:  client,
		params:  params,
		request: oaReq,
		runtime: runtimeOpts,
	}, nil
}

// buildResponse extracts status/headers/body from darabonba's response
// map and decodes the body with UseNumber so large integers keep full
// precision in Parsed. The body is requested as a raw string (see
// params.BodyType in send).
func buildResponse(raw map[string]any) *Response {
	resp := &Response{Headers: map[string][]string{}}
	resp.StatusCode = asInt(raw["statusCode"])
	if hs, ok := raw["headers"].(map[string]*string); ok {
		for k, v := range hs {
			if v != nil {
				resp.Headers[k] = []string{*v}
			}
		}
	}

	// Normalise the body to raw bytes regardless of the SDK's
	// representation (string / []byte / already-parsed value).
	switch b := raw["body"].(type) {
	case string:
		resp.Raw = []byte(b)
	case *string:
		// The POP gateway returns a string pointer for BodyType=string.
		resp.Raw = []byte(tea.StringValue(b))
	case []byte:
		resp.Raw = b
	case nil:
		// no body
	default:
		if m, err := json.Marshal(b); err == nil {
			resp.Raw = m
		}
	}

	if len(resp.Raw) > 0 {
		dec := json.NewDecoder(bytes.NewReader(resp.Raw))
		dec.UseNumber()
		var parsed any
		if dec.Decode(&parsed) == nil {
			resp.Parsed = parsed
		}
	}
	return resp
}

// asInt coerces the SDK's statusCode (int / *int / json.Number /
// float64) into an int.
func asInt(v any) int {
	switch t := v.(type) {
	case int:
		return t
	case *int:
		if t != nil {
			return *t
		}
	case int64:
		return int(t)
	case float64:
		return int(t)
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return int(n)
		}
	}
	return 0
}

// ============================================================================
// small helpers
// ============================================================================

func defaultMethod(m, style string) string {
	if m != "" {
		return strings.ToUpper(m)
	}
	if strings.EqualFold(style, string(meta.StyleRPC)) {
		return "POST"
	}
	return "GET"
}

func defaultProtocol(p string) string {
	if p == "" {
		return "HTTPS"
	}
	return p
}

func orSlash(p string) string {
	if p == "" {
		return "/"
	}
	return p
}

func reqBodyType(t string) string {
	if strings.EqualFold(strings.TrimSpace(t), "formData") {
		return "formData"
	}
	return "json"
}

func isDirectBodyParameter(p *meta.Parameter) bool {
	return p != nil && p.Position == meta.PosBody && p.DirectBody
}

// darabonbaStyle translates the engine's meta.APIStyle vocabulary into
// the two values the darabonba-openapi client actually recognises:
// "RPC" and "ROA".
func darabonbaStyle(s string) string {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "ROA", "RESTFUL":
		return "ROA"
	default:
		return "RPC"
	}
}

func stripScheme(ep string) string {
	ep = strings.TrimPrefix(strings.TrimPrefix(ep, "https://"), "http://")
	return strings.TrimSuffix(ep, "/")
}

func toStrPtrMap(m map[string]string) map[string]*string {
	out := make(map[string]*string, len(m))
	for k, v := range m {
		out[k] = tea.String(v)
	}
	return out
}

func mergeFlat(dst, src map[string]string) {
	for k, v := range src {
		dst[k] = v
	}
}

func scalarString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case bool:
		if t {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprintf("%v", v)
	}
}
