package util

import (
	"os"
	"sort"
	"strings"

	"github.com/aliyun/aliyun-cli/v3/sysconfig"
)

// 设计原则：
//   - 仅输出严格 sanitize 后的 **固定枚举**，不携带工作区名、路径等可变字段；
//   - 仅依赖业界已记录在案的 **Agent 自身** 环境变量是否存在。

const (
	agentEnvProposal = "AGENT"

	agentSegmentPrefix = "Agent/"

	agentProposalName = "1"

	agentCodeGeneric = "g"
	agentCodeUnknown = "u"
)

// agentRule maps a fixed set of agent-owned environment variables to the
// User-Agent 1.0.0 agent name and code. A rule matches when any env is
// non-empty; all matching rules are reported in the `a` field.
type agentRule struct {
	envs []string
	name string
	code string
}

var agentRules = []agentRule{
	{envs: []string{"CURSOR_AGENT"}, name: "cursor", code: "c"},
	{envs: []string{"CLAUDECODE", "CLAUDE_CODE"}, name: "claude-code", code: "b"},
	{envs: []string{"GEMINI_CLI"}, name: "gemini-cli", code: "j"},
	{envs: []string{"AUGMENT_AGENT"}, name: "augment", code: "a"},
	{envs: []string{"OPENCODE", "OPENCODE_CLIENT"}, name: "opencode", code: "o"},
	{envs: []string{"CLINE_ACTIVE"}, name: "cline", code: "l"},
	{envs: []string{"CODEX_SHELL", "CODEX_SANDBOX"}, name: "codex", code: "d"},
	{envs: []string{"PI_CODING_AGENT"}, name: "pi", code: "p"},
	{envs: []string{"KIRO_SESSION_ID"}, name: "kiro", code: "v"},
	{envs: []string{"ANTIGRAVITY_AGENT"}, name: "antigravity", code: "e"},
	{envs: []string{"AMP_CURRENT_THREAD_ID"}, name: "amp", code: "f"},
	{envs: []string{"COPILOT_CLI"}, name: "copilot-cli", code: "x"},
	{envs: []string{"QWENWORK_BASE_URL", "QODERWORK_EXECUTION_ENV"}, name: "qwenwork", code: "y"},
	{envs: []string{"QODERCN_CLI"}, name: "qoder_cn_cli", code: "r"},
	{envs: []string{"QODER_AGENT"}, name: "qoder", code: "q"},
	{envs: []string{"QODER_CLI"}, name: "qoder-cli", code: "r"},
	{envs: []string{"QWENPAW_LOG_LEVEL"}, name: "qwenpaw", code: "s"},
	{envs: []string{"WORKBUDDY_APP_NAME"}, name: "workbuddy", code: "w"},
	{envs: []string{"TRAE_BRAND_NAME"}, name: "trae", code: "t"},
	{envs: []string{"HERMES_AGENT"}, name: "hermes", code: "k"},
	{envs: []string{"DSH_SHELL"}, name: "dsh", code: "h"},
	{envs: []string{"MAVIS_SESSION_TRANSFER_CLIENT"}, name: "minimax", code: "i"},
	{envs: []string{"KIMI_AGENT_CLIENT_ID"}, name: "kimi", code: "m"},
	{envs: []string{"ZCODE_APP_VERSION"}, name: "zcode", code: "z"},
	{envs: []string{"ALIBABA_CLOUD_OPEN_AGENT"}, name: "openagent", code: "n"},
}

// knownAgentEnv is kept for tests and plugin env merging.
var knownAgentEnv = func() []struct{ env, name string } {
	var out []struct{ env, name string }
	for _, rule := range agentRules {
		for _, env := range rule.envs {
			out = append(out, struct{ env, name string }{env, rule.name})
		}
	}
	return out
}()

func ruleMatched(rule agentRule) bool {
	for _, env := range rule.envs {
		if strings.TrimSpace(os.Getenv(env)) != "" {
			return true
		}
	}
	return false
}

// DetectAgentCodes returns all matched agent codes, deduplicated and sorted in
// ASCII ascending order. A concrete match suppresses generic. When only the
// generic AGENT proposal is present it returns "g"; with no match it returns
// "u".
func DetectAgentCodes() []string {
	codes := make([]string, 0, len(agentRules))
	seen := make(map[string]struct{}, len(agentRules))
	for _, rule := range agentRules {
		if !ruleMatched(rule) || rule.code == "" {
			continue
		}
		if _, ok := seen[rule.code]; ok {
			continue
		}
		seen[rule.code] = struct{}{}
		codes = append(codes, rule.code)
	}
	if len(codes) > 0 {
		sort.Strings(codes)
		return codes
	}
	if strings.TrimSpace(os.Getenv(agentEnvProposal)) != "" {
		return []string{agentCodeGeneric}
	}
	return []string{agentCodeUnknown}
}

// DetectAgentName returns the first matched concrete agent name for the legacy
// Agent/<name> segment. It returns "1" for the generic AGENT proposal and ""
// when no rule matches.
func DetectAgentName() string {
	for _, rule := range agentRules {
		if ruleMatched(rule) {
			return rule.name
		}
	}
	if strings.TrimSpace(os.Getenv(agentEnvProposal)) != "" {
		return agentProposalName
	}
	return ""
}

func GetAgentUserAgentSegment() string {
	name := DetectAgentName()
	if name == "" {
		return ""
	}
	return agentSegmentPrefix + name
}

func MergeAgentSegmentIntoPluginEnvs(envs map[string]string) {
	if envs == nil {
		return
	}
	seg := GetAgentUserAgentSegment()
	if seg == "" {
		return
	}
	base := strings.TrimSpace(envs[sysconfig.EnvUserAgent])
	if base == "" {
		base = strings.TrimSpace(os.Getenv(sysconfig.EnvUserAgent))
	}
	if base == "" {
		envs[sysconfig.EnvUserAgent] = seg
		return
	}
	envs[sysconfig.EnvUserAgent] = base + " " + seg
}
