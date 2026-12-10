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

// Package uahost adapts aliyun-cli request context to the User-Agent 1.0.0
// official fields. It must not import the openapi or runtimehost packages to
// avoid import cycles; both call into this package instead.
package uahost

import (
	"encoding/json"
	"os"
	"runtime/debug"
	"strings"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/aliyun/aliyun-cli/v3/meta"
	"github.com/aliyun/aliyun-cli/v3/sysconfig"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/aimode"
	"github.com/aliyun/aliyun-cli/v3/useragent"
	"github.com/aliyun/aliyun-cli/v3/util"
)

// Route values for the `r` official field.
const (
	RouteInner     = "i"
	RouteMetadata  = "m"
	RoutePlugin    = "x"
	RouteDedicated = "d"
)

// PluginContextEnv carries the host-resolved User-Agent context to an
// executable plugin runtime. The JSON payload is versioned by
// PluginContextVersion; the transfer protocol version is independent from the
// User-Agent official block version.
const PluginContextEnv = "ALIBABA_CLOUD_INNER_CLI_UA_CONTEXT"

// PluginContextVersion is the host/plugin transfer protocol version.
const PluginContextVersion = 1

// MCPCallEnv marks the official MCP Server origin. Only the exact lowercase
// value "y" confirms that every request of this process belongs to an official
// MCP call; any other value is not a confirmed origin.
const MCPCallEnv = "ALIBABA_CLOUD_INNER_MCP_CALL"

// legacyEnvUserAgent is the pre-1.0.0 custom UA variable. It is a fallback
// alias of ALIBABA_CLOUD_USER_AGENT so existing wrappers keep working.
const legacyEnvUserAgent = "ALIYUN_USER_AGENT"

type PluginCustomerContext struct {
	Env  []string `json:"env,omitempty"`
	Flag string   `json:"flag,omitempty"`
	AI   string   `json:"ai,omitempty"`
}

// PluginContext carries structured host results only: the runtime fills
// request-local state (features, invocation id, endpoint result) and assembles
// the final block. Customer inputs stay separate from official fields.
type PluginContext struct {
	Version        int                   `json:"version"`
	CLIVersion     string                `json:"cliVersion"`
	Route          string                `json:"route"`
	Agent          string                `json:"agent,omitempty"`
	AgentSegment   string                `json:"agentSegment,omitempty"`
	AISource       string                `json:"aiSource,omitempty"`
	AIMarker       string                `json:"aiMarker,omitempty"`
	MCPCall        string                `json:"mcpCall,omitempty"`
	CredentialPath []string              `json:"credentialPath,omitempty"`
	EndpointSource string                `json:"endpointSource,omitempty"`
	Customer       PluginCustomerContext `json:"customer"`
}

// Options carries caller-known official fields. Route is required.
type Options struct {
	Route            string
	PluginName       string
	PluginVersion    string
	RuntimeVersion   string
	MetadataSource   string
	EndpointSource   string
	Features         []string
	CredentialPath   []string
	ExtraCustomTexts []string
	// LegacyProduct appends "/<product>" to the Aliyun-CLI/{version} legacy
	// token, keeping the marker older dedicated handlers already emit
	// (for example Aliyun-CLI/x/aliyun-cli-mcp-proxy).
	LegacyProduct string
	// OmitSDKIdentity drops the SDK-specific `l`/`d`/`sg`/`pv` fields. Native
	// HTTP transports (for example the MCP proxy) never send through the SDK,
	// so they must not inherit the SDK identity of the whole binary.
	OmitSDKIdentity bool
}

// BuildBlock returns the acua/acuc suffix for one request.
func BuildBlock(ctx *cli.Context, profile *config.Profile, opts Options) string {
	if opts.Route == "" {
		opts.Route = RouteInner
	}
	_, aiSource, _ := aiState(ctx)
	lang, sdk, sg := buildIdentity()
	pv := "n"
	if opts.OmitSDKIdentity {
		lang, sdk, sg, pv = "", "", "", ""
	}
	fields := useragent.Fields{
		C:    cli.GetVersion(),
		R:    opts.Route,
		L:    lang,
		D:    sdk,
		SG:   sg,
		PV:   pv,
		A:    agentField(),
		CP:   useragent.EncodeChain(credentialPath(profile, opts.CredentialPath)),
		F:    useragent.EncodeSet(opts.Features),
		EP:   opts.EndpointSource,
		AS:   aiSource,
		MS:   opts.MetadataSource,
		AMCP: mcpCallMarker(),
		AC:   "n",
	}
	if opts.PluginName != "" && opts.PluginVersion != "" {
		fields.G = opts.PluginName
		fields.GV = opts.PluginVersion
	}
	if opts.Route == RouteMetadata {
		fields.RV = opts.RuntimeVersion
	}
	return useragent.Build(fields, customText(ctx, opts.ExtraCustomTexts))
}

// buildIdentity reports the executable's own build identity: `l` language and
// toolchain version, `d` SDK core library and release, `sg` SDK generation.
// Only the V2 module path counts: the CLI chain uses SDK V2, and a
// darabonba-openapi module without /v2 is not SDK V1 (V1 has its own module
// path). When no V2 module is linked or its release is not traceable, `d` is
// omitted and `sg` degrades to unknown.
var readBuildInfo = debug.ReadBuildInfo

func buildIdentity() (lang, sdk, sg string) {
	info, ok := readBuildInfo()
	if !ok || info == nil {
		return "", "", "u"
	}
	goVersion := strings.TrimPrefix(info.GoVersion, "go")
	if goVersion != "" {
		lang = "Go/" + goVersion
	}
	const v2Path = "github.com/alibabacloud-go/darabonba-openapi/v2"
	for _, dep := range info.Deps {
		if dep == nil || dep.Path != v2Path {
			continue
		}
		// A local-path replace has no traceable SDK release: report the
		// identity as unknown instead of the original require version.
		if release, ok := moduleRelease(dep); ok {
			return lang, sdkDisplay(release), "2"
		}
		return lang, "", "u"
	}
	if info.Main.Path == v2Path {
		if release, ok := moduleRelease(&info.Main); ok {
			return lang, sdkDisplay(release), "2"
		}
		return lang, "", "u"
	}
	return lang, "", "u"
}

// moduleRelease returns the module identity actually linked into the binary.
// A Go `replace` changes the effective version, so the replacement is used when
// it names a release; a local-path replacement has no release to report.
func moduleRelease(dep *debug.Module) (string, bool) {
	if dep == nil {
		return "", false
	}
	if dep.Replace == nil {
		return dep.Path + "@" + dep.Version, true
	}
	if dep.Replace.Version != "" && dep.Replace.Version != "(devel)" {
		return dep.Replace.Path + "@" + dep.Replace.Version, true
	}
	return "", false
}

// sdkCoreName is the display name of the SDK core library in the `d` field,
// which identifies the core library and release rather than its Go module path.
const sdkCoreName = "openapi-core"

// sdkDisplay renders moduleRelease as `<core name>@<release>`. moduleRelease
// yields `<module path>@<release>`; the path is dropped so `d` reports the core
// library name regardless of the linked or replaced module path. The release is
// emitted without its leading "v", per the UA spec (d=openapi-core@0.3.20).
func sdkDisplay(release string) string {
	if i := strings.LastIndex(release, "@"); i >= 0 {
		return sdkCoreName + "@" + strings.TrimPrefix(release[i+1:], "v")
	}
	return sdkCoreName
}

// LegacyPrefix returns the legacy identity segments that existing parsers read:
// Aliyun-CLI, vendor, Agent/<name> and the AI-mode marker. Customer text is not
// included; it belongs in acuc.
func LegacyPrefix(ctx *cli.Context) string {
	parts := []string{"Aliyun-CLI/" + cli.GetVersion()}
	if vendor, ok := os.LookupEnv("ALIBABA_CLOUD_VENDOR"); ok && vendor != "" {
		parts = append(parts, "vendor/"+useragent.EncodeExternalToken(vendor))
	}
	if seg := util.GetAgentUserAgentSegment(); seg != "" {
		parts = append(parts, seg)
	}
	if enabled, _, _ := aiState(ctx); enabled {
		parts = append(parts, aimode.UserAgentEnabledMarker)
	}
	return strings.Join(parts, " ")
}

// LegacySuffix returns the legacy segments a host appends after its own
// Aliyun-CLI/{version} identity: vendor, Agent/<name> and the AI-mode marker.
func LegacySuffix(ctx *cli.Context) string {
	fields := strings.Fields(LegacyPrefix(ctx))
	if len(fields) > 0 && strings.HasPrefix(fields[0], "Aliyun-CLI/") {
		fields = fields[1:]
	}
	return strings.Join(fields, " ")
}

// BuildFull returns legacy segments followed by the official/customer blocks.
func BuildFull(ctx *cli.Context, profile *config.Profile, opts Options) string {
	prefix := LegacyPrefix(ctx)
	if opts.LegacyProduct != "" {
		identity := "Aliyun-CLI/" + cli.GetVersion()
		prefix = strings.Replace(prefix, identity, identity+"/"+useragent.EncodeExternalToken(opts.LegacyProduct), 1)
	}
	block := BuildBlock(ctx, profile, opts)
	if block == "" {
		return prefix
	}
	if prefix == "" {
		return block
	}
	return prefix + " " + block
}

// mcpCallMarker reports the optional `amcp` official field. Only the exact
// lowercase value "y" confirms an official MCP Server origin; the legacy
// ALIBABA_CLOUD_INNER_MCP_CALL_ID and an inbound JSON-RPC id are not proof.
func mcpCallMarker() string {
	if os.Getenv(MCPCallEnv) == "y" {
		return "y"
	}
	return ""
}

func agentField() string {
	return useragent.EncodeSet(util.DetectAgentCodes())
}

// HeaderCustomTexts returns the custom User-Agent texts supplied through
// --header, one entry per value. The host diverts them from the request headers
// into the customer block, so they never override the generated official block.
// Keeping each value separate lets the final join truncate every input once
// instead of dropping the tail of an already merged string. The flag is read by
// name to avoid importing the openapi package (which imports this one).
func HeaderCustomTexts(ctx *cli.Context) []string {
	if ctx == nil || ctx.Flags() == nil {
		return nil
	}
	f := ctx.Flags().Get("header")
	if f == nil {
		return nil
	}
	var values []string
	for _, raw := range f.GetValues() {
		key, value, ok := cli.SplitStringWithPrefix(raw, "=")
		// Match the engine's header-name normalization: `--header ' User-Agent =x'`
		// must be recognized exactly like `--header 'user-agent=x'`.
		if ok && strings.EqualFold(strings.TrimSpace(key), "user-agent") {
			values = append(values, value)
		}
	}
	return values
}

func credentialPath(profile *config.Profile, explicit []string) []string {
	if len(explicit) > 0 {
		return explicit
	}
	if profile == nil || profile.Mode == "" {
		return []string{"u"}
	}
	if chain := profile.CredentialPath(); len(chain) > 0 {
		return chain
	}
	return []string{"u"}
}

// EndpointSource classifies endpoint resolution for the `ep` field:
// p user-provided, s location service, l local resolution, u unknown.
// The CLI does not query the Location service on these paths, so a known
// product endpoint is always local resolution.
func EndpointSource(ctx *cli.Context, profile *config.Profile, product *meta.Product) string {
	if ctx != nil {
		if v, ok := config.EndpointFlag(ctx.Flags()).GetValue(); ok && strings.TrimSpace(v) != "" {
			return "p"
		}
	}
	if profile != nil && strings.TrimSpace(profile.Endpoint) != "" {
		return "p"
	}
	if product == nil {
		return "u"
	}
	return "l"
}

// Features reports pager/waiter participation for the `f` field.
func Features(ctx *cli.Context) []string {
	if ctx == nil || ctx.Flags() == nil {
		return nil
	}
	var out []string
	for _, name := range []string{"pager", "waiter"} {
		if f := ctx.Flags().Get(name); f != nil && f.IsAssigned() {
			out = append(out, string(name[0]))
		}
	}
	return out
}

// AISource exposes the `as` value and whether AI mode is enabled.
func AISource(ctx *cli.Context) string {
	_, source, _ := aiState(ctx)
	return source
}

func aiState(ctx *cli.Context) (enabled bool, source, custom string) {
	var cfg *aimode.AiConfig
	if ctx != nil {
		cfg, _ = aimode.Load(config.GetConfigDir(ctx))
	}
	if cfg == nil {
		cfg = aimode.DefaultAiConfig()
	}
	forceOn, forceOff := false, false
	if ctx != nil && ctx.Flags() != nil {
		if f := ctx.Flags().Get("no-cli-ai-mode"); f != nil && f.IsAssigned() {
			forceOff = true
		}
		if f := ctx.Flags().Get("cli-ai-mode"); f != nil && f.IsAssigned() {
			forceOn = true
		}
	}
	if forceOff {
		return false, "n", ""
	}
	if forceOn {
		return true, "f", cfg.UserAgent
	}
	if envEnabled, ok := aimode.EnvironmentOverride(); ok {
		if envEnabled {
			return true, "e", cfg.UserAgent
		}
		return false, "n", ""
	}
	isAgent := (ctx != nil && ctx.IsAgent()) || util.GetAgentUserAgentSegment() != ""
	if isAgent && aimode.AgentAIModeIntegrationEnabled() {
		return true, "a", cfg.UserAgent
	}
	if cfg.Enabled {
		return true, "c", cfg.UserAgent
	}
	return false, "n", ""
}

func customText(ctx *cli.Context, extras []string) string {
	inputs := make([]string, 0, 5+len(extras))
	// Both the current and the legacy variable are kept: a wrapper that only
	// exports the legacy alias must not lose its customer text.
	if v := os.Getenv(sysconfig.EnvUserAgent); v != "" {
		inputs = append(inputs, v)
	}
	if v := os.Getenv(legacyEnvUserAgent); v != "" {
		inputs = append(inputs, v)
	}
	if ctx != nil && ctx.Flags() != nil {
		if f := ctx.Flags().Get("user-agent"); f != nil {
			if v, ok := f.GetValue(); ok && v != "" {
				inputs = append(inputs, v)
			}
		}
	}
	enabled, _, aiCustom := aiState(ctx)
	if enabled && aiCustom != "" {
		inputs = append(inputs, aiCustom)
	}
	if len(extras) > 0 {
		inputs = append(inputs, extras...)
	}
	return useragent.JoinCustom(inputs...)
}

// PluginContextJSON builds the versioned host results passed to executable
// plugin runtimes. Values are structured, not concatenated or percent-encoded;
// the runtime fills request-local state, validates the payload and assembles
// the final User-Agent.
func PluginContextJSON(ctx *cli.Context, profile *config.Profile, product *meta.Product) string {
	return PluginContextJSONForDelivery(ctx, credentialPath(profile, nil), EndpointSource(ctx, profile, product))
}

// PluginContextJSONForDelivery builds the same payload from what the host
// actually delivered to the plugin process. When the host falls back to
// BuildBaselineEnv (no credentials, no profile endpoint), the context must say
// cp=u and classify ep from the delivered environment instead of echoing the
// profile the host failed to forward.
func PluginContextJSONForDelivery(ctx *cli.Context, credentialPath []string, endpointSource string) string {
	enabled, source, aiCustom := aiState(ctx)
	pc := PluginContext{
		Version:        PluginContextVersion,
		CLIVersion:     cli.GetVersion(),
		Route:          RoutePlugin,
		Agent:          agentField(),
		AgentSegment:   util.GetAgentUserAgentSegment(),
		AISource:       source,
		MCPCall:        mcpCallMarker(),
		CredentialPath: credentialPath,
		EndpointSource: endpointSource,
	}
	if enabled {
		pc.AIMarker = aimode.UserAgentEnabledMarker
	}
	var envs []string
	for _, raw := range []string{
		os.Getenv(sysconfig.EnvUserAgent),
		os.Getenv(legacyEnvUserAgent),
	} {
		// Bound each input before JSON serialization: an unbounded env value
		// would inflate past the exec environment size limit before the plugin
		// could sanitize it. Truncate and clean here, send unescaped text.
		if v := useragent.SanitizeCustom(raw); strings.TrimSpace(v) != "" {
			envs = append(envs, v)
		}
	}
	pc.Customer.Env = envs
	if ctx != nil && ctx.Flags() != nil {
		if f := ctx.Flags().Get("user-agent"); f != nil {
			if v, ok := f.GetValue(); ok {
				pc.Customer.Flag = useragent.SanitizeCustom(v)
			}
		}
	}
	if enabled {
		pc.Customer.AI = useragent.SanitizeCustom(aiCustom)
	}
	data, err := json.Marshal(pc)
	if err != nil {
		return ""
	}
	return string(data)
}
