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
	"github.com/aliyun/aliyun-cli/v3/canonicalmeta"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/i18n"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/safety"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func enterSafetyPolicySub(t *testing.T, ctx *cli.Context, name string) *cli.Command {
	t.Helper()
	root := NewConfigureSafetyPolicyCommand()
	ctx.EnterCommand(root)
	sub := root.GetSubCommand(name)
	require.NotNil(t, sub, "subcommand %q", name)
	ctx.EnterCommand(sub)
	return sub
}

func TestConfigureSafetyPolicy_Show_Default(t *testing.T) {
	dir := t.TempDir()
	ctx, w := testAiModeContext(t, dir)
	sub := enterSafetyPolicySub(t, ctx, "show")
	require.NoError(t, sub.Run(ctx, []string{}))
	var p safety.Policy
	require.NoError(t, json.Unmarshal([]byte(strings.TrimSpace(w.String())), &p))
	assert.False(t, p.Enabled)
	assert.Empty(t, p.Rules)
}

func TestConfigureSafetyPolicy_Display_UsesEffectivePolicyWithoutSaving(t *testing.T) {
	for _, command := range []string{"default", "show", "list"} {
		for _, tc := range []struct {
			name        string
			fileEnabled bool
			enabledEnv  string
			rulesEnv    string
			want        safety.Policy
		}{
			{
				name:       "enable_and_replace_rules",
				enabledEnv: "true",
				rulesEnv:   "ecs:Update*=confirm",
				want: safety.Policy{Enabled: true, Rules: []safety.Rule{
					{Pattern: "ecs:Update*", Action: safety.ActionConfirm},
				}},
			},
			{
				name:        "disable_and_replace_rules",
				fileEnabled: true,
				enabledEnv:  "false",
				rulesEnv:    "ecs:Update*=confirm",
				want: safety.Policy{Enabled: false, Rules: []safety.Rule{
					{Pattern: "ecs:Update*", Action: safety.ActionConfirm},
				}},
			},
			{
				name:        "empty_override_clears_rules",
				fileEnabled: true,
				enabledEnv:  "true",
				want:        safety.Policy{Enabled: true, Rules: []safety.Rule{}},
			},
		} {
			t.Run(command+"/"+tc.name, func(t *testing.T) {
				dir := t.TempDir()
				require.NoError(t, safety.SavePolicy(dir, &safety.Policy{Enabled: tc.fileEnabled,
					Rules: []safety.Rule{{Pattern: "ecs:Delete*", Action: safety.ActionDeny}}}))
				path := safety.GetPolicyFilePath(dir)
				before, err := os.ReadFile(path)
				require.NoError(t, err)
				t.Setenv(safety.EnvSafetyPolicyEnabled, tc.enabledEnv)
				t.Setenv(safety.EnvSafetyPolicyRules, tc.rulesEnv)

				ctx, w := testAiModeContext(t, dir)
				cmd := NewConfigureSafetyPolicyCommand()
				ctx.EnterCommand(cmd)
				if command != "default" {
					cmd = cmd.GetSubCommand(command)
					require.NotNil(t, cmd)
					ctx.EnterCommand(cmd)
				}
				require.NoError(t, cmd.Run(ctx, nil))
				if command == "list" {
					assert.Contains(t, w.String(), "Safety policy: "+enabledStatus(tc.want.Enabled)+"\n")
					assert.NotContains(t, w.String(), "ecs:Delete*")
					for _, rule := range tc.want.Rules {
						assert.Contains(t, w.String(), rule.Pattern+" -> "+string(rule.Action))
					}
				} else {
					var got safety.Policy
					require.NoError(t, json.Unmarshal(w.Bytes(), &got))
					assert.Equal(t, tc.want, got)
				}
				after, err := os.ReadFile(path)
				require.NoError(t, err)
				assert.Equal(t, before, after, "displaying effective policy must not overwrite the file policy")
			})
		}
	}
}

func TestConfigureSafetyPolicy_Display_RejectsInvalidEnvironment(t *testing.T) {
	for _, command := range []string{"default", "show", "list"} {
		for _, tc := range []struct {
			name       string
			enabledEnv string
			rulesEnv   string
			errorEnv   string
		}{
			{"invalid_enabled", "invalid", "ecs:Update*=confirm", safety.EnvSafetyPolicyEnabled},
			{"invalid_rules", "true", "ecs:Update*=confirm,invalid", safety.EnvSafetyPolicyRules},
		} {
			t.Run(command+"/"+tc.name, func(t *testing.T) {
				dir := t.TempDir()
				require.NoError(t, safety.SavePolicy(dir, &safety.Policy{Enabled: true,
					Rules: []safety.Rule{{Pattern: "ecs:Delete*", Action: safety.ActionDeny}}}))
				path := safety.GetPolicyFilePath(dir)
				before, err := os.ReadFile(path)
				require.NoError(t, err)
				t.Setenv(safety.EnvSafetyPolicyEnabled, tc.enabledEnv)
				t.Setenv(safety.EnvSafetyPolicyRules, tc.rulesEnv)

				ctx, w := testAiModeContext(t, dir)
				cmd := NewConfigureSafetyPolicyCommand()
				ctx.EnterCommand(cmd)
				if command != "default" {
					cmd = cmd.GetSubCommand(command)
					require.NotNil(t, cmd)
					ctx.EnterCommand(cmd)
				}
				err = cmd.Run(ctx, nil)
				assert.ErrorContains(t, err, "load effective safety policy failed")
				assert.ErrorContains(t, err, tc.errorEnv)
				assert.Empty(t, w.String(), "an invalid effective policy must not display the file policy as a fallback")
				after, err := os.ReadFile(path)
				require.NoError(t, err)
				assert.Equal(t, before, after)
			})
		}
	}
}

func TestConfigureSafetyPolicy_ParentRun_DefaultShow(t *testing.T) {
	dir := t.TempDir()
	ctx, w := testAiModeContext(t, dir)
	root := NewConfigureSafetyPolicyCommand()
	ctx.EnterCommand(root)
	require.NoError(t, root.Run(ctx, []string{}))
	var p safety.Policy
	require.NoError(t, json.Unmarshal([]byte(strings.TrimSpace(w.String())), &p))
	assert.False(t, p.Enabled)
}

func TestConfigureSafetyPolicy_EnableDisable(t *testing.T) {
	dir := t.TempDir()
	ctx, _ := testAiModeContext(t, dir)
	enable := enterSafetyPolicySub(t, ctx, "enable")
	require.NoError(t, enable.Run(ctx, []string{}))
	p, err := safety.LoadPolicy(dir)
	require.NoError(t, err)
	assert.True(t, p.Enabled)

	ctx2, _ := testAiModeContext(t, dir)
	disable := enterSafetyPolicySub(t, ctx2, "disable")
	require.NoError(t, disable.Run(ctx2, []string{}))
	p2, err := safety.LoadPolicy(dir)
	require.NoError(t, err)
	assert.False(t, p2.Enabled)
}

func TestConfigureSafetyPolicy_AddRemoveList(t *testing.T) {
	dir := t.TempDir()
	ctx, _ := testAiModeContext(t, dir)
	add := enterSafetyPolicySub(t, ctx, "add")
	pat := ctx.Flags().Get("pattern")
	act := ctx.Flags().Get("action")
	require.NotNil(t, pat)
	require.NotNil(t, act)
	pat.SetAssigned(true)
	pat.SetValue("ecs:Delete*")
	act.SetAssigned(true)
	act.SetValue(string(safety.ActionDeny))
	require.NoError(t, add.Run(ctx, []string{}))

	p, err := safety.LoadPolicy(dir)
	require.NoError(t, err)
	require.Len(t, p.Rules, 1)
	assert.Equal(t, "ecs:Delete*", p.Rules[0].Pattern)
	assert.Equal(t, safety.ActionDeny, p.Rules[0].Action)

	ctx2, w2 := testAiModeContext(t, dir)
	list := enterSafetyPolicySub(t, ctx2, "list")
	require.NoError(t, list.Run(ctx2, []string{}))
	out := w2.String()
	assert.Contains(t, out, "Safety policy:")
	assert.Contains(t, out, "Config file:")
	assert.Contains(t, out, "ecs:Delete*")
	assert.Contains(t, out, string(safety.ActionDeny))

	ctx3, _ := testAiModeContext(t, dir)
	rm := enterSafetyPolicySub(t, ctx3, "remove")
	pat3 := ctx3.Flags().Get("pattern")
	pat3.SetAssigned(true)
	pat3.SetValue("ecs:Delete*")
	require.NoError(t, rm.Run(ctx3, []string{}))
	p3, err := safety.LoadPolicy(dir)
	require.NoError(t, err)
	assert.Empty(t, p3.Rules)
}

func TestConfigureSafetyPolicy_Add_UpdatesExistingPattern(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, safety.SavePolicy(dir, &safety.Policy{
		Enabled: true,
		Rules:   []safety.Rule{{Pattern: "x:Y", Action: safety.ActionDeny}},
	}))

	ctx, _ := testAiModeContext(t, dir)
	add := enterSafetyPolicySub(t, ctx, "add")
	ctx.Flags().Get("pattern").SetAssigned(true)
	ctx.Flags().Get("pattern").SetValue("x:Y")
	ctx.Flags().Get("action").SetAssigned(true)
	ctx.Flags().Get("action").SetValue(string(safety.ActionConfirm))
	require.NoError(t, add.Run(ctx, []string{}))

	p, err := safety.LoadPolicy(dir)
	require.NoError(t, err)
	require.Len(t, p.Rules, 1)
	assert.Equal(t, safety.ActionConfirm, p.Rules[0].Action)
}

func TestConfigureSafetyPolicy_Add_ForbidAction(t *testing.T) {
	dir := t.TempDir()
	ctx, _ := testAiModeContext(t, dir)
	add := enterSafetyPolicySub(t, ctx, "add")
	ctx.Flags().Get("pattern").SetAssigned(true)
	ctx.Flags().Get("pattern").SetValue("*:Delete*")
	ctx.Flags().Get("action").SetAssigned(true)
	ctx.Flags().Get("action").SetValue(string(safety.ActionForbid))
	require.NoError(t, add.Run(ctx, []string{}))
	p, err := safety.LoadPolicy(dir)
	require.NoError(t, err)
	require.Len(t, p.Rules, 1)
	assert.Equal(t, safety.ActionForbid, p.Rules[0].Action)
}

func TestConfigureSafetyPolicy_Add_MissingPattern(t *testing.T) {
	dir := t.TempDir()
	ctx, _ := testAiModeContext(t, dir)
	add := enterSafetyPolicySub(t, ctx, "add")
	ctx.Flags().Get("action").SetAssigned(true)
	ctx.Flags().Get("action").SetValue(string(safety.ActionDeny))
	err := add.Run(ctx, []string{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--pattern is required")
}

func TestConfigureSafetyPolicy_Add_MissingAction(t *testing.T) {
	dir := t.TempDir()
	ctx, _ := testAiModeContext(t, dir)
	add := enterSafetyPolicySub(t, ctx, "add")
	ctx.Flags().Get("pattern").SetAssigned(true)
	ctx.Flags().Get("pattern").SetValue("a:b")
	err := add.Run(ctx, []string{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--action is required")
}

func TestConfigureSafetyPolicy_Add_InvalidAction(t *testing.T) {
	dir := t.TempDir()
	ctx, _ := testAiModeContext(t, dir)
	add := enterSafetyPolicySub(t, ctx, "add")
	ctx.Flags().Get("pattern").SetAssigned(true)
	ctx.Flags().Get("pattern").SetValue("a:b")
	ctx.Flags().Get("action").SetAssigned(true)
	ctx.Flags().Get("action").SetValue("nope")
	err := add.Run(ctx, []string{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "action must be allow, deny, or confirm")
}

func TestConfigureSafetyPolicy_Add_InvalidActionKeepsPolicyFile(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, safety.SavePolicy(dir, &safety.Policy{
		Enabled: true,
		Rules:   []safety.Rule{{Pattern: "ecs:Delete*", Action: safety.ActionDeny}},
	}))
	path := safety.GetPolicyFilePath(dir)
	before, err := os.ReadFile(path)
	require.NoError(t, err)

	ctx, _ := testAiModeContext(t, dir)
	add := enterSafetyPolicySub(t, ctx, "add")
	ctx.Flags().Get("pattern").SetAssigned(true)
	ctx.Flags().Get("pattern").SetValue("ecs:DescribeInstances")
	ctx.Flags().Get("action").SetAssigned(true)
	ctx.Flags().Get("action").SetValue("alow")
	err = add.Run(ctx, []string{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "action must be allow, deny, or confirm")

	after, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, before, after)
}

func TestConfigureSafetyPolicy_Add_AllowAction(t *testing.T) {
	dir := t.TempDir()
	ctx, _ := testAiModeContext(t, dir)
	add := enterSafetyPolicySub(t, ctx, "add")
	ctx.Flags().Get("pattern").SetAssigned(true)
	ctx.Flags().Get("pattern").SetValue("ecs:DescribeInstances")
	ctx.Flags().Get("action").SetAssigned(true)
	ctx.Flags().Get("action").SetValue(string(safety.ActionAllow))
	require.NoError(t, add.Run(ctx, []string{}))

	p, err := safety.LoadPolicy(dir)
	require.NoError(t, err)
	require.Equal(t, []safety.Rule{{Pattern: "ecs:DescribeInstances", Action: safety.ActionAllow}}, p.Rules)

	listCtx, listOut := testAiModeContext(t, dir)
	list := enterSafetyPolicySub(t, listCtx, "list")
	require.NoError(t, list.Run(listCtx, []string{}))
	assert.Contains(t, listOut.String(), "ecs:DescribeInstances -> allow")

	showCtx, showOut := testAiModeContext(t, dir)
	show := enterSafetyPolicySub(t, showCtx, "show")
	require.NoError(t, show.Run(showCtx, []string{}))
	var shown safety.Policy
	require.NoError(t, json.Unmarshal([]byte(strings.TrimSpace(showOut.String())), &shown))
	require.Len(t, shown.Rules, 1)
	assert.Equal(t, safety.ActionAllow, shown.Rules[0].Action)
}

func TestConfigureSafetyPolicy_Add_UpdatesExistingPatternToAllowKeepsPosition(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, safety.SavePolicy(dir, &safety.Policy{
		Enabled: true,
		Rules: []safety.Rule{
			{Pattern: "ecs:Delete*", Action: safety.ActionDeny},
			{Pattern: "ecs:DescribeInstances", Action: safety.ActionDeny},
			{Pattern: "cs:DELETE/*", Action: safety.ActionConfirm},
		},
	}))

	ctx, _ := testAiModeContext(t, dir)
	add := enterSafetyPolicySub(t, ctx, "add")
	ctx.Flags().Get("pattern").SetAssigned(true)
	ctx.Flags().Get("pattern").SetValue("ecs:DescribeInstances")
	ctx.Flags().Get("action").SetAssigned(true)
	ctx.Flags().Get("action").SetValue(string(safety.ActionAllow))
	require.NoError(t, add.Run(ctx, []string{}))

	p, err := safety.LoadPolicy(dir)
	require.NoError(t, err)
	require.Equal(t, []safety.Rule{
		{Pattern: "ecs:Delete*", Action: safety.ActionDeny},
		{Pattern: "ecs:DescribeInstances", Action: safety.ActionAllow},
		{Pattern: "cs:DELETE/*", Action: safety.ActionConfirm},
	}, p.Rules)

	checked := p.Check(safety.CommandInfo{Product: "ecs", ApiOrMethod: "DescribeInstances"})
	assert.True(t, checked.Matched)
	assert.Equal(t, safety.ActionAllow, checked.Action)
}

func TestConfigureSafetyPolicy_HelpMentionsAllow(t *testing.T) {
	originalLanguage := i18n.GetLanguage()
	t.Cleanup(func() { i18n.SetLanguage(originalLanguage) })

	for _, tc := range []struct{ lang, wantFlag string }{
		{"en", "rule action: allow, deny, or confirm"},
		{"zh", "规则动作: allow、deny 或 confirm"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			i18n.SetLanguage(tc.lang)
			root := NewConfigureSafetyPolicyCommand()
			add := root.GetSubCommand("add")
			require.NotNil(t, add)
			assert.Contains(t, add.Usage, "<allow|deny|confirm>")
			flag := root.Flags().Get("action")
			require.NotNil(t, flag)
			assert.Equal(t, tc.wantFlag, flag.Short.GetMessage())
		})
	}
}

func TestConfigureSafetyPolicy_Remove_MissingPattern(t *testing.T) {
	dir := t.TempDir()
	ctx, _ := testAiModeContext(t, dir)
	rm := enterSafetyPolicySub(t, ctx, "remove")
	err := rm.Run(ctx, []string{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--pattern is required")
}

func TestConfigureSafetyPolicy_Subcommand_ExtraArgs(t *testing.T) {
	dir := t.TempDir()
	ctx, _ := testAiModeContext(t, dir)
	sub := enterSafetyPolicySub(t, ctx, "show")
	err := sub.Run(ctx, []string{"extra"})
	require.Error(t, err)
}

func TestConfigureSafetyPolicy_ParentRun_ExtraArgs(t *testing.T) {
	dir := t.TempDir()
	ctx, _ := testAiModeContext(t, dir)
	root := NewConfigureSafetyPolicyCommand()
	ctx.EnterCommand(root)
	err := root.Run(ctx, []string{"nope"})
	require.Error(t, err)
}

func TestConfigureSafetyPolicy_List_NoRulesMessage(t *testing.T) {
	dir := t.TempDir()
	ctx, w := testAiModeContext(t, dir)
	list := enterSafetyPolicySub(t, ctx, "list")
	require.NoError(t, list.Run(ctx, []string{}))
	assert.Contains(t, w.String(), "Safety policy:")
	// Empty rules: either English or Chinese "no rules" message
	assert.True(t,
		strings.Contains(w.String(), "No rules") || strings.Contains(w.String(), "未配置"),
		"output: %s", w.String())
}

func TestConfigureSafetyPolicy_AddStyleNotice(t *testing.T) {
	originalLanguage := i18n.GetLanguage()
	t.Cleanup(func() { i18n.SetLanguage(originalLanguage) })
	for _, lang := range []string{"en", "zh"} {
		i18n.SetLanguage(lang)
		for _, pattern := range []string{"ecs:DeleteInstance", "ecs:delete-instance", "ecs:DeleteI*", "*:Delete*"} {
			t.Run(lang+"/"+pattern, func(t *testing.T) {
				dir := t.TempDir()
				// Exercise both insertion and update without adding a second rule.
				for _, action := range []string{"deny", "confirm"} {
					ctx, stdout := testAiModeContext(t, dir)
					cmd := enterSafetyPolicySub(t, ctx, "add")
					ctx.Flags().Get("pattern").SetAssigned(true)
					ctx.Flags().Get("pattern").SetValue(pattern)
					ctx.Flags().Get("action").SetAssigned(true)
					ctx.Flags().Get("action").SetValue(action)
					require.NoError(t, cmd.Run(ctx, nil))
					stderr := ctx.Stderr().(interface{ String() string }).String()
					if strings.Contains(pattern, "*") {
						assert.Empty(t, stderr)
					} else {
						alternative := "ecs:delete-instance"
						if pattern == alternative {
							alternative = "ecs:DeleteInstance"
						}
						assert.Contains(t, stderr, alternative)
						assert.NotContains(t, stderr, "PascalCase")
					}
					assert.Empty(t, stdout.String())
					policy, err := safety.LoadPolicy(dir)
					require.NoError(t, err)
					require.Equal(t, []safety.Rule{{Pattern: pattern, Action: safety.Action(action)}}, policy.Rules)
				}
			})
		}
	}
}

func TestConfigureSafetyPolicy_AddFailureHasNoStyleNotice(t *testing.T) {
	ctx, stdout := testAiModeContext(t, t.TempDir())
	cmd := enterSafetyPolicySub(t, ctx, "add")
	ctx.Flags().Get("pattern").SetAssigned(true)
	ctx.Flags().Get("pattern").SetValue("ecs:DeleteInstance")
	ctx.Flags().Get("action").SetAssigned(true)
	ctx.Flags().Get("action").SetValue("invalid")
	require.Error(t, cmd.Run(ctx, nil))
	assert.Empty(t, ctx.Stderr().(interface{ String() string }).String())
	assert.Empty(t, stdout.String())
}

func TestSafetyStyleNoticeCoverage(t *testing.T) {
	for _, tc := range []struct {
		name, pattern string
		rules         []safety.Rule
		notice        bool
	}{
		{"missing", "ecs:DeleteInstance", nil, true},
		{"exact coverage", "ecs:DeleteInstance", []safety.Rule{{Pattern: "ecs:delete-instance", Action: safety.ActionDeny}}, false},
		{"wildcard coverage", "ecs:DeleteInstance", []safety.Rule{{Pattern: "ecs:Delete*", Action: safety.ActionDeny}}, false},
		{"first allow wins", "ecs:DeleteInstance", []safety.Rule{{Pattern: "ecs:delete-instance", Action: safety.ActionAllow}, {Pattern: "ecs:*", Action: safety.ActionDeny}}, true},
		{"different action", "ecs:DeleteInstance", []safety.Rule{{Pattern: "ecs:delete-instance", Action: safety.ActionConfirm}}, true},
		{"unknown", "ecs:NotAnAPI", nil, false},
		{"plugin hierarchy", "fc:function:delete", nil, false},
		{"REST", "ecs:DELETE/instances", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			ctx, stdout := testAiModeContext(t, dir)
			policy := &safety.Policy{Rules: append(tc.rules, safety.Rule{Pattern: tc.pattern, Action: safety.ActionDeny})}
			require.NoError(t, saveSafetyPolicyWithStyleNotice(ctx, dir, policy, tc.pattern))
			stderr := ctx.Stderr().(interface{ String() string }).String()
			assert.Equal(t, tc.notice, stderr != "")
			assert.Empty(t, stdout.String())
			saved, err := safety.LoadPolicy(dir)
			require.NoError(t, err)
			assert.Equal(t, policy, saved)
		})
	}
}

func TestSafetyAlternativeNameMetadata(t *testing.T) {
	for _, tc := range []struct{ name, index, pattern, want string }{
		{"metadata name", `{"apis":{"DeleteThing":{"cmd_name":"remove-item"}}}`, "demo:DeleteThing", "demo:remove-item"},
		{"reverse", `{"apis":{"DeleteThing":{"cmd_name":"remove-item"}}}`, "DEMO:remove-item", "DEMO:DeleteThing"},
		{"ambiguous", `{"apis":{"DeleteThing":{"cmd_name":"remove-item"},"Other":{"cmd_name":"remove-item"}}}`, "demo:remove-item", ""},
		{"case only", `{"apis":{"DeleteThing":{"cmd_name":"deletething"}}}`, "demo:DeleteThing", ""},
		{"missing command", `{"apis":{"DeleteThing":{}}}`, "demo:DeleteThing", ""},
		{"invalid metadata", `{`, "demo:DeleteThing", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := canonicalmeta.NewRepository(fstest.MapFS{
				"metadatas/products.json":        &fstest.MapFile{Data: []byte(`{"products":[{"code":"demo","version":"v1"}]}`)},
				"canonical/demo/v1/version.json": &fstest.MapFile{Data: []byte(tc.index)},
			})
			assert.Equal(t, tc.want, safetyAlternativeName(repo, tc.pattern))
		})
	}
	assert.Empty(t, safetyAlternativeName(canonicalmeta.NewRepository(fstest.MapFS{}), "ecs:DeleteInstance"))
}
