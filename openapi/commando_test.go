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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/aliyun/aliyun-cli/v3/canonicalmeta"
	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/cli/plugin"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/aliyun/aliyun-cli/v3/i18n"
	"github.com/aliyun/aliyun-cli/v3/internal/legacyapi"
	"github.com/aliyun/aliyun-cli/v3/meta"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/aimode"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/pluginsettings"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/safety"
)

func TestCommandoAgentModeNormalizesOnlyInProcessErrors(t *testing.T) {
	t.Setenv(aimode.EnvAIMode, "")
	t.Setenv("NO_COLOR", "")
	cli.SetNoColorOverride(false)
	t.Cleanup(func() { cli.SetNoColorOverride(false) })

	sourceErr := errors.New("source")
	normalizedErr := errors.New("normalized")
	originalNormalizer := agentErrorNormalizer
	agentErrorNormalizer = func(err error, args []string) error {
		assert.ErrorIs(t, err, sourceErr)
		assert.Equal(t, []string{"ecs", "describe-instances"}, args)
		return normalizedErr
	}
	t.Cleanup(func() { agentErrorNormalizer = originalNormalizer })

	newContext := func(t *testing.T, configured bool, forceOn bool, forceOff bool) *cli.Context {
		t.Helper()
		configDir := t.TempDir()
		assert.NoError(t, aimode.Save(configDir, &aimode.AiConfig{Enabled: configured}))
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		configPath := config.NewConfigurePathFlag()
		configPath.SetAssigned(true)
		configPath.SetValue(filepath.Join(configDir, "config.json"))
		ctx.Flags().Add(configPath)
		if forceOn {
			flag := NewCliAIModeFlag()
			flag.SetAssigned(true)
			ctx.Flags().Add(flag)
		}
		if forceOff {
			flag := NewCliNoAIModeFlag()
			flag.SetAssigned(true)
			ctx.Flags().Add(flag)
		}
		return ctx
	}

	tests := []struct {
		name       string
		configured bool
		forceOn    bool
		forceOff   bool
		want       error
	}{
		{name: "configured off", want: sourceErr},
		{name: "configured on", configured: true, want: normalizedErr},
		{name: "force on", forceOn: true, want: normalizedErr},
		{name: "force off", configured: true, forceOff: true, want: sourceErr},
		{name: "force off wins", configured: true, forceOn: true, forceOff: true, want: sourceErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := newContext(t, tt.configured, tt.forceOn, tt.forceOff)
			got := (&Commando{}).finishCommandRun(ctx, []string{"ecs", "describe-instances"}, sourceErr)
			assert.ErrorIs(t, got, tt.want)
		})
	}

	t.Run("detected agent", func(t *testing.T) {
		ctx := newContext(t, false, false, false)
		ctx.SetAgentName("codex")
		got := (&Commando{}).finishCommandRun(ctx, []string{"ecs", "describe-instances"}, sourceErr)
		assert.ErrorIs(t, got, normalizedErr)
	})

	t.Run("force off wins over detected agent", func(t *testing.T) {
		ctx := newContext(t, false, false, true)
		ctx.SetAgentName("codex")
		got := (&Commando{}).finishCommandRun(ctx, []string{"ecs", "describe-instances"}, sourceErr)
		assert.ErrorIs(t, got, sourceErr)
	})

	t.Run("external plugin bypasses normalization", func(t *testing.T) {
		ctx := newContext(t, true, false, false)
		got := (&Commando{}).finishCommandRun(ctx, []string{"fc", "invoke"}, &externalPluginError{err: sourceErr})
		assert.Equal(t, sourceErr, got)
	})

	t.Run("effective mode controls host colors without mutating NO_COLOR", func(t *testing.T) {
		configuredOn := newContext(t, true, false, false)
		_ = (&Commando{}).finishCommandRun(configuredOn, []string{"ecs", "describe-instances"}, sourceErr)
		assert.Equal(t, "text", cli.Colorized(cli.Red, "text"))
		assert.Empty(t, os.Getenv("NO_COLOR"))

		configuredOff := newContext(t, false, false, false)
		_ = (&Commando{}).finishCommandRun(configuredOff, []string{"ecs", "describe-instances"}, sourceErr)
		assert.Equal(t, "\x1b[0;31mtext\x1b[0m", cli.Colorized(cli.Red, "text"))
	})
}

// setTestHomeDir sets the test home directory for cross-platform testing.
// Returns a cleanup function that restores the original environment variables.
func setTestHomeDir(t *testing.T, testHome string) func() {
	originalHome := os.Getenv("HOME")
	originalUserProfile := os.Getenv("USERPROFILE")
	originalHomeDrive := os.Getenv("HOMEDRIVE")
	originalHomePath := os.Getenv("HOMEPATH")

	os.Setenv("HOME", testHome)
	if runtime.GOOS == "windows" {
		os.Setenv("USERPROFILE", testHome)
		// Clear HOMEDRIVE and HOMEPATH to ensure USERPROFILE or HOME is used
		os.Unsetenv("HOMEDRIVE")
		os.Unsetenv("HOMEPATH")
	}

	return func() {
		os.Setenv("HOME", originalHome)
		if runtime.GOOS == "windows" {
			os.Setenv("USERPROFILE", originalUserProfile)
			os.Setenv("HOMEDRIVE", originalHomeDrive)
			os.Setenv("HOMEPATH", originalHomePath)
		}
	}
}

func Test_main(t *testing.T) {
	// Isolate HOME: command.main loads the profile from the real config when
	// no test home is set, and a non-English profile would leak into the
	// global i18n language and break later tests asserting English output.
	testHome := t.TempDir()
	cleanup := setTestHomeDir(t, testHome)
	defer cleanup()
	writeMinimalConfigJSON(t, testHome)

	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	profile := config.Profile{
		Language: "en",
		RegionId: "cn-hangzhou",
	}
	command := NewCommando(w, profile)
	assert.NotNil(t, command)

	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	command.InitWithCommand(cmd)

	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	ctx.Command().Short = &i18n.Text{}
	err := command.main(ctx, nil)
	assert.Nil(t, err)

	args := []string{"test"}
	profileflag := config.NewProfileFlag()
	configpathflag := config.NewConfigurePathFlag()
	profileflag.SetAssigned(true)
	profileflag.SetValue("ecs")
	skipflag := config.NewSkipSecureVerify()
	skipflag.SetAssigned(true)

	ctx.Flags().Add(profileflag)
	ctx.Flags().Add(skipflag)
	ctx.Flags().Add(config.NewRegionFlag())
	ctx.Flags().Add(configpathflag)

	err = command.main(ctx, args)
	assert.NotNil(t, err)
	assert.Equal(t, `"test" is not a valid command or product. See `+"`aliyun help`"+`.`, err.Error())
	ctx.Flags().Get("region").SetAssigned(true)
	ctx.Flags().Get("region").SetValue("cn-hangzhou")
	ctx.Flags().Add(config.NewAccessKeyIdFlag())
	ctx.Flags().Get("access-key-id").SetAssigned(true)
	ctx.Flags().Get("access-key-id").SetValue("AccessKeyID")
	ctx.Flags().Add(config.NewAccessKeySecretFlag())
	ctx.Flags().Get("access-key-secret").SetAssigned(true)
	ctx.Flags().Get("access-key-secret").SetValue("AccessKeySecret")
	args = []string{"test"}
	profileflag.SetAssigned(false)
	err = command.main(ctx, args)
	assert.NotNil(t, err)
	assert.Equal(t, `"test" is not a valid command or product. See `+"`aliyun help`"+`.`, err.Error())

	ctx.Flags().Get("force").SetAssigned(true)
	ctx.Flags().Get("version").SetAssigned(true)
	ctx.Flags().Get("version").SetValue("2011-11-11")
	args = []string{"ecs", "DescribeRegions"}
	err = command.main(ctx, args)
	assert.NotNil(t, err)
	assert.Equal(t, "unchecked version 2011-11-11", err.Error())

	ctx.Flags().Get("version").SetValue("2014-05-26")
	ctx.Flags().Get("force").SetAssigned(false)
	args = []string{"ecs", "NonExistentApi"}
	err = command.main(ctx, args)
	assert.NotNil(t, err)
	assert.Contains(t, err.Error(), `"NonExistentApi" is not a valid api`)

	ctx.Flags().Get("force").SetAssigned(false)
	ctx.Flags().Get("version").SetAssigned(false)

	args = []string{"aos", "test2"}
	err = command.main(ctx, args)
	assert.NotNil(t, err)
	assert.Equal(t, `"aos" is not a valid product. See `+"`aliyun help`"+`.`, err.Error())

	args = []string{"test", "test2", "test1"}
	err = command.main(ctx, args)
	assert.NotNil(t, err)
	assert.Equal(t, `"test" is not a valid product. See `+"`aliyun help`"+`.`, err.Error())

	args = []string{"test", "Test2", "test1", "test3"}
	err = command.main(ctx, args)
	assert.NotNil(t, err)
	assert.Equal(t, "too many arguments", err.Error())

}

func TestMain_SingleBuiltinProduct_PluginNotInstalled_NoSuggestion(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	// Point plugin manifest lookup at an empty dir so the plugin counts as "not installed",
	// and isolate HOME so the developer's real config is never loaded.
	t.Setenv(plugin.EnvPluginsDir, t.TempDir())
	cleanup := setTestHomeDir(t, t.TempDir())
	defer cleanup()

	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	profile := config.Profile{Language: "en", RegionId: "cn-hangzhou"}
	command := NewCommando(w, profile)

	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	command.InitWithCommand(cmd)
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	ctx.Command().Short = &i18n.Text{}
	ctx.Flags().Add(config.NewProfileFlag())
	ctx.Flags().Add(config.NewSkipSecureVerify())
	ctx.Flags().Add(config.NewRegionFlag())
	ctx.Flags().Add(config.NewConfigurePathFlag())

	// Built-in product exists and a matching plugin is known but not installed.
	command.library.builtinRepo = getRepository()
	command.pluginIndex = &plugin.Index{Plugins: []plugin.PluginInfo{
		{Name: "aliyun-cli-ecs", ProductCode: "ecs"},
	}}

	// The profile load may fail in the isolated HOME; only the stdout contract matters here.
	_ = command.main(ctx, []string{"ecs"})

	assert.NotContains(t, w.String(), "[Suggestion]")
	assert.NotContains(t, w.String(), "aliyun plugin install --names")
}

func TestMain_OpenapiApiNameCopiesKnownQueryFlags(t *testing.T) {
	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, stderr)

	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	ctx.Command().Short = &i18n.Text{}

	ctx.Flags().Add(config.NewModeFlag())
	ctx.Flags().Get(config.ModeFlagName).SetAssigned(true)
	ctx.Flags().Get(config.ModeFlagName).SetValue("standard")

	configPath := filepath.Join(t.TempDir(), "config.json")
	err := os.WriteFile(configPath, []byte(`{
		"current": "default",
		"profiles": [{
			"name": "default",
			"mode": "AK",
			"access_key_id": "test-access-key-id",
			"access_key_secret": "test-access-key-secret",
			"region_id": "cn-hangzhou"
		}]
	}`), 0600)
	assert.NoError(t, err)
	configPathFlag := config.NewConfigurePathFlag()
	configPathFlag.SetAssigned(true)
	configPathFlag.SetValue(configPath)
	ctx.Flags().Add(configPathFlag)

	projectFlag := &cli.Flag{Name: "project"}
	projectFlag.SetAssigned(true)
	projectFlag.SetValue("test-project")
	ctx.UnknownFlags().Add(projectFlag)

	DryRunJsonFlag(ctx.Flags()).SetAssigned(true)

	slsProduct := meta.Product{
		Code:     "sls",
		Version:  "2020-12-30",
		ApiStyle: "restful",
		ApiNames: []string{"ListLogStores"},
	}
	mockRepo, _ := meta.MockLoadRepository([]meta.Product{slsProduct})
	fakeRepo := newFakeCanonicalRepo()
	fakeRepo.AddAPI("sls", "2020-12-30", canonicalTestAPI(&testLegacyAPI{
		Name:        "ListLogStores",
		Method:      "GET",
		PathPattern: "/logstores",
		Parameters: []testLegacyParameter{
			{Name: "project", Position: "Host", Required: true},
			{Name: "mode", Position: "Query"},
		},
	}))

	command := NewCommando(stdout, config.Profile{
		Language:        "en",
		Mode:            "AK",
		AccessKeyId:     "test-access-key-id",
		AccessKeySecret: "test-access-key-secret",
		RegionId:        "cn-hangzhou",
	})
	command.library = &Library{
		builtinRepo:   mockRepo,
		canonicalRepo: fakeRepo,
	}

	err = command.main(ctx, []string{"sls", "ListLogStores"})
	assert.NoError(t, err)

	var out CliDryRunOutput
	assert.NoError(t, json.Unmarshal([]byte(strings.TrimSpace(stdout.String())), &out))
	assert.Equal(t, "standard", out.Query["mode"])
}

func Test_processInvoke(t *testing.T) {
	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true

	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)

	//AddFlags(ctx.Flags())

	skipflag := config.NewSkipSecureVerify()
	skipflag.SetAssigned(true)
	ctx.Flags().Add(skipflag)

	regionflag := config.NewRegionFlag()
	regionflag.SetAssigned(true)
	regionflag.SetValue("cn-hangzhou")
	ctx.Flags().Add(regionflag)

	endpointflag := config.NewEndpointFlag()
	endpointflag.SetAssigned(true)
	endpointflag.SetValue("ecs.cn-hangzhou.aliyuncs")
	ctx.Flags().Add(endpointflag)

	VersionFlag(ctx.Flags()).SetAssigned(true)
	VersionFlag(ctx.Flags()).SetValue("v1.0")

	HeaderFlag(ctx.Flags()).SetValues([]string{"Accept=xml", "Content-Type=json"})

	profile := config.Profile{
		Language:        "en",
		Mode:            "AK",
		AccessKeyId:     "accesskeyid",
		AccessKeySecret: "accesskeysecret",
		RegionId:        "cn-hangzhou",
	}
	command := NewCommando(w, profile)

	productCode := "test"
	apiOrMethod := "get"
	path := "/user"
	ForceFlag(ctx.Flags()).SetAssigned(true)

	err := command.processInvoke(ctx, productCode, apiOrMethod, path)
	assert.NotNil(t, err)
	assert.Contains(t, err.Error(), "lookup ecs.cn-hangzhou.aliyuncs")

	DryRunFlag(ctx.Flags()).SetAssigned(true)
	err = command.processInvoke(ctx, productCode, apiOrMethod, path)
	assert.Nil(t, err)

	DryRunFlag(ctx.Flags()).SetAssigned(false)
	DryRunJsonFlag(ctx.Flags()).SetAssigned(true)
	err = command.processInvoke(ctx, productCode, apiOrMethod, path)
	assert.Nil(t, err)

	DryRunJsonFlag(ctx.Flags()).SetAssigned(false)
	PagerFlag.SetAssigned(true)
	err = command.processInvoke(ctx, productCode, apiOrMethod, path)
	assert.NotNil(t, err)
	assert.Contains(t, err.Error(), "lookup ecs.cn-hangzhou.aliyuncs")

	PagerFlag.SetAssigned(false)
	WaiterFlag.SetAssigned(true)
	err = command.processInvoke(ctx, productCode, apiOrMethod, path)
	assert.NotNil(t, err)
	assert.Contains(t, err.Error(), "lookup ecs.cn-hangzhou.aliyuncs")

	originhookdo := hookdo
	defer func() {
		hookdo = originhookdo
	}()
	hookdo = func(fn func() (*legacyapi.Response, error)) func() (*legacyapi.Response, error) {
		resp := legacyapi.NewResponse()
		return func() (*legacyapi.Response, error) {
			return resp, nil
		}
	}
	WaiterFlag.SetAssigned(false)
	QuietFlag(ctx.Flags()).SetAssigned(true)
	err = command.processInvoke(ctx, productCode, apiOrMethod, path)
	assert.Nil(t, err)

	QuietFlag(ctx.Flags()).SetAssigned(false)
	OutputFlag(ctx.Flags()).SetAssigned(true)
	err = command.processInvoke(ctx, productCode, apiOrMethod, path)
	assert.NotNil(t, err)
	assert.Equal(t, "you need to assign col=col1,col2,... with --output", err.Error())

	OutputFlag(ctx.Flags()).SetAssigned(false)
	err = command.processInvoke(ctx, productCode, apiOrMethod, path)
	assert.Nil(t, err)

	out := `{"requestid":"test","name":"json"}`
	out = sortJSON(out)
	assert.Equal(t, "{\n\t\"name\": \"json\",\n\t\"requestid\": \"test\"\n}", out)

	out = `{"downloadlink":"aaa&bbb"}`
	out = sortJSON(out)
	assert.Equal(t, "{\n\t\"downloadlink\": \"aaa&bbb\"\n}", out)
}

// TestProcessInvoke_DryRunJSON focuses on the --cli-dry-run-json branch of
// processInvoke: JSON output on stdout with full request details.
func TestProcessInvoke_DryRunJSON(t *testing.T) {
	newCtx := func(stdout, stderr *bytes.Buffer) *cli.Context {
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
		return ctx
	}

	newFcCtx := func(stdout, stderr *bytes.Buffer) *cli.Context {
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
		endpointflag.SetValue("fcv3.cn-hangzhou.aliyuncs.com")
		ctx.Flags().Add(endpointflag)

		DryRunJsonFlag(ctx.Flags()).SetAssigned(true)
		return ctx
	}

	profile := config.Profile{
		Language:        "en",
		Mode:            "AK",
		AccessKeyId:     "accesskeyid",
		AccessKeySecret: "accesskeysecret",
		RegionId:        "cn-hangzhou",
	}

	parseOutput := func(t *testing.T, stdout *bytes.Buffer) CliDryRunOutput {
		t.Helper()
		output := strings.TrimSpace(stdout.String())
		assert.NotEmpty(t, output, "stdout must not be empty")
		var m CliDryRunOutput
		assert.Nil(t, json.Unmarshal([]byte(output), &m), "stdout must be valid JSON: %q", output)
		return m
	}

	t.Run("ForceRpcInvoker", func(t *testing.T) {
		stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
		ctx := newCtx(stdout, stderr)
		command := NewCommando(stdout, profile)

		err := command.processInvoke(ctx, "ecs", "DescribeRegions", "")
		assert.Nil(t, err)

		m := parseOutput(t, stdout)
		assert.Equal(t, "RPC", m.Style)
		assert.Equal(t, "2014-05-26", m.Version)
		assert.Equal(t, "DescribeRegions", m.Action)
		assert.Equal(t, "ecs.cn-hangzhou.aliyuncs.com", m.Endpoint)
	})

	t.Run("RestfulInvoker_LookupByPath", func(t *testing.T) {
		t.Skip("Skipping: fc product not available in canonical data")
		stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
		ctx := newFcCtx(stdout, stderr)
		command := NewCommando(stdout, profile)

		err := command.processInvoke(ctx, "fc", "GET", "/2023-03-30/functions/function-test4/aliases/alias2")
		assert.Nil(t, err)

		m := parseOutput(t, stdout)
		assert.Equal(t, "ROA", m.Style)
		assert.Equal(t, "fcv3.cn-hangzhou.aliyuncs.com", m.Endpoint)
	})

	t.Run("RestfulInvoker_FallbackWhenPathNotFound", func(t *testing.T) {
		t.Skip("Skipping: fc product not available in canonical data")
		// Known FC product but path does not match any API metadata → fallback to "<METHOD> <path>".
		stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
		ctx := newFcCtx(stdout, stderr)
		command := NewCommando(stdout, profile)

		err := command.processInvoke(ctx, "fc", "GET", "/2023-03-30/no-such-api")
		assert.Nil(t, err)

		m := parseOutput(t, stdout)
		assert.Equal(t, "ROA", m.Style)
		assert.Equal(t, "GET", m.Method)
	})

	t.Run("RestfulInvoker_FallbackWhenForceAndUnknownProduct", func(t *testing.T) {
		stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
		ctx := newCtx(stdout, stderr)
		command := NewCommando(stdout, profile)

		err := command.processInvoke(ctx, "unknown-product-xyz", "GET", "/instances")
		assert.Nil(t, err)

		m := parseOutput(t, stdout)
		assert.Equal(t, "ROA", m.Style)
		assert.Equal(t, "GET", m.Method)
	})
}

func TestProcessInvokeQueryFlag(t *testing.T) {
	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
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
	endpointflag.SetValue("ecs.cn-hangzhou.aliyuncs")
	ctx.Flags().Add(endpointflag)

	VersionFlag(ctx.Flags()).SetAssigned(true)
	VersionFlag(ctx.Flags()).SetValue("v1.0")

	profile := config.Profile{
		Language:        "en",
		Mode:            "AK",
		AccessKeyId:     "accesskeyid",
		AccessKeySecret: "accesskeysecret",
		RegionId:        "cn-hangzhou",
	}
	command := NewCommando(stdout, profile)

	productCode := "test"
	apiOrMethod := "get"
	path := "/user"
	ForceFlag(ctx.Flags()).SetAssigned(true)

	originalHookdo := hookdo
	defer func() {
		hookdo = originalHookdo
	}()

	t.Run("QueryFlagAssignedWithInvalidQuery", func(t *testing.T) {
		PagerFlag.SetAssigned(false)
		hookdo = func(fn func() (*legacyapi.Response, error)) func() (*legacyapi.Response, error) {
			return func() (*legacyapi.Response, error) {
				resp := legacyapi.NewResponse()
				return resp, nil
			}
		}

		QueryFlag(ctx.Flags()).SetAssigned(true)
		QueryFlag(ctx.Flags()).SetValue("invalid[")

		stdout.Reset()
		err := command.processInvoke(ctx, productCode, apiOrMethod, path)
		assert.NoError(t, err)
	})

	t.Run("QueryFlagNotAssigned", func(t *testing.T) {
		hookdo = func(fn func() (*legacyapi.Response, error)) func() (*legacyapi.Response, error) {
			return func() (*legacyapi.Response, error) {
				resp := legacyapi.NewResponse()
				return resp, nil
			}
		}
		QueryFlag(ctx.Flags()).SetAssigned(false)

		stdout.Reset()
		err := command.processInvoke(ctx, productCode, apiOrMethod, path)
		assert.NoError(t, err)
	})
}
func Test_sortJSON(t *testing.T) {
	out := `{"Id":1000000000000000010241024}`
	out = sortJSON(out)
	assert.Equal(t, "{\n\t\"Id\": 1000000000000000010241024\n}", out)
}
func Test_help(t *testing.T) {
	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true

	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	ctx.Command().Short = &i18n.Text{}

	profile := config.Profile{
		Language:        "en",
		Mode:            "AK",
		AccessKeyId:     "accesskeyid",
		AccessKeySecret: "accesskeysecret",
		RegionId:        "cn-hangzhou",
	}
	command := NewCommando(w, profile)
	args := []string{}
	err := command.help(ctx, args)
	assert.Nil(t, err)

	args = []string{"test"}
	err = command.help(ctx, args)
	assert.NotNil(t, err)
	assert.Equal(t, `"test" is not a valid command or product. See `+"`aliyun help`"+`.`, err.Error())

	args = []string{"test", "test0"}
	err = command.help(ctx, args)
	assert.NotNil(t, err)
	assert.Equal(t, `"test" is not a valid command or product. See `+"`aliyun help`"+`.`, err.Error())

	args = []string{"test", "test0", "test1"}
	err = command.help(ctx, args)
	assert.NotNil(t, err)
	assert.Contains(t, err.Error(), "too many Help target arguments")
}

func Test_complete(t *testing.T) {
	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true

	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	ctx.Command().Short = &i18n.Text{}
	ctx.SetCompletion(&cli.Completion{
		Current: "aos",
	})

	profile := config.Profile{
		Language:        "en",
		Mode:            "AK",
		AccessKeyId:     "accesskeyid",
		AccessKeySecret: "accesskeysecret",
		RegionId:        "cn-hangzhou",
	}
	command := NewCommando(w, profile)
	command.library.builtinRepo = meta.LoadRepository()
	args := []string{}
	str := command.complete(ctx, args)
	assert.Equal(t, []string{}, str)

	args = []string{"obs"}
	str = command.complete(ctx, args)
	assert.Equal(t, []string{}, str)

	ctx.SetCompletion(&cli.Completion{
		Current: "DescribeRegions",
	})
	args = []string{"ecs"}
	str = command.complete(ctx, args)
	assert.Equal(t, []string{}, str)

	ctx.SetCompletion(&cli.Completion{
		Current: "DescribeRegions",
	})
	args = []string{"ecs", "aos"}
	str = command.complete(ctx, args)
	assert.Equal(t, []string{}, str)

	args = []string{"aos"}
	str = command.complete(ctx, args)
	assert.Equal(t, []string{}, str)
}

func TestCompleteRPCAPIsDefaultsToPascalCase(t *testing.T) {
	t.Setenv(plugin.EnvPluginsDir, t.TempDir())
	t.Setenv(baselineProductHelpEnv, "")
	t.Setenv(originalProductHelpEnv, "")

	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	cmd := &cli.Command{EnableUnknownFlag: true}
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	ctx.Command().Short = &i18n.Text{}
	ctx.SetCompletion(&cli.Completion{Current: "Describe"})

	repo, err := meta.MockLoadRepository([]meta.Product{{
		Code:     "ecs",
		Version:  "2014-05-26",
		ApiStyle: "rpc",
		ApiNames: []string{"DescribeInstances", "DescribeDBInstances", "RunInstances"},
	}})
	assert.NoError(t, err)
	command := &Commando{library: &Library{builtinRepo: repo}}

	str := command.complete(ctx, []string{"ecs"})
	assert.Equal(t, []string{}, str)
	assert.Equal(t, "DescribeDBInstances\nDescribeInstances\n", w.String())
	assert.NotContains(t, w.String(), "describe-instances")
}

func TestCompleteRPCAPIsUsesKebabCaseWhenBaselineHelpRequested(t *testing.T) {
	t.Setenv(plugin.EnvPluginsDir, t.TempDir())
	t.Setenv(baselineProductHelpEnv, "true")
	t.Setenv(originalProductHelpEnv, "")

	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	cmd := &cli.Command{EnableUnknownFlag: true}
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	ctx.Command().Short = &i18n.Text{}
	ctx.SetCompletion(&cli.Completion{Current: "describe-v"})

	repo, err := meta.MockLoadRepository([]meta.Product{{
		Code:     "ecs",
		Version:  "2014-05-26",
		ApiStyle: "rpc",
		ApiNames: []string{"DescribeVRouters"},
	}})
	assert.NoError(t, err)
	canonicalRepo := newFakeCanonicalRepo()
	canonicalRepo.AddVersionIndex("ecs", "2014-05-26", &canonicalmeta.VersionIndex{
		Version: "2014-05-26",
		APIs: map[string]canonicalmeta.VersionAPIEntry{
			"DescribeVRouters": {CmdName: "describe-vrouters"},
		},
	})
	command := &Commando{library: &Library{builtinRepo: repo, canonicalRepo: canonicalRepo}}

	str := command.complete(ctx, []string{"ecs"})
	assert.Equal(t, []string{}, str)
	assert.Equal(t, "describe-vrouters\n", w.String())
	assert.NotContains(t, w.String(), "describe-v-routers")
}

func TestCompleteRPCAPIsUsesKebabCaseWhenProductPluginInstalled(t *testing.T) {
	pluginsDir := t.TempDir()
	t.Setenv(plugin.EnvPluginsDir, pluginsDir)
	t.Setenv(baselineProductHelpEnv, "")
	t.Setenv(originalProductHelpEnv, "")
	writeTestLocalPluginManifest(t, pluginsDir, "ecs")

	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	cmd := &cli.Command{EnableUnknownFlag: true}
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	ctx.Command().Short = &i18n.Text{}
	ctx.SetCompletion(&cli.Completion{Current: "describe-v"})

	repo, err := meta.MockLoadRepository([]meta.Product{{
		Code:     "ecs",
		Version:  "2014-05-26",
		ApiStyle: "rpc",
		ApiNames: []string{"DescribeVRouters"},
	}})
	assert.NoError(t, err)
	canonicalRepo := newFakeCanonicalRepo()
	canonicalRepo.AddVersionIndex("ecs", "2014-05-26", &canonicalmeta.VersionIndex{
		Version: "2014-05-26",
		APIs: map[string]canonicalmeta.VersionAPIEntry{
			"DescribeVRouters": {CmdName: "describe-vrouters"},
		},
	})
	command := &Commando{library: &Library{builtinRepo: repo, canonicalRepo: canonicalRepo}}

	str := command.complete(ctx, []string{"ecs"})
	assert.Equal(t, []string{}, str)
	assert.Equal(t, "describe-vrouters\n", w.String())
}

func TestCompleteRPCAPIsOriginalHelpOverridesInstalledPlugin(t *testing.T) {
	pluginsDir := t.TempDir()
	t.Setenv(plugin.EnvPluginsDir, pluginsDir)
	t.Setenv(baselineProductHelpEnv, "")
	t.Setenv(originalProductHelpEnv, "true")
	writeTestLocalPluginManifest(t, pluginsDir, "ecs")

	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	cmd := &cli.Command{EnableUnknownFlag: true}
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	ctx.Command().Short = &i18n.Text{}
	ctx.SetCompletion(&cli.Completion{Current: "Describe"})

	repo, err := meta.MockLoadRepository([]meta.Product{{
		Code:     "ecs",
		Version:  "2014-05-26",
		ApiStyle: "rpc",
		ApiNames: []string{"DescribeInstances", "DescribeDBInstances"},
	}})
	assert.NoError(t, err)
	command := &Commando{library: &Library{builtinRepo: repo}}

	str := command.complete(ctx, []string{"ecs"})
	assert.Equal(t, []string{}, str)
	assert.Equal(t, "DescribeDBInstances\nDescribeInstances\n", w.String())
}

func writeTestLocalPluginManifest(t *testing.T, pluginsDir, productCode string) {
	t.Helper()
	manifest := plugin.LocalManifest{
		Plugins: map[string]plugin.LocalPlugin{
			"aliyun-cli-" + productCode: {
				Name:        "aliyun-cli-" + productCode,
				ProductCode: productCode,
				Command:     productCode,
				Path:        filepath.Join(pluginsDir, "aliyun-cli-"+productCode),
				CmdNames:    []string{"describe-vrouters"},
			},
		},
	}
	data, err := json.Marshal(manifest)
	assert.NoError(t, err)
	assert.NoError(t, os.WriteFile(filepath.Join(pluginsDir, "manifest.json"), data, 0600))
}

func TestApiNameToKebab(t *testing.T) {
	tests := map[string]string{
		"DescribeInstances":    "describe-instances",
		"DescribeDBInstances":  "describe-db-instances",
		"CreateIpv6Translator": "create-ipv6-translator",
		"ListTagResources":     "list-tag-resources",
		"Describe_Instances":   "describe-instances",
		"Describe Instances":   "describe-instances",
	}

	for name, want := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, want, apiNameToKebab(name))
		})
	}
}

func TestCreateInvoker(t *testing.T) {
	profile := config.NewProfile("test")
	profile.Mode = config.AK
	profile.AccessKeyId = "AccessKeyId"
	profile.AccessKeySecret = "AccessKeySecret"
	profile.RegionId = "cn-hangzhou"
	w := new(bytes.Buffer)
	commando := NewCommando(w, profile)

	tempWriter := new(bytes.Buffer)
	tempStderrWriter := new(bytes.Buffer)
	ctx := cli.NewCommandContext(tempWriter, tempStderrWriter)
	config.AddFlags(ctx.Flags())
	AddFlags(ctx.Flags())
	ctx.Flags().Get("force").SetAssigned(true)
	invoker, err := commando.createInvoker(ctx, "ecs", "DescribeRegions", "")
	rpcinvoker, ok := invoker.(*ForceRpcInvoker)
	assert.True(t, ok)
	assert.Nil(t, err)
	assert.Equal(t, rpcinvoker.method, "DescribeRegions")

	ctx.Flags().Get("version").SetAssigned(true)
	ctx.Flags().Get("version").SetValue("2014-05-26")
	invoker, err = commando.createInvoker(ctx, "ecs", "CreateInstance", "")
	_, ok = invoker.(*ForceRpcInvoker)
	assert.True(t, ok)
	assert.Nil(t, err)

	_, err = commando.createInvoker(ctx, "ecs", "DescribeRegions", "/unexpected")
	var invalidArgument *InvalidArgumentError
	assert.ErrorAs(t, err, &invalidArgument)
	assert.Equal(t, "/unexpected", invalidArgument.FieldPath)

}

func TestCheckApiParamWithBuildInArgs(t *testing.T) {
	// Initialize cli.Context
	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	ctx.EnterCommand(cmd)

	// Add known flags to context
	knownFlag := &cli.Flag{
		Name: "KnownParam",
	}
	knownFlag.SetValue("KnownValue")
	knownFlag.SetAssigned(true)
	ctx.Flags().Add(knownFlag)

	// Initialize testLegacyAPI with parameters
	api := testLegacyAPI{
		Parameters: []testLegacyParameter{
			{
				Name:     "KnownParam",
				Position: "Query",
			},
			{
				Name:     "UnknownParam",
				Position: "Query",
			},
		},
	}

	// Create Commando instance
	profile := config.Profile{
		Language: "en",
		RegionId: "cn-hangzhou",
	}
	commando := NewCommando(w, profile)

	// Call CheckApiParamWithBuildInArgs
	commando.CheckApiParamWithBuildInArgs(ctx, canonicalTestAPI(&api))

	// Verify unknown flags
	unknownFlag, ok := ctx.UnknownFlags().GetValue("KnownParam")
	assert.True(t, ok)
	assert.Equal(t, "KnownValue", unknownFlag)
}

func TestDetectInConfigureMode(t *testing.T) {
	// Test case 1: No flags set
	flags := cli.NewFlagSet()
	result := DetectInConfigureMode(flags)
	assert.True(t, result, "Expected true when no flags are set")

	// Test case 2: Mode flag assigned but empty — treat as unset
	flags = cli.NewFlagSet()
	emptyModeFlag := &cli.Flag{Name: config.ModeFlagName}
	emptyModeFlag.SetAssigned(true)
	emptyModeFlag.SetValue("")
	flags.Add(emptyModeFlag)
	result = DetectInConfigureMode(flags)
	assert.True(t, result, "Expected true when mode flag is empty")

	// Test case 2b: Mode flag assigned with whitespace only — treat as unset
	flags = cli.NewFlagSet()
	wsModeFlag := &cli.Flag{Name: config.ModeFlagName}
	wsModeFlag.SetAssigned(true)
	wsModeFlag.SetValue("   ")
	flags.Add(wsModeFlag)
	result = DetectInConfigureMode(flags)
	assert.True(t, result, "Expected true when mode flag is whitespace-only")

	// Test case 2c: Mode flag set to a non-empty value without credential flags
	flags = cli.NewFlagSet()
	modeFlag := &cli.Flag{Name: config.ModeFlagName}
	modeFlag.SetAssigned(true)
	modeFlag.SetValue("AK")
	flags.Add(modeFlag)
	result = DetectInConfigureMode(flags)
	assert.False(t, result, "Expected false when mode flag has a non-empty value without credential flags")

	// Test case 3: AccessKeyId flag set
	flags = cli.NewFlagSet()
	modeFlag.SetAssigned(true)
	flags.Add(modeFlag)
	akFlag := &cli.Flag{Name: config.AccessKeyIdFlagName}
	akFlag.SetAssigned(true)
	flags.Add(akFlag)
	result = DetectInConfigureMode(flags)
	assert.True(t, result, "Expected true when AccessKeyId flag is set")

	// Test case 4: AccessKeySecret flag set
	flags = cli.NewFlagSet()
	skFlag := &cli.Flag{Name: config.AccessKeySecretFlagName}
	skFlag.SetAssigned(true)
	flags.Add(skFlag)
	flags.Add(modeFlag)
	result = DetectInConfigureMode(flags)
	assert.True(t, result, "Expected true when AccessKeySecret flag is set")

	// Test case 5: StsToken flag set
	flags = cli.NewFlagSet()
	stsFlag := &cli.Flag{Name: config.StsTokenFlagName}
	stsFlag.SetAssigned(true)
	flags.Add(stsFlag)
	flags.Add(modeFlag)
	result = DetectInConfigureMode(flags)
	assert.True(t, result, "Expected true when StsToken flag is set")

	// Test case 6: RamRoleName flag set
	flags = cli.NewFlagSet()
	ramRoleNameFlag := &cli.Flag{Name: config.RamRoleNameFlagName}
	ramRoleNameFlag.SetAssigned(true)
	flags.Add(ramRoleNameFlag)
	flags.Add(modeFlag)
	result = DetectInConfigureMode(flags)
	assert.True(t, result, "Expected true when RamRoleName flag is set")

	// Test case 7: RamRoleArn flag set
	flags = cli.NewFlagSet()
	ramRoleArnFlag := &cli.Flag{Name: config.RamRoleArnFlagName}
	ramRoleArnFlag.SetAssigned(true)
	flags.Add(ramRoleArnFlag)
	flags.Add(modeFlag)
	result = DetectInConfigureMode(flags)
	assert.True(t, result, "Expected true when RamRoleArn flag is set")

	// Test case 8: RoleSessionName flag set
	flags = cli.NewFlagSet()
	roleSessionNameFlag := &cli.Flag{Name: config.RoleSessionNameFlagName}
	roleSessionNameFlag.SetAssigned(true)
	flags.Add(roleSessionNameFlag)
	flags.Add(modeFlag)
	result = DetectInConfigureMode(flags)
	assert.True(t, result, "Expected true when RoleSessionName flag is set")

	// Test case 9: PrivateKey flag set
	flags = cli.NewFlagSet()
	privateKeyFlag := &cli.Flag{Name: config.PrivateKeyFlagName}
	privateKeyFlag.SetAssigned(true)
	flags.Add(privateKeyFlag)
	flags.Add(modeFlag)
	result = DetectInConfigureMode(flags)
	assert.True(t, result, "Expected true when PrivateKey flag is set")

	// Test case 10: KeyPairName flag set
	flags = cli.NewFlagSet()
	keyPairNameFlag := &cli.Flag{Name: config.KeyPairNameFlagName}
	keyPairNameFlag.SetAssigned(true)
	flags.Add(keyPairNameFlag)
	flags.Add(modeFlag)
	result = DetectInConfigureMode(flags)
	assert.True(t, result, "Expected true when KeyPairName flag is set")

	// Test case 11: OIDCProviderARN flag set
	flags = cli.NewFlagSet()
	oidcProviderArnFlag := &cli.Flag{Name: config.OIDCProviderARNFlagName}
	oidcProviderArnFlag.SetAssigned(true)
	flags.Add(oidcProviderArnFlag)
	flags.Add(modeFlag)
	result = DetectInConfigureMode(flags)
	assert.True(t, result, "Expected true when OIDCProviderARN flag is set")

	// Test case 12: OIDCTokenFile flag set
	flags = cli.NewFlagSet()
	oidcTokenFileFlag := &cli.Flag{Name: config.OIDCTokenFileFlagName}
	oidcTokenFileFlag.SetAssigned(true)
	flags.Add(oidcTokenFileFlag)
	flags.Add(modeFlag)
	result = DetectInConfigureMode(flags)
	assert.True(t, result, "Expected true when OIDCTokenFile flag is set")

	// Test case 13: OIDCToken flag set
	flags = cli.NewFlagSet()
	oidcTokenFlag := &cli.Flag{Name: config.OIDCTokenFlagName}
	oidcTokenFlag.SetAssigned(true)
	flags.Add(oidcTokenFlag)
	flags.Add(modeFlag)
	result = DetectInConfigureMode(flags)
	assert.True(t, result, "Expected true when OIDCToken flag is set")
}

func TestProcessApiInvoke(t *testing.T) {
	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)

	profile := config.Profile{
		Language:        "en",
		Mode:            "AK",
		AccessKeyId:     "accesskeyid",
		AccessKeySecret: "accesskeysecret",
		RegionId:        "cn-hangzhou",
	}
	command := NewCommando(w, profile)

	t.Run("NilProduct", func(t *testing.T) {
		err := command.processApiInvoke(ctx, nil, nil, "GET", "/test")
		assert.Error(t, err)
		assert.Equal(t, "invalid product, please check product code", err.Error())
	})

	t.Run("CreateHttpContextError", func(t *testing.T) {
		product := &meta.Product{
			Code: "test",
		}
		err := command.processApiInvoke(ctx, product, nil, "INVALID", "/test")
		assert.Error(t, err)
	})

	t.Run("QuietFlagAssigned", func(t *testing.T) {
		product := &meta.Product{
			Code: "sls",
		}
		api := &testLegacyAPI{
			Name: "TestApi",
			Product: &meta.Product{
				Version: "2017-08-01",
			},
		}
		QuietFlag(ctx.Flags()).SetAssigned(true)

		originCallHook := hookHttpContextCall
		originhook := hookHttpContextGetResponse
		defer func() {
			hookHttpContextGetResponse = originhook
			hookHttpContextCall = originCallHook
		}()
		hookHttpContextCall = func(fn func() error) func() error {
			return func() error {
				return nil
			}
		}
		hookHttpContextGetResponse = func(fn func() (string, error)) func() (string, error) {
			return func() (string, error) {
				return "test bytes", nil
			}
		}

		err := command.processApiInvoke(ctx, product, canonicalTestAPI(api), "GET", "/test")
		assert.NoError(t, err)
		assert.Empty(t, w.String())
	})

	t.Run("SuccessWithOutput", func(t *testing.T) {
		product := &meta.Product{
			Code: "sls",
		}
		api := &testLegacyAPI{
			Name: "TestApi",
			Product: &meta.Product{
				Version: "2017-08-01",
			},
		}

		originCallHook := hookHttpContextCall
		originhook := hookHttpContextGetResponse
		defer func() {
			hookHttpContextGetResponse = originhook
			hookHttpContextCall = originCallHook
		}()
		hookHttpContextCall = func(fn func() error) func() error {
			return func() error {
				return nil
			}
		}
		hookHttpContextGetResponse = func(fn func() (string, error)) func() (string, error) {
			return func() (string, error) {
				return "test", nil
			}
		}
		err := command.processApiInvoke(ctx, product, canonicalTestAPI(api), "GET", "/test")
		assert.NoError(t, err)
	})

	t.Run("ProcessApiInvokeFail", func(t *testing.T) {
		product := &meta.Product{
			Code: "sls",
		}
		api := &testLegacyAPI{
			Name: "PullLogs",
			Product: &meta.Product{
				Version: "2017-08-01",
			},
		}

		originCallHook := hookHttpContextCall
		defer func() {
			hookHttpContextCall = originCallHook
		}()
		hookHttpContextCall = func(fn func() error) func() error {
			return func() error {
				return errors.New("test error")
			}
		}
		err := command.processApiInvoke(ctx, product, canonicalTestAPI(api), "GET", "/PullLogs")
		assert.Equal(t, "test error", err.Error())
	})

	t.Run("ProcessApiInvokeNoOutput", func(t *testing.T) {
		product := &meta.Product{
			Code: "sls",
		}
		api := &testLegacyAPI{
			Name: "PutLogs",
			Product: &meta.Product{
				Version: "2017-08-01",
			},
		}

		originCallHook := hookHttpContextCall
		originhook := hookHttpContextGetResponse
		defer func() {
			hookHttpContextGetResponse = originhook
			hookHttpContextCall = originCallHook
		}()
		hookHttpContextCall = func(fn func() error) func() error {
			return func() error {
				return nil
			}
		}
		hookHttpContextGetResponse = func(fn func() (string, error)) func() (string, error) {
			return func() (string, error) {
				return "", nil
			}
		}
		jsonData := `{
			"Logs": [
				{
					"Time": 1712345678,
					"Contents": [
						{ "Key": "method", "Value": "POST" },
						{ "Key": "path", "Value": "/api/login" }
					]
				}
			],
			"Topic": "web-logs",
			"Source": "192.168.1.100",
			"LogTags": [
				{ "Key": "env", "Value": "prod" }
			]
		}`
		BodyFlag(ctx.Flags()).SetAssigned(true)
		BodyFlag(ctx.Flags()).SetValue(string(jsonData))
		err := command.processApiInvoke(ctx, product, canonicalTestAPI(api), "GET", "/PutLogs")
		assert.NoError(t, err)
	})

	t.Run("ProcessApiInvokeGetResponseFail", func(t *testing.T) {
		product := &meta.Product{
			Code: "sls",
		}
		api := &testLegacyAPI{
			Name: "PullLogs",
			Product: &meta.Product{
				Version: "2017-08-01",
			},
		}

		originCallHook := hookHttpContextCall
		originhook := hookHttpContextGetResponse
		defer func() {
			hookHttpContextGetResponse = originhook
			hookHttpContextCall = originCallHook
		}()
		hookHttpContextCall = func(fn func() error) func() error {
			return func() error {
				return nil
			}
		}
		hookHttpContextGetResponse = func(fn func() (string, error)) func() (string, error) {
			return func() (string, error) {
				return "", errors.New("test error")
			}
		}
		err := command.processApiInvoke(ctx, product, canonicalTestAPI(api), "GET", "/PullLogs")
		assert.Equal(t, "test error", err.Error())
	})

	t.Run("QueryFlagAssignedWithValidQuery", func(t *testing.T) {
		product := &meta.Product{
			Code: "sls",
		}
		api := &testLegacyAPI{
			Name: "TestApi",
			Product: &meta.Product{
				Version: "2017-08-01",
			},
		}

		// Reset flags
		QuietFlag(ctx.Flags()).SetAssigned(false)
		QueryFlag(ctx.Flags()).SetAssigned(true)
		QueryFlag(ctx.Flags()).SetValue("key")

		originCallHook := hookHttpContextCall
		originhook := hookHttpContextGetResponse
		defer func() {
			hookHttpContextGetResponse = originhook
			hookHttpContextCall = originCallHook
			QueryFlag(ctx.Flags()).SetAssigned(false)
		}()
		hookHttpContextCall = func(fn func() error) func() error {
			return func() error {
				return nil
			}
		}
		hookHttpContextGetResponse = func(fn func() (string, error)) func() (string, error) {
			return func() (string, error) {
				return `{"key": "value"}`, nil
			}
		}

		w.Reset()
		err := command.processApiInvoke(ctx, product, canonicalTestAPI(api), "GET", "/test")
		assert.NoError(t, err)
		assert.Contains(t, w.String(), "value")
		assert.NotContains(t, w.String(), "key")
	})

	t.Run("QueryFlagAssignedWithQueryError", func(t *testing.T) {
		product := &meta.Product{
			Code: "sls",
		}
		api := &testLegacyAPI{
			Name: "TestApi",
			Product: &meta.Product{
				Version: "2017-08-01",
			},
		}

		// Reset flags
		QuietFlag(ctx.Flags()).SetAssigned(false)
		QueryFlag(ctx.Flags()).SetAssigned(true)
		QueryFlag(ctx.Flags()).SetValue("invalid[")

		originCallHook := hookHttpContextCall
		originhook := hookHttpContextGetResponse
		defer func() {
			hookHttpContextGetResponse = originhook
			hookHttpContextCall = originCallHook
			QueryFlag(ctx.Flags()).SetAssigned(false)
		}()
		hookHttpContextCall = func(fn func() error) func() error {
			return func() error {
				return nil
			}
		}
		hookHttpContextGetResponse = func(fn func() (string, error)) func() (string, error) {
			return func() (string, error) {
				return `{"key": "value"}`, nil
			}
		}

		err := command.processApiInvoke(ctx, product, canonicalTestAPI(api), "GET", "/test")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "invalid --cli-query")
	})

	t.Run("QueryFlagNotAssigned", func(t *testing.T) {
		product := &meta.Product{
			Code: "sls",
		}
		api := &testLegacyAPI{
			Name: "TestApi",
			Product: &meta.Product{
				Version: "2017-08-01",
			},
		}

		QuietFlag(ctx.Flags()).SetAssigned(false)

		originCallHook := hookHttpContextCall
		originhook := hookHttpContextGetResponse
		defer func() {
			hookHttpContextGetResponse = originhook
			hookHttpContextCall = originCallHook
		}()
		hookHttpContextCall = func(fn func() error) func() error {
			return func() error {
				return nil
			}
		}
		hookHttpContextGetResponse = func(fn func() (string, error)) func() (string, error) {
			return func() (string, error) {
				return `{"key": "value"}`, nil
			}
		}

		w.Reset()
		err := command.processApiInvoke(ctx, product, canonicalTestAPI(api), "GET", "/test")
		assert.NoError(t, err)
		assert.Contains(t, w.String(), "key")
		assert.Contains(t, w.String(), "value")
	})
}

func TestProcessApiInvokeFilterError(t *testing.T) {
	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)

	profile := config.Profile{
		Language:        "en",
		Mode:            "AK",
		AccessKeyId:     "accesskeyid",
		AccessKeySecret: "accesskeysecret",
		RegionId:        "cn-hangzhou",
	}
	command := NewCommando(w, profile)
	product := &meta.Product{
		Code: "sls",
	}
	api := &testLegacyAPI{
		Name: "TestApi",
		Product: &meta.Product{
			Version: "2017-08-01",
		},
	}

	originCallHook := hookHttpContextCall
	originhook := hookHttpContextGetResponse
	defer func() {
		hookHttpContextGetResponse = originhook
		hookHttpContextCall = originCallHook
	}()
	hookHttpContextCall = func(fn func() error) func() error {
		return func() error {
			return nil
		}
	}
	hookHttpContextGetResponse = func(fn func() (string, error)) func() (string, error) {
		return func() (string, error) {
			return `{"Instances":{"Instance":[{"InstanceId":"i-123","InstanceName":"test-instance"}]}}`, nil
		}
	}
	OutputFlag(ctx.Flags()).SetAssigned(true)
	err := command.processApiInvoke(ctx, product, canonicalTestAPI(api), "GET", "/test")
	assert.Contains(t, err.Error(), "you need to assign col=col1,col2")
}

func TestProcessApiInvoke_DryRunJSON(t *testing.T) {
	const secret = "FAKE_SECRET_123"
	body := `{"content":"` + strings.Repeat("x", 1100) + `","password":"` + secret + `"}`
	profile := config.Profile{
		Language:        "en",
		Mode:            "AK",
		AccessKeyId:     "accesskeyid",
		AccessKeySecret: "accesskeysecret",
		RegionId:        "cn-hangzhou",
	}

	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, stderr)
	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	DryRunJsonFlag(ctx.Flags()).SetAssigned(true)
	BodyFlag(ctx.Flags()).SetAssigned(true)
	BodyFlag(ctx.Flags()).SetValue(body)

	command := NewCommando(stdout, profile)
	product := &meta.Product{Code: "sls", Version: "2020-03-31"}
	api := &testLegacyAPI{
		Name:    "GetProject",
		Product: product,
	}

	originCallHook := hookHttpContextCall
	originRespHook := hookHttpContextGetResponse
	defer func() {
		hookHttpContextCall = originCallHook
		hookHttpContextGetResponse = originRespHook
	}()
	// If dry-run short-circuits correctly, these hooks must never be invoked.
	hookHttpContextCall = func(fn func() error) func() error {
		return func() error {
			t.Fatal("apiContext.Call must not be invoked when --cli-dry-run-json is set")
			return nil
		}
	}
	hookHttpContextGetResponse = func(fn func() (string, error)) func() (string, error) {
		return func() (string, error) {
			t.Fatal("apiContext.GetResponse must not be invoked when --cli-dry-run-json is set")
			return "", nil
		}
	}

	err := command.processApiInvoke(ctx, product, canonicalTestAPI(api), "POST", "/clusters")
	assert.NoError(t, err)

	output := strings.TrimSpace(stdout.String())
	assert.NotEmpty(t, output)

	var m CliDryRunOutput
	assert.Nil(t, json.Unmarshal([]byte(output), &m), "stdout must be valid JSON: %q", output)
	assert.Equal(t, "ROA", m.Style)
	assert.Equal(t, "POST", m.Method)
	assert.Equal(t, "GetProject", m.Action)
	assert.Equal(t, "2020-03-31", m.Version)
	assert.Equal(t, "json", m.BodyFormat)
	assert.Equal(t, `{"content":"`+strings.Repeat("x", 1100)+`","password":"FAKE***"}`, m.Body)
	assert.NotContains(t, stdout.String(), secret)
	assert.NotContains(t, stderr.String(), secret)
	assert.Empty(t, stderr.String())
	// SLS without --endpoint / profile.Endpoint falls back to {region}.log.aliyuncs.com.
	assert.Equal(t, "cn-hangzhou.log.aliyuncs.com", m.Endpoint)
}

func TestCreateHttpContext(t *testing.T) {
	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)

	profile := config.Profile{
		Language:        "en",
		Mode:            "AK",
		AccessKeyId:     "accesskeyid",
		AccessKeySecret: "accesskeysecret",
		RegionId:        "cn-hangzhou",
	}
	command := NewCommando(w, profile)

	t.Run("NilProduct", func(t *testing.T) {
		invoker, err := command.createHttpContext(ctx, nil, nil, "GET", "/test")
		assert.Error(t, err)
		assert.Nil(t, invoker)
		assert.Equal(t, "invalid product, please check product code", err.Error())
	})

	t.Run("InvalidApiStyle", func(t *testing.T) {
		product := &meta.Product{
			Code:     "test",
			ApiStyle: "invalid",
		}
		invoker, err := command.createHttpContext(ctx, product, nil, "GET", "/test")
		assert.Error(t, err)
		assert.Nil(t, invoker)
		assert.Contains(t, err.Error(), "unchecked api style: invalid")
	})

	t.Run("ForceFlagWithUncheckedVersion", func(t *testing.T) {
		product := &meta.Product{
			Code:     "test",
			ApiStyle: "restful",
		}
		ForceFlag(ctx.Flags()).SetAssigned(true)
		VersionFlag(ctx.Flags()).SetAssigned(true)
		VersionFlag(ctx.Flags()).SetValue("2022-01-01")
		defer func() {
			ForceFlag(ctx.Flags()).SetAssigned(false)
			VersionFlag(ctx.Flags()).SetAssigned(false)
		}()

		invoker, err := command.createHttpContext(ctx, product, nil, "GET", "/test")
		assert.Error(t, err)
		assert.Nil(t, invoker)
		assert.Contains(t, err.Error(), "unchecked version 2022-01-01")
	})

	t.Run("ForceFlagWithStyleFlag", func(t *testing.T) {
		product := &meta.Product{
			Code:     "test",
			ApiStyle: "restful",
		}
		ForceFlag(ctx.Flags()).SetAssigned(true)
		VersionFlag(ctx.Flags()).SetAssigned(true)
		VersionFlag(ctx.Flags()).SetValue("2022-01-01")
		unknownFlag := &cli.Flag{
			Name: "style",
		}
		unknownFlag.SetValue("restful")
		unknownFlag.SetAssigned(true)
		ctx.Flags().Add(unknownFlag)
		defer func() {
			ForceFlag(ctx.Flags()).SetAssigned(false)
			VersionFlag(ctx.Flags()).SetAssigned(false)
		}()

		invoker, err := command.createHttpContext(ctx, product, nil, "test", "/test")
		assert.Error(t, err)
		assert.Nil(t, invoker)
		assert.Contains(t, err.Error(), "unchecked api style: restful or product: test")
	})

	t.Run("Success", func(t *testing.T) {
		product := &meta.Product{
			Code:     "sls",
			ApiStyle: "restful",
			Version:  "2017-08-01",
		}
		api := &testLegacyAPI{
			Name: "TestApi",
		}

		invoker, _ := command.createHttpContext(ctx, product, canonicalTestAPI(api), "GET", "/test")
		assert.NotNil(t, invoker)
		openapiCtx, ok := invoker.(*OpenapiContext)
		assert.True(t, ok)
		assert.Equal(t, "GET", openapiCtx.method)
		assert.Equal(t, "/test", openapiCtx.path)
		assert.Equal(t, canonicalTestAPI(api), openapiCtx.api)
	})
}

func TestCreateHttpContextInitFail(t *testing.T) {
	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, stderr)
	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)

	profile := config.Profile{
		Language:        "en",
		Mode:            "AK",
		AccessKeyId:     "accesskeyid",
		AccessKeySecret: "accesskeysecret",
	}
	command := NewCommando(stdout, profile)
	product := &meta.Product{
		Code:     "sls",
		ApiStyle: "restful",
		Version:  "2017-08-01",
	}
	api := &testLegacyAPI{
		Name: "TestApi",
	}

	_, err := command.createHttpContext(ctx, product, canonicalTestAPI(api), "GET", "/test")
	assert.Contains(t, err.Error(), "init openapi client failed")
}

func TestCreateHttpContextRestCheckFail(t *testing.T) {
	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, stderr)
	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)

	profile := config.Profile{
		Language:        "en",
		Mode:            "AK",
		AccessKeyId:     "accesskeyid",
		AccessKeySecret: "accesskeysecret",
		RegionId:        "cn-hangzhou",
	}
	command := NewCommando(stdout, profile)
	product := &meta.Product{
		Code:     "sls",
		ApiStyle: "restful",
		Version:  "2017-08-01",
	}
	api := &testLegacyAPI{
		Name: "TestApi",
	}

	_, err := command.createHttpContext(ctx, product, canonicalTestAPI(api), "GET", "aaa/test")
	assert.NotNil(t, err)
	assert.Contains(t, err.Error(), "bad restful path aaa/test")
}

func TestMainForSlsProduct(t *testing.T) {
	// Isolate HOME: command.main loads the profile from the real config when
	// no test home is set, and a non-English profile would leak into the
	// global i18n language and break later tests asserting English output.
	testHome := t.TempDir()
	cleanup := setTestHomeDir(t, testHome)
	defer cleanup()
	writeMinimalConfigJSON(t, testHome)

	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, stderr)
	profile := config.Profile{
		Language: "en",
		RegionId: "cn-hangzhou",
	}
	command := NewCommando(stdout, profile)
	assert.NotNil(t, command)

	cmd := &cli.Command{}
	AddFlags(cmd.Flags())
	cmd.EnableUnknownFlag = true
	command.InitWithCommand(cmd)

	t.Run("SLSProductWithOpenApi", func(t *testing.T) {
		slsProduct := meta.Product{
			Code:     "sls",
			Version:  "2020-03-20",
			ApiStyle: "restful",
			ApiNames: []string{"GetProject"},
		}
		mockRepo, _ := meta.MockLoadRepository([]meta.Product{slsProduct})

		mockLibrary := &Library{
			builtinRepo: mockRepo,
		}
		command.library = mockLibrary

		stdout.Reset()
		ctx = cli.NewCommandContext(stdout, stderr)
		ctx.EnterCommand(cmd)

		// Add required flags for SLS
		regionflag := config.NewRegionFlag()
		regionflag.SetAssigned(true)
		regionflag.SetValue("cn-hangzhou")
		ctx.Flags().Add(regionflag)

		accessKeyIDFlag := config.NewAccessKeyIdFlag()
		accessKeyIDFlag.SetAssigned(true)
		accessKeyIDFlag.SetValue("test-access-key-id")
		ctx.Flags().Add(accessKeyIDFlag)

		accessKeySecretFlag := config.NewAccessKeySecretFlag()
		accessKeySecretFlag.SetAssigned(true)
		accessKeySecretFlag.SetValue("test-access-key-secret")
		ctx.Flags().Add(accessKeySecretFlag)

		// Test the SLS product call that should use OpenAPI
		args := []string{"sls", "TestApi"}
		err := command.main(ctx, args)
		assert.Equal(t, `"TestApi" is not a valid api. Search matching APIs with `+"`aliyun sls --help-search Test`"+`.`, err.Error())
	})

	t.Run("SLSProductInvalidRestCall", func(t *testing.T) {
		slsProduct := meta.Product{
			Code:     "sls",
			Version:  "2020-03-20",
			ApiStyle: "restful",
			ApiNames: []string{"GetProject"},
		}
		mockRepo, _ := meta.MockLoadRepository([]meta.Product{slsProduct})

		mockLibrary := &Library{
			builtinRepo: mockRepo,
		}
		fakeRepo := newFakeCanonicalRepo()
		fakeRepo.AddAPI("sls", "2020-03-20", canonicalTestAPI(&testLegacyAPI{
			Name:        "GetProject",
			Method:      "Get",
			PathPattern: "/",
			Parameters: []testLegacyParameter{
				{
					Name:     "TestParam",
					Position: "Query",
					Required: false,
				},
			},
		}))
		mockLibrary.canonicalRepo = fakeRepo
		command.library = mockLibrary

		// Set up context for SLS product call
		stdout.Reset()
		ctx = cli.NewCommandContext(stdout, stderr)
		ctx.EnterCommand(cmd)

		// Add required flags for SLS
		regionflag := config.NewRegionFlag()
		regionflag.SetAssigned(true)
		regionflag.SetValue("cn-hangzhou")
		ctx.Flags().Add(regionflag)

		accessKeyIDFlag := config.NewAccessKeyIdFlag()
		accessKeyIDFlag.SetAssigned(true)
		accessKeyIDFlag.SetValue("test-access-key-id")
		ctx.Flags().Add(accessKeyIDFlag)

		accessKeySecretFlag := config.NewAccessKeySecretFlag()
		accessKeySecretFlag.SetAssigned(true)
		accessKeySecretFlag.SetValue("test-access-key-secret")
		ctx.Flags().Add(accessKeySecretFlag)

		args := []string{"sls", "Get", "/"}
		err := command.main(ctx, args)
		assert.Contains(t, err.Error(), "too broad path: / for method: Get, please use specific ApiName instead")
	})

	t.Run("SLSProductWithRestCall", func(t *testing.T) {
		slsProduct := meta.Product{
			Code:     "sls",
			Version:  "2020-03-20",
			ApiStyle: "restful",
			ApiNames: []string{"TestApi"},
		}
		mockRepo, _ := meta.MockLoadRepository([]meta.Product{slsProduct})

		mockLibrary := &Library{
			builtinRepo: mockRepo,
		}
		command.library = mockLibrary

		// Set up context for SLS product call
		stdout.Reset()
		ctx = cli.NewCommandContext(stdout, stderr)
		ctx.EnterCommand(cmd)

		// Add required flags for SLS
		regionflag := config.NewRegionFlag()
		regionflag.SetAssigned(true)
		regionflag.SetValue("cn-hangzhou")
		ctx.Flags().Add(regionflag)

		accessKeyIDFlag := config.NewAccessKeyIdFlag()
		accessKeyIDFlag.SetAssigned(true)
		accessKeyIDFlag.SetValue("test-access-key-id")
		ctx.Flags().Add(accessKeyIDFlag)

		accessKeySecretFlag := config.NewAccessKeySecretFlag()
		accessKeySecretFlag.SetAssigned(true)
		accessKeySecretFlag.SetValue("test-access-key-secret")
		ctx.Flags().Add(accessKeySecretFlag)

		args := []string{"sls", "Gets", "/abc"}
		err := command.main(ctx, args)
		assert.Contains(t, err.Error(), "can not find api by path /abc")
	})
}

func TestMainForNonSlsProductApi(t *testing.T) {
	// Isolate HOME so command.main never loads the developer's real profile
	// (a non-English profile language would pollute the global i18n state).
	testHome := t.TempDir()
	cleanup := setTestHomeDir(t, testHome)
	defer cleanup()
	writeMinimalConfigJSON(t, testHome)

	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	profile := config.Profile{
		Language: "en",
		RegionId: "cn-hangzhou",
	}
	command := NewCommando(stdout, profile)
	assert.NotNil(t, command)

	cmd := &cli.Command{}
	AddFlags(cmd.Flags())
	cmd.EnableUnknownFlag = true
	command.InitWithCommand(cmd)
	ecsProduct := meta.Product{
		Code:     "ecs",
		Version:  "2020-03-20",
		ApiStyle: "restful",
		ApiNames: []string{"TestApi"},
	}
	mockRepo, _ := meta.MockLoadRepository([]meta.Product{ecsProduct})

	mockLibrary := &Library{
		builtinRepo: mockRepo,
	}
	command.library = mockLibrary

	stdout.Reset()
	ctx := cli.NewCommandContext(stdout, stderr)
	ctx.EnterCommand(cmd)

	regionflag := config.NewRegionFlag()
	regionflag.SetAssigned(true)
	regionflag.SetValue("cn-hangzhou")
	ctx.Flags().Add(regionflag)

	accessKeyIDFlag := config.NewAccessKeyIdFlag()
	accessKeyIDFlag.SetAssigned(true)
	accessKeyIDFlag.SetValue("test-access-key-id")
	ctx.Flags().Add(accessKeyIDFlag)

	accessKeySecretFlag := config.NewAccessKeySecretFlag()
	accessKeySecretFlag.SetAssigned(true)
	accessKeySecretFlag.SetValue("test-access-key-secret")
	ctx.Flags().Add(accessKeySecretFlag)

	args := []string{"ecs", "TestApi"}
	err := command.main(ctx, args)
	assert.NotNil(t, err)
}

// Regression test: for a restful product, when the user provides an API name that does not exist in metadata (e.g. `aliyun apig GetPlugin`), the error should be `InvalidApiError` with suggestions,
// NOT the confusing `product 'xxx' need restful call` produced by checkRestfulMethod.
func TestMainRestfulProductWithInvalidApiName(t *testing.T) {
	// Isolate HOME so command.main never loads the developer's real profile
	// (a non-English profile language would pollute the global i18n state).
	testHome := t.TempDir()
	cleanup := setTestHomeDir(t, testHome)
	defer cleanup()
	writeMinimalConfigJSON(t, testHome)

	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	profile := config.Profile{
		Language: "en",
		RegionId: "cn-hangzhou",
	}
	command := NewCommando(stdout, profile)
	assert.NotNil(t, command)

	cmd := &cli.Command{}
	AddFlags(cmd.Flags())
	cmd.EnableUnknownFlag = true
	command.InitWithCommand(cmd)

	apigProduct := meta.Product{
		Code:     "APIG",
		Version:  "2024-03-27",
		ApiStyle: "restful",
		ApiNames: []string{"ListPlugins", "GetPluginAttachment", "InstallPlugin"},
	}
	mockRepo, _ := meta.MockLoadRepository([]meta.Product{apigProduct})
	command.library = &Library{builtinRepo: mockRepo}

	ctx := cli.NewCommandContext(stdout, stderr)
	ctx.EnterCommand(cmd)

	regionflag := config.NewRegionFlag()
	regionflag.SetAssigned(true)
	regionflag.SetValue("cn-hangzhou")
	ctx.Flags().Add(regionflag)

	accessKeyIDFlag := config.NewAccessKeyIdFlag()
	accessKeyIDFlag.SetAssigned(true)
	accessKeyIDFlag.SetValue("test-access-key-id")
	ctx.Flags().Add(accessKeyIDFlag)

	accessKeySecretFlag := config.NewAccessKeySecretFlag()
	accessKeySecretFlag.SetAssigned(true)
	accessKeySecretFlag.SetValue("test-access-key-secret")
	ctx.Flags().Add(accessKeySecretFlag)

	args := []string{"apig", "GetPlugin"}
	err := command.main(ctx, args)
	assert.NotNil(t, err)
	// Must be InvalidApiError, not the generic "need restful call" message.
	invalidApiErr, ok := err.(*InvalidApiError)
	assert.True(t, ok, "expected *InvalidApiError, got %T: %v", err, err)
	assert.Equal(t, "GetPlugin", invalidApiErr.Name)
	assert.Contains(t, err.Error(), `"GetPlugin" is not a valid api`)
	assert.NotContains(t, err.Error(), "need restful call")
}

func TestMainForNonSlsProductApiWithRestCall(t *testing.T) {
	// Isolate HOME so command.main never loads the developer's real profile
	// (a non-English profile language would pollute the global i18n state).
	testHome := t.TempDir()
	cleanup := setTestHomeDir(t, testHome)
	defer cleanup()
	writeMinimalConfigJSON(t, testHome)

	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	profile := config.Profile{
		Language: "en",
		RegionId: "cn-hangzhou",
	}
	command := NewCommando(stdout, profile)

	cmd := &cli.Command{}
	AddFlags(cmd.Flags())
	cmd.EnableUnknownFlag = true
	command.InitWithCommand(cmd)
	ecsProduct := meta.Product{
		Code:     "ecs",
		Version:  "2020-03-20",
		ApiStyle: "restful",
		ApiNames: []string{"TestApi"},
	}
	mockRepo, _ := meta.MockLoadRepository([]meta.Product{ecsProduct})

	mockLibrary := &Library{
		builtinRepo: mockRepo,
	}
	command.library = mockLibrary

	// Set up context for SLS product call
	stdout.Reset()
	ctx := cli.NewCommandContext(stdout, stderr)
	ctx.EnterCommand(cmd)

	// Add required flags for SLS
	regionflag := config.NewRegionFlag()
	regionflag.SetAssigned(true)
	regionflag.SetValue("cn-hangzhou")
	ctx.Flags().Add(regionflag)

	accessKeyIDFlag := config.NewAccessKeyIdFlag()
	accessKeyIDFlag.SetAssigned(true)
	accessKeyIDFlag.SetValue("test-access-key-id")
	ctx.Flags().Add(accessKeyIDFlag)

	accessKeySecretFlag := config.NewAccessKeySecretFlag()
	accessKeySecretFlag.SetAssigned(true)
	accessKeySecretFlag.SetValue("test-access-key-secret")
	ctx.Flags().Add(accessKeySecretFlag)

	args := []string{"ecs", "Gets", "/abc"}
	err := command.main(ctx, args)
	assert.NotNil(t, err)
}

func TestApplyQueryFilter(t *testing.T) {
	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	AddFlags(ctx.Flags())

	t.Run("QueryFlagNotAssigned", func(t *testing.T) {
		output := `{"key": "value"}`
		result, err := ApplyQueryFilter(ctx, output)
		assert.NoError(t, err)
		assert.Equal(t, output, result)
	})

	t.Run("QueryFlagEmpty", func(t *testing.T) {
		queryFlag := QueryFlag(ctx.Flags())
		queryFlag.SetAssigned(true)
		queryFlag.SetValue("")
		output := `{"key": "value"}`
		result, err := ApplyQueryFilter(ctx, output)
		assert.NoError(t, err)
		assert.Equal(t, output, result)
	})

	t.Run("EmptyOutput", func(t *testing.T) {
		queryFlag := QueryFlag(ctx.Flags())
		queryFlag.SetAssigned(true)
		queryFlag.SetValue("key")
		output := ""
		result, err := ApplyQueryFilter(ctx, output)
		assert.NoError(t, err)
		assert.Equal(t, output, result)
	})

	t.Run("InvalidJSON", func(t *testing.T) {
		queryFlag := QueryFlag(ctx.Flags())
		queryFlag.SetAssigned(true)
		queryFlag.SetValue("key")
		output := `invalid json`
		result, err := ApplyQueryFilter(ctx, output)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "failed to parse JSON response")
		assert.Equal(t, output, result)
	})

	t.Run("ValidQuerySimpleField", func(t *testing.T) {
		queryFlag := QueryFlag(ctx.Flags())
		queryFlag.SetAssigned(true)
		queryFlag.SetValue("key")
		output := `{"key": "value"}`
		result, err := ApplyQueryFilter(ctx, output)
		assert.NoError(t, err)
		assert.Equal(t, `"value"`, result)
	})

	t.Run("ValidQueryNestedField", func(t *testing.T) {
		queryFlag := QueryFlag(ctx.Flags())
		queryFlag.SetAssigned(true)
		queryFlag.SetValue("nested.field")
		output := `{"nested": {"field": "value"}}`
		result, err := ApplyQueryFilter(ctx, output)
		assert.NoError(t, err)
		assert.Equal(t, `"value"`, result)
	})

	t.Run("ValidQueryArray", func(t *testing.T) {
		queryFlag := QueryFlag(ctx.Flags())
		queryFlag.SetAssigned(true)
		queryFlag.SetValue("items[*].name")
		output := `{"items": [{"name": "item1"}, {"name": "item2"}]}`
		result, err := ApplyQueryFilter(ctx, output)
		assert.NoError(t, err)
		// Result should be JSON array
		assert.Contains(t, result, "item1")
		assert.Contains(t, result, "item2")
	})

	t.Run("ValidQueryArrayOfArrays", func(t *testing.T) {
		queryFlag := QueryFlag(ctx.Flags())
		queryFlag.SetAssigned(true)
		queryFlag.SetValue("instances[*].[instanceId,status]")
		output := `{"instances": [{"instanceId": "i-xxx", "status": "Running"}, {"instanceId": "i-yyy", "status": "Stopped"}]}`
		result, err := ApplyQueryFilter(ctx, output)
		assert.NoError(t, err)
		// Result should be array of arrays
		assert.Contains(t, result, "i-xxx")
		assert.Contains(t, result, "Running")
		assert.Contains(t, result, "i-yyy")
		assert.Contains(t, result, "Stopped")
	})

	t.Run("ValidQueryObjectArray", func(t *testing.T) {
		queryFlag := QueryFlag(ctx.Flags())
		queryFlag.SetAssigned(true)
		queryFlag.SetValue("instances[*].{id: instanceId, name: instanceName}")
		output := `{"instances": [{"instanceId": "i-xxx", "instanceName": "test"}, {"instanceId": "i-yyy", "instanceName": "prod"}]}`
		result, err := ApplyQueryFilter(ctx, output)
		assert.NoError(t, err)
		// Result should be array of objects
		assert.Contains(t, result, "i-xxx")
		assert.Contains(t, result, "test")
		assert.Contains(t, result, "i-yyy")
		assert.Contains(t, result, "prod")
	})

	t.Run("InvalidJMESPath", func(t *testing.T) {
		queryFlag := QueryFlag(ctx.Flags())
		queryFlag.SetAssigned(true)
		queryFlag.SetValue("invalid[")
		output := `{"key": "value"}`
		result, err := ApplyQueryFilter(ctx, output)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "invalid --cli-query")
		assert.Equal(t, output, result)
	})

	t.Run("QueryReturnsNull", func(t *testing.T) {
		queryFlag := QueryFlag(ctx.Flags())
		queryFlag.SetAssigned(true)
		queryFlag.SetValue("nonexistent")
		output := `{"key": "value"}`
		result, err := ApplyQueryFilter(ctx, output)
		assert.NoError(t, err)
		assert.Equal(t, "null", result)
	})

	t.Run("QueryReturnsNumber", func(t *testing.T) {
		queryFlag := QueryFlag(ctx.Flags())
		queryFlag.SetAssigned(true)
		queryFlag.SetValue("count")
		output := `{"count": 42}`
		result, err := ApplyQueryFilter(ctx, output)
		assert.NoError(t, err)
		assert.Equal(t, "42", result)
	})

	t.Run("LargeJSONNumbersCompareExactly", func(t *testing.T) {
		queryFlag := QueryFlag(ctx.Flags())
		queryFlag.SetAssigned(true)
		output := `[{"A":9007199254740992,"B":9007199254740993}]`

		queryFlag.SetValue("[?A == B]")
		result, err := ApplyQueryFilter(ctx, output)
		assert.NoError(t, err)
		assert.Equal(t, "[]", result)

		queryFlag.SetValue("[?A < B]")
		result, err = ApplyQueryFilter(ctx, output)
		assert.NoError(t, err)
		assert.Equal(t, output, result)
	})

	t.Run("QueryReturnsBoolean", func(t *testing.T) {
		queryFlag := QueryFlag(ctx.Flags())
		queryFlag.SetAssigned(true)
		queryFlag.SetValue("enabled")
		output := `{"enabled": true}`
		result, err := ApplyQueryFilter(ctx, output)
		assert.NoError(t, err)
		assert.Equal(t, "true", result)
	})

	t.Run("QueryReturnsArray", func(t *testing.T) {
		queryFlag := QueryFlag(ctx.Flags())
		queryFlag.SetAssigned(true)
		queryFlag.SetValue("items")
		output := `{"items": [1, 2, 3]}`
		result, err := ApplyQueryFilter(ctx, output)
		assert.NoError(t, err)
		assert.Equal(t, "[1,2,3]", result)
	})

	t.Run("QueryReturnsObject", func(t *testing.T) {
		queryFlag := QueryFlag(ctx.Flags())
		queryFlag.SetAssigned(true)
		queryFlag.SetValue("metadata")
		output := `{"metadata": {"key": "value"}}`
		result, err := ApplyQueryFilter(ctx, output)
		assert.NoError(t, err)
		assert.Contains(t, result, "key")
		assert.Contains(t, result, "value")
	})

	t.Run("ComplexNestedQuery", func(t *testing.T) {
		queryFlag := QueryFlag(ctx.Flags())
		queryFlag.SetAssigned(true)
		queryFlag.SetValue("data.items[0].name")
		output := `{"data": {"items": [{"name": "first"}, {"name": "second"}]}}`
		result, err := ApplyQueryFilter(ctx, output)
		assert.NoError(t, err)
		assert.Equal(t, `"first"`, result)
	})

	t.Run("QueryWithFilter", func(t *testing.T) {
		queryFlag := QueryFlag(ctx.Flags())
		queryFlag.SetAssigned(true)
		queryFlag.SetValue("items[?status=='active'].name")
		output := `{"items": [{"name": "item1", "status": "active"}, {"name": "item2", "status": "inactive"}]}`
		result, err := ApplyQueryFilter(ctx, output)
		assert.NoError(t, err)
		assert.Contains(t, result, "item1")
		assert.NotContains(t, result, "item2")
	})

	t.Run("QueryToEntriesWithFilter", func(t *testing.T) {
		queryFlag := QueryFlag(ctx.Flags())
		queryFlag.SetAssigned(true)
		queryFlag.SetValue("to_entries(items)")
		output := `{"items": {"name": "item1", "status": "active"}}`
		result, err := ApplyQueryFilter(ctx, output)
		assert.NoError(t, err)
		assert.Equal(t, `[{"key":"name","value":"item1"},{"key":"status","value":"active"}]`, result)
	})
}

func TestMain_RestfulCallWithForceAndApiFinding(t *testing.T) {
	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	profile := config.Profile{
		Language:        "en",
		Mode:            "AK",
		AccessKeyId:     "test-access-key-id",
		AccessKeySecret: "test-access-key-secret",
		RegionId:        "cn-hangzhou",
	}
	command := NewCommando(stdout, profile)

	cmd := &cli.Command{}
	AddFlags(cmd.Flags())
	cmd.EnableUnknownFlag = true
	command.InitWithCommand(cmd)

	// Mock product
	ecsProduct := meta.Product{
		Code:     "ecs",
		Version:  "2014-05-26",
		ApiStyle: "restful",
		ApiNames: []string{"DescribeInstances"},
	}
	mockRepo, _ := meta.MockLoadRepository([]meta.Product{ecsProduct})
	mockLibrary := &Library{
		builtinRepo: mockRepo,
	}
	command.library = mockLibrary

	// Set environment variable to skip profile file loading
	// This allows LoadProfileWithContext to use flags directly instead of loading from file
	originalIgnoreProfile := os.Getenv("ALIBABA_CLOUD_IGNORE_PROFILE")
	os.Setenv("ALIBABA_CLOUD_IGNORE_PROFILE", "TRUE")
	defer func() {
		if originalIgnoreProfile == "" {
			os.Unsetenv("ALIBABA_CLOUD_IGNORE_PROFILE")
		} else {
			os.Setenv("ALIBABA_CLOUD_IGNORE_PROFILE", originalIgnoreProfile)
		}
	}()

	t.Run("ApiNotFoundWithoutForce", func(t *testing.T) {
		mockLibrary.canonicalRepo = nil
		command.library = mockLibrary

		ctx := cli.NewCommandContext(stdout, stderr)
		ctx.EnterCommand(cmd)
		regionflag := config.NewRegionFlag()
		regionflag.SetAssigned(true)
		regionflag.SetValue("cn-hangzhou")
		ctx.Flags().Add(regionflag)
		accessKeyIDFlag := config.NewAccessKeyIdFlag()
		accessKeyIDFlag.SetAssigned(true)
		accessKeyIDFlag.SetValue("test-access-key-id")
		ctx.Flags().Add(accessKeyIDFlag)
		accessKeySecretFlag := config.NewAccessKeySecretFlag()
		accessKeySecretFlag.SetAssigned(true)
		accessKeySecretFlag.SetValue("test-access-key-secret")
		ctx.Flags().Add(accessKeySecretFlag)
		ForceFlag(ctx.Flags()).SetAssigned(false) // No force flag

		args := []string{"ecs", "GET", "/nonexistent"}
		err := command.main(ctx, args)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "can not find api by path")
		assert.Contains(t, err.Error(), "/nonexistent")
	})

	t.Run("ApiNotFoundWithForce", func(t *testing.T) {
		mockLibrary.canonicalRepo = nil
		command.library = mockLibrary

		ctx := cli.NewCommandContext(stdout, stderr)
		ctx.EnterCommand(cmd)
		regionflag := config.NewRegionFlag()
		regionflag.SetAssigned(true)
		regionflag.SetValue("cn-hangzhou")
		ctx.Flags().Add(regionflag)
		accessKeyIDFlag := config.NewAccessKeyIdFlag()
		accessKeyIDFlag.SetAssigned(true)
		accessKeyIDFlag.SetValue("test-access-key-id")
		ctx.Flags().Add(accessKeyIDFlag)
		accessKeySecretFlag := config.NewAccessKeySecretFlag()
		accessKeySecretFlag.SetAssigned(true)
		accessKeySecretFlag.SetValue("test-access-key-secret")
		ctx.Flags().Add(accessKeySecretFlag)
		skipflag := config.NewSkipSecureVerify()
		skipflag.SetAssigned(true)
		ctx.Flags().Add(skipflag)
		endpointflag := config.NewEndpointFlag()
		endpointflag.SetAssigned(true)
		endpointflag.SetValue("ecs.cn-hangzhou.aliyuncs.com")
		ctx.Flags().Add(endpointflag)
		ForceFlag(ctx.Flags()).SetAssigned(true) // Force flag enabled

		originalHookdo := hookdo
		defer func() {
			hookdo = originalHookdo
		}()
		hookdo = func(fn func() (*legacyapi.Response, error)) func() (*legacyapi.Response, error) {
			return func() (*legacyapi.Response, error) {
				resp := legacyapi.NewResponse()
				return resp, nil
			}
		}

		DryRunFlag(ctx.Flags()).SetAssigned(true)
		args := []string{"ecs", "GET", "/nonexistent"}
		err := command.main(ctx, args)
		assert.NoError(t, err) // succeed with force flag
	})

	t.Run("ApiFoundCallsCheckApiParamWithBuildInArgs", func(t *testing.T) {
		fakeRepo := newFakeCanonicalRepo()
		fakeRepo.AddAPI("ecs", "2014-05-26", canonicalTestAPI(&testLegacyAPI{
			Name:        "DescribeInstances",
			Method:      "GET",
			PathPattern: "/instances",
			Parameters: []testLegacyParameter{
				{
					Name:     "RegionId",
					Position: "Query",
					Required: true,
				},
			},
		}))
		mockLibrary.canonicalRepo = fakeRepo
		command.library = mockLibrary

		ctx := cli.NewCommandContext(stdout, stderr)
		ctx.EnterCommand(cmd)
		regionflag := config.NewRegionFlag()
		regionflag.SetAssigned(true)
		regionflag.SetValue("cn-hangzhou")
		ctx.Flags().Add(regionflag)
		accessKeyIDFlag := config.NewAccessKeyIdFlag()
		accessKeyIDFlag.SetAssigned(true)
		accessKeyIDFlag.SetValue("test-access-key-id")
		ctx.Flags().Add(accessKeyIDFlag)
		accessKeySecretFlag := config.NewAccessKeySecretFlag()
		accessKeySecretFlag.SetAssigned(true)
		accessKeySecretFlag.SetValue("test-access-key-secret")
		ctx.Flags().Add(accessKeySecretFlag)
		skipflag := config.NewSkipSecureVerify()
		skipflag.SetAssigned(true)
		ctx.Flags().Add(skipflag)
		endpointflag := config.NewEndpointFlag()
		endpointflag.SetAssigned(true)
		endpointflag.SetValue("ecs.cn-hangzhou.aliyuncs.com")
		ctx.Flags().Add(endpointflag)

		// Add RegionId as a known flag to test CheckApiParamWithBuildInArgs
		regionIdFlag := &cli.Flag{Name: "RegionId"}
		regionIdFlag.SetValue("cn-hangzhou")
		regionIdFlag.SetAssigned(true)
		ctx.Flags().Add(regionIdFlag)

		originalHookdo := hookdo
		defer func() {
			hookdo = originalHookdo
		}()
		hookdo = func(fn func() (*legacyapi.Response, error)) func() (*legacyapi.Response, error) {
			return func() (*legacyapi.Response, error) {
				resp := legacyapi.NewResponse()
				return resp, nil
			}
		}

		DryRunFlag(ctx.Flags()).SetAssigned(true)
		args := []string{"ecs", "GET", "/instances"}
		err := command.main(ctx, args)
		assert.NoError(t, err)

		unknownFlag, ok := ctx.UnknownFlags().GetValue("RegionId")
		assert.True(t, ok, "RegionId should be copied to UnknownFlags by CheckApiParamWithBuildInArgs")
		assert.Equal(t, "cn-hangzhou", unknownFlag)
	})

	t.Run("ApiFoundWithShouldUseOpenapi", func(t *testing.T) {
		slsProduct := meta.Product{
			Code:     "sls",
			Version:  "2020-03-20",
			ApiStyle: "restful",
			ApiNames: []string{"GetProject"},
		}
		mockRepo, _ := meta.MockLoadRepository([]meta.Product{slsProduct})
		mockLibrary := &Library{
			builtinRepo: mockRepo,
		}
		command.library = mockLibrary

		processApiInvokeCalled := false

		originalHookCall := hookHttpContextCall
		originalHookGetResponse := hookHttpContextGetResponse
		defer func() {
			hookHttpContextCall = originalHookCall
			hookHttpContextGetResponse = originalHookGetResponse
		}()
		hookHttpContextCall = func(fn func() error) func() error {
			processApiInvokeCalled = true
			return func() error {
				return nil
			}
		}
		hookHttpContextGetResponse = func(fn func() (string, error)) func() (string, error) {
			return func() (string, error) {
				return "{}", nil
			}
		}

		ctx := cli.NewCommandContext(stdout, stderr)
		ctx.EnterCommand(cmd)
		regionflag := config.NewRegionFlag()
		regionflag.SetAssigned(true)
		regionflag.SetValue("cn-hangzhou")
		ctx.Flags().Add(regionflag)
		accessKeyIDFlag := config.NewAccessKeyIdFlag()
		accessKeyIDFlag.SetAssigned(true)
		accessKeyIDFlag.SetValue("test-access-key-id")
		ctx.Flags().Add(accessKeyIDFlag)
		accessKeySecretFlag := config.NewAccessKeySecretFlag()
		accessKeySecretFlag.SetAssigned(true)
		accessKeySecretFlag.SetValue("test-access-key-secret")
		ctx.Flags().Add(accessKeySecretFlag)

		args := []string{"sls", "GET", "/projects"}
		err := command.main(ctx, args)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "can not find api by path /projects")
		assert.False(t, processApiInvokeCalled, "processApiInvoke should not be called without canonical API")
	})

	t.Run("ApiFoundWithoutShouldUseOpenapi", func(t *testing.T) {
		ecsProduct := meta.Product{
			Code:     "ecs",
			Version:  "2014-05-26",
			ApiStyle: "restful",
			ApiNames: []string{"DescribeInstances"},
		}
		mockRepo, _ := meta.MockLoadRepository([]meta.Product{ecsProduct})
		mockLibrary := &Library{
			builtinRepo: mockRepo,
		}
		fakeRepo := newFakeCanonicalRepo()
		fakeRepo.AddAPI("ecs", "2014-05-26", canonicalTestAPI(&testLegacyAPI{
			Name:        "DescribeInstances",
			Method:      "GET",
			PathPattern: "/instances",
		}))
		mockLibrary.canonicalRepo = fakeRepo
		command.library = mockLibrary

		originalHookdo := hookdo
		defer func() {
			hookdo = originalHookdo
		}()
		hookdo = func(fn func() (*legacyapi.Response, error)) func() (*legacyapi.Response, error) {
			return func() (*legacyapi.Response, error) {
				resp := legacyapi.NewResponse()
				return resp, nil
			}
		}

		ctx := cli.NewCommandContext(stdout, stderr)
		ctx.EnterCommand(cmd)
		regionflag := config.NewRegionFlag()
		regionflag.SetAssigned(true)
		regionflag.SetValue("cn-hangzhou")
		ctx.Flags().Add(regionflag)
		accessKeyIDFlag := config.NewAccessKeyIdFlag()
		accessKeyIDFlag.SetAssigned(true)
		accessKeyIDFlag.SetValue("test-access-key-id")
		ctx.Flags().Add(accessKeyIDFlag)
		accessKeySecretFlag := config.NewAccessKeySecretFlag()
		accessKeySecretFlag.SetAssigned(true)
		accessKeySecretFlag.SetValue("test-access-key-secret")
		ctx.Flags().Add(accessKeySecretFlag)
		skipflag := config.NewSkipSecureVerify()
		skipflag.SetAssigned(true)
		ctx.Flags().Add(skipflag)
		endpointflag := config.NewEndpointFlag()
		endpointflag.SetAssigned(true)
		endpointflag.SetValue("ecs.cn-hangzhou.aliyuncs.com")
		ctx.Flags().Add(endpointflag)

		DryRunFlag(ctx.Flags()).SetAssigned(true)
		args := []string{"ecs", "GET", "/instances"}
		err := command.main(ctx, args)
		assert.NoError(t, err)
	})

	t.Run("ApiNotFoundWithShouldUseOpenapi", func(t *testing.T) {
		// Test the specific error path at lines 188-190
		// This happens when ShouldUseOpenapi is true (SLS product) and API is not found
		slsProduct := meta.Product{
			Code:     "sls",
			Version:  "2020-03-20",
			ApiStyle: "restful",
			ApiNames: []string{"GetProject"},
		}
		mockRepo, _ := meta.MockLoadRepository([]meta.Product{slsProduct})
		mockLibrary := &Library{
			builtinRepo: mockRepo,
		}
		command.library = mockLibrary

		ctx := cli.NewCommandContext(stdout, stderr)
		ctx.EnterCommand(cmd)
		regionflag := config.NewRegionFlag()
		regionflag.SetAssigned(true)
		regionflag.SetValue("cn-hangzhou")
		ctx.Flags().Add(regionflag)
		accessKeyIDFlag := config.NewAccessKeyIdFlag()
		accessKeyIDFlag.SetAssigned(true)
		accessKeyIDFlag.SetValue("test-access-key-id")
		ctx.Flags().Add(accessKeyIDFlag)
		accessKeySecretFlag := config.NewAccessKeySecretFlag()
		accessKeySecretFlag.SetAssigned(true)
		accessKeySecretFlag.SetValue("test-access-key-secret")
		ctx.Flags().Add(accessKeySecretFlag)
		ForceFlag(ctx.Flags()).SetAssigned(true) // force flag to true

		args := []string{"sls", "GET", "/nonexistent"}
		err := command.main(ctx, args)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "can not find api by path")
		assert.Contains(t, err.Error(), "/nonexistent")
		if errorWithTip, ok := err.(cli.ErrorWithTip); ok {
			assert.Contains(t, errorWithTip.GetTip("en"), "Please confirm if the API path exists")
		} else {
			t.Fatalf("Expected ErrorWithTip, got %T", err)
		}
	})
}

func TestMain_PluginExecution_KebabCase(t *testing.T) {
	// This suite exercises Go-plugin discovery/execution behavior.
	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	profile := config.Profile{
		Language: "en",
		RegionId: "cn-hangzhou",
	}
	command := NewCommando(w, profile)

	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	command.InitWithCommand(cmd)
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	ctx.Command().Short = &i18n.Text{}

	originalArgs := os.Args
	defer func() {
		os.Args = originalArgs
	}()

	// Point plugin index fetches at a local fake so these cases stay offline-
	// stable (Windows CI cannot reach the real CDN within the 10s timeout).
	pkgIndex := &plugin.Index{
		Plugins: []plugin.PluginInfo{
			{Name: "aliyun-cli-fc", ProductCode: "fc"},
		},
	}
	searchIndex := plugin.CommandIndex{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "plugin_pkg_index.json"):
			_ = json.NewEncoder(w).Encode(pkgIndex)
		case strings.HasSuffix(r.URL.Path, "plugin_search_index.json"):
			_ = json.NewEncoder(w).Encode(searchIndex)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv(pluginsettings.EnvSourceBase, server.URL)

	t.Run("Kebab-case API name triggers plugin execution - plugin not found", func(t *testing.T) {
		testHome := t.TempDir()
		cleanup := setTestHomeDir(t, testHome)
		defer cleanup()

		writeMinimalConfigJSON(t, testHome)
		manifestPath := filepath.Join(testHome, ".aliyun", "plugins", "manifest.json")
		os.MkdirAll(filepath.Dir(manifestPath), 0755)
		os.WriteFile(manifestPath, []byte(`{"plugins":{}}`), 0644)

		command.pluginLoaded = false
		command.pluginIndex = nil
		command.pluginIndexErr = nil

		os.Args = []string{"aliyun", "qqq", "describe-regions"}
		args := []string{"qqq", "describe-regions"}

		// Mock isInteractiveInput to false for CI/CD
		oldInteractive := isInteractiveInput
		isInteractiveInput = func() bool { return false }
		defer func() { isInteractiveInput = oldInteractive }()

		err := command.main(ctx, args)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), `"qqq" is not a valid product`)
	})

	t.Run("Kebab-case API name with multiple arguments extracts all args", func(t *testing.T) {
		testHome := t.TempDir()
		cleanup := setTestHomeDir(t, testHome)
		defer cleanup()

		writeMinimalConfigJSON(t, testHome)
		manifestPath := filepath.Join(testHome, ".aliyun", "plugins", "manifest.json")
		os.MkdirAll(filepath.Dir(manifestPath), 0755)
		os.WriteFile(manifestPath, []byte(`{"plugins":{}}`), 0644)

		command.pluginLoaded = false
		command.pluginIndex = nil
		command.pluginIndexErr = nil

		os.Args = []string{"aliyun", "qqq", "describe-regions", "--region", "cn-hangzhou"}
		args := []string{"qqq", "describe-regions"}

		err := command.main(ctx, args)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), `"qqq" is not a valid product`)
	})

	t.Run("Non-kebab-case API name does not trigger plugin", func(t *testing.T) {
		testHome := t.TempDir()
		cleanup := setTestHomeDir(t, testHome)
		defer cleanup()

		manifestPath := filepath.Join(testHome, ".aliyun", "plugins", "manifest.json")
		os.MkdirAll(filepath.Dir(manifestPath), 0755)
		os.WriteFile(manifestPath, []byte(`{"plugins":{}}`), 0644)

		os.Args = []string{"aliyun", "ecs", "DescribeRegions"}
		args := []string{"ecs", "DescribeRegions"}

		// Execute main - should NOT trigger plugin execution
		// Instead, it should continue with normal product/API lookup
		err := command.main(ctx, args)
		if err != nil {
			assert.NotContains(t, err.Error(), "plugin")
		}
	})

	t.Run("Single argument does not trigger plugin check", func(t *testing.T) {
		testHome := t.TempDir()
		cleanup := setTestHomeDir(t, testHome)
		defer cleanup()

		manifestPath := filepath.Join(testHome, ".aliyun", "plugins", "manifest.json")
		os.MkdirAll(filepath.Dir(manifestPath), 0755)
		os.WriteFile(manifestPath, []byte(`{"plugins":{}}`), 0644)

		command.pluginLoaded = false
		command.pluginIndex = nil
		command.pluginIndexErr = nil

		os.Args = []string{"aliyun", "fc"}
		args := []string{"fc"}

		err := command.main(ctx, args)
		if err != nil {
			assert.NotContains(t, err.Error(), "plugin")
		}
	})

	t.Run("Kebab-case with command not in os.Args", func(t *testing.T) {
		testHome := t.TempDir()
		cleanup := setTestHomeDir(t, testHome)
		defer cleanup()

		writeMinimalConfigJSON(t, testHome)
		manifestPath := filepath.Join(testHome, ".aliyun", "plugins", "manifest.json")
		os.MkdirAll(filepath.Dir(manifestPath), 0755)
		os.WriteFile(manifestPath, []byte(`{"plugins":{}}`), 0644)

		command.pluginLoaded = false
		command.pluginIndex = nil
		command.pluginIndexErr = nil

		os.Args = []string{"aliyun", "other-command"}
		args := []string{"qqq", "describe-regions"}

		// Mock isInteractiveInput to false for CI/CD
		oldInteractive := isInteractiveInput
		isInteractiveInput = func() bool { return false }
		defer func() { isInteractiveInput = oldInteractive }()

		err := command.main(ctx, args)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), `"qqq" is not a valid product`)
	})
}

func TestMain_UninstalledPluginAlwaysTriesBuiltInRuntime(t *testing.T) {
	testHome := t.TempDir()
	cleanup := setTestHomeDir(t, testHome)
	defer cleanup()
	os.MkdirAll(filepath.Join(testHome, ".aliyun", "plugins"), 0755)
	os.WriteFile(filepath.Join(testHome, ".aliyun", "plugins", "manifest.json"), []byte(`{"plugins":{}}`), 0644)

	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	repo, err := meta.MockLoadRepository(nil)
	assert.NoError(t, err)
	command := &Commando{library: &Library{builtinRepo: repo, writer: w}}
	cmd := &cli.Command{EnableUnknownFlag: true}
	command.InitWithCommand(cmd)
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	ctx.Command().Short = &i18n.Text{}

	wantErr := errors.New("runtime handled request")
	originalTryDispatch := runtimeTryDispatch
	runtimeTryDispatch = func(_ *cli.Context, args []string) (bool, error) {
		assert.Equal(t, []string{"ecs", "describe-instances"}, args)
		return true, wantErr
	}
	t.Cleanup(func() { runtimeTryDispatch = originalTryDispatch })

	originalArgs := os.Args
	t.Cleanup(func() { os.Args = originalArgs })
	os.Args = []string{"aliyun", "ecs", "describe-instances"}

	err = command.main(ctx, []string{"ecs", "describe-instances"})
	assert.ErrorIs(t, err, wantErr)
}

func TestMain_AutoInstalledMetaPluginDispatchesWithoutBinary(t *testing.T) {
	testHome := t.TempDir()
	cleanup := setTestHomeDir(t, testHome)
	defer cleanup()
	writeMinimalConfigJSON(t, testHome)
	pluginRoot := filepath.Join(testHome, ".aliyun", "plugins")
	assert.NoError(t, os.MkdirAll(pluginRoot, 0755))
	assert.NoError(t, os.WriteFile(filepath.Join(pluginRoot, "manifest.json"), []byte(`{"plugins":{}}`), 0644))

	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	repo, err := meta.MockLoadRepository(nil)
	assert.NoError(t, err)
	command := &Commando{library: &Library{builtinRepo: repo, writer: w}}
	cmd := &cli.Command{EnableUnknownFlag: true}
	command.InitWithCommand(cmd)
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	ctx.Command().Short = &i18n.Text{}

	originalTryDispatch := runtimeTryDispatch
	runtimeTryDispatch = func(_ *cli.Context, _ []string) (bool, error) {
		return false, nil
	}
	t.Cleanup(func() { runtimeTryDispatch = originalTryDispatch })

	originalInstall := installPluginForCommand
	installPluginForCommand = func(_ *Commando, _ *cli.Context, commandName, productCode string) (string, error) {
		assert.Equal(t, "bssopenapi create-instance", commandName)
		assert.Equal(t, "bssopenapi", productCode)
		pluginDir := filepath.Join(pluginRoot, "aliyun-cli-bssopenapi")
		assert.NoError(t, os.MkdirAll(pluginDir, 0755))
		manifest := fmt.Sprintf(`{"plugins":{"aliyun-cli-bssopenapi":{"name":"aliyun-cli-bssopenapi","version":"0.9.0","type":"meta","path":%q,"command":"bssopenapi"}}}`, pluginDir)
		assert.NoError(t, os.WriteFile(filepath.Join(pluginRoot, "manifest.json"), []byte(manifest), 0644))
		return "aliyun-cli-bssopenapi", nil
	}
	t.Cleanup(func() { installPluginForCommand = originalInstall })

	wantErr := errors.New("metadata runtime invoked")
	originalDispatch := runtimeDispatch
	runtimeDispatch = func(_ *cli.Context, got []string) error {
		assert.Equal(t, []string{"bssopenapi", "create-instance", "--product-code", "kms"}, got)
		return wantErr
	}
	t.Cleanup(func() { runtimeDispatch = originalDispatch })

	originalArgs := os.Args
	t.Cleanup(func() { os.Args = originalArgs })
	os.Args = []string{"aliyun", "bssopenapi", "create-instance", "--product-code", "kms"}

	err = command.main(ctx, []string{"bssopenapi", "create-instance"})
	assert.ErrorIs(t, err, wantErr)
	assert.NotContains(t, err.Error(), "plugin binary")
}

func TestMain_InstalledGoPluginOverridesBuiltInRuntime(t *testing.T) {
	testHome := t.TempDir()
	cleanup := setTestHomeDir(t, testHome)
	defer cleanup()
	writeMinimalConfigJSON(t, testHome)

	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	profile := config.Profile{Language: "en", RegionId: "cn-hangzhou"}
	repo, err := meta.MockLoadRepository(nil)
	assert.NoError(t, err)
	command := &Commando{
		profile: profile,
		library: &Library{builtinRepo: repo, writer: w},
	}
	cmd := &cli.Command{EnableUnknownFlag: true}
	command.InitWithCommand(cmd)
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	ctx.Command().Short = &i18n.Text{}

	pluginDir := filepath.Join(testHome, ".aliyun", "plugins", "aliyun-cli-fc")
	os.MkdirAll(pluginDir, 0755)
	manifestPath := filepath.Join(testHome, ".aliyun", "plugins", "manifest.json")
	manifest := fmt.Sprintf(`{"plugins":{"aliyun-cli-fc":{"name":"aliyun-cli-fc","version":"1.0.0","type":"go","path":%q,"command":"fc"}}}`, pluginDir)
	os.WriteFile(manifestPath, []byte(manifest), 0644)

	originalArgs := os.Args
	defer func() { os.Args = originalArgs }()
	os.Args = []string{"aliyun", "fc", "describe-regions"}

	err = command.main(ctx, []string{"fc", "describe-regions"})
	assert.ErrorContains(t, err, "failed to resolve plugin binary path")
}

func TestMain_InstalledMetaPluginVersionUsesPackageManifest(t *testing.T) {
	testHome := t.TempDir()
	cleanup := setTestHomeDir(t, testHome)
	defer cleanup()
	writeMinimalConfigJSON(t, testHome)

	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	command := NewCommando(w, config.Profile{Language: "en", RegionId: "cn-hangzhou"})
	cmd := &cli.Command{EnableUnknownFlag: true}
	command.InitWithCommand(cmd)
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	ctx.Command().Short = &i18n.Text{}

	pluginDir := filepath.Join(testHome, ".aliyun", "plugins", "aliyun-cli-actiontrail")
	assert.NoError(t, os.MkdirAll(pluginDir, 0755))
	manifestPath := filepath.Join(testHome, ".aliyun", "plugins", "manifest.json")
	manifest := fmt.Sprintf(`{"plugins":{"aliyun-cli-actiontrail":{"name":"aliyun-cli-actiontrail","version":"0.9.0-test.4","type":"meta","path":%q,"command":"actiontrail"}}}`, pluginDir)
	assert.NoError(t, os.WriteFile(manifestPath, []byte(manifest), 0644))

	originalArgs := os.Args
	defer func() { os.Args = originalArgs }()
	os.Args = []string{"aliyun", "actiontrail", "version"}

	err := command.main(ctx, []string{"actiontrail", "version"})
	assert.NoError(t, err)
	assert.Equal(t, "aliyun-cli-actiontrail 0.9.0-test.4\n", w.String())
	assert.Empty(t, stderr.String())
}

func TestMain_InstalledGoPluginVersionStillExecutesPlugin(t *testing.T) {
	testHome := t.TempDir()
	cleanup := setTestHomeDir(t, testHome)
	defer cleanup()
	writeMinimalConfigJSON(t, testHome)

	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	command := NewCommando(w, config.Profile{Language: "en", RegionId: "cn-hangzhou"})
	cmd := &cli.Command{EnableUnknownFlag: true}
	command.InitWithCommand(cmd)
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	ctx.Command().Short = &i18n.Text{}

	pluginDir := filepath.Join(testHome, ".aliyun", "plugins", "aliyun-cli-fc")
	assert.NoError(t, os.MkdirAll(pluginDir, 0755))
	manifestPath := filepath.Join(testHome, ".aliyun", "plugins", "manifest.json")
	manifest := fmt.Sprintf(`{"plugins":{"aliyun-cli-fc":{"name":"aliyun-cli-fc","version":"1.0.0","type":"go","path":%q,"command":"fc"}}}`, pluginDir)
	assert.NoError(t, os.WriteFile(manifestPath, []byte(manifest), 0644))

	originalArgs := os.Args
	defer func() { os.Args = originalArgs }()
	os.Args = []string{"aliyun", "fc", "version"}

	err := command.main(ctx, []string{"fc", "version"})
	assert.ErrorContains(t, err, "failed to resolve plugin binary path")
}

// TestMain_PluginExecution_ProfileFailFast 验证 plugin 路径下 profile 校验失败时必须 fail-fast，不能 silent 吞错回退到默认 profile。
// 回归保护：历史上 commando.main 的 `if profile, err := LoadProfileWithContext(ctx); err == nil` 会把 err 吞掉，导致 `--profile xxx` 指向坏 profile 时悄悄换回默认 profile。
func TestMain_PluginExecution_ProfileFailFast(t *testing.T) {
	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	bootProfile := config.Profile{
		Name:     "AkProfile", // 模拟 main.go 启动时已经加载的 default profile
		Language: "en",
		RegionId: "cn-hangzhou",
	}
	command := NewCommando(w, bootProfile)

	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	command.InitWithCommand(cmd)
	AddFlags(cmd.Flags())
	config.AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	ctx.Command().Short = &i18n.Text{}

	originalArgs := os.Args
	defer func() { os.Args = originalArgs }()

	t.Run("auto-install path: invalid --profile fails fast (does not silently fall back)", func(t *testing.T) {
		testHome := t.TempDir()
		cleanup := setTestHomeDir(t, testHome)
		defer cleanup()

		// config.json: current=AkProfile（合法 AK），bad-oauth profile（OAuth 但缺 site_type）
		dir := filepath.Join(testHome, ".aliyun")
		os.MkdirAll(dir, 0755)
		os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{
  "current": "AkProfile",
  "profiles": [
    {"name":"AkProfile","mode":"AK","access_key_id":"ak","access_key_secret":"sk","region_id":"cn-hangzhou"},
    {"name":"bad-oauth","mode":"OAuth","region_id":"cn-hangzhou"}
  ]
}`), 0644)
		manifestPath := filepath.Join(testHome, ".aliyun", "plugins", "manifest.json")
		os.MkdirAll(filepath.Dir(manifestPath), 0755)
		os.WriteFile(manifestPath, []byte(`{"plugins":{}}`), 0644)

		// 模拟 --profile bad-oauth
		config.ProfileFlag(ctx.Flags()).SetAssigned(true)
		config.ProfileFlag(ctx.Flags()).SetValue("bad-oauth")
		defer func() { config.ProfileFlag(ctx.Flags()).SetAssigned(false) }()

		os.Args = []string{"aliyun", "qqq", "describe-regions", "--profile", "bad-oauth"}
		args := []string{"qqq", "describe-regions"}

		oldInteractive := isInteractiveInput
		isInteractiveInput = func() bool { return false }
		defer func() { isInteractiveInput = oldInteractive }()

		err := command.main(ctx, args)
		assert.Error(t, err)
		// 关键：应当报 profile 校验错误，而不是 silent 回到 AkProfile 后再报"插件没找到"
		assert.Contains(t, err.Error(), "oauth_site_type",
			"profile 校验错误必须暴露出来，不能 silent 吞掉 / 回退到 default profile")
		assert.NotContains(t, err.Error(), "is not a valid product",
			"fail-fast 应当在 profile 校验阶段就触发，不能继续走到 plugin 检查")
	})

	t.Run("execution prep path: invalid --profile fails fast when plugin already installed", func(t *testing.T) {
		testHome := t.TempDir()
		cleanup := setTestHomeDir(t, testHome)
		defer cleanup()

		dir := filepath.Join(testHome, ".aliyun")
		os.MkdirAll(dir, 0755)
		os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{
  "current": "AkProfile",
  "profiles": [
    {"name":"AkProfile","mode":"AK","access_key_id":"ak","access_key_secret":"sk","region_id":"cn-hangzhou"},
    {"name":"bad-oauth","mode":"OAuth","region_id":"cn-hangzhou"}
  ]
}`), 0644)

		pluginDir := filepath.Join(testHome, ".aliyun", "plugins")
		pluginPath := filepath.Join(pluginDir, "qqq")
		os.MkdirAll(pluginPath, 0755)
		manifestPath := filepath.Join(pluginDir, "manifest.json")
		manifest := fmt.Sprintf(`{
  "plugins": {
    "qqq": {
      "name": "qqq",
      "version": "1.0.0",
      "path": %q
    }
  }
}`, pluginPath)
		os.WriteFile(manifestPath, []byte(manifest), 0644)

		config.ProfileFlag(ctx.Flags()).SetAssigned(true)
		config.ProfileFlag(ctx.Flags()).SetValue("bad-oauth")
		defer func() { config.ProfileFlag(ctx.Flags()).SetAssigned(false) }()

		os.Args = []string{"aliyun", "qqq", "describe-regions", "--profile", "bad-oauth"}
		args := []string{"qqq", "describe-regions"}

		err := command.main(ctx, args)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "oauth_site_type",
			"执行前 LoadProfileWithContext 必须 fail-fast，不能保留启动时的 AkProfile")
		assert.NotContains(t, err.Error(), "failed to resolve plugin binary",
			"profile 错误应早于 ExecutePlugin，不应尝试拉起插件进程")
		_, ok := err.(cli.ErrorWithTip)
		assert.True(t, ok, "应返回 ErrorWithTip，与 legacy 路径一致")
		if ok {
			assert.Contains(t, err.(cli.ErrorWithTip).GetTip("en"), "aliyun configure")
		}
	})
}

// TestMain_PluginExecution_LenientProfile mirrors ProfileFailFast but for
// plugins that opt out via `profileRequired: false`. The contract:
//   - bad / missing profile must NOT abort the call before the plugin runs;
//     instead the plugin process is invoked with a baseline env.
//   - we still surface plugin-level errors (e.g. missing binary), so we
//     assert the failure point shifted from profile-validation to plugin
//     execution.
func TestMain_PluginExecution_LenientProfile(t *testing.T) {
	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	bootProfile := config.Profile{
		Name:     "AkProfile",
		Language: "en",
		RegionId: "cn-hangzhou",
	}
	command := NewCommando(w, bootProfile)

	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	command.InitWithCommand(cmd)
	AddFlags(cmd.Flags())
	config.AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	ctx.Command().Short = &i18n.Text{}

	originalArgs := os.Args
	defer func() { os.Args = originalArgs }()

	// Plugin manifest declares profileRequired=false. The bad-oauth profile
	// would normally fail Profile.Validate; lenient mode must swallow that
	// and still attempt to spawn the plugin (which then fails with a binary
	// resolution error because we don't actually drop a real binary).
	t.Run("invalid profile is bypassed when plugin opts out via profileRequired=false", func(t *testing.T) {
		testHome := t.TempDir()
		cleanup := setTestHomeDir(t, testHome)
		defer cleanup()

		dir := filepath.Join(testHome, ".aliyun")
		os.MkdirAll(dir, 0755)
		os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{
  "current": "AkProfile",
  "profiles": [
    {"name":"AkProfile","mode":"AK","access_key_id":"ak","access_key_secret":"sk","region_id":"cn-hangzhou"},
    {"name":"bad-oauth","mode":"OAuth","region_id":"cn-hangzhou"}
  ]
}`), 0644)

		pluginDir := filepath.Join(testHome, ".aliyun", "plugins")
		pluginPath := filepath.Join(pluginDir, "rdc")
		os.MkdirAll(pluginPath, 0755)
		manifestPath := filepath.Join(pluginDir, "manifest.json")
		manifest := fmt.Sprintf(`{
  "plugins": {
    "rdc": {
      "name": "rdc",
      "version": "1.0.0",
      "path": %q,
      "profileRequired": false
    }
  }
}`, pluginPath)
		os.WriteFile(manifestPath, []byte(manifest), 0644)

		config.ProfileFlag(ctx.Flags()).SetAssigned(true)
		config.ProfileFlag(ctx.Flags()).SetValue("bad-oauth")
		defer func() { config.ProfileFlag(ctx.Flags()).SetAssigned(false) }()

		os.Args = []string{"aliyun", "rdc", "list", "--profile", "bad-oauth"}
		args := []string{"rdc", "list"}

		err := command.main(ctx, args)
		assert.Error(t, err)
		assert.NotContains(t, err.Error(), "oauth_site_type",
			"profileRequired=false 的插件不应被 profile 校验阻塞")
		assert.Contains(t, err.Error(), "failed to resolve plugin binary",
			"宽松路径下应继续到 ExecutePlugin，错误来自 binary 解析阶段")
	})

	// Even when no profile exists at all (no config.json on disk),
	// profileRequired=false plugins must still execute end-to-end up to the
	// plugin binary stage.
	t.Run("missing profile config does not block opted-out plugin", func(t *testing.T) {
		testHome := t.TempDir()
		cleanup := setTestHomeDir(t, testHome)
		defer cleanup()

		// Reset profile flag possibly set by previous subtests.
		config.ProfileFlag(ctx.Flags()).SetAssigned(false)
		config.ProfileFlag(ctx.Flags()).SetValue("")

		// Intentionally do NOT write config.json — profile loading will
		// either return an empty profile or fail; either way, lenient mode
		// must keep going.
		pluginDir := filepath.Join(testHome, ".aliyun", "plugins")
		pluginPath := filepath.Join(pluginDir, "rdc")
		os.MkdirAll(pluginPath, 0755)
		manifestPath := filepath.Join(pluginDir, "manifest.json")
		manifest := fmt.Sprintf(`{
  "plugins": {
    "rdc": {
      "name": "rdc",
      "version": "1.0.0",
      "path": %q,
      "profileRequired": false
    }
  }
}`, pluginPath)
		os.WriteFile(manifestPath, []byte(manifest), 0644)

		os.Args = []string{"aliyun", "rdc", "list"}
		args := []string{"rdc", "list"}

		err := command.main(ctx, args)
		assert.Error(t, err)
		assert.NotContains(t, err.Error(), "profile not found",
			"profileRequired=false 不应触发 'profile not found' 报错")
		assert.NotContains(t, err.Error(), "Configuration failed",
			"profileRequired=false 不应触发 Configuration failed 报错")
		assert.Contains(t, err.Error(), "failed to resolve plugin binary",
			"宽松路径下错误应来自 binary 解析阶段")
	})
}

func TestPluginExecutionLogic(t *testing.T) {
	// Setup test environment
	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, stderr)
	profile := config.Profile{
		Language: "en",
		RegionId: "cn-hangzhou",
	}
	command := NewCommando(stdout, profile)

	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	command.InitWithCommand(cmd)
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	regionflag := config.NewRegionFlag()
	regionflag.SetAssigned(true)
	regionflag.SetValue("cn-hangzhou")
	ctx.Flags().Add(regionflag)
	accessKeyIDFlag := config.NewAccessKeyIdFlag()
	accessKeyIDFlag.SetAssigned(true)
	accessKeyIDFlag.SetValue("test-access-key-id")
	ctx.Flags().Add(accessKeyIDFlag)
	accessKeySecretFlag := config.NewAccessKeySecretFlag()
	accessKeySecretFlag.SetAssigned(true)
	accessKeySecretFlag.SetValue("test-access-key-secret")
	ctx.Flags().Add(accessKeySecretFlag)

	ctx.Command().Short = &i18n.Text{}

	originalArgs := os.Args
	defer func() {
		os.Args = originalArgs
	}()

	// Set up plugin environment
	testHome := t.TempDir()
	cleanup := setTestHomeDir(t, testHome)
	defer cleanup()

	originalIgnoreProfile := os.Getenv("ALIBABA_CLOUD_IGNORE_PROFILE")
	os.Setenv("ALIBABA_CLOUD_IGNORE_PROFILE", "TRUE")
	defer func() {
		if originalIgnoreProfile == "" {
			os.Unsetenv("ALIBABA_CLOUD_IGNORE_PROFILE")
		} else {
			os.Setenv("ALIBABA_CLOUD_IGNORE_PROFILE", originalIgnoreProfile)
		}
	}()

	pluginDir := filepath.Join(testHome, ".aliyun", "plugins")
	manifestPath := filepath.Join(pluginDir, "manifest.json")
	err := os.MkdirAll(pluginDir, 0755)
	assert.NoError(t, err)
	t.Run("Plugin execution with valid executable", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("shell script test skipped on Windows")
		}
		testPluginManifest := `{
			"plugins": {
				"testplugin": {
					"name": "testplugin",
					"version": "1.0.0",
					"path": "` + filepath.Join(pluginDir, "testplugin") + `"
				}
			}
		}`
		err := os.WriteFile(manifestPath, []byte(testPluginManifest), 0644)
		assert.NoError(t, err)

		// Create mock plugin executable that succeeds
		pluginPath := filepath.Join(pluginDir, "testplugin", "testplugin")
		err = os.MkdirAll(filepath.Dir(pluginPath), 0755)
		assert.NoError(t, err)

		mockPluginScript := `#!/bin/bash
echo "Plugin executed successfully"
exit 0
`
		err = os.WriteFile(pluginPath, []byte(mockPluginScript), 0755)
		assert.NoError(t, err)

		os.Args = []string{"aliyun", "testplugin", "test-command"}
		args := []string{"testplugin", "test-command"}

		err = command.main(ctx, args)
		assert.NoError(t, err)
		assert.Contains(t, stdout.String(), "Plugin executed successfully")
	})

	t.Run("Plugin binary not found after installation check", func(t *testing.T) {
		// Test case where plugin is in manifest but binary doesn't exist
		// This tests the (ok=false, err=nil) path from ExecutePlugin
		testPluginManifest := `{
			"plugins": {
				"missingplugin": {
					"name": "missingplugin",
					"version": "1.0.0",
					"path": "` + filepath.ToSlash(filepath.Join(pluginDir, "missingplugin")) + `",
					"command": "missing-cmd"
				}
			}
		}`
		err := os.WriteFile(manifestPath, []byte(testPluginManifest), 0644)
		assert.NoError(t, err)

		// Create directory but don't create the binary
		err = os.MkdirAll(filepath.Join(pluginDir, "missingplugin"), 0755)
		assert.NoError(t, err)

		os.Args = []string{"aliyun", "missingplugin", "missing-cmd"}
		args := []string{"missingplugin", "missing-cmd"}

		err = command.main(ctx, args)
		// Should get "plugin not found" error
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "failed to resolve plugin binary path")
		assert.Contains(t, err.Error(), "plugin")
		assert.Contains(t, err.Error(), "not found")
	})

	t.Run("Original help env keeps plugin help when no legacy product exists", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("shell script test skipped on Windows")
		}
		// Set environment variable
		originalEnv := os.Getenv("ALIBABA_CLOUD_ORIGINAL_PRODUCT_HELP")
		os.Setenv("ALIBABA_CLOUD_ORIGINAL_PRODUCT_HELP", "true")
		defer func() {
			if originalEnv == "" {
				os.Unsetenv("ALIBABA_CLOUD_ORIGINAL_PRODUCT_HELP")
			} else {
				os.Setenv("ALIBABA_CLOUD_ORIGINAL_PRODUCT_HELP", originalEnv)
			}
		}()

		// Create a plugin that exists
		testPluginManifest := `{
			"plugins": {
				"envtest": {
					"name": "envtest",
					"version": "1.0.0",
					"path": "` + filepath.Join(pluginDir, "envtest") + `",
					"command": "envtest"
				}
			}
		}`
		err := os.WriteFile(manifestPath, []byte(testPluginManifest), 0644)
		assert.NoError(t, err)

		// Create the plugin binary so it could be executed
		pluginPath := filepath.Join(pluginDir, "envtest", "envtest")
		err = os.MkdirAll(filepath.Dir(pluginPath), 0755)
		assert.NoError(t, err)

		mockPluginScript := `#!/bin/bash
echo "Plugin product help"
exit 0
`
		err = os.WriteFile(pluginPath, []byte(mockPluginScript), 0755)
		assert.NoError(t, err)

		// Test with single argument (product-level help scenario)
		os.Args = []string{"aliyun", "envtest"}
		args := []string{"envtest"}

		stdout.Reset()
		err = command.main(ctx, args)

		// There is no legacy product named envtest, so the installed plugin
		// remains the only valid product-help source.
		assert.NoError(t, err)
		assert.Contains(t, stdout.String(), "Plugin product help")

	})

	t.Run("detected agent injects AI env into plugin", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("shell script test skipped on Windows")
		}
		testPluginManifest := `{
			"plugins": {
				"aientv": {
					"name": "aientv",
					"version": "1.0.0",
					"path": "` + filepath.Join(pluginDir, "aientv") + `",
					"command": "aientv"
				}
			}
		}`
		err := os.WriteFile(manifestPath, []byte(testPluginManifest), 0644)
		assert.NoError(t, err)

		pluginPath := filepath.Join(pluginDir, "aientv", "aientv")
		err = os.MkdirAll(filepath.Dir(pluginPath), 0755)
		assert.NoError(t, err)
		err = os.WriteFile(pluginPath, []byte(`#!/bin/bash
echo "AI_MODE=${ALIBABA_CLOUD_CLI_AI_MODE}"
echo "AI_UA=${ALIBABA_CLOUD_CLI_AI_USER_AGENT}"
exit 0
`), 0755)
		assert.NoError(t, err)

		ctx.SetAgentName("codex")
		t.Cleanup(func() { ctx.SetAgentName("") })

		os.Args = []string{"aliyun", "aientv", "list"}
		stdout.Reset()
		err = command.main(ctx, []string{"aientv", "list"})
		assert.NoError(t, err)
		assert.Contains(t, stdout.String(), "AI_MODE=1")
		assert.Contains(t, stdout.String(), "AI_UA="+aimode.UserAgentEnabledMarker)
	})

	t.Run("no-cli-ai-mode wins over detected agent for plugin env", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("shell script test skipped on Windows")
		}
		testPluginManifest := `{
			"plugins": {
				"aientvoff": {
					"name": "aientvoff",
					"version": "1.0.0",
					"path": "` + filepath.Join(pluginDir, "aientvoff") + `",
					"command": "aientvoff"
				}
			}
		}`
		err := os.WriteFile(manifestPath, []byte(testPluginManifest), 0644)
		assert.NoError(t, err)

		pluginPath := filepath.Join(pluginDir, "aientvoff", "aientvoff")
		err = os.MkdirAll(filepath.Dir(pluginPath), 0755)
		assert.NoError(t, err)
		err = os.WriteFile(pluginPath, []byte(`#!/bin/bash
echo "AI_MODE=${ALIBABA_CLOUD_CLI_AI_MODE}"
echo "AI_UA=${ALIBABA_CLOUD_CLI_AI_USER_AGENT}"
exit 0
`), 0755)
		assert.NoError(t, err)

		ctx.SetAgentName("codex")
		CliNoAIModeFlag(ctx.Flags()).SetAssigned(true)
		t.Cleanup(func() {
			ctx.SetAgentName("")
			CliNoAIModeFlag(ctx.Flags()).SetAssigned(false)
		})

		os.Args = []string{"aliyun", "aientvoff", "list"}
		stdout.Reset()
		err = command.main(ctx, []string{"aientvoff", "list"})
		assert.NoError(t, err)
		assert.NotContains(t, stdout.String(), "AI_MODE=1")
		assert.NotContains(t, stdout.String(), aimode.UserAgentEnabledMarker)
	})

	t.Run("Kebab-case command triggers plugin execution", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("shell script test skipped on Windows")
		}
		// Verify that kebab-case in second argument triggers plugin execution
		testPluginManifest := `{
			"plugins": {
				"kebabtest": {
					"name": "kebabtest",
					"version": "1.0.0",
					"path": "` + filepath.Join(pluginDir, "kebabtest") + `",
					"command": "kebabtest"
				}
			}
		}`
		err := os.WriteFile(manifestPath, []byte(testPluginManifest), 0644)
		assert.NoError(t, err)

		pluginPath := filepath.Join(pluginDir, "kebabtest", "kebabtest")
		err = os.MkdirAll(filepath.Dir(pluginPath), 0755)
		assert.NoError(t, err)

		mockPluginScript := `#!/bin/bash
echo "Kebab-case command executed"
exit 0
`
		err = os.WriteFile(pluginPath, []byte(mockPluginScript), 0755)
		assert.NoError(t, err)

		os.Args = []string{"aliyun", "kebabtest", "list-resources"}
		args := []string{"kebabtest", "list-resources"}

		stdout.Reset()
		err = command.main(ctx, args)

		// Should execute plugin due to kebab-case in args[1]
		assert.NoError(t, err)
		assert.Contains(t, stdout.String(), "Kebab-case command executed")
	})
}

func TestSingleProductPluginExecution(t *testing.T) {
	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, stderr)
	profile := config.Profile{
		Language: "en",
		RegionId: "cn-hangzhou",
	}
	command := NewCommando(stdout, profile)

	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	command.InitWithCommand(cmd)
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)

	regionflag := config.NewRegionFlag()
	regionflag.SetAssigned(true)
	regionflag.SetValue("cn-hangzhou")
	ctx.Flags().Add(regionflag)
	accessKeyIDFlag := config.NewAccessKeyIdFlag()
	accessKeyIDFlag.SetAssigned(true)
	accessKeyIDFlag.SetValue("test-access-key-id")
	ctx.Flags().Add(accessKeyIDFlag)
	accessKeySecretFlag := config.NewAccessKeySecretFlag()
	accessKeySecretFlag.SetAssigned(true)
	accessKeySecretFlag.SetValue("test-access-key-secret")
	ctx.Flags().Add(accessKeySecretFlag)

	ctx.Command().Short = &i18n.Text{}

	originalArgs := os.Args
	defer func() {
		os.Args = originalArgs
	}()

	testHome := t.TempDir()
	cleanup := setTestHomeDir(t, testHome)
	defer cleanup()

	originalIgnoreProfile := os.Getenv("ALIBABA_CLOUD_IGNORE_PROFILE")
	os.Setenv("ALIBABA_CLOUD_IGNORE_PROFILE", "TRUE")
	defer func() {
		if originalIgnoreProfile == "" {
			os.Unsetenv("ALIBABA_CLOUD_IGNORE_PROFILE")
		} else {
			os.Setenv("ALIBABA_CLOUD_IGNORE_PROFILE", originalIgnoreProfile)
		}
	}()

	pluginDir := filepath.Join(testHome, ".aliyun", "plugins")
	manifestPath := filepath.Join(pluginDir, "manifest.json")
	err := os.MkdirAll(pluginDir, 0755)
	assert.NoError(t, err)
	refreshLocalManifest := func() {
		command.localLoaded = false
		command.localManifest = nil
		command.localManifestErr = nil
	}

	t.Run("Single arg - plugin installed and executes successfully", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("shell script test skipped on Windows")
		}
		// installed=true, ok=true, err=nil -> return nil
		testPluginManifest := `{
			"plugins": {
				"singletest": {
					"name": "singletest",
					"version": "1.0.0",
					"path": "` + filepath.Join(pluginDir, "singletest") + `",
					"command": "singletest"
				}
			}
		}`
		err := os.WriteFile(manifestPath, []byte(testPluginManifest), 0644)
		assert.NoError(t, err)

		pluginPath := filepath.Join(pluginDir, "singletest", "singletest")
		err = os.MkdirAll(filepath.Dir(pluginPath), 0755)
		assert.NoError(t, err)

		mockPluginScript := `#!/bin/bash
echo "Single product plugin executed"
exit 0
`
		err = os.WriteFile(pluginPath, []byte(mockPluginScript), 0755)
		assert.NoError(t, err)

		os.Args = []string{"aliyun", "singletest"}
		args := []string{"singletest"}
		refreshLocalManifest()

		stdout.Reset()
		err = command.main(ctx, args)

		assert.NoError(t, err)
		assert.Contains(t, stdout.String(), "Single product plugin executed")
	})

	t.Run("Single arg - plugin installed but binary not found", func(t *testing.T) {
		// installed=true, ok=false -> return error
		testPluginManifest := `{
			"plugins": {
				"missingbin": {
					"name": "missingbin",
					"version": "1.0.0",
					"path": "` + filepath.ToSlash(filepath.Join(pluginDir, "missingbin")) + `",
					"command": "missingbin"
				}
			}
		}`
		err := os.WriteFile(manifestPath, []byte(testPluginManifest), 0644)
		assert.NoError(t, err)

		// Create directory but don't create the binary
		err = os.MkdirAll(filepath.Join(pluginDir, "missingbin"), 0755)
		assert.NoError(t, err)

		os.Args = []string{"aliyun", "missingbin"}
		args := []string{"missingbin"}
		refreshLocalManifest()

		stdout.Reset()
		err = command.main(ctx, args)

		assert.Error(t, err)
		assert.Contains(t, err.Error(), "plugin")
		assert.Contains(t, err.Error(), "not found")
	})

	t.Run("Single arg - plugin not installed", func(t *testing.T) {
		// installed=false -> continue to normal flow
		testPluginManifest := `{
			"plugins": {}
		}`
		err := os.WriteFile(manifestPath, []byte(testPluginManifest), 0644)
		assert.NoError(t, err)

		os.Args = []string{"aliyun", "notinstalled"}
		args := []string{"notinstalled"}
		refreshLocalManifest()

		stdout.Reset()
		err = command.main(ctx, args)

		// Plugin not installed, should continue to normal product lookup
		assert.Error(t, err)
		assert.NotContains(t, err.Error(), "plugin notinstalled not found")
	})

	t.Run("Single arg - IsPluginInstalled returns error", func(t *testing.T) {
		// err != nil from IsPluginInstalled

		// Write invalid JSON to manifest
		err := os.WriteFile(manifestPath, []byte(`{invalid json`), 0644)
		assert.NoError(t, err)

		os.Args = []string{"aliyun", "testprod"}
		args := []string{"testprod"}
		refreshLocalManifest()

		stdout.Reset()
		err = command.main(ctx, args)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "failed to check plugin status")
	})

	t.Run("Single arg - original env keeps plugin when legacy help is unavailable", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("shell script test skipped on Windows")
		}
		originalEnv := os.Getenv("ALIBABA_CLOUD_ORIGINAL_PRODUCT_HELP")
		os.Setenv("ALIBABA_CLOUD_ORIGINAL_PRODUCT_HELP", "true")
		defer func() {
			if originalEnv == "" {
				os.Unsetenv("ALIBABA_CLOUD_ORIGINAL_PRODUCT_HELP")
			} else {
				os.Setenv("ALIBABA_CLOUD_ORIGINAL_PRODUCT_HELP", originalEnv)
			}
		}()

		testPluginManifest := `{
			"plugins": {
				"envskip": {
					"name": "envskip",
					"version": "1.0.0",
					"path": "` + filepath.Join(pluginDir, "envskip") + `",
					"command": "envskip"
				}
			}
		}`
		err := os.WriteFile(manifestPath, []byte(testPluginManifest), 0644)
		assert.NoError(t, err)

		pluginPath := filepath.Join(pluginDir, "envskip", "envskip")
		err = os.MkdirAll(filepath.Dir(pluginPath), 0755)
		assert.NoError(t, err)

		mockPluginScript := `#!/bin/bash
echo "Plugin-only product help"
exit 0
`
		err = os.WriteFile(pluginPath, []byte(mockPluginScript), 0755)
		assert.NoError(t, err)

		os.Args = []string{"aliyun", "envskip"}
		args := []string{"envskip"}
		refreshLocalManifest()

		stdout.Reset()
		err = command.main(ctx, args)

		assert.NoError(t, err)
		assert.Contains(t, stdout.String(), "Plugin-only product help")
	})
}

// TestAutoInstallPlugin tests the autoInstallPlugin function
func TestAutoInstallPlugin(t *testing.T) {
	t.Run("Install_fails_-_plugin_not_in_index", func(t *testing.T) {
		testHome := t.TempDir()
		cleanup := setTestHomeDir(t, testHome)
		defer cleanup()

		// Create minimal plugin infrastructure
		pluginDir := filepath.Join(testHome, ".aliyun", "plugins")
		os.MkdirAll(pluginDir, 0755)

		// Create empty manifest
		manifestPath := filepath.Join(pluginDir, "manifest.json")
		manifestJSON := `{"plugins":{}}`
		os.WriteFile(manifestPath, []byte(manifestJSON), 0644)

		stdout := new(bytes.Buffer)
		stderr := new(bytes.Buffer)
		ctx := cli.NewCommandContext(stdout, stderr)
		profile := config.Profile{
			Language: "en",
			RegionId: "cn-hangzhou",
		}
		command := NewCommando(stdout, profile)

		mgr, err := plugin.NewManager()
		assert.NoError(t, err)

		pluginName, err := command.autoInstallPlugin(ctx, mgr, "nonexistent-plugin", "some-command", false)

		assert.Error(t, err, "Should fail when plugin is not in index")
		assert.Empty(t, pluginName, "Plugin name should be empty on failure")
		assert.Contains(t, err.Error(), "failed to install plugin")

		// Verify stderr output
		stderrOutput := stderr.String()
		assert.Contains(t, stderrOutput, "Plugin 'nonexistent-plugin' is required for command 'some-command'")
		assert.Contains(t, stderrOutput, "Auto-installing plugin 'nonexistent-plugin'...")
		assert.NotContains(t, stderrOutput, "including pre-release versions", "Should not mention pre-release when enablePre=false")
	})

	t.Run("Install_fails_-_plugin_not_in_index_with_enablePre", func(t *testing.T) {
		testHome := t.TempDir()
		cleanup := setTestHomeDir(t, testHome)
		defer cleanup()

		pluginDir := filepath.Join(testHome, ".aliyun", "plugins")
		os.MkdirAll(pluginDir, 0755)

		manifestPath := filepath.Join(pluginDir, "manifest.json")
		manifestJSON := `{"plugins":{}}`
		os.WriteFile(manifestPath, []byte(manifestJSON), 0644)

		stdout := new(bytes.Buffer)
		stderr := new(bytes.Buffer)
		ctx := cli.NewCommandContext(stdout, stderr)
		profile := config.Profile{
			Language: "en",
			RegionId: "cn-hangzhou",
		}
		command := NewCommando(stdout, profile)

		mgr, err := plugin.NewManager()
		assert.NoError(t, err)

		pluginName, err := command.autoInstallPlugin(ctx, mgr, "nonexistent-plugin", "some-command", true)

		assert.Error(t, err, "Should fail when plugin is not in index")
		assert.Empty(t, pluginName, "Plugin name should be empty on failure")

		stderrOutput := stderr.String()
		assert.Contains(t, stderrOutput, "Plugin 'nonexistent-plugin' is required for command 'some-command'")
		assert.Contains(t, stderrOutput, "Auto-installing plugin 'nonexistent-plugin' (including pre-release versions)...")
	})

	t.Run("Output_format_verification", func(t *testing.T) {
		testHome := t.TempDir()
		cleanup := setTestHomeDir(t, testHome)
		defer cleanup()

		pluginDir := filepath.Join(testHome, ".aliyun", "plugins")
		os.MkdirAll(pluginDir, 0755)

		manifestPath := filepath.Join(pluginDir, "manifest.json")
		manifestJSON := `{"plugins":{}}`
		os.WriteFile(manifestPath, []byte(manifestJSON), 0644)

		stdout := new(bytes.Buffer)
		stderr := new(bytes.Buffer)
		ctx := cli.NewCommandContext(stdout, stderr)
		profile := config.Profile{
			Language: "en",
			RegionId: "cn-hangzhou",
		}
		command := NewCommando(stdout, profile)

		mgr, err := plugin.NewManager()
		assert.NoError(t, err)

		command.autoInstallPlugin(ctx, mgr, "test-plugin", "test-command", false)

		stderrOutput := stderr.String()
		assert.Contains(t, stderrOutput, "Plugin 'test-plugin' is required for command 'test-command' but not installed.")
		assert.Contains(t, stderrOutput, "Auto-installing plugin 'test-plugin'...")

		stderr.Reset()

		command.autoInstallPlugin(ctx, mgr, "test-plugin", "test-command", true)

		stderrOutput = stderr.String()
		assert.Contains(t, stderrOutput, "Plugin 'test-plugin' is required for command 'test-command' but not installed.")
		assert.Contains(t, stderrOutput, "Auto-installing plugin 'test-plugin' (including pre-release versions)...")
	})

	t.Run("Manager_creation_validation", func(t *testing.T) {
		testHome := t.TempDir()
		cleanup := setTestHomeDir(t, testHome)
		defer cleanup()

		pluginDir := filepath.Join(testHome, ".aliyun", "plugins")
		os.MkdirAll(pluginDir, 0755)

		stdout := new(bytes.Buffer)
		stderr := new(bytes.Buffer)
		ctx := cli.NewCommandContext(stdout, stderr)
		profile := config.Profile{
			Language: "en",
			RegionId: "cn-hangzhou",
		}
		command := NewCommando(stdout, profile)

		mgr, err := plugin.NewManager()
		assert.NoError(t, err)
		assert.NotNil(t, mgr, "Manager should be created successfully")

		_, err = command.autoInstallPlugin(ctx, mgr, "test-plugin", "test-command", false)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "failed to install plugin")
	})
}

func TestHandleInstallError(t *testing.T) {
	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, stderr)
	profile := config.Profile{
		Language: "en",
	}
	command := NewCommando(stdout, profile)

	t.Run("Stable version not available error", func(t *testing.T) {
		stderr.Reset()
		err := fmt.Errorf("no stable version available for plugin test-plugin")
		command.handleInstallError(ctx, err, "test-plugin", false)

		output := stderr.String()
		assert.Contains(t, output, "no stable version available for plugin test-plugin")
		assert.Contains(t, output, "Tip: This command may require a pre-release version")
		assert.Contains(t, output, "aliyun configure set --auto-plugin-install-enable-pre true")
		assert.Contains(t, output, "aliyun plugin install --names test-plugin --enable-pre")
	})

	t.Run("Stable version not available error with enablePre=true", func(t *testing.T) {
		stderr.Reset()
		err := fmt.Errorf("no stable version available for plugin test-plugin")
		command.handleInstallError(ctx, err, "test-plugin", true)

		output := stderr.String()
		assert.Empty(t, output, "Should not print tip when enablePre is already true")
	})

	t.Run("Other error", func(t *testing.T) {
		stderr.Reset()
		err := fmt.Errorf("some other error")
		command.handleInstallError(ctx, err, "test-plugin", false)

		output := stderr.String()
		assert.Empty(t, output, "Should not print tip for unrelated errors")
	})
}

func TestInteractiveInstallPlugin(t *testing.T) {
	testHome := t.TempDir()
	cleanup := setTestHomeDir(t, testHome)
	defer cleanup()

	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, stderr)
	profile := config.Profile{Language: "en"}
	command := NewCommando(stdout, profile)

	mgr, err := plugin.NewManager()
	assert.NoError(t, err)

	originalStdin := stdin
	defer func() { stdin = originalStdin }()

	t.Run("User accepts installation", func(t *testing.T) {
		stderr.Reset()
		stdin = strings.NewReader("y\n")
		// expect this to fail eventually because the plugin doesn't exist in index,
		// but we want to check if it processed the "y" correctly.
		pluginName, err := command.interactiveInstallPlugin(ctx, mgr, "test-plugin", "test-command", false)

		assert.Error(t, err)
		assert.Contains(t, err.Error(), "failed to install plugin 'test-plugin'")
		assert.Empty(t, pluginName)

		output := stderr.String()
		assert.Contains(t, output, "Do you want to install it? [Y/n]:")
		assert.Contains(t, output, "Installing plugin 'test-plugin'...")
	})

	t.Run("User cancels installation", func(t *testing.T) {
		stderr.Reset()
		stdin = strings.NewReader("n\n")
		pluginName, err := command.interactiveInstallPlugin(ctx, mgr, "test-plugin", "test-command", false)

		assert.NoError(t, err)
		assert.Empty(t, pluginName)

		output := stderr.String()
		assert.Contains(t, output, "Do you want to install it? [Y/n]:")
		assert.Contains(t, output, "Installation cancelled.")
	})

	t.Run("User accepts with 'yes'", func(t *testing.T) {
		stderr.Reset()
		stdin = strings.NewReader("YES\n")
		_, err := command.interactiveInstallPlugin(ctx, mgr, "test-plugin", "test-command", false)
		assert.Error(t, err) // Should proceed to install and fail
		assert.Contains(t, stderr.String(), "Installing plugin 'test-plugin'...")
	})

	t.Run("Default to yes on empty input", func(t *testing.T) {
		stderr.Reset()
		stdin = strings.NewReader("\n")
		_, err := command.interactiveInstallPlugin(ctx, mgr, "test-plugin", "test-command", false)
		assert.Error(t, err) // Should proceed to install and fail
		assert.Contains(t, stderr.String(), "Installing plugin 'test-plugin'...")
	})
}

// writeMinimalConfigJSON 在 testHome 里写入一份最小合法 config.json，让
// LoadProfileWithContext / profile.Validate 能正常通过，便于测试聚焦在 plugin
// 路径本身的行为（不让"region/mode 缺失"的校验错误把测试干扰掉）。
func writeMinimalConfigJSON(t *testing.T, testHome string) {
	t.Helper()
	dir := filepath.Join(testHome, ".aliyun")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	content := `{
  "current": "default",
  "profiles": [
    {
      "name": "default",
      "mode": "AK",
      "access_key_id": "test-ak",
      "access_key_secret": "test-sk",
      "region_id": "cn-hangzhou",
      "language": "en"
    }
  ]
}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(content), 0644); err != nil {
		t.Fatalf("write config.json: %v", err)
	}
}

// 构造一个带 --language flag 注册的 ctx，便于测试 setLangEnv 在不同 flag / profile 组合下选用哪个语言。
// 注意：ctx.EnterCommand 必须在 AddFlags 之前调用，否则 ctx.Flags() 返回的是命令级
// 子 FlagSet，root 上注册的 language flag 读不到。
func newCtxWithLangFlag(t *testing.T, langFlag string, flagAssigned bool) *cli.Context {
	t.Helper()
	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	ctx.EnterCommand(&cli.Command{})
	config.AddFlags(ctx.Flags())
	if flagAssigned {
		config.LanguageFlag(ctx.Flags()).SetAssigned(true)
		config.LanguageFlag(ctx.Flags()).SetValue(langFlag)
	}
	return ctx
}

func TestSetLangEnv(t *testing.T) {
	t.Run("nil ctx is noop", func(t *testing.T) {
		c := &Commando{}
		assert.NotPanics(t, func() { c.setLangEnv(nil) })
	})

	t.Run("--language flag wins over profile", func(t *testing.T) {
		ctx := newCtxWithLangFlag(t, "en", true)
		c := &Commando{}
		c.profile.Language = "zh" // profile 说 zh，flag 说 en
		c.setLangEnv(ctx)
		assert.Equal(t, "en_US.UTF-8", ctx.GetRuntimeEnvs()["LANG"])
	})

	t.Run("--language flag wins when profile empty", func(t *testing.T) {
		ctx := newCtxWithLangFlag(t, "en", true)
		c := &Commando{} // profile.Language == ""
		c.setLangEnv(ctx)
		assert.Equal(t, "en_US.UTF-8", ctx.GetRuntimeEnvs()["LANG"])
	})

	t.Run("--language flag zh", func(t *testing.T) {
		ctx := newCtxWithLangFlag(t, "zh", true)
		c := &Commando{}
		c.setLangEnv(ctx)
		assert.Equal(t, "zh_CN.UTF-8", ctx.GetRuntimeEnvs()["LANG"])
	})

	t.Run("falls back to profile when flag not assigned", func(t *testing.T) {
		ctx := newCtxWithLangFlag(t, "", false)
		c := &Commando{}
		c.profile.Language = "zh"
		c.setLangEnv(ctx)
		assert.Equal(t, "zh_CN.UTF-8", ctx.GetRuntimeEnvs()["LANG"])
	})

	t.Run("falls back to i18n.GetLanguage when both empty", func(t *testing.T) {
		prev := i18n.GetLanguage()
		t.Cleanup(func() { i18n.SetLanguage(prev) })
		i18n.SetLanguage("en")

		ctx := newCtxWithLangFlag(t, "", false)
		c := &Commando{} // profile.Language == ""
		c.setLangEnv(ctx)
		assert.Equal(t, "en_US.UTF-8", ctx.GetRuntimeEnvs()["LANG"])
	})

	t.Run("unknown language defaults to en_US.UTF-8", func(t *testing.T) {
		ctx := newCtxWithLangFlag(t, "fr", true)
		c := &Commando{}
		c.setLangEnv(ctx)
		assert.Equal(t, "en_US.UTF-8", ctx.GetRuntimeEnvs()["LANG"])
	})

	t.Run("preserves existing runtime envs", func(t *testing.T) {
		ctx := newCtxWithLangFlag(t, "en", true)
		ctx.SetRuntimeEnvs(map[string]string{"FOO": "bar"})
		c := &Commando{}
		c.setLangEnv(ctx)
		envs := ctx.GetRuntimeEnvs()
		assert.Equal(t, "en_US.UTF-8", envs["LANG"])
		assert.Equal(t, "bar", envs["FOO"], "existing entries must be kept")
	})
}

// writeSafetyPolicy writes a safety-policy.json under ~/.aliyun in testHome and
// makes sure no leftover env override is present, so the policy on disk is the
// one that actually takes effect during the test.
func writeSafetyPolicy(t *testing.T, testHome string, rules []safety.Rule) {
	t.Helper()

	for _, k := range []string{safety.EnvSafetyPolicyEnabled, safety.EnvSafetyPolicyRules} {
		prev, had := os.LookupEnv(k)
		os.Unsetenv(k)
		t.Cleanup(func() {
			if had {
				os.Setenv(k, prev)
			} else {
				os.Unsetenv(k)
			}
		})
	}

	dir := filepath.Join(testHome, ".aliyun")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	if err := safety.SavePolicy(dir, &safety.Policy{Enabled: true, Rules: rules}); err != nil {
		t.Fatalf("save safety policy: %v", err)
	}
}

// newSafetyCommandoTestCtx builds a ctx + commando wired with the standard
// flags so command.main can run end-to-end. Mirrors the setup used by other
// integration tests in this file.
func newSafetyCommandoTestCtx(t *testing.T) (*cli.Context, *Commando) {
	t.Helper()
	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(stdout, stderr)
	profile := config.Profile{
		Language:        "en",
		Mode:            "AK",
		AccessKeyId:     "test-ak",
		AccessKeySecret: "test-sk",
		RegionId:        "cn-hangzhou",
	}
	command := NewCommando(stdout, profile)

	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	command.InitWithCommand(cmd)
	AddFlags(cmd.Flags())
	config.AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	ctx.Command().Short = &i18n.Text{}
	return ctx, command
}

// TestMain_SafetyPolicyEnforcement guards every execution route: bundled
// baseline metadata, installed metadata plugins, Go plugins, 2-arg
// RPC/REST-by-ApiName and 3-arg REST-by-method/path. Each subtest writes a
// deny rule shaped exactly like what users type and asserts that command.main
// short-circuits with the canonical "blocked by safety policy" error before
// any actual API / plugin execution kicks in.
func TestMain_SafetyPolicyEnforcement(t *testing.T) {
	originalArgs := os.Args
	defer func() { os.Args = originalArgs }()

	t.Run("bundled baseline meta: kebab-case command is blocked", func(t *testing.T) {
		testHome := t.TempDir()
		cleanup := setTestHomeDir(t, testHome)
		defer cleanup()
		writeMinimalConfigJSON(t, testHome)
		writeSafetyPolicy(t, testHome, []safety.Rule{
			{Pattern: "ecs:describe-regions", Action: safety.ActionDeny},
		})

		ctx, command := newSafetyCommandoTestCtx(t)
		os.Args = []string{"aliyun", "ecs", "describe-regions"}

		err := command.main(ctx, []string{"ecs", "describe-regions"})
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "blocked by safety policy")
		assert.Contains(t, err.Error(), "ecs:describe-regions")
	})

	t.Run("installed meta plugin: kebab-case command is blocked", func(t *testing.T) {
		testHome := t.TempDir()
		cleanup := setTestHomeDir(t, testHome)
		defer cleanup()
		writeMinimalConfigJSON(t, testHome)
		writeSafetyPolicy(t, testHome, []safety.Rule{
			{Pattern: "metaonlytest:delete-widget", Action: safety.ActionDeny},
		})

		pluginDir := filepath.Join(testHome, ".aliyun", "plugins")
		pluginPath := filepath.Join(pluginDir, "aliyun-cli-metaonlytest")
		if err := os.MkdirAll(pluginPath, 0755); err != nil {
			t.Fatalf("mkdir plugin dir: %v", err)
		}
		manifest := fmt.Sprintf(`{
  "plugins": {
    "aliyun-cli-metaonlytest": {
      "name": "aliyun-cli-metaonlytest",
      "version": "1.0.0",
      "type": "meta",
      "productCode": "metaonlytest",
      "command": "metaonlytest",
      "path": %q
    }
  }
}`, pluginPath)
		if err := os.WriteFile(filepath.Join(pluginDir, "manifest.json"), []byte(manifest), 0644); err != nil {
			t.Fatalf("write manifest: %v", err)
		}

		ctx, command := newSafetyCommandoTestCtx(t)
		os.Args = []string{"aliyun", "metaonlytest", "delete-widget"}

		err := command.main(ctx, []string{"metaonlytest", "delete-widget"})
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "blocked by safety policy")
		assert.Contains(t, err.Error(), "metaonlytest:delete-widget")
	})

	t.Run("2-arg RPC: rule on ApiName blocks the call", func(t *testing.T) {
		testHome := t.TempDir()
		cleanup := setTestHomeDir(t, testHome)
		defer cleanup()
		writeMinimalConfigJSON(t, testHome)
		writeSafetyPolicy(t, testHome, []safety.Rule{
			{Pattern: "ecs:DeleteInstance", Action: safety.ActionDeny},
		})

		ctx, command := newSafetyCommandoTestCtx(t)
		os.Args = []string{"aliyun", "ecs", "DeleteInstance"}
		args := []string{"ecs", "DeleteInstance"}

		err := command.main(ctx, args)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "blocked by safety policy")
		assert.Contains(t, err.Error(), "ecs:DeleteInstance",
			"matched rule pattern should be reported back")
	})

	t.Run("2-arg ROA invoked by ApiName: rule on ApiName blocks the call", func(t *testing.T) {
		t.Skip("Skipping: sls product not available in canonical data")
		// Regression for the original bug: `aliyun sls ListProject` is
		// dispatched as REST GET / under the hood, but a rule keyed on the
		// ApiName the user actually typed must still match.
		testHome := t.TempDir()
		cleanup := setTestHomeDir(t, testHome)
		defer cleanup()
		writeMinimalConfigJSON(t, testHome)
		writeSafetyPolicy(t, testHome, []safety.Rule{
			{Pattern: "sls:ListProject", Action: safety.ActionDeny},
		})

		ctx, command := newSafetyCommandoTestCtx(t)
		os.Args = []string{"aliyun", "sls", "ListProject"}
		args := []string{"sls", "ListProject"}

		err := command.main(ctx, args)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "blocked by safety policy")
		assert.Contains(t, err.Error(), "sls:ListProject")
	})

	t.Run("3-arg REST: rule on METHOD/path blocks the call", func(t *testing.T) {
		t.Skip("Skipping: cs product not available in canonical data")
		testHome := t.TempDir()
		cleanup := setTestHomeDir(t, testHome)
		defer cleanup()
		writeMinimalConfigJSON(t, testHome)
		writeSafetyPolicy(t, testHome, []safety.Rule{
			{Pattern: "cs:DELETE/*", Action: safety.ActionDeny},
		})

		ctx, command := newSafetyCommandoTestCtx(t)
		ForceFlag(ctx.Flags()).SetAssigned(true) // skip metadata lookup for path
		os.Args = []string{"aliyun", "cs", "DELETE", "/clusters/abc"}
		args := []string{"cs", "DELETE", "/clusters/abc"}

		err := command.main(ctx, args)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "blocked by safety policy")
		assert.Contains(t, err.Error(), "cs:DELETE/*")
	})

	t.Run("plugin multi-segment: colon-joined rule blocks the call", func(t *testing.T) {
		testHome := t.TempDir()
		cleanup := setTestHomeDir(t, testHome)
		defer cleanup()
		writeMinimalConfigJSON(t, testHome)
		writeSafetyPolicy(t, testHome, []safety.Rule{
			{Pattern: "fc:function:create", Action: safety.ActionDeny},
		})

		// Pretend the plugin is installed so commando.main proceeds past the
		// "is plugin installed?" gate and reaches the safety check.
		pluginDir := filepath.Join(testHome, ".aliyun", "plugins")
		pluginPath := filepath.Join(pluginDir, "fc")
		if err := os.MkdirAll(pluginPath, 0755); err != nil {
			t.Fatalf("mkdir plugin dir: %v", err)
		}
		manifest := fmt.Sprintf(`{
  "plugins": {
    "fc": {
      "name": "fc",
      "version": "1.0.0",
      "path": %q
    }
  }
}`, pluginPath)
		if err := os.WriteFile(filepath.Join(pluginDir, "manifest.json"), []byte(manifest), 0644); err != nil {
			t.Fatalf("write manifest: %v", err)
		}

		ctx, command := newSafetyCommandoTestCtx(t)
		os.Args = []string{"aliyun", "fc", "function", "create"}
		args := []string{"fc", "function", "create"}

		err := command.main(ctx, args)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "blocked by safety policy")
		assert.Contains(t, err.Error(), "fc:function:create")
	})

	t.Run("plugin single-segment: rule on sub-command blocks the call", func(t *testing.T) {
		// Single-segment plugins (`aliyun fc create-function`) must keep
		// matching the historical `product:sub-command` form.
		testHome := t.TempDir()
		cleanup := setTestHomeDir(t, testHome)
		defer cleanup()
		writeMinimalConfigJSON(t, testHome)
		writeSafetyPolicy(t, testHome, []safety.Rule{
			{Pattern: "fc:create-function", Action: safety.ActionDeny},
		})

		pluginDir := filepath.Join(testHome, ".aliyun", "plugins")
		pluginPath := filepath.Join(pluginDir, "fc")
		if err := os.MkdirAll(pluginPath, 0755); err != nil {
			t.Fatalf("mkdir plugin dir: %v", err)
		}
		manifest := fmt.Sprintf(`{
  "plugins": {
    "fc": {
      "name": "fc",
      "version": "1.0.0",
      "path": %q
    }
  }
}`, pluginPath)
		if err := os.WriteFile(filepath.Join(pluginDir, "manifest.json"), []byte(manifest), 0644); err != nil {
			t.Fatalf("write manifest: %v", err)
		}

		ctx, command := newSafetyCommandoTestCtx(t)
		os.Args = []string{"aliyun", "fc", "create-function"}
		args := []string{"fc", "create-function"}

		err := command.main(ctx, args)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "blocked by safety policy")
		assert.Contains(t, err.Error(), "fc:create-function")
	})
}

// useNonInteractiveStdin swaps os.Stdin for a pipe so the safety confirm path
// deterministically takes its non-interactive branch and never blocks on a TTY.
func useNonInteractiveStdin(t *testing.T) {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	original := os.Stdin
	os.Stdin = reader
	t.Cleanup(func() {
		os.Stdin = original
		_ = reader.Close()
		_ = writer.Close()
	})
}

// TestMain_SafetyPolicyUnknownProductWithForce covers the --force path for
// products absent from local metadata: the policy key must keep the product
// name the user typed instead of the empty product.Code, while deny/confirm
// rules and the non-force product check stay unchanged.
func TestMain_SafetyPolicyUnknownProductWithForce(t *testing.T) {
	originalArgs := os.Args
	defer func() { os.Args = originalArgs }()

	newCtx := func(t *testing.T) (*cli.Context, *Commando, *bytes.Buffer) {
		t.Helper()
		stdout := new(bytes.Buffer)
		stderr := new(bytes.Buffer)
		ctx := cli.NewCommandContext(stdout, stderr)
		profile := config.Profile{
			Language:        "en",
			Mode:            "AK",
			AccessKeyId:     "test-ak",
			AccessKeySecret: "test-sk",
			RegionId:        "cn-hangzhou",
		}
		command := NewCommando(stdout, profile)
		cmd := &cli.Command{}
		cmd.EnableUnknownFlag = true
		command.InitWithCommand(cmd)
		AddFlags(cmd.Flags())
		config.AddFlags(cmd.Flags())
		ctx.EnterCommand(cmd)
		ctx.Command().Short = &i18n.Text{}
		return ctx, command, stdout
	}

	setupPolicy := func(t *testing.T, rules []safety.Rule) {
		t.Helper()
		testHome := t.TempDir()
		cleanup := setTestHomeDir(t, testHome)
		t.Cleanup(cleanup)
		writeMinimalConfigJSON(t, testHome)
		writeSafetyPolicy(t, testHome, rules)
	}

	assignForceDryRun := func(ctx *cli.Context) {
		ForceFlag(ctx.Flags()).SetAssigned(true)
		DryRunFlag(ctx.Flags()).SetAssigned(true)
		endpointFlag := config.EndpointFlag(ctx.Flags())
		endpointFlag.SetValue("cdt.aliyuncs.com")
		endpointFlag.SetAssigned(true)
		versionFlag := VersionFlag(ctx.Flags())
		versionFlag.SetValue("2021-08-13")
		versionFlag.SetAssigned(true)
	}

	t.Run("2-arg RPC: typed product name matches the specific allow", func(t *testing.T) {
		setupPolicy(t, []safety.Rule{
			{Pattern: "cdt:GetProductCdtUpgradeInfo", Action: safety.ActionAllow},
			{Pattern: "cdt:get-product-cdt-upgrade-info", Action: safety.ActionAllow},
			{Pattern: "*", Action: safety.ActionDeny},
		})

		ctx, command, stdout := newCtx(t)
		assignForceDryRun(ctx)
		args := []string{"cdt", "GetProductCdtUpgradeInfo"}
		os.Args = append([]string{"aliyun"}, args...)

		err := command.main(ctx, args)
		assert.NoError(t, err)
		assert.Contains(t, stdout.String(), "Skip invoke in dry-run mode")
		assert.Contains(t, stdout.String(), "GetProductCdtUpgradeInfo")
	})

	t.Run("3-arg REST: typed product name matches the specific allow", func(t *testing.T) {
		setupPolicy(t, []safety.Rule{
			{Pattern: "cdt:GET/upgrade-info", Action: safety.ActionAllow},
			{Pattern: "*", Action: safety.ActionDeny},
		})

		ctx, command, stdout := newCtx(t)
		assignForceDryRun(ctx)
		args := []string{"cdt", "GET", "/upgrade-info"}
		os.Args = append([]string{"aliyun"}, args...)

		err := command.main(ctx, args)
		assert.NoError(t, err)
		assert.Contains(t, stdout.String(), "Skip invoke in dry-run mode")
	})

	t.Run("3-arg REST: deny still blocks and reports the typed product name", func(t *testing.T) {
		setupPolicy(t, []safety.Rule{{Pattern: "*", Action: safety.ActionDeny}})

		ctx, command, _ := newCtx(t)
		assignForceDryRun(ctx)
		args := []string{"cdt", "GET", "/upgrade-info"}
		os.Args = append([]string{"aliyun"}, args...)

		err := command.main(ctx, args)
		if assert.Error(t, err) {
			assert.Contains(t, err.Error(), "blocked by safety policy")
			assert.Contains(t, err.Error(), "cdt GET /upgrade-info")
		}
	})

	t.Run("catch-all deny still blocks and reports the typed product name", func(t *testing.T) {
		setupPolicy(t, []safety.Rule{{Pattern: "*", Action: safety.ActionDeny}})

		ctx, command, _ := newCtx(t)
		assignForceDryRun(ctx)
		args := []string{"cdt", "GetProductCdtUpgradeInfo"}
		os.Args = append([]string{"aliyun"}, args...)

		err := command.main(ctx, args)
		if assert.Error(t, err) {
			assert.Contains(t, err.Error(), "blocked by safety policy")
			assert.Contains(t, err.Error(), "cdt GetProductCdtUpgradeInfo")
		}
	})

	t.Run("explicit deny on the typed product name still wins", func(t *testing.T) {
		setupPolicy(t, []safety.Rule{
			{Pattern: "cdt:GetProductCdtUpgradeInfo", Action: safety.ActionDeny},
		})

		ctx, command, _ := newCtx(t)
		assignForceDryRun(ctx)
		args := []string{"cdt", "GetProductCdtUpgradeInfo"}
		os.Args = append([]string{"aliyun"}, args...)

		err := command.main(ctx, args)
		if assert.Error(t, err) {
			assert.Contains(t, err.Error(), "blocked by safety policy")
			assert.Contains(t, err.Error(), "cdt:GetProductCdtUpgradeInfo")
		}
	})

	t.Run("confirm rule is not skipped by force alone", func(t *testing.T) {
		t.Setenv("ALIBABA_CLOUD_SAFETY_SKIP_CONFIRM", "")
		useNonInteractiveStdin(t)
		setupPolicy(t, []safety.Rule{
			{Pattern: "cdt:GetProductCdtUpgradeInfo", Action: safety.ActionConfirm},
			{Pattern: "*", Action: safety.ActionDeny},
		})

		ctx, command, _ := newCtx(t)
		assignForceDryRun(ctx)
		args := []string{"cdt", "GetProductCdtUpgradeInfo"}
		os.Args = append([]string{"aliyun"}, args...)

		err := command.main(ctx, args)
		if assert.Error(t, err) {
			assert.Contains(t, err.Error(), "Safety policy requires confirmation")
			assert.Contains(t, err.Error(), "cdt GetProductCdtUpgradeInfo")
		}
	})

	t.Run("yes confirms an unknown product under force", func(t *testing.T) {
		setupPolicy(t, []safety.Rule{
			{Pattern: "cdt:GetProductCdtUpgradeInfo", Action: safety.ActionConfirm},
			{Pattern: "*", Action: safety.ActionDeny},
		})

		ctx, command, stdout := newCtx(t)
		assignForceDryRun(ctx)
		YesFlag(ctx.Flags()).SetAssigned(true)
		args := []string{"cdt", "GetProductCdtUpgradeInfo"}
		os.Args = append([]string{"aliyun"}, args...)

		err := command.main(ctx, args)
		assert.NoError(t, err)
		assert.Contains(t, stdout.String(), "Skip invoke in dry-run mode")
	})

	t.Run("known product keeps the metadata code in the diagnostic", func(t *testing.T) {
		setupPolicy(t, []safety.Rule{{Pattern: "ecs:*", Action: safety.ActionDeny}})

		ctx, command, _ := newCtx(t)
		ForceFlag(ctx.Flags()).SetAssigned(true)
		DryRunFlag(ctx.Flags()).SetAssigned(true)
		args := []string{"ecs", "DescribeRegions"}
		os.Args = append([]string{"aliyun"}, args...)

		err := command.main(ctx, args)
		if assert.Error(t, err) {
			assert.Contains(t, err.Error(), "Ecs DescribeRegions")
			assert.Contains(t, err.Error(), "ecs:*")
		}
	})

	t.Run("without force an unknown product is still rejected", func(t *testing.T) {
		setupPolicy(t, []safety.Rule{
			{Pattern: "cdt:GetProductCdtUpgradeInfo", Action: safety.ActionAllow},
			{Pattern: "*", Action: safety.ActionDeny},
		})

		ctx, command, _ := newCtx(t)
		DryRunFlag(ctx.Flags()).SetAssigned(true)
		args := []string{"cdt", "GetProductCdtUpgradeInfo"}
		os.Args = append([]string{"aliyun"}, args...)

		err := command.main(ctx, args)
		var invalid *InvalidProductError
		if assert.ErrorAs(t, err, &invalid) {
			assert.Equal(t, "cdt", invalid.Code)
		}
	})
}

func TestMain_SafetyPolicyLoadFailureDoesNotFailOpen(t *testing.T) {
	originalArgs := os.Args
	defer func() { os.Args = originalArgs }()

	testHome := t.TempDir()
	cleanup := setTestHomeDir(t, testHome)
	defer cleanup()
	writeMinimalConfigJSON(t, testHome)
	dir := filepath.Join(testHome, ".aliyun")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, safety.SafetyPolicyFileName), 0755); err != nil {
		t.Fatalf("mkdir policy path: %v", err)
	}

	ctx, command := newSafetyCommandoTestCtx(t)
	os.Args = []string{"aliyun", "ecs", "DescribeRegions"}
	err := command.main(ctx, []string{"ecs", "DescribeRegions"})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "load safety policy failed")
	assert.NotContains(t, err.Error(), "blocked by safety policy")
}

func TestEstimateCostContextRequiresEstimateCost(t *testing.T) {
	// Isolate HOME so command.main never loads the developer's real profile
	// (a non-English profile language would pollute the global i18n state).
	testHome := t.TempDir()
	cleanup := setTestHomeDir(t, testHome)
	defer cleanup()
	writeMinimalConfigJSON(t, testHome)

	w := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	ctx := cli.NewCommandContext(w, stderr)
	profile := config.Profile{Mode: config.AK, AccessKeyId: "id", AccessKeySecret: "secret", RegionId: "cn-hangzhou"}
	command := NewCommando(w, profile)
	cmd := &cli.Command{}
	cmd.EnableUnknownFlag = true
	command.InitWithCommand(cmd)
	AddFlags(cmd.Flags())
	ctx.EnterCommand(cmd)
	ctx.Command().Short = &i18n.Text{}

	// context assigned but --estimate-cost NOT assigned → must fail loudly.
	f := EstimateCostContextFlag(ctx.Flags())
	f.SetAssigned(true)
	f.SetValues([]string{"EstimatedInternetTrafficOutGB=100"})

	err := command.main(ctx, []string{"ecs", "RunInstances"})
	assert.NotNil(t, err)
	assert.Contains(t, err.Error(), "--estimate-cost-context requires --estimate-cost")
	var invalidOptions *InvalidOptionCombinationError
	assert.ErrorAs(t, err, &invalidOptions)
	assert.ElementsMatch(t, []string{"--estimate-cost-context", "--estimate-cost"}, invalidOptions.Options)
}

func TestFormatResponseJSONCompactInAIMode(t *testing.T) {
	content := "{\n\t\"Zones\": {\n\t\t\"Zone\": [\"a\", \"b\"]\n\t},\n\t\"RequestId\": \"req-1\"\n}"

	c, ctx, _, _ := newTestCommandoForResponse(t, "0")
	_ = c
	out := formatResponseJSON(ctx, content)
	assert.Contains(t, out, "\n\t")
	assert.Contains(t, out, "\"RequestId\": \"req-1\"")

	_, ctx2, _, _ := newTestCommandoForResponse(t, "1")
	compact := formatResponseJSON(ctx2, content)
	assert.Equal(t, `{"Zones":{"Zone":["a","b"]},"RequestId":"req-1"}`, compact)

	assert.Equal(t, "plain text", formatResponseJSON(ctx2, "plain text"))
}

func newTestCommandoForResponse(t *testing.T, aimodeEnv string) (*Commando, *cli.Context, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	t.Setenv(aimode.EnvAIMode, aimodeEnv)
	c, stdout, stderr := newTestCommando()
	root := testMachineHelpRootCommand()
	AddFlags(root.Flags())
	ctx := cli.NewCommandContext(stdout, stderr)
	ctx.EnterCommand(root)
	return c, ctx, stdout, stderr
}

func TestApplyQueryFilterNumericRegressions(t *testing.T) {
	// F06: response numbers and expression literals must keep adjacent IDs
	// distinct above 2^53, including when filtering and ordering records.
	const response = `{"A":9007199254740992,"B":9007199254740993,"Items":[{"Id":9007199254740993,"Name":"B"},{"Id":9007199254740992,"Name":"A"}]}`
	for _, tc := range []struct {
		name, query, want string
	}{
		{"adjacent IDs differ", "A == B", "false"},
		{"inequality", "A != B", "true"},
		{"less than", "A < B", "true"},
		{"greater than", "B > A", "true"},
		{"literal does not round down", "A == `9007199254740993`", "false"},
		{"literal matches exact ID", "B == `9007199254740993`", "true"},
		{"filter exact ID", "Items[?Id == `9007199254740993`].Name", `["B"]`},
		{"filter greater IDs", "Items[?Id > `9007199254740992`].Name", `["B"]`},
		{"sorted IDs retain precision", "sort(Items[].Id)", "[9007199254740992,9007199254740993]"},
		{"largest record", "max_by(Items, &Id).Name", `"B"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkNumericQuery(t, response, tc.query, tc.want)
		})
	}
}

func TestApplyQueryFilterEmptyAverageRegression(t *testing.T) {
	// F07: a record without samples must not match a numeric condition.
	const response = `{"Items":[{"Name":"empty","Values":[]},{"Name":"match","Values":[90,110]},{"Name":"other","Values":[200]}]}`
	for _, tc := range []struct {
		name, query, want string
	}{
		{"empty average is null", "avg(`[]`)", "null"},
		{"empty average is not 100", "avg(`[]`) == `100`", "false"},
		{"reversed equality", "`100` == avg(`[]`)", "false"},
		{"empty average inequality", "avg(`[]`) != `100`", "true"},
		{"empty average equals null", "avg(`[]`) == `null`", "true"},
		{"less than null", "avg(`[]`) < `100`", "null"},
		{"less than or equal null", "avg(`[]`) <= `100`", "null"},
		{"greater than null", "avg(`[]`) > `100`", "null"},
		{"greater than or equal null", "avg(`[]`) >= `100`", "null"},
		{"filter excludes empty samples", "Items[?avg(Values) == `100`].Name", `["match"]`},
		{"filter includes only numeric averages", "Items[?avg(Values) >= `100`].Name", `["match","other"]`},
		{"find records without samples", "Items[?avg(Values) == `null`].Name", `["empty"]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkNumericQuery(t, response, tc.query, tc.want)
		})
	}
}

func checkNumericQuery(t *testing.T, response, query, want string) {
	t.Helper()
	ctx := cli.NewCommandContext(io.Discard, io.Discard)
	AddFlags(ctx.Flags())
	flag := QueryFlag(ctx.Flags())
	flag.SetAssigned(true)
	flag.SetValue(query)
	got, err := ApplyQueryFilter(ctx, response)
	if err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	if got != want {
		t.Fatalf("query %q: got %s, want %s", query, got, want)
	}
}
