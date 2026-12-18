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

// Package uaenv extracts CLI runtime environment facts shared by the host
// User-Agent builder and the configure validation request: build identity,
// legacy prefix/vendor tokens, Agent/AI/MCP origins and custom text inputs.
// It must not import config or uahost, which both depend on it.
package uaenv

import (
	"os"
	"runtime/debug"
	"strings"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/sysconfig"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/aimode"
	"github.com/aliyun/aliyun-cli/v3/useragent"
	"github.com/aliyun/aliyun-cli/v3/util"
)

// RouteInner is the `r` value for requests sent through the inner SDK route.
const RouteInner = "i"

// MCPCallEnv marks the official MCP Server origin. Only the exact lowercase
// value "y" confirms that every request of this process belongs to an official
// MCP call; any other value is not a confirmed origin.
const MCPCallEnv = "ALIBABA_CLOUD_INNER_MCP_CALL"

// LegacyEnvUserAgent is the pre-1.0.0 custom UA variable. It is a fallback
// alias of ALIBABA_CLOUD_USER_AGENT so existing wrappers keep working.
const LegacyEnvUserAgent = "ALIYUN_USER_AGENT"

// AIModeEnabledMarker is the legacy AI-mode marker segment.
const AIModeEnabledMarker = aimode.UserAgentEnabledMarker

// ReadBuildInfo reports the executable's build info; tests replace it to pin
// the SDK identity.
var ReadBuildInfo = debug.ReadBuildInfo

// BuildIdentity reports the executable's own build identity: `l` language and
// toolchain version, `d` SDK core library and release, `sg` SDK generation.
// Only the V2 module path counts: the CLI chain uses SDK V2, and a
// darabonba-openapi module without /v2 is not SDK V1 (V1 has its own module
// path). When no V2 module is linked or its release is not traceable, `d` is
// omitted and `sg` degrades to unknown.
func BuildIdentity() (lang, sdk, sg string) {
	info, ok := ReadBuildInfo()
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

// AIState is the resolved AI mode state for a request context.
type AIState struct {
	Enabled bool
	Source  string
	Custom  string
}

// LoadAIState resolves AI mode from explicit context flags, environment
// override, agent detection and the ai-mode.json config in configDir.
func LoadAIState(ctx *cli.Context, configDir string) AIState {
	var cfg *aimode.AiConfig
	if ctx != nil {
		cfg, _ = aimode.Load(configDir)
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
		return AIState{Source: "n"}
	}
	if forceOn {
		return AIState{Enabled: true, Source: "f", Custom: cfg.UserAgent}
	}
	if envEnabled, ok := aimode.EnvironmentOverride(); ok {
		if envEnabled {
			return AIState{Enabled: true, Source: "e", Custom: cfg.UserAgent}
		}
		return AIState{Source: "n"}
	}
	isAgent := (ctx != nil && ctx.IsAgent()) || AgentSegment() != ""
	if isAgent && aimode.AgentAIModeIntegrationEnabled() {
		return AIState{Enabled: true, Source: "a", Custom: cfg.UserAgent}
	}
	if cfg.Enabled {
		return AIState{Enabled: true, Source: "c", Custom: cfg.UserAgent}
	}
	return AIState{Source: "n"}
}

// LegacyPrefix returns the legacy identity segments that existing parsers read:
// Aliyun-CLI, vendor, Agent/<name> and the AI-mode marker. Customer text is not
// included; it belongs in acuc.
func LegacyPrefix(aiEnabled bool) string {
	parts := []string{"Aliyun-CLI/" + cli.GetVersion()}
	if vendor, ok := os.LookupEnv("ALIBABA_CLOUD_VENDOR"); ok && vendor != "" {
		parts = append(parts, "vendor/"+useragent.EncodeExternalToken(vendor))
	}
	if seg := AgentSegment(); seg != "" {
		parts = append(parts, seg)
	}
	if aiEnabled {
		parts = append(parts, AIModeEnabledMarker)
	}
	return strings.Join(parts, " ")
}

// AgentSegment returns the detected Agent legacy segment, if any.
func AgentSegment() string {
	return util.GetAgentUserAgentSegment()
}

// AgentField returns the encoded `a` official field from the current environment.
func AgentField() string {
	return useragent.EncodeSet(util.DetectAgentCodes())
}

// MCPCallMarker reports the optional `amcp` official field. Only the exact
// lowercase value "y" confirms an official MCP Server origin; the legacy
// ALIBABA_CLOUD_INNER_MCP_CALL_ID and an inbound JSON-RPC id are not proof.
func MCPCallMarker() string {
	if os.Getenv(MCPCallEnv) == "y" {
		return "y"
	}
	return ""
}

// EnvCustomInputs returns the current and legacy custom UA environment values
// in contract order.
func EnvCustomInputs() []string {
	var inputs []string
	if v := os.Getenv(sysconfig.EnvUserAgent); v != "" {
		inputs = append(inputs, v)
	}
	if v := os.Getenv(LegacyEnvUserAgent); v != "" {
		inputs = append(inputs, v)
	}
	return inputs
}

// FlagCustomText returns the custom User-Agent text supplied through the
// --user-agent flag, if the context has one.
func FlagCustomText(ctx *cli.Context) string {
	if ctx == nil || ctx.Flags() == nil {
		return ""
	}
	f := ctx.Flags().Get("user-agent")
	if f == nil {
		return ""
	}
	if v, ok := f.GetValue(); ok && v != "" {
		return v
	}
	return ""
}

// JoinCustom bounds each input and joins them into the acuc customer text.
func JoinCustom(inputs ...string) string {
	return useragent.JoinCustom(inputs...)
}
