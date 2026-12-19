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
package config

import (
	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/internal/uaenv"
	"github.com/aliyun/aliyun-cli/v3/useragent"
)

// buildHelloUserAgent assembles the User-Agent 1.0.0 header for the implicit
// Sts.GetCallerIdentity validation request sent by `aliyun configure`.
// Request-local fields that do not apply to this path (g, gv, rv, ms, f) are
// omitted, and configure does not support --user-agent, --header or
// --cli-ai-mode.
func buildHelloUserAgent(ctx *cli.Context, profile *Profile) string {
	ai := uaenv.LoadAIState(ctx, GetConfigDir(ctx))
	lang, sdk, sg := uaenv.BuildIdentity()
	fields := useragent.Fields{
		C:    cli.GetVersion(),
		R:    uaenv.RouteInner,
		L:    lang,
		D:    sdk,
		SG:   sg,
		PV:   "n",
		A:    uaenv.AgentField(),
		CP:   useragent.EncodeChain(helloCredentialPath(profile)),
		EP:   helloEndpointSource(profile),
		AS:   ai.Source,
		AMCP: uaenv.MCPCallMarker(),
		AC:   "n",
	}
	inputs := uaenv.EnvCustomInputs()
	if ai.Enabled && ai.Custom != "" {
		inputs = append(inputs, ai.Custom)
	}
	return uaenv.LegacyPrefix(ai.Enabled) + " " + useragent.Build(fields, uaenv.JoinCustom(inputs...))
}

func helloCredentialPath(profile *Profile) []string {
	return profile.CredentialPath()
}

func helloEndpointSource(profile *Profile) string {
	if profile.StsEndpoint != "" {
		return "p"
	}
	return "l"
}
