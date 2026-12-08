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
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/aliyun/aliyun-cli/v3/canonicalmeta"
	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/aliyun/aliyun-cli/v3/internal/legacyapi"
	"github.com/aliyun/aliyun-cli/v3/meta"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/aimode"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/otel"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/throttlingretry"
	"github.com/aliyun/aliyun-cli/v3/uahost"
	"github.com/aliyun/aliyun-openapi-runtime/endpoint"
	runtimemeta "github.com/aliyun/aliyun-openapi-runtime/meta"
)

func (a *BasicInvoker) applyMetadataTimeout(api *canonicalmeta.API) {
	if api == nil || a.request == nil || (api.Operation != nil && api.Operation.IsSSE) {
		return
	}
	if a.request.GetReadTimeout() != 0 || (a.profile != nil && a.profile.ReadTimeout > 0) {
		return
	}
	if api.Operation != nil && api.Operation.APIVersion != "" && a.request.Version != "" && api.Operation.APIVersion != a.request.Version {
		return
	}
	if timeout := runtimemeta.MetadataReadTimeout(api.TimeoutMS); timeout > 0 {
		a.request.SetReadTimeout(timeout)
	}
}

func GetClient(cp *config.Profile, ctx *cli.Context) (client *legacyapi.Client, err error) {
	if cp.Mode == config.Anonymous {
		return nil, fmt.Errorf("anonymous mode is only supported via the OpenAPI path; legacy SDK cannot disable signing")
	}
	if cp.Mode == config.BearerToken {
		return nil, config.ErrBearerTokenRequiresPlugin("")
	}

	credential, err := cp.GetCredential(ctx, nil)
	if err != nil {
		return
	}

	model, err := credential.GetCredential()
	if err != nil {
		return
	}

	if cp.RegionId == "" {
		return nil, fmt.Errorf("default RegionId is empty! run `aliyun configure` first")
	}
	if !regexp.MustCompile(`^[a-zA-Z0-9_-]+$`).MatchString(cp.RegionId) {
		return nil, fmt.Errorf("regionId contains invalid characters")
	}
	token := ""
	if model.SecurityToken != nil {
		token = *model.SecurityToken
	}
	client = legacyapi.NewClient(cp.RegionId, *model.AccessKeyId, *model.AccessKeySecret, token)
	client.UseSTSCredential = model.SecurityToken != nil
	client.RetryCount = cp.RetryCount

	if client != nil {
		if cp.ReadTimeout > 0 {
			client.SetReadTimeout(time.Duration(cp.ReadTimeout) * time.Second)
		}
		if cp.ConnectTimeout > 0 {
			client.SetConnectTimeout(time.Duration(cp.ConnectTimeout) * time.Second)
		}
		if config.SkipSecureVerify(ctx.Flags()).IsAssigned() {
			client.SetHTTPSInsecure(true)
		}
	}
	return client, err
}

// implementations:
// - RpcInvoker,
// - RpcForceInvoker
// - RestfulInvoker
type Invoker interface {
	getClient() *legacyapi.Client
	getRequest() *legacyapi.Request
	Prepare(ctx *cli.Context) error
	Call() (*legacyapi.Response, error)
}

// implementations
// - Waiter
// - Pager
type InvokeHelper interface {
	CallWith(invoker Invoker) (string, error)
}

// basic invoker to init common object and headers
type BasicInvoker struct {
	profile *config.Profile
	client  *legacyapi.Client
	request *legacyapi.Request
	product *meta.Product

	// uaOptions is kept so constructors can record metadata provenance before
	// the legacy client renders the block at Send time.
	uaOptions uahost.Options

	throttlingRetryConfig *throttlingretry.Config
}

func NewBasicInvoker(cp *config.Profile) *BasicInvoker {
	return &BasicInvoker{profile: cp}
}

func (a *BasicInvoker) getClient() *legacyapi.Client {
	return a.client
}

func (a *BasicInvoker) getRequest() *legacyapi.Request {
	return a.request
}

func (a *BasicInvoker) productCode() string {
	if a.product == nil {
		return ""
	}
	return a.product.Code
}

// SetMetadataSource records where the command definition came from. It is left
// empty when no metadata resolved so the block omits `ms` instead of claiming a
// source that was never used.
func (a *BasicInvoker) SetMetadataSource(source string) {
	a.uaOptions.MetadataSource = source
}

func (a *BasicInvoker) usesSignatureV4() bool {
	return a.profile != nil && a.profile.SignatureVersion == config.SignatureVersionV4 && !strings.EqualFold(a.productCode(), "fnf")
}

func aiModeSuffixForContext(ctx *cli.Context) string {
	configDir := config.GetConfigDir(ctx)
	aiCfg, err := aimode.Load(configDir)
	if err != nil {
		aiCfg = aimode.DefaultAiConfig()
	}
	forceOn, forceOff := CliAIOverridesForOpenAPI(ctx)
	return aimode.RequestUserAgentSuffixForCommand(aiCfg, forceOn, forceOff)
}

func (a *BasicInvoker) Init(ctx *cli.Context, product *meta.Product) error {
	if err := endpoint.Validate(); err != nil {
		return err
	}
	var err error
	dryRun := clientDryRunAssigned(ctx)
	if !dryRun {
		initThrottlingLog(ctx)
	}
	a.product = product
	// Capture endpoint provenance before GetClient: an external provider may
	// rewrite the profile. The credential chain is read after resolution.
	endpointSource := uahost.EndpointSource(ctx, a.profile, product)

	if !dryRun && a.profile.Mode == config.BearerToken {
		code := product.GetLowerCode()
		return cli.NewErrorWithTip(
			config.ErrBearerTokenRequiresPlugin(code),
			"Install the plugin if needed: `aliyun plugin install --name %s`",
			code)
	}

	a.request = legacyapi.NewRequest()
	a.request.Product = product.Code
	if !dryRun {
		if cfg, cfgErr := throttlingretry.LoadEffective(config.GetConfigDir(ctx)); cfgErr == nil {
			a.throttlingRetryConfig = cfg
		}
	}

	a.request.RegionId = a.profile.RegionId
	if v, ok := config.RegionFlag(ctx.Flags()).GetValue(); ok {
		a.request.RegionId = v
	} else if v, ok := config.RegionIdFlag(ctx.Flags()).GetValue(); ok {
		a.request.RegionId = v
	}
	if dryRun && a.request.RegionId == "" && ctx.UnknownFlags() != nil {
		if regionFlag := ctx.UnknownFlags().Get("RegionId"); regionFlag != nil {
			a.request.RegionId, _ = regionFlag.GetValue()
		}
	}

	a.request.Version = product.Version
	if v, ok := VersionFlag(ctx.Flags()).GetValue(); ok {
		a.request.Version = v
	}

	if v, ok := config.EndpointFlag(ctx.Flags()).GetValue(); ok {
		a.request.Domain = v
	} else if a.profile.Endpoint != "" {
		a.request.Domain = a.profile.Endpoint
	}

	var headerCustom []string
	for _, s := range HeaderFlag(ctx.Flags()).GetValues() {
		if k, v, ok := cli.SplitStringWithPrefix(s, "="); ok {
			// Names may arrive padded (`--header ' User-Agent =team/blue'`);
			// normalize once so detection and storage agree with uahost.
			k = strings.TrimSpace(k)
			if strings.EqualFold(k, "user-agent") {
				// A custom User-Agent is customer text, never an override of
				// the generated official block.
				headerCustom = append(headerCustom, v)
				if dryRun {
					// Dry-run renders the request without building a client, so
					// keep the explicit header visible instead of consuming it
					// as customer text only.
					a.request.Headers[k] = v
				}
				continue
			}
			a.request.Headers[k] = v
			if k == "Accept" {
				if strings.Contains(v, "xml") {
					a.request.AcceptFormat = "XML"
				} else if strings.Contains(v, "json") {
					a.request.AcceptFormat = "JSON"
				}
			}
			if k == "Content-Type" {
				a.request.SetContentType(v)
			}
		} else {
			return &InvalidHeaderError{
				Input:          s,
				ExpectedFormat: "HeaderName=Value",
				Err:            fmt.Errorf("invalid flag --header `%s` use `--header HeaderName=Value`", s),
			}
		}
	}

	hint := "you can find it on https://help.aliyun.com"
	if product.Version != "" {
		hint = fmt.Sprintf("please use `aliyun help %s` get more information.", product.GetLowerCode())
	}

	if a.request.Version == "" {
		return cli.NewErrorWithTip(fmt.Errorf("missing version for product %s", product.Code),
			"Use flag `--version <YYYY-MM-DD>` to assign version, %s", hint)
	}

	if a.request.RegionId == "" {
		return cli.NewErrorWithTip(fmt.Errorf("missing region for product %s", product.Code),
			"Use flag --region <regionId> to assign region, %s", hint)
	}

	if dryRun {
		if a.request.Domain == "" {
			a.request.Domain, err = product.GetEndpointWithType(a.request.RegionId, a.profile.EndpointType)
			if err != nil {
				return cli.NewErrorWithTip(
					fmt.Errorf("unknown endpoint for %s/%s! failed %w", product.GetLowerCode(), a.request.RegionId, err),
					"List available endpoints with `%s`, use a supported --region, or pass --endpoint <host> explicitly.", endpointDiagnosticsCommand(recoveryContext{product: product.GetLowerCode()}))
			}
		}
		a.request.Domain = endpoint.WithSuffix(a.request.Domain)
		return nil
	}

	a.client, err = GetClient(a.profile, ctx)
	if err != nil {
		return fmt.Errorf("init client failed: %w", err)
	}
	a.client.UseSignatureV4 = a.usesSignatureV4()
	credentialPath := a.profile.CredentialPath()
	uaOptions := &a.uaOptions
	*uaOptions = uahost.Options{
		Route:          uahost.RouteInner,
		EndpointSource: endpointSource,
		Features:       uahost.Features(ctx),
		CredentialPath: credentialPath,
	}
	if len(headerCustom) > 0 {
		uaOptions.ExtraCustomTexts = headerCustom
	}
	for _, segment := range strings.Fields(uahost.LegacyPrefix(ctx)) {
		a.client.AppendUserAgentToken(segment)
	}
	a.client.SetUserAgentBlock(func() string {
		// Read at Send time so a constructor-recorded metadata source is visible.
		return uahost.BuildBlock(ctx, a.profile, *uaOptions)
	})

	if a.request.Domain == "" {
		if EstimateCostFlag(ctx.Flags()).IsAssigned() {
			// Quote-only run: --estimate-cost is a terminal branch that routes
			// the prepared request to CloudControl GetApiPrice and never dials
			// the product API, so endpoint resolution is skipped entirely — a
			// product without an endpoint in this region (e.g. appstream-center
			// only serves cn-shanghai/ap-southeast-1) must not block quoting.
			// The placeholder satisfies the SDK's non-empty domain check and is
			// never connected to. This is the earliest hook the quote path can
			// use: Init() rebuilds a.request, so callers can't pre-set the
			// domain, and failing here would abort Prepare before the request
			// parameters the quote needs are assembled.
			a.request.Domain = "estimate-cost-placeholder.invalid"
		} else {
			endpointType := a.profile.EndpointType
			a.request.Domain, err = product.GetEndpointWithType(a.request.RegionId, endpointType)
			if err != nil {
				// Wrap with %w (not %s) so *meta.InvalidEndpointError survives the
				// chain and the AI-mode normalizer can render a JSON envelope.
				return cli.NewErrorWithTip(
					fmt.Errorf("unknown endpoint for %s/%s! failed %w", product.GetLowerCode(), a.request.RegionId, err),
					"List available endpoints with `%s`, use a supported --region, or pass --endpoint <host> explicitly.", endpointDiagnosticsCommand(recoveryContext{product: product.GetLowerCode()}))
			}
		}
	}

	a.request.Domain = endpoint.WithSuffix(a.request.Domain)
	otel.InjectHeaders(a.request.Headers)

	return nil
}
