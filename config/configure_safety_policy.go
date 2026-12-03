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
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aliyun/aliyun-cli/v3/bundledmeta"
	"github.com/aliyun/aliyun-cli/v3/canonicalmeta"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/i18n"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/safety"
)

func NewConfigureSafetyPolicyCommand() *cli.Command {
	cmd := &cli.Command{
		Name: "safety-policy",
		Short: i18n.T(
			"manage safety policy and human-in-the-loop rules",
			"管理安全策略和人工确认规则"),
		Usage: "safety-policy [command] [--config-path <configPath>]",
		Long: i18n.T(
			`Configure safety policy to allow, deny, or require confirmation for operations.
Rules match command spelling case-insensitively, with * as a wildcard; API aliases are not expanded.
For example, ecs:DeleteInstance does not match ecs:delete-instance. Add a rule for each spelling you use.
The first matching rule wins; unmatched commands are allowed.`,
			`配置安全策略，用于允许、拒绝或要求确认操作。
规则按命令写法匹配，不区分大小写，支持 * 通配符；不会展开 API 别名。
例如 ecs:DeleteInstance 不匹配 ecs:delete-instance，需要分别配置所使用的写法。
第一条匹配的规则生效；未匹配的命令允许执行。`),
		Run: func(ctx *cli.Context, args []string) error {
			if len(args) > 0 {
				return cli.NewInvalidCommandError(args[0], ctx)
			}
			configDir, policy, err := loadEffectiveSafetyPolicy(ctx)
			if err != nil {
				return err
			}
			return doSafetyPolicyShow(ctx, configDir, policy)
		},
	}

	cmd.Flags().Add(&cli.Flag{
		Category:     "safety",
		Name:         "pattern",
		AssignedMode: cli.AssignedOnce,
		Persistent:   true,
		Short: i18n.T(
			"case-insensitive command pattern with * wildcard; ecs:DeleteInstance does not match ecs:delete-instance",
			"命令写法匹配，不区分大小写，支持 *；ecs:DeleteInstance 不匹配 ecs:delete-instance"),
	})
	cmd.Flags().Add(&cli.Flag{
		Category:     "safety",
		Name:         "action",
		AssignedMode: cli.AssignedOnce,
		Persistent:   true,
		Short: i18n.T(
			"rule action: allow, deny, or confirm",
			"规则动作: allow、deny 或 confirm"),
	})

	AddFlags(cmd.Flags())

	cmd.AddSubCommand(newConfigureSafetyPolicyShowCommand())
	cmd.AddSubCommand(newConfigureSafetyPolicyEnableCommand())
	cmd.AddSubCommand(newConfigureSafetyPolicyDisableCommand())
	cmd.AddSubCommand(newConfigureSafetyPolicyAddCommand())
	cmd.AddSubCommand(newConfigureSafetyPolicyRemoveCommand())
	cmd.AddSubCommand(newConfigureSafetyPolicyListCommand())
	return cmd
}

func loadSafetyPolicy(ctx *cli.Context) (configDir string, policy *safety.Policy, err error) {
	configDir = GetConfigDir(ctx)
	policy, err = safety.LoadPolicy(configDir)
	if err != nil {
		return "", nil, fmt.Errorf("load safety policy failed: %w", err)
	}
	return configDir, policy, nil
}

func loadEffectiveSafetyPolicy(ctx *cli.Context) (configDir string, policy *safety.Policy, err error) {
	configDir = GetConfigDir(ctx)
	policy, err = safety.LoadEffectivePolicy(configDir)
	if err != nil {
		return "", nil, fmt.Errorf("load effective safety policy failed: %w", err)
	}
	return configDir, policy, nil
}

func newConfigureSafetyPolicyShowCommand() *cli.Command {
	return &cli.Command{
		Name:  "show",
		Usage: "show [--config-path <configPath>]",
		Short: i18n.T("display current safety policy", "显示当前安全策略"),
		Run: func(ctx *cli.Context, args []string) error {
			if len(args) > 0 {
				return cli.NewInvalidCommandError(args[0], ctx)
			}
			configDir, policy, err := loadEffectiveSafetyPolicy(ctx)
			if err != nil {
				return err
			}
			return doSafetyPolicyShow(ctx, configDir, policy)
		},
	}
}

func newConfigureSafetyPolicyEnableCommand() *cli.Command {
	return &cli.Command{
		Name:  "enable",
		Usage: "enable [--config-path <configPath>]",
		Short: i18n.T("enable safety policy", "启用安全策略"),
		Run: func(ctx *cli.Context, args []string) error {
			if len(args) > 0 {
				return cli.NewInvalidCommandError(args[0], ctx)
			}
			configDir, policy, err := loadSafetyPolicy(ctx)
			if err != nil {
				return err
			}
			return doSafetyPolicyEnable(ctx, configDir, policy)
		},
	}
}

func newConfigureSafetyPolicyDisableCommand() *cli.Command {
	return &cli.Command{
		Name:  "disable",
		Usage: "disable [--config-path <configPath>]",
		Short: i18n.T("disable safety policy", "禁用安全策略"),
		Run: func(ctx *cli.Context, args []string) error {
			if len(args) > 0 {
				return cli.NewInvalidCommandError(args[0], ctx)
			}
			configDir, policy, err := loadSafetyPolicy(ctx)
			if err != nil {
				return err
			}
			return doSafetyPolicyDisable(ctx, configDir, policy)
		},
	}
}

func newConfigureSafetyPolicyAddCommand() *cli.Command {
	return &cli.Command{
		Name:  "add",
		Usage: "add --pattern <pattern> --action <allow|deny|confirm> [--config-path <configPath>]",
		Short: i18n.T("add or update a safety rule", "添加或更新安全规则"),
		Run: func(ctx *cli.Context, args []string) error {
			if len(args) > 0 {
				return cli.NewInvalidCommandError(args[0], ctx)
			}
			configDir, policy, err := loadSafetyPolicy(ctx)
			if err != nil {
				return err
			}
			return doSafetyPolicyAdd(ctx, configDir, policy)
		},
	}
}

func newConfigureSafetyPolicyRemoveCommand() *cli.Command {
	return &cli.Command{
		Name:  "remove",
		Usage: "remove --pattern <pattern> [--config-path <configPath>]",
		Short: i18n.T("remove a safety rule by pattern", "按模式删除安全规则"),
		Run: func(ctx *cli.Context, args []string) error {
			if len(args) > 0 {
				return cli.NewInvalidCommandError(args[0], ctx)
			}
			configDir, policy, err := loadSafetyPolicy(ctx)
			if err != nil {
				return err
			}
			return doSafetyPolicyRemove(ctx, configDir, policy)
		},
	}
}

func newConfigureSafetyPolicyListCommand() *cli.Command {
	return &cli.Command{
		Name:  "list",
		Usage: "list [--config-path <configPath>]",
		Short: i18n.T("list all safety rules", "列出所有安全规则"),
		Run: func(ctx *cli.Context, args []string) error {
			if len(args) > 0 {
				return cli.NewInvalidCommandError(args[0], ctx)
			}
			configDir, policy, err := loadEffectiveSafetyPolicy(ctx)
			if err != nil {
				return err
			}
			return doSafetyPolicyList(ctx, configDir, policy)
		},
	}
}

func doSafetyPolicyShow(ctx *cli.Context, configDir string, policy *safety.Policy) error {
	data, err := json.MarshalIndent(policy, "", "  ")
	if err != nil {
		return err
	}
	cli.Println(ctx.Stdout(), string(data))
	return nil
}

func doSafetyPolicyEnable(ctx *cli.Context, configDir string, policy *safety.Policy) error {
	policy.Enabled = true
	return safety.SavePolicy(configDir, policy)
}

func doSafetyPolicyDisable(ctx *cli.Context, configDir string, policy *safety.Policy) error {
	policy.Enabled = false
	return safety.SavePolicy(configDir, policy)
}

func doSafetyPolicyAdd(ctx *cli.Context, configDir string, policy *safety.Policy) error {
	pattern, ok := ctx.Flags().Get("pattern").GetValue()
	if !ok || pattern == "" {
		return fmt.Errorf("--pattern is required for add")
	}
	actionStr, ok := ctx.Flags().Get("action").GetValue()
	if !ok || actionStr == "" {
		return fmt.Errorf("--action is required for add (allow, deny, or confirm)")
	}

	action := safety.Action(actionStr)
	if action != safety.ActionAllow && action != safety.ActionDeny && action != safety.ActionConfirm && action != safety.ActionForbid {
		return fmt.Errorf("action must be allow, deny, or confirm")
	}

	// Check if rule already exists, update it
	for i := range policy.Rules {
		if policy.Rules[i].Pattern == pattern {
			policy.Rules[i].Action = action
			return saveSafetyPolicyWithStyleNotice(ctx, configDir, policy, pattern)
		}
	}

	policy.Rules = append(policy.Rules, safety.Rule{
		Pattern: pattern,
		Action:  action,
	})
	return saveSafetyPolicyWithStyleNotice(ctx, configDir, policy, pattern)
}

// Metadata is used only for configuration advice. Never expand stored rules or
// change runtime first-match ordering. Inspect the saved file policy even when
// disabled: this advice concerns rules being configured, not environment overrides.
func saveSafetyPolicyWithStyleNotice(ctx *cli.Context, configDir string, policy *safety.Policy, pattern string) error {
	if err := safety.SavePolicy(configDir, policy); err != nil {
		return err
	}
	alternative := safetyAlternativeName(canonicalmeta.NewRepository(bundledmeta.Metadatas), pattern)
	if alternative == "" {
		return nil
	}
	parts := strings.SplitN(alternative, ":", 2)
	configured := safety.Policy{Enabled: true, Rules: policy.Rules}
	covered := configured.Check(safety.CommandInfo{Product: parts[0], ApiOrMethod: parts[1]})
	var action safety.Action
	for _, rule := range policy.Rules {
		if rule.Pattern == pattern {
			action = rule.Action
			break
		}
	}
	if action == safety.ActionForbid {
		action = safety.ActionConfirm
	}
	if covered.Matched && covered.Action == action {
		return nil
	}
	_, _ = fmt.Fprintf(ctx.Stderr(), i18n.T(
		"Rule saved. This rule does not match %q. To apply the same restriction to that command, add a separate rule.\n",
		"已保存规则。此规则不匹配 %q，如需对该命令应用相同限制，请另行添加规则。\n",
	).GetMessage(), alternative)
	return nil
}

// Only exact, unambiguous names from the bundled default API version qualify.
// Wildcards, REST paths and plugin command hierarchies cannot be converted by
// changing case or removing hyphens. Missing metadata must not prevent saving.
func safetyAlternativeName(repo *canonicalmeta.Repository, pattern string) string {
	if strings.ContainsAny(pattern, "*/") || strings.Count(pattern, ":") != 1 {
		return ""
	}
	parts := strings.SplitN(pattern, ":", 2)
	products, err := repo.GetProducts()
	if err != nil {
		return ""
	}
	for _, product := range products.Products {
		if !strings.EqualFold(product.Code, parts[0]) {
			continue
		}
		index, err := repo.GetVersionIndex(product.Code, product.Version)
		if err != nil {
			return ""
		}
		alternative, matches := "", 0
		for name, entry := range index.APIs {
			if !strings.EqualFold(name, parts[1]) && !strings.EqualFold(entry.CmdName, parts[1]) {
				continue
			}
			matches++
			other := entry.CmdName
			if strings.EqualFold(entry.CmdName, parts[1]) {
				other = name
			}
			if other != "" && !strings.EqualFold(other, parts[1]) {
				alternative = parts[0] + ":" + other
			}
		}
		if matches == 1 {
			return alternative
		}
		return ""
	}
	return ""
}

func doSafetyPolicyRemove(ctx *cli.Context, configDir string, policy *safety.Policy) error {
	pattern, ok := ctx.Flags().Get("pattern").GetValue()
	if !ok || pattern == "" {
		return fmt.Errorf("--pattern is required for remove")
	}

	newRules := make([]safety.Rule, 0)
	for _, r := range policy.Rules {
		if r.Pattern != pattern {
			newRules = append(newRules, r)
		}
	}
	policy.Rules = newRules
	return safety.SavePolicy(configDir, policy)
}

func doSafetyPolicyList(ctx *cli.Context, configDir string, policy *safety.Policy) error {
	w := ctx.Stdout()
	cli.Printf(w, "Safety policy: %s\n", enabledStatus(policy.Enabled))
	cli.Printf(w, "Config file: %s\n", safety.GetPolicyFilePath(configDir))
	cli.Println(w, "")
	if len(policy.Rules) == 0 {
		cli.Println(w, i18n.T("No rules configured.", "未配置规则。").GetMessage())
		return nil
	}
	cli.Println(w, "Rules:")
	for i, r := range policy.Rules {
		cli.Printf(w, "  %d. %s -> %s\n", i+1, r.Pattern, r.Action)
	}
	return nil
}

func enabledStatus(enabled bool) string {
	if enabled {
		return i18n.T("enabled", "已启用").GetMessage()
	}
	return i18n.T("disabled", "已禁用").GetMessage()
}
