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
	"bufio"
	"bytes"
	"errors"

	"github.com/alibabacloud-go/tea/dara"
	"github.com/aliyun/aliyun-cli/v3/canonicalmeta"
	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/cli/plugin"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/aliyun/aliyun-cli/v3/i18n"
	"github.com/aliyun/aliyun-cli/v3/internal/legacyapi"
	"github.com/aliyun/aliyun-cli/v3/meta"
	"github.com/aliyun/aliyun-cli/v3/openapi/runtimehost"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/aimode"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/headers"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/safety"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/telemetry"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/throttlingretry"
	"github.com/aliyun/aliyun-cli/v3/uahost"
	"github.com/aliyun/aliyun-cli/v3/util"
	"github.com/aliyun/aliyun-openapi-runtime/argparser"
	"github.com/aliyun/aliyun-openapi-runtime/endpoint"
	"github.com/aliyun/aliyun-openapi-runtime/engine"
	runtime "github.com/aliyun/aliyun-openapi-runtime/runtime"

	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"

	jmespath "github.com/jmespath/go-jmespath"
)

// main entrance of aliyun cli
type Commando struct {
	profile                 config.Profile
	library                 *Library
	pluginIndex             *plugin.Index
	pluginIndexErr          error // set when remote plugin index could not be loaded
	localManifest           *plugin.LocalManifest
	localManifestErr        error
	pluginLoaded            bool
	localLoaded             bool
	recoverySearchValidator RecoverySearchValidator
	rootCommandHelpSpecs    []RootCommandSpec
	rootFlagHelpSpecs       []RootFlagSpec
}

var hookdo = func(fn func() (*legacyapi.Response, error)) func() (*legacyapi.Response, error) {
	return fn
}

var runtimeTryDispatch = runtimehost.TryDispatch

var runtimeDispatch = runtimehost.Dispatch

var streamSSE = (*legacyapi.Client).StreamSSE

var installPluginForCommand = func(c *Commando, ctx *cli.Context, commandName, productCode string) (string, error) {
	return c.findAndInstallPlugin(ctx, commandName, productCode)
}

var agentErrorNormalizer = normalizeAgentError

var agentErrorNormalizerWithSearch = normalizeAgentErrorWithSearch

type externalPluginError struct {
	err error
}

func (e *externalPluginError) Error() string {
	return e.err.Error()
}

func (e *externalPluginError) Unwrap() error {
	return e.err
}

func NewCommando(w io.Writer, profile config.Profile) *Commando {
	r := &Commando{
		profile: profile,
	}
	r.library = NewLibrary(w, profile.Language) //TODO: load from local repository
	return r
}

// SetRecoverySearchValidator injects the host Help search validator used to
// prove that a proposed --help-search recovery command has at least one match.
// A nil validator always falls back to ordinary Help.
func (c *Commando) SetRecoverySearchValidator(validate RecoverySearchValidator) {
	c.recoverySearchValidator = validate
}

// SetRootHelpSpecs injects the explicit, locally registered root command and
// flag classification used by the offline command-tree document.
func (c *Commando) SetRootHelpSpecs(commands []RootCommandSpec, flags []RootFlagSpec) {
	c.rootCommandHelpSpecs = append([]RootCommandSpec(nil), commands...)
	c.rootFlagHelpSpecs = append([]RootFlagSpec(nil), flags...)
}

func (c *Commando) loadPlugins() {
	if c.pluginLoaded {
		return
	}
	c.pluginLoaded = true
	mgr, err := plugin.NewManager()
	if err != nil {
		c.pluginIndexErr = err
		return
	}
	// Remote index may fail offline; local manifest still loads for installed plugins.
	c.pluginIndex, c.pluginIndexErr = mgr.GetIndex()
	c.localManifest, _ = mgr.GetLocalManifest()
	c.localLoaded = true
}

// loadLocalPlugins reads only the on-disk manifest. Canonical Help paths use
// it to preserve installed-plugin ownership without making Help depend on the
// remote plugin index.
func (c *Commando) loadLocalPlugins() {
	if c.localLoaded || c.localManifest != nil {
		c.localLoaded = true
		return
	}
	c.localLoaded = true
	mgr, err := plugin.NewManager()
	if err != nil {
		c.localManifestErr = err
		return
	}
	c.localManifest, c.localManifestErr = mgr.GetLocalManifest()
}

func (c *Commando) printPluginIndexLoadFailureNote(ctx *cli.Context) {
	if c.pluginIndexErr == nil {
		return
	}
	cli.PrintfWithColor(ctx.Stderr(), cli.Yellow, "%s: %v\n",
		i18n.T("Note: Could not load the remote plugin catalog", "提示：未能加载远程插件目录").Text(),
		c.pluginIndexErr)
}

func (c *Commando) InitWithCommand(cmd *cli.Command) {
	cmd.Run = c.run
	cmd.Help = c.help
	cmd.AutoComplete = c.complete
	cmd.BeforeParseRoute = c.beforeParseHelpRoute
	cmd.CheckDetachedValue = c.checkLegacyDetachedValue
	cmd.BeforeExecute = func(ctx *cli.Context, args []string) {
		if c.isExtensionInvocation(args) {
			return
		}
		c.applyEffectiveAIModeForArgs(ctx, args)
	}
	cmd.NormalizeError = c.finishCommandRun
}

func (c *Commando) run(ctx *cli.Context, args []string) error {
	ctx.SetErrorNormalizationArgs(args)
	c.applyEffectiveAIMode(ctx)
	return c.main(ctx, args)
}

func (c *Commando) finishCommandRun(ctx *cli.Context, args []string, err error) (result error) {
	if err == nil {
		return nil
	}

	var pluginErr *externalPluginError
	if errors.As(err, &pluginErr) {
		return pluginErr.err
	}
	if c.isExtensionInvocation(args) {
		return err
	}

	// Credential-safe rendering in every mode: transport failures carry the
	// signed request URL (AccessKeyId/Signature in the query for the legacy
	// chain), which must never reach stderr, logs, or models. Sanitize before
	// the AI gate so non-AI output is protected too.
	err = sanitizeNetworkTransportError(err)
	err = suggestKebabProfileFlagCase(err, args)
	c.attachAPIImportance(err, args)

	enabled := c.applyEffectiveAIModeForArgs(ctx, args)
	defer func() {
		if agentErr, ok := result.(*cli.AgentError); enabled && ok {
			result = agentErr.WithSchemaVersion()
		}
	}()

	if !enabled && !explicitLocalErrorJSONRequested(ctx, err) {
		normalizationArgs := recoveryNormalizationArgs(ctx, args, false)
		context := newRecoveryContext(normalizationArgs)
		var legacyEndpoint *meta.InvalidEndpointError
		var runtimeEndpoint *runtime.EndpointNotResolvedError
		if errors.As(err, &legacyEndpoint) || errors.As(err, &runtimeEndpoint) {
			tip := fmt.Sprintf(
				"List available endpoints with `%s`, use a supported --region, or pass --endpoint <host> explicitly.", endpointDiagnosticsCommand(context))
			var originalTip cli.ErrorWithTip
			if errors.As(err, &originalTip) {
				return cli.NewErrorWithTip(err, "%s", tip)
			}
			// Adding guidance must not turn a plain error (exit 1) into an
			// ErrorWithTip (exit 3).
			return fmt.Errorf("%w\n\n%s", err, tip)
		}
		if isSectionHelpAllConflict(err) {
			if command := context.sectionSearchCommand("<keyword>"); command != "" {
				return &sectionHelpAllRecoveryError{cause: err, command: command}
			}
		}
		return err
	}
	normalizationArgs := recoveryNormalizationArgs(ctx, args, enabled)
	var queryError *engine.QueryFilterError
	if errors.As(err, &queryError) && rawHelpRequested(ctx.InvocationArgs()) {
		normalizationArgs = append(normalizationArgs, "--help")
	}
	if c.recoverySearchValidator != nil {
		return agentErrorNormalizerWithSearch(err, normalizationArgs, c.recoverySearchValidator)
	}
	if c.library != nil && c.library.helpRepo != nil {
		return agentErrorNormalizerWithSearch(err, normalizationArgs, func(request RecoverySearchRequest) bool {
			return c.validateRecoverySearch(ctx, request)
		})
	}
	return agentErrorNormalizer(err, normalizationArgs)
}

type kebabProfileFlagCaseError struct {
	cause   error
	product string
	command string
}

func (e *kebabProfileFlagCaseError) Error() string {
	return fmt.Sprintf("unknown flag --Profile, did you mean --profile? (run `aliyun %s %s --help` for accepted flags)",
		e.product, e.command)
}

func (e *kebabProfileFlagCaseError) Unwrap() error { return e.cause }

func (*kebabProfileFlagCaseError) AIRecoveryEligible()    {}
func (*kebabProfileFlagCaseError) LocalErrorCode() string { return "INVALID_FLAG" }

// suggestKebabProfileFlagCase preserves case-sensitive rejection while adding
// the one host-flag correction approved for kebab OpenAPI commands.
func suggestKebabProfileFlagCase(err error, args []string) error {
	if len(args) < 2 || commandStyle(args[1]) != "kebab" {
		return err
	}
	var unknown *argparser.UnknownFlagError
	if !errors.As(err, &unknown) || unknown.Flag != "Profile" {
		return err
	}
	if !containsString(unknown.Known, "profile") {
		unknown.Known = append(append([]string(nil), unknown.Known...), "profile")
	}
	return &kebabProfileFlagCaseError{cause: err, product: args[0], command: args[1]}
}

type sectionHelpAllRecoveryError struct {
	cause   error
	command string
}

func (e *sectionHelpAllRecoveryError) Error() string        { return e.cause.Error() }
func (e *sectionHelpAllRecoveryError) Unwrap() error        { return e.cause }
func (*sectionHelpAllRecoveryError) AIRecoveryEligible()    {}
func (*sectionHelpAllRecoveryError) LocalErrorCode() string { return "HELP_OPTION_ERROR" }

func (e *sectionHelpAllRecoveryError) GetTip(language string) string {
	message := "Search this Help:"
	if language == "zh" {
		message = "搜索当前 Help："
	}
	return message + "\n  " + helpHintTextCommand(e.command)
}

func isSectionHelpAllConflict(err error) bool {
	var runtimeConflict *engine.InvalidOptionCombinationError
	if errors.As(err, &runtimeConflict) {
		return containsString(runtimeConflict.Options, "--cli-section") && containsString(runtimeConflict.Options, "--help-all")
	}
	var hostConflict *InvalidOptionCombinationError
	return errors.As(err, &hostConflict) &&
		containsString(hostConflict.Options, "--cli-section") && containsString(hostConflict.Options, "--help-all")
}

// explicitLocalErrorJSONRequested reports whether the caller explicitly
// selected JSON output for a CLI-local error. --cli-output is orthogonal to
// Help, so this check belongs in the shared error-rendering gate rather than
// the Help router. Remote server, network, and credential errors retain their
// existing non-AI rendering.
func explicitLocalErrorJSONRequested(ctx *cli.Context, err error) bool {
	if ctx == nil || ctx.Flags() == nil || !cli.IsAIRecoveryEligible(err) {
		return false
	}
	flag := CliOutputFlag(ctx.Flags())
	if flag == nil || !flag.IsAssigned() {
		return false
	}
	value, _ := flag.GetValue()
	return strings.TrimSpace(value) == string(cli.HelpOutputJSON)
}

func (c *Commando) isExtensionInvocation(args []string) bool {
	if len(args) == 0 {
		return false
	}
	for _, spec := range c.rootCommandHelpSpecs {
		if spec.Group == RootGroupExtension && len(spec.Path) > 0 && spec.Path[0] == args[0] {
			return true
		}
	}
	return false
}

// adaptEngineUnknownCommand wraps the engine's UnknownCommandError into the
// host error type that carries suggestions, so kebab typos on engine-served
// products (baseline or installed meta plugin) get did-you-mean output in
// both human and AI modes. Other errors pass through unchanged.
func (c *Commando) adaptEngineUnknownCommand(err error) error {
	if err == nil {
		return nil
	}
	var unknown *engine.UnknownCommandError
	if !errors.As(err, &unknown) {
		return err
	}
	return &InvalidBaselineCommandError{
		Product:    unknown.Product,
		Command:    unknown.Command,
		Candidates: runtimehost.ProductCommands(unknown.Product),
		Err:        err,
	}
}

func (c *Commando) applyEffectiveAIMode(ctx *cli.Context) bool {
	return c.applyEffectiveAIModeForArgs(ctx, nil)
}

func (c *Commando) applyEffectiveAIModeForArgs(ctx *cli.Context, args []string) bool {
	cfg, loadErr := aimode.Load(config.GetConfigDir(ctx))
	if loadErr != nil {
		cfg = aimode.DefaultAiConfig()
	}
	forceOn, forceOff := CliAIOverridesForOpenAPI(ctx)
	for _, arg := range args {
		switch arg {
		case "--no-cli-ai-mode":
			forceOff = true
		case "--cli-ai-mode":
			forceOn = true
		}
	}
	enabled := aimode.EnabledForCommand(cfg, forceOn, forceOff)
	cli.SetNoColorOverride(enabled)
	return enabled
}

func recoveryNormalizationArgs(ctx *cli.Context, args []string, aiMode ...bool) []string {
	aiEnabled := len(aiMode) > 0 && aiMode[0]
	result := make([]string, 0, len(args)+2)
	for index := 0; index < len(args); index++ {
		arg := args[index]
		if arg != "--cli-ai-mode" && arg != "--no-cli-ai-mode" {
			if aiEnabled && arg == "--"+CliOutputFlagName {
				index++
				continue
			}
			if aiEnabled && strings.HasPrefix(arg, "--"+CliOutputFlagName+"=") {
				continue
			}
			result = append(result, arg)
		}
	}
	if ctx == nil || ctx.Flags() == nil {
		return result
	}
	if _, version := explicitVersion(result); version == "" {
		versionFlag := VersionFlag(ctx.Flags())
		if versionFlag != nil {
			version, assigned := versionFlag.GetValue()
			if assigned && strings.TrimSpace(version) != "" {
				flagName := "--version"
				pathOffset := 0
				if len(result) > 0 && result[0] == "help" {
					pathOffset = 1
				}
				if len(result) > pathOffset+1 && commandStyle(result[pathOffset+1]) == "kebab" {
					flagName = "--api-version"
				}
				result = append(result, flagName, version)
			}
		}
	}
	if _, present := recoveryOptionValue(result, "--"+CliHelpSectionFlagName); !present {
		if flag := CliHelpSectionFlag(ctx.Flags()); flag != nil && flag.IsAssigned() {
			value, _ := flag.GetValue()
			if value = strings.TrimSpace(value); value != "" {
				result = append(result, "--"+CliHelpSectionFlagName, value)
			}
		}
	}
	if !aiEnabled {
		if _, present := recoveryOptionValue(result, "--"+CliOutputFlagName); !present {
			if flag := CliOutputFlag(ctx.Flags()); flag != nil && flag.IsAssigned() {
				value, _ := flag.GetValue()
				if strings.TrimSpace(value) == string(cli.HelpOutputJSON) {
					result = append(result, "--"+CliOutputFlagName, string(cli.HelpOutputJSON))
				}
			}
		}
	}
	return result
}

func DetectInConfigureMode(flags *cli.FlagSet) bool {
	mode, modeExist := flags.GetValue(config.ModeFlagName)
	// Empty --mode is treated as unset so OverwriteWithFlags still runs
	// (env credentials / timeout / retry flags remain effective).
	if !modeExist || strings.TrimSpace(mode) == "" || config.Anonymous == config.NormalizeMode(mode) {
		return true
	}
	// if mode exist, check if other flags exist
	_, akExist := flags.GetValue(config.AccessKeyIdFlagName)
	if akExist {
		return true
	}
	_, skExist := flags.GetValue(config.AccessKeySecretFlagName)
	if skExist {
		return true
	}
	_, stsExist := flags.GetValue(config.StsTokenFlagName)
	if stsExist {
		return true
	}
	// RamRoleNameFlagName
	_, ramRoleNameExist := flags.GetValue(config.RamRoleNameFlagName)
	if ramRoleNameExist {
		return true
	}
	// RamRoleArnFlagName
	_, ramRoleArnExist := flags.GetValue(config.RamRoleArnFlagName)
	if ramRoleArnExist {
		return true
	}
	// RoleSessionNameFlagName
	_, roleSessionNameExist := flags.GetValue(config.RoleSessionNameFlagName)
	if roleSessionNameExist {
		return true
	}
	// PrivateKeyFlagName
	_, privateKeyExist := flags.GetValue(config.PrivateKeyFlagName)
	if privateKeyExist {
		return true
	}
	// KeyPairNameFlagName
	_, keyPairNameExist := flags.GetValue(config.KeyPairNameFlagName)
	if keyPairNameExist {
		return true
	}
	// OIDCProviderARNFlagName
	_, oidcProviderArnExist := flags.GetValue(config.OIDCProviderARNFlagName)
	if oidcProviderArnExist {
		return true
	}
	// OIDCTokenFlagName
	_, oidcTokenExist := flags.GetValue(config.OIDCTokenFlagName)
	if oidcTokenExist {
		return true
	}
	// OIDCTokenFileFlagName
	_, oidcTokenFileExist := flags.GetValue(config.OIDCTokenFileFlagName)
	if oidcTokenFileExist {
		return true
	}
	return false
}

var isInteractiveInput = func() bool {
	info, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

var stdin io.Reader = os.Stdin

func (c *Commando) main(ctx *cli.Context, args []string) error {
	// fmt.Println("commando main", args)
	if canonicalHelpOptionAssigned(ctx.Flags()) {
		return c.help(ctx, args)
	}

	// --estimate-cost needs a product + api to estimate against. Without an
	// early fail here, len(args) == 0 below would silently print usage and
	// exit 0 — users (and Agents) would see "nothing happened" and assume
	// the flag is broken or unknown. Fail loud with a concrete example.
	if EstimateCostFlag(ctx.Flags()).IsAssigned() && len(args) < 2 {
		return cli.NewErrorWithTip(
			fmt.Errorf("--estimate-cost requires a product and an API name"),
			"example: aliyun ecs RunInstances --version 2014-05-26 --RegionId cn-hangzhou ... --estimate-cost\n"+
				"        run `aliyun utils list-supported-pricing-apis` to see every API that supports cost estimation")
	}

	// --estimate-cost-context only makes sense alongside --estimate-cost (it
	// supplies PricingContext for the quote). Reject it standalone so a
	// forgotten --estimate-cost doesn't silently run the real API.
	if EstimateCostContextFlag(ctx.Flags()).IsAssigned() && !EstimateCostFlag(ctx.Flags()).IsAssigned() {
		return cli.NewErrorWithTip(
			&InvalidOptionCombinationError{
				Options: []string{"--estimate-cost-context", "--estimate-cost"},
				Err:     fmt.Errorf("--estimate-cost-context requires --estimate-cost"),
			},
			"add --estimate-cost, e.g. aliyun ecs RunInstances ... --estimate-cost --estimate-cost-context EstimatedInternetTrafficOutGB=100")
	}

	// --cli-input-json fills parameters of a product API call, so it needs the
	// product and API name. Fail loud instead of printing usage as if the flag
	// had been honoured.
	if CliInputJSONFlag(ctx.Flags()) != nil && CliInputJSONFlag(ctx.Flags()).IsAssigned() && len(args) < 2 {
		return cli.NewErrorWithTip(
			fmt.Errorf("--cli-input-json requires a product and an API name"),
			"example: aliyun ecs CreateDeploymentSet --cli-input-json create-deployment-set.json")
	}

	// aliyun
	if len(args) == 0 {
		return c.help(ctx, args)
	}

	// Strategy: Plugin Execution
	// If the second argument (API name) is all lowercase or version, use plugin.
	// Product-level help (one arg) is routed centrally by printProductUsage.

	// fmt.Println("args", args)
	// fmt.Println("os.Args", os.Args)
	if len(args) == 1 {
		return c.help(ctx, args)
	} else if len(args) > 1 {
		apiOrMethod := args[1]
		// Check if it's all lowercase (plugin format) and not an HTTP method
		upperMethod := strings.ToUpper(apiOrMethod)
		isHttpMethod := upperMethod == "GET" || upperMethod == "POST" || upperMethod == "PUT" || upperMethod == "DELETE"
		if strings.ToLower(apiOrMethod) == apiOrMethod && !isHttpMethod {
			// "version" is a local/plugin route, not a product API call here.
			if err := rejectCliInputJSONVersionRoute(ctx, apiOrMethod); err != nil {
				return err
			}
			// Extract plugin arguments from os.Args
			var pluginArgs []string
			cmdIndex := -1
			for i, arg := range os.Args {
				if arg == args[0] {
					cmdIndex = i
					break
				}
			}
			if cmdIndex != -1 && cmdIndex < len(os.Args) {
				pluginArgs = os.Args[cmdIndex:]
			} else {
				pluginArgs = args
			}

			// Kebab/engine and installed-plugin commands parse parameters
			// themselves; expand the file here so they never see the host flag.
			expandedArgs, expandErr := expandCliInputJSONArgv(ctx, pluginArgs)
			if expandErr != nil {
				return expandErr
			}
			pluginArgs = expandedArgs

			installed, pluginName, err := plugin.IsPluginInstalled(args[0])
			if err != nil {
				return fmt.Errorf("failed to check plugin status: %w", err)
			}

			// aliyun-openapi-runtime routing (does NOT absorb installed Go plugin processes). A product ships as exactly one form:
			//   - installed Go plugin   -> fall through to ExecutePlugin
			//   - installed meta plugin -> aliyun-openapi-runtime engine
			//   - not installed but the engine resolves it (baseline / user meta plugin) -> aliyun-openapi-runtime engine.
			//     Products marked distribution=="go" are abstained by the engine so they still reach auto-install.
			if installed {
				if handled, dispatchErr := c.dispatchInstalledMetaPlugin(ctx, args[0], apiOrMethod, pluginArgs); handled {
					return dispatchErr
				}
			} else {
				if validationErr := c.validateCanonicalRuntimeCommand(args, ctx); validationErr != nil {
					return validationErr
				}
				if handled, derr := runtimeTryDispatch(ctx, pluginArgs); handled {
					return c.adaptEngineUnknownCommand(derr)
				}
			}

			if !installed {
				ctx.SetInConfigureMode(DetectInConfigureMode(ctx.Flags()))
				// profile 加载 / 校验失败必须 fail-fast，不要 silent 吞错。否则会停留在main.go 启动时的默认 profile，--profile xxx 的语义丢失，用户毫无感知。
				profile, err := config.LoadProfileWithContext(ctx)
				if err != nil {
					return cli.NewErrorWithTip(&credentialConfigurationError{Err: err}, "Configuration failed, use `aliyun configure` to configure it")
				}
				c.profile = profile
				// 需要判断是否plugin auto install enabled, 且支持环境变量
				commandName := buildCommandName(args)
				// fmt.Println("commandName", commandName, pluginArgs)

				foundPluginName, err := installPluginForCommand(c, ctx, commandName, args[0])
				if err != nil {
					return err
				}
				if foundPluginName == "" {
					if runtimehost.HasProduct(args[0]) {
						return &InvalidBaselineCommandError{
							Product:    args[0],
							Command:    args[1],
							Candidates: runtimehost.ProductCommands(args[0]),
							Err:        c.invalidBaselineCommandError(args[0], args[1]),
						}
					}
					c.loadPlugins()
					if c.pluginIndex != nil {
						for _, pInfo := range c.pluginIndex.Plugins {
							if strings.EqualFold(pInfo.ProductCode, args[0]) {
								return fmt.Errorf("'%s' is not a valid built-in product.\nA plugin '%s' is available which supports this product.\nRun 'aliyun plugin install --name %s' to install it.", args[0], pInfo.Name, pInfo.Name)
							}
						}
					} else if c.pluginIndexErr != nil {
						c.printPluginIndexLoadFailureNote(ctx)
					}
					var plugins []plugin.PluginInfo
					if c.pluginIndex != nil {
						plugins = c.pluginIndex.Plugins
					}
					return &InvalidProductOrPluginError{Code: args[0], library: c.library, plugins: plugins}
				}
				pluginName = foundPluginName

				// Installation may have added a metadata-only plugin.
				// Re-evaluate its type in the same invocation instead of falling through to the Go-plugin executor, which would look for a non-existent binary.
				if handled, dispatchErr := c.dispatchInstalledMetaPlugin(ctx, args[0], apiOrMethod, pluginArgs); handled {
					return dispatchErr
				}
			}

			// The selected Go plugin may have been installed after telemetry
			// began. Record its current manifest before preparation or execution
			// can fail or forward a subprocess exit code.
			if local, lookupErr := plugin.LookupLocalPlugin(args[0]); lookupErr == nil {
				telemetry.SetPluginRoute(local)
				if local != nil {
					ctx.SetUpdateOwner("plugin-go", local.Name)
				}
			}

			// Prepare config related env for plugin
			// Only prepare credentials if it's NOT a version command AND NOT a help request
			// AND it has more than 2 arguments (product + api + more)
			isHelp := cli.HelpFlag(ctx.Flags()).IsAssigned() // this should not be true cause help is captured in parent level
			isVersion := (apiOrMethod == "version")
			if !isHelp && !isVersion && len(pluginArgs) >= 2 {
				ctx.SetInConfigureMode(DetectInConfigureMode(ctx.Flags()))
				// Plugins may opt out of host-side profile enforcement by setting `profileRequired: false` in their manifest.
				// When opted out, profile resolution is best-effort: we still try to load and forward the profile's env if it works,
				// but we never block the plugin on host-side credential failures — the plugin is expected to resolve auth itself.
				profileRequired := plugin.IsProfileRequiredForCommand(args[0])

				profile, profileErr := config.LoadProfileWithContext(ctx)

				var envs map[string]string
				deliveredFallback := false
				if profileErr == nil && profile.Name != "" {
					c.profile = profile
					var rtErr error
					envs, rtErr = c.profile.GetRuntimeEnv(ctx)
					if rtErr != nil {
						if profileRequired {
							return cli.NewErrorWithTip(&credentialConfigurationError{Err: rtErr},
								"profile %q: failed to resolve credentials", c.profile.Name)
						}
						envs = config.BuildBaselineEnv(ctx)
						deliveredFallback = true
					}
				} else {
					if profileRequired {
						if profileErr != nil {
							return cli.NewErrorWithTip(&credentialConfigurationError{Err: profileErr}, "Configuration failed, use `aliyun configure` to configure it")
						}
						return &credentialConfigurationError{Err: fmt.Errorf("profile not found, use `aliyun configure` to configure it")}
					}
					envs = config.BuildBaselineEnv(ctx)
					deliveredFallback = true
				}

				configDir := config.GetConfigDir(ctx)
				forceOn, forceOff := CliAIOverridesForOpenAPI(ctx)
				aimode.MergeUserAgentIntoPluginEnvs(configDir, envs, forceOn, forceOff)
				util.MergeAgentSegmentIntoPluginEnvs(envs)
				var uaContext string
				if deliveredFallback {
					// The fallback env carries no credentials and no profile
					// endpoint, so provenance must describe what was delivered.
					ep := "u"
					if envs["ALIBABA_CLOUD_ENDPOINT"] != "" {
						ep = "p"
					}
					uaContext = uahost.PluginContextJSONForDelivery(ctx, nil, ep)
				} else {
					uaContext = uahost.PluginContextJSON(ctx, &c.profile, nil)
				}
				if uaContext != "" {
					envs[uahost.PluginContextEnv] = uaContext
				}
				safety.MergeSafetyPolicyPathIntoEnvs(configDir, envs)
				throttlingretry.MergeIntoPluginEnvs(configDir, envs)
				headers.MergeIntoPluginEnvs(envs)
				ctx.SetRuntimeEnvs(envs)
			} else if isHelp || isVersion {
				c.setLangEnv(ctx)
			}

			// Safety policy check for plugin execution (before spawning plugin process).
			// Plugins can be N-level (e.g. `aliyun fc function create`), so the
			// command identifier joins every positional segment with ':' to stay
			// consistent with how `product:command` itself is separated:
			//   aliyun fc create-function       -> fc:create-function
			//   aliyun fc function create       -> fc:function:create
			//   aliyun fc invoke my-fn          -> fc:invoke:my-fn
			// Users can still match coarsely with wildcards like `fc:function:*` or `fc:function*`.
			if !isHelp && !isVersion {
				cmdName := strings.Join(args[1:], ":")
				if err := c.checkSafetyPolicy(ctx, args[0], cmdName, ""); err != nil {
					return err
				}
			}

			ok, err := plugin.ExecutePlugin(args[0], pluginArgs, ctx)
			if err != nil {
				return &externalPluginError{err: err}
			}
			if !ok {
				return fmt.Errorf("plugin %s not found", pluginName)
			}
			return nil
		}
	}

	if cli.HelpFlag(ctx.Flags()).IsAssigned() {
		return c.help(ctx, args)
	}

	// Merge --cli-input-json values into the legacy PascalCase route before any
	// canonical validation so required/unknown parameter checks see the final
	// set, exactly as if every parameter had been passed on the command line.
	if err := injectCliInputJSONParams(ctx); err != nil {
		return err
	}

	// Reject an unknown built-in API before profile resolution. This is a
	// local command-tree error and must not be masked by an unrelated missing
	// credential/region error. Installed and runtime plugins have already had
	// the opportunity to own the invocation above.
	telemetry.SetOpenAPILegacyRoute()
	if err := c.validateCanonicalAPICommand(args, ctx); err != nil {
		return err
	}

	// detect if in configure mode
	ctx.SetInConfigureMode(DetectInConfigureMode(ctx.Flags()))

	// update current `Profile` with flags
	var err error
	if clientDryRunAssigned(ctx) {
		c.profile, err = config.LoadProfileForDryRunWithContext(ctx)
	} else {
		c.profile, err = config.LoadProfileWithContext(ctx)
	}
	if err != nil {
		return cli.NewErrorWithTip(&credentialConfigurationError{Err: err}, "Configuration failed, use `aliyun configure` to configure it")
	}
	if !clientDryRunAssigned(ctx) {
		err = c.profile.Validate()
		if err != nil {
			return cli.NewErrorWithTip(&credentialConfigurationError{Err: err}, "Configuration failed, use `aliyun configure` to configure it.")
		}
	}
	i18n.SetLanguage(c.profile.Language)

	// process following commands:
	//   aliyun <productCode>
	//   aliyun <productCode> <method> --param1 value1
	//   aliyun <productCode> GET <path>
	productName := args[0]
	if len(args) == 2 {
		// rpc or restful call
		// aliyun <productCode> <method> --param1 value1
		product, _ := c.library.GetProduct(args[0])
		// explicitVersion is only set when the caller pinned a non-empty
		// --version; it lets the restful two-args branch resolve the API from
		// that version instead of the product default.
		explicitVersion := ""
		if product.Code != "" {
			if version, _ := ctx.Flags().Get("version").GetValue(); version != "" {
				explicitVersion = version
				if style, ok := c.library.GetStyle(productName, version); ok {
					product.ApiStyle = style
				} else {
					// A quote needs no style/method/path — only the triple.
					// Explicit versions the local metadata doesn't know
					// (Selectdb 2022-10-19, pai-dlc 2022-01-12, ...) can
					// still be estimated; the server rejects unknown triples.
					if EstimateCostFlag(ctx.Flags()).IsAssigned() {
						return c.processEstimateCostByTriple(ctx, &product, version, args[1])
					}
					return cli.NewErrorWithTip(fmt.Errorf("unchecked version %s", version),
						"Please contact the customer support to get more info about API version")
				}
			}
		}
		// Safety policy is keyed on what the user actually typed, so a rule like `sls:ListProject` matches `aliyun sls ListProject`
		// regardless of how the cli later dispatches it (REST GET /, RPC, etc.).
		// Known products keep their metadata code so the policy diagnostic is
		// unchanged; products absent from local metadata (--force only) fall back
		// to the typed name, which would otherwise lose the product segment.
		policyProduct := product.Code
		if policyProduct == "" {
			policyProduct = productName
		}
		if err := c.checkSafetyPolicy(ctx, policyProduct, args[1], ""); err != nil {
			return err
		}
		if product.ApiStyle == "restful" {
			force := ForceFlag(ctx.Flags()).IsAssigned()
			// `--version V --force` pins the call to version V. Resolving the
			// API from the product default would miss APIs that only exist in
			// V, or use a different method/path/parameter set.
			pinnedVersion := explicitVersion != "" && force
			apiVersion := product.Version
			if pinnedVersion {
				apiVersion = explicitVersion
			}
			// Pinned calls prefer the --version definition and only fall back to
			// the product-default definition when that default version is itself
			// RESTful; the request still goes out with the pinned version.
			api, _, found := c.library.SelectTwoArgsRestfulAPI(product.Code, args[1], apiVersion, pinnedVersion)
			// For restful products, the 2-arg form `aliyun <product> <ApiName>` requires a valid ApiName so we can resolve the underlying Method + PathPattern from metadata.
			// Otherwise we'd fall through with empty Method/PathPattern and surface the confusing "product 'xxx' need restful call" error from checkRestfulMethod.
			if !found {
				// The api name may be absent only from the LOCAL metadata —
				// a product with no api definitions at all (Tablestore) or
				// an api of the non-default version. A quote doesn't need
				// the metadata-resolved method/path, so estimate by triple
				// instead of failing; typos come back as PricingNotSupported.
				// Checked before --force: forcing cannot make the restful
				// invoker resolve a method/path the metadata doesn't have,
				// so the quote intent always wins here.
				if EstimateCostFlag(ctx.Flags()).IsAssigned() {
					return c.processEstimateCostByTriple(ctx, &product, apiVersion, args[1])
				}
				// Neither the pinned version nor a valid RESTful default fallback
				// defines the API, so never continue with an empty method/path.
				// Reuse InvalidApiError so the shared normalizer recognizes it in
				// AI and JSON modes. A local product copy carries the pinned
				// version and only that version's API candidates, so neither the
				// message nor the suggestions mix in default-version data; with
				// no candidates there is nothing to recommend.
				if pinnedVersion {
					pinnedProduct := product
					pinnedProduct.Version = apiVersion
					pinnedProduct.ApiNames = c.library.GetVersionAPINames(product.Code, apiVersion)
					return &InvalidApiError{Name: args[1], product: &pinnedProduct, Version: apiVersion}
				}
				if !force {
					return &InvalidApiError{Name: args[1], product: &product}
				}
			}
			ctx.Command().Name = args[1]
			// The top-level method may be a multi-value candidate list such as
			// "GET|POST"; resolve it to the single operation method before the
			// RESTful validator sees it.
			restfulMethod := ""
			if api != nil {
				var err error
				restfulMethod, err = resolveRESTfulAPIMethod(api)
				if err != nil {
					return cli.NewErrorWithTip(err,
						"Use `aliyun %s {GET|PUT|POST|DELETE|PATCH} <path> ...` to choose the HTTP method explicitly",
						product.GetLowerCode())
				}
			}
			if ShouldUseOpenapi(ctx, &product) {
				if api == nil {
					return &InvalidApiError{Name: args[1], product: &product}
				}
				c.CheckApiParamWithBuildInArgs(ctx, api)
				return c.processApiInvoke(ctx, &product, api, restfulMethod, api.PathPattern)
			}
			if api == nil {
				return c.processInvoke(ctx, productName, args[1], "")
			}
			c.CheckApiParamWithBuildInArgs(ctx, api)
			return c.processInvoke(ctx, productName, restfulMethod, api.PathPattern)
		} else {
			// RPC need check API parameters too
			api, found := c.library.GetApi(product.Code, product.Version, args[1])
			if ShouldUseOpenapi(ctx, &product) {
				if !found || api == nil {
					return &InvalidApiError{Name: args[1], product: &product}
				}
				ctx.Command().Name = args[1]
				c.CheckApiParamWithBuildInArgs(ctx, api)
				return c.processApiInvoke(ctx, &product, api, api.GetMethod(), api.PathPattern)
			}
			c.CheckApiParamWithBuildInArgs(ctx, api)
		}

		return c.processInvoke(ctx, productName, args[1], "")
	} else if len(args) == 3 {
		// restful call
		// aliyun <productCode> {GET|PUT|POST|DELETE|PATCH} <path> --
		product, _ := c.library.GetProduct(productName)
		api, find := c.library.GetApiByPath(product.Code, product.Version, args[1], args[2])
		force := ForceFlag(ctx.Flags()).IsAssigned()
		if !find && !force {
			// throw error, can not find api by path
			return cli.NewErrorWithTip(fmt.Errorf("can not find api by path %s", args[2]),
				"Please confirm if the API path exists")
		}
		if find {
			c.CheckApiParamWithBuildInArgs(ctx, api)
		}
		policyProduct := product.Code
		if policyProduct == "" {
			policyProduct = productName
		}
		if err := c.checkSafetyPolicy(ctx, policyProduct, args[1], args[2]); err != nil {
			return err
		}
		if ShouldUseOpenapi(ctx, &product) {
			if !find {
				return cli.NewErrorWithTip(fmt.Errorf("can not find api by path %s", args[2]),
					"Please confirm if the API path exists")
			}
			if args[2] == "/" {
				return cli.NewErrorWithTip(fmt.Errorf("too broad path: %s for method: %s, please use specific ApiName instead",
					args[2], args[1]), "Please confirm the API path")
			}
			if api == nil {
				return cli.NewErrorWithTip(fmt.Errorf("can not find api by path %s", args[2]),
					"Please confirm if the API path exists")
			}
			return c.processApiInvoke(ctx, &product, api, args[1], args[2])
		}
		return c.processInvoke(ctx, productName, args[1], args[2])
	} else {
		return cli.NewErrorWithTip(fmt.Errorf("too many arguments"),
			"Use `aliyun --help` to show usage")
	}
}

// dispatchInstalledMetaPlugin routes an installed metadata plugin through the in-process OpenAPI runtime.
// It returns handled=false for Go plugins so the caller can continue to the external binary execution path.
func (c *Commando) dispatchInstalledMetaPlugin(ctx *cli.Context, productCode, apiOrMethod string, pluginArgs []string) (bool, error) {
	local, lookupErr := plugin.LookupLocalPlugin(productCode)
	if lookupErr != nil || local == nil || !local.IsMeta() {
		return false, nil
	}
	telemetry.SetPluginRoute(local)
	ctx.SetUpdateOwner("plugin-meta", local.Name)
	if err := plugin.CheckPluginCliVersion(ctx, productCode); err != nil {
		return true, err
	}
	// Meta plugins have no executable in which to register the package-level version command. Read it from the installed manifest instead.
	if apiOrMethod == "version" {
		name, version, err := plugin.InstalledPluginPackageVersion(productCode)
		if err != nil {
			return true, err
		}
		telemetry.SetResolvedMetaCommand(productCode, apiOrMethod)
		cli.Printf(ctx.Stdout(), "%s %s\n", name, version)
		return true, nil
	}
	return true, c.adaptEngineUnknownCommand(runtimeDispatch(ctx, pluginArgs))
}

func (c *Commando) processApiInvoke(ctx *cli.Context, product *meta.Product, api *canonicalmeta.API, method string, path string) error {
	if product == nil {
		return fmt.Errorf("invalid product, please check product code")
	}

	apiContext, err := c.createHttpContext(ctx, product, api, method, path)
	if err != nil {
		return err
	}
	if err = validateLegacyDocRequired(ctx, api); err != nil {
		return err
	}
	if err = validateLegacyConstraints(ctx, api); err != nil {
		return err
	}
	err = apiContext.Prepare(ctx)
	if err != nil {
		return err
	}

	if CliDryRunFlag(ctx.Flags()).IsAssigned() {
		oc, ok := apiContext.(*OpenapiContext)
		if !ok {
			return fmt.Errorf("--cli-dry-run is only supported for OpenAPI invoke path")
		}
		return processCliDryRunOpenapi(ctx, oc)
	}

	if DryRunJsonFlag(ctx.Flags()).IsAssigned() {
		oc, ok := apiContext.(*OpenapiContext)
		if !ok {
			return fmt.Errorf("--cli-dry-run-json is only supported for OpenAPI invoke path")
		}
		return processCliDryRunOpenapiJson(ctx, oc)
	}

	// --estimate-cost: after Prepare the openapi request carries the fully
	// assembled query/body/path parameters — route them to the quote service
	// instead of invoking the target API (same interception contract as the
	// Invoker path in processInvoke).
	if EstimateCostFlag(ctx.Flags()).IsAssigned() {
		oc, ok := apiContext.(*OpenapiContext)
		if !ok {
			return cli.NewErrorWithTip(
				fmt.Errorf("--estimate-cost is not supported for product %s on this invoke path", product.Code),
				"cost estimation supports RPC, ROA(restful) and openapi-path products only")
		}
		return c.processEstimateCostOpenapi(ctx, oc)
	}

	// SSE APIs stream events instead of returning a single buffered response.
	if oc, ok := apiContext.(*OpenapiContext); ok && oc.IsSSE() {
		return hookHttpContextCall(func() error {
			return oc.CallSSE(ctx.Stdout())
		})()
	}

	err = hookHttpContextCall(apiContext.Call)()
	if err != nil {
		return err
	}
	out, err := hookHttpContextGetResponse(apiContext.GetResponse)()
	if err != nil {
		return err
	}
	if out == "" {
		return nil
	}

	// if `--quiet` assigned. do not print anything
	if QuietFlag(ctx.Flags()).IsAssigned() {
		return nil
	}

	if QueryFlag(ctx.Flags()).IsAssigned() {
		out, err = ApplyQueryFilter(ctx, out)
		if err != nil {
			return err
		}
	}

	if filter := GetOutputFilter(ctx); filter != nil {
		out, err = filter.FilterOutput(out)
		if err != nil {
			return err
		}
	}
	out = formatResponseJSON(ctx, out)
	cli.Println(ctx.Stdout(), out)
	return nil
}

// sseStreamingProducts lists products whose SSE APIs need the v3 signature and
// a non-buffered response while staying on their original channel: their SSE
// endpoints reject the legacy signature and the legacy transport buffers the
// whole body. Non-SSE APIs are unaffected.
var sseStreamingProducts = map[string]bool{
	"das": true,
}

// isStreamingSSEAPI reports whether api must be streamed with the v3 signature
// on the original channel.
func isStreamingSSEAPI(productCode string, api *canonicalmeta.API) bool {
	if api == nil || !strings.Contains(strings.ToUpper(api.Protocol), "SSE") {
		return false
	}
	return sseStreamingProducts[strings.ToLower(productCode)]
}

func (c *Commando) processInvoke(ctx *cli.Context, productCode string, apiOrMethod string, path string) error {
	useV4, err := c.profile.UseSignatureV4()
	if err != nil {
		return err
	}

	// create specific invoker
	invoker, err := c.createInvoker(ctx, productCode, apiOrMethod, path)
	if err != nil {
		return err
	}
	legacyAPI := legacyAPIForInvoker(invoker)
	if err = validateLegacyDocRequiredWithImplicit(ctx, legacyAPI, legacyImplicitDocRequiredArgs(invoker)); err != nil {
		return err
	}
	if err = validateLegacyConstraints(ctx, legacyAPI); err != nil {
		return err
	}
	err = invoker.Prepare(ctx)
	if err != nil {
		return err
	}

	if CliDryRunFlag(ctx.Flags()).IsAssigned() {
		return processCliDryRun(ctx, invoker)
	}

	if DryRunJsonFlag(ctx.Flags()).IsAssigned() {
		return processCliDryRunJson(ctx, invoker)
	}
	// --estimate-cost: terminal branch. Must come before --dryrun so we don't
	// hit TransToAcsRequest side effects on the way to a quote.
	if EstimateCostFlag(ctx.Flags()).IsAssigned() {
		return c.processEstimateCost(ctx, invoker)
	}
	if useV4 && legacyAPI != nil && strings.Contains(strings.ToUpper(legacyAPI.Protocol), "SSE") {
		return fmt.Errorf("SSE API does not support signature version v4")
	}
	// process --dryrun
	if DryRunFlag(ctx.Flags()).IsAssigned() {
		if err := invoker.getClient().Preview(invoker.getRequest()); err != nil {
			return err
		}
		cli.Printf(ctx.Stdout(), "Skip invoke in dry-run mode, request is:\n------------------------------------\n%s\n",
			invoker.getRequest().String())
		return nil
	}

	// SSE APIs that reject the legacy signature stream through this same
	// channel: identical preparation and parameters, v3-signed wire and a
	// non-buffered response.
	if isStreamingSSEAPI(invoker.getRequest().Product, legacyAPI) {
		quiet := QuietFlag(ctx.Flags()).IsAssigned()
		return streamSSE(invoker.getClient(), invoker.getRequest(), func(event *dara.SSEEvent) error {
			if quiet {
				return nil
			}
			data, ok := runtime.MarshalSSEEvent(event)
			if !ok {
				return nil
			}
			if _, err := fmt.Fprintln(ctx.Stdout(), string(data)); err != nil {
				return err
			}
			if f, ok := ctx.Stdout().(interface{ Flush() }); ok {
				f.Flush()
			}
			return nil
		})
	}

	// if invoke with helper
	out, err, ok := c.invokeWithHelper(invoker)

	// cli.Printf("invoker %v %v \n", invoker, reflect.TypeOf(invoker))
	if ok {
		if err != nil { // call with helper failed
			return err
		}
	} else {
		resp, err := hookdo(invoker.Call)()
		if err != nil {
			// Preserve the legacy raw-response fallback, including its exit
			// semantics. A missing response must never be dereferenced.
			if resp == nil || !strings.Contains(strings.ToLower(err.Error()), "unmarshal") {
				return err
			}
		}
		out = resp.GetHttpContentString()
	}

	// if `--quiet` assigned. do not print anything
	if QuietFlag(ctx.Flags()).IsAssigned() {
		return nil
	}

	if QueryFlag(ctx.Flags()).IsAssigned() {
		out, err = ApplyQueryFilter(ctx, out)
		if err != nil {
			return err
		}
	}

	// process `--output ...`
	if filter := GetOutputFilter(ctx); filter != nil {
		out, err = filter.FilterOutput(out)
		if err != nil {
			return err
		}
	}

	out = formatResponseJSON(ctx, out)

	cli.Println(ctx.Stdout(), out)
	return nil
}

// formatResponseJSON normalizes response output for printing: AI mode gets a
// compact encoding (server key order preserved), every other mode keeps the
// pretty-printed, key-sorted form.
func formatResponseJSON(ctx *cli.Context, content string) string {
	if !legacyAIModeEnabled(ctx) {
		return sortJSON(content)
	}
	if !json.Valid([]byte(content)) {
		return content
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, []byte(content)); err != nil {
		return content
	}
	return buf.String()
}

func sortJSON(content string) string {
	var v interface{}
	dec := json.NewDecoder(bytes.NewReader([]byte(content)))
	dec.UseNumber()
	err := dec.Decode(&v)
	if err != nil {
		return content
	}
	buf := new(bytes.Buffer)
	encoder := json.NewEncoder(buf)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "\t")
	err = encoder.Encode(v)
	if err != nil {
		return content
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

type dryRunInvokeMeta struct {
	Product  string `json:"product"`
	Version  string `json:"version"`
	API      string `json:"api"`
	Region   string `json:"region,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`
}

func effectiveDryRunRegion(ctx *cli.Context, profile *config.Profile) string {
	if ctx != nil && ctx.Flags() != nil {
		if v, ok := config.RegionFlag(ctx.Flags()).GetValue(); ok && v != "" {
			return v
		}
		if v, ok := config.RegionIdFlag(ctx.Flags()).GetValue(); ok && v != "" {
			return v
		}
	}
	if profile != nil {
		return profile.RegionId
	}
	return ""
}

func dryRunOpenapiEndpoint(ctx *cli.Context, o *OpenapiContext) (resolved string) {
	defer func() { resolved = endpoint.WithSuffix(resolved) }()
	h := o.HttpContext
	if h.openapiRequest != nil && h.openapiRequest.EndpointOverride != nil {
		if v := *h.openapiRequest.EndpointOverride; v != "" {
			return v
		}
	}
	if h.profile != nil && h.profile.Endpoint != "" {
		return h.profile.Endpoint
	}
	if h.product != nil && strings.ToLower(h.product.Code) == "sls" {
		rid := effectiveDryRunRegion(ctx, h.profile)
		if rid != "" {
			return rid + ".log.aliyuncs.com"
		}
	}
	if h.product != nil {
		region := effectiveDryRunRegion(ctx, h.profile)
		endpointType := ""
		if h.profile != nil {
			endpointType = h.profile.EndpointType
		}
		if endpoint, err := h.product.GetEndpointWithType(region, endpointType); err == nil {
			return endpoint
		}
	}
	return ""
}

func buildDryRunOpenapiMeta(ctx *cli.Context, o *OpenapiContext) dryRunInvokeMeta {
	region := effectiveDryRunRegion(ctx, o.profile)
	return dryRunInvokeMeta{
		Product:  o.product.Code,
		Version:  o.product.Version,
		API:      o.api.Name,
		Region:   region,
		Endpoint: dryRunOpenapiEndpoint(ctx, o),
	}
}

func marshalDryRunOpenapiMeta(ctx *cli.Context, o *OpenapiContext) (string, error) {
	b, err := json.Marshal(buildDryRunOpenapiMeta(ctx, o))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func dryRunRestfulAPIByPath(library *Library, productCode, version, method, path string) string {
	fallback := strings.TrimSpace(method + " " + path)
	if library == nil || productCode == "" || method == "" || path == "" {
		return fallback
	}
	api, ok := library.GetApiByPath(productCode, version, method, path)
	if ok && api.Name != "" {
		return api.Name
	}
	return fallback
}

func buildDryRunInvokeMeta(library *Library, inv Invoker) dryRunInvokeMeta {
	req := inv.getRequest()
	out := dryRunInvokeMeta{
		Product:  req.Product,
		Version:  req.Version,
		Region:   req.RegionId,
		API:      req.ApiName,
		Endpoint: req.Domain,
	}
	if out.API != "" {
		return out
	}
	if r, ok := inv.(*RestfulInvoker); ok {
		if r.api != nil {
			out.API = r.api.Name
		} else {
			out.API = dryRunRestfulAPIByPath(library, req.Product, req.Version, r.method, r.path)
		}
	}
	return out
}

func marshalDryRunInvokeMeta(library *Library, inv Invoker) (string, error) {
	b, err := json.Marshal(buildDryRunInvokeMeta(library, inv))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// invoke with helper
func (c *Commando) invokeWithHelper(invoker Invoker) (resp string, err error, ok bool) {
	if pager := GetPager(); pager != nil {
		// cli.Printf("call with pager")
		resp, err = pager.CallWith(invoker)
		ok = true
		return
	}

	if waiter := GetWaiter(); waiter != nil {
		// cli.Printf("call with waiter")
		resp, err = waiter.CallWith(invoker)
		ok = true
		return
	}

	ok = false
	return
}

// create invoker for specific case
// rpc: RpcInvoker, ForceRpcInvoker
// restful: RestfulInvoker
func (c *Commando) createInvoker(ctx *cli.Context, productCode string, apiOrMethod string, path string) (Invoker, error) {
	force := ForceFlag(ctx.Flags()).IsAssigned()
	basicInvoker := NewBasicInvoker(&c.profile)

	//
	// get product info
	if product, ok := c.library.GetProduct(productCode); ok {
		err := basicInvoker.Init(ctx, &product)
		if err != nil {
			return nil, err
		}
		if force {
			if version, _ := ctx.Flags().Get("version").GetValue(); version != "" {
				if style, ok := c.library.GetStyle(productCode, version); ok {
					product.ApiStyle = style
				} else {
					// 没有在 versions.json 中配置的版本可以通过 --style 自行指定
					style, _ := ctx.Flags().Get("style").GetValue()
					if style == "" {
						return nil, cli.NewErrorWithTip(fmt.Errorf("uncheked version %s", version),
							"Please use --style to specify API style, rpc or restful.")
					}
					product.ApiStyle = style
				}
			}
		}

		if strings.ToLower(product.ApiStyle) == "rpc" {
			//
			// Rpc call
			if path != "" {
				return nil, cli.NewErrorWithTip(&InvalidArgumentError{
					FieldPath: path,
					Err:       fmt.Errorf("invalid argument %s", path),
				},
					"Use `aliyun help %s` see more information.", product.GetLowerCode())
			}
			if force || basicInvoker.request.Version != product.Version {
				metaAPI := c.library.GetCanonicalApi(product.Code, basicInvoker.request.Version, apiOrMethod)
				if metaAPI != nil {
					basicInvoker.SetMetadataSource("b")
				}
				basicInvoker.applyMetadataTimeout(metaAPI)
			}
			if force {
				return &ForceRpcInvoker{
					basicInvoker,
					apiOrMethod,
				}, nil
			}
			if api := c.library.GetCanonicalApi(product.Code, product.Version, apiOrMethod); api != nil {
				basicInvoker.SetMetadataSource("b")
				return &RpcInvoker{
					basicInvoker,
					api,
				}, nil
			}
			c.loadPlugins()
			if c.localManifest != nil {
				pluginName := "aliyun-cli-" + strings.ToLower(product.Code)
				localPlugin, isInstalled := c.localManifest.Plugins[pluginName]
				if isInstalled {
					return nil, &InvalidUnifiedApiError{Name: apiOrMethod, product: &product, lPlugin: localPlugin}
				}
			}
			return nil, &InvalidApiError{Name: apiOrMethod, product: &product}
		}

		//
		// Restful Call
		// aliyun cs GET /clusters
		// aliyun cs /clusters --roa GET
		ok, method, path, err := checkRestfulMethod(ctx, apiOrMethod, path)
		if err != nil {
			return nil, err
		}

		if !ok {
			return nil, cli.NewErrorWithTip(fmt.Errorf("product '%s' need restful call", product.GetLowerCode()),
				"Use `aliyun %s {GET|PUT|POST|DELETE|PATCH} <path> ...`", product.GetLowerCode())
		}

		// Resolve the canonical parameter definition with the same selection rule
		// the two-args RESTful entry used, so method/path and parameters always
		// come from one version. Pinned calls prefer the --version definition and
		// fall back to the product-default definition only when that default is
		// RESTful. Only the two-args form sets ctx.Command().Name to the APIName;
		// the three-args `{METHOD} {path}` form keeps the root command name
		// ("aliyun"), so its lookup misses and its actual call behavior stays
		// unchanged.
		apiVersion := product.Version
		pinned := false
		if force {
			if version, _ := ctx.Flags().Get("version").GetValue(); version != "" {
				apiVersion = version
				pinned = true
			}
		}
		api, _, _ := c.library.SelectTwoArgsRestfulAPI(product.Code, ctx.Command().Name, apiVersion, pinned)
		if api != nil {
			basicInvoker.SetMetadataSource("b")
		}
		return &RestfulInvoker{
			basicInvoker,
			method,
			path,
			force,
			api,
		}, nil
	} else {
		if !force {
			return nil, &InvalidProductError{Code: productCode, library: c.library}
		}

		//
		// force call on unknown product, use temporary product info
		product = meta.Product{
			Code: productCode,
		}
		err := basicInvoker.Init(ctx, &product)
		if err != nil {
			return nil, err
		}

		//
		// Restful Call
		// aliyun cs GET /clusters
		// aliyun cs /clusters --roa GET
		ok, method, path, err := checkRestfulMethod(ctx, apiOrMethod, path)
		if err != nil {
			return nil, err
		}
		if ok {
			return &RestfulInvoker{
				basicInvoker,
				method,
				path,
				force,
				nil,
			}, nil
		}
		return &ForceRpcInvoker{
			basicInvoker,
			apiOrMethod,
		}, nil
	}
}

func ApplyQueryFilter(ctx *cli.Context, output string) (string, error) {
	queryExpr, ok := QueryFlag(ctx.Flags()).GetValue()
	if !ok || queryExpr == "" {
		return output, nil
	}

	if output == "" {
		return output, nil
	}

	var v interface{}
	decoder := json.NewDecoder(bytes.NewBufferString(output))
	decoder.UseNumber()
	err := decoder.Decode(&v)
	if err != nil {
		return output, fmt.Errorf("failed to parse JSON response: %w", err)
	}

	result, err := jmespath.Search(queryExpr, v)
	if err != nil {
		return output, &engine.QueryFilterError{Expr: queryExpr, Err: err}
	}

	resultBytes, err := json.Marshal(result)
	if err != nil {
		return output, fmt.Errorf("failed to marshal query result: %w", err)
	}

	return string(resultBytes), nil
}

// openapi context
func (c *Commando) createHttpContext(ctx *cli.Context, product *meta.Product, api *canonicalmeta.API, method string, path string) (HttpInvoker, error) {
	if product == nil {
		return nil, fmt.Errorf("invalid product, please check product code")
	}

	force := ForceFlag(ctx.Flags()).IsAssigned()
	if force {
		if version, _ := ctx.Flags().Get("version").GetValue(); version != "" {
			if style, ok := c.library.GetStyle(product.Code, version); ok {
				product.ApiStyle = style
			} else {
				// 没有在 versions.json 中配置的版本可以通过 --style 自行指定
				style, _ := ctx.Flags().Get("style").GetValue()
				if style == "" {
					return nil, cli.NewErrorWithTip(fmt.Errorf("unchecked version %s", version),
						"Please use --style to specify API style, rpc or restful.")
				}
				product.ApiStyle = style
			}
		}
	}

	// Validate routing before building the client: an unsupported product must
	// report the style/product error, not an endpoint-resolution failure that
	// only the routed channel would ever hit.
	if !ShouldUseOpenapi(ctx, product) {
		return nil, cli.NewErrorWithTip(fmt.Errorf("unchecked api style: %s or product: %s", product.ApiStyle, product.Code),
			"Unsupported api style or product")
	}

	apiContext := NewHttpContext(&c.profile)
	if err := apiContext.Init(ctx, product); err != nil {
		return nil, err
	}

	// RPC style: the darabonba channel uses params.Pathname directly, so no
	// restful method/path validation is needed. Default the pathname to "/"
	// when the API declares no explicit path (the common RPC case).
	if strings.ToLower(product.ApiStyle) == "rpc" {
		if path == "" {
			path = "/"
		}
		if method == "" {
			method = "POST"
		}
		return &OpenapiContext{HttpContext: apiContext, method: method, path: path, api: api}, nil
	}

	// RESTful style: validate method and path
	ok, method, path, err := checkRestfulMethod(ctx, method, path)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, cli.NewErrorWithTip(fmt.Errorf("product '%s' need proper restful call with ApiName or {GET|PUT|POST|DELETE|PATCH} <path>",
			product.GetLowerCode()),
			"Use `aliyun %s <ApiName> ...` or `aliyun %s {GET|PUT|POST|DELETE|PATCH} <path> ...`",
			product.GetLowerCode(),
			product.GetLowerCode())
	}
	return &OpenapiContext{HttpContext: apiContext, method: method, path: path, api: api}, nil
}

func (c *Commando) help(ctx *cli.Context, args []string) error {
	ctx.SetErrorNormalizationArgs(args)
	raw := ctx.InvocationArgs()
	if len(raw) == 0 {
		raw = append(append([]string(nil), args...), "--help")
	}
	if delegated, err := c.delegateInstalledPluginHelp(ctx, raw); delegated {
		return err
	}
	positionals := rawHelpPositionals(raw)
	hostCommand := len(positionals) > 0 && ctx.Command() != nil && ctx.Command().GetSubCommand(positionals[0]) != nil
	if !hostCommand && runtimeHelpCandidate(positionals) {
		if handled, err := runtimeTryHelp(ctx, raw); handled {
			return err
		}
	}
	aiMode := c.applyEffectiveAIModeForArgs(ctx, raw)
	target, _, err := c.resolveParsedHelpTarget(ctx, args)
	if err != nil {
		return err
	}
	return c.renderHostHelpTarget(ctx, target, aiMode)
}

// legacyHelp retains the pre-V2 implementation for focused compatibility
// tests while every public host entry is routed through help above.
func (c *Commando) legacyHelp(ctx *cli.Context, args []string) error {
	ctx.SetErrorNormalizationArgs(args)
	c.applyEffectiveAIMode(ctx)
	// fmt.Println("commando help", args)
	helpOpts, err := parseHelpOptions(ctx, args)
	if err != nil {
		return err
	}
	if formatFlag := MachineHelpFormatFlag(ctx.Flags()); formatFlag != nil && formatFlag.IsAssigned() {
		format, _ := formatFlag.GetValue()
		return c.printMachineHelp(ctx, args, format, helpOpts)
	}

	c.loadLocalPlugins()
	aiMode := legacyAIModeEnabled(ctx)
	installedPlugin := len(args) > 0 && c.hasInstalledProductPlugin(args[0])
	if helpOpts.Section == helpSectionResponse && len(args) == 2 && !installedPlugin {
		if c.library == nil || c.library.helpRepo == nil {
			return fmt.Errorf("response Help is unavailable: canonical metadata repository is unavailable")
		}
		document, buildErr := newMachineHelpService(c.library.helpRepo).buildAPIResponse(args[0], args[1], requestedMachineHelpVersion(ctx))
		if buildErr != nil {
			return buildErr
		}
		if applyErr := applyResponseHelpOptions(document, helpOpts); applyErr != nil {
			return applyErr
		}
		if helpOpts.Search != "" {
			document.ResponseQuery = nil
			if document.OutputSchema != nil {
				document.ResponseQuery = projectResponseQueryExample(
					helpResponseSchema(document),
					document.Target.Path[1],
					document.Target.Path[len(document.Target.Path)-1],
					document.Target.RequestedStyle,
					requestedMachineHelpVersion(ctx),
				)
			}
		}
		if renderErr := renderResponseHelpText(ctx.Stdout(), document); renderErr != nil {
			return renderErr
		}
		return c.finishCanonicalTextHelp(ctx, aiMode)
	}

	// The new Search and AI listing views use only the local Canonical index.
	// Installed plugins retain ownership of their text Help and bypass this path.
	if !installedPlugin && c.library != nil && c.library.helpRepo != nil {
		service := newMachineHelpService(c.library.helpRepo)
		switch {
		case len(args) == 0 && (helpOpts.Search != "" || helpOpts.All || aiMode):
			document, buildErr := service.buildRoot(ctx.Command())
			if buildErr != nil {
				return buildErr
			}
			applyRootHelpOptions(document, helpOpts, aiMode)
			if renderErr := renderCanonicalRootText(ctx.Stdout(), document, helpOpts.Search); renderErr != nil {
				return renderErr
			}
			return c.finishCanonicalTextHelp(ctx, aiMode)
		case len(args) == 1 && (helpOpts.Search != "" || helpOpts.All || aiMode):
			style := ""
			if productHelpEnvEnabled(originalProductHelpEnv) {
				style = "camel"
			} else if productHelpEnvEnabled(baselineProductHelpEnv) {
				style = "kebab"
			}
			document, buildErr := service.buildProductForStyle(args[0], requestedMachineHelpVersion(ctx), style)
			if buildErr != nil {
				return buildErr
			}
			applyProductHelpOptions(document, helpOpts, aiMode)
			if renderErr := renderCanonicalProductText(ctx.Stdout(), document, helpOpts.Search); renderErr != nil {
				return renderErr
			}
			return c.finishCanonicalTextHelp(ctx, aiMode)
		case len(args) == 2 && (helpOpts.Search != "" || helpOpts.All || aiMode):
			document, buildErr := service.buildAPI(args[0], args[1], requestedMachineHelpVersion(ctx))
			if buildErr != nil {
				return buildErr
			}
			return c.renderProjectedOriginalRequestHelp(ctx, args, document, helpOpts, aiMode)
		}
	}
	c.loadPlugins()
	cmd := ctx.Command()
	if len(args) == 0 {
		cmd.PrintHead(ctx)
		cmd.PrintUsage(ctx)
		cmd.PrintSubCommands(ctx)
		cmd.PrintFlags(ctx)
		cmd.PrintSample(ctx)
		c.printProducts(ctx)
		cmd.PrintTail(ctx)
		if !aiMode {
			return renderAIModeEnableHelpHint(ctx.Stdout())
		}
		return nil
	} else if len(args) == 1 {
		cmd.PrintHead(ctx)
		if err := c.printProductUsageForMode(ctx, args[0], aiMode); err != nil {
			return err
		}
		if !installedPlugin && !aiMode {
			return renderAIModeEnableHelpHint(ctx.Stdout())
		}
		return nil
	} else if len(args) == 2 {
		cmd.PrintHead(ctx)
		if err := c.printApiUsage(ctx, args[0], args[1]); err != nil {
			return err
		}
		if !installedPlugin && c.library != nil && c.library.helpRepo != nil {
			document, buildErr := newMachineHelpService(c.library.helpRepo).buildAPI(args[0], args[1], requestedMachineHelpVersion(ctx))
			if buildErr == nil {
				if renderErr := renderRequestQueryExampleText(ctx.Stdout(), document.ResponseQuery); renderErr != nil {
					return renderErr
				}
			}
		}
		if !installedPlugin && !aiMode {
			return renderAIModeEnableHelpHint(ctx.Stdout())
		}
		return nil
	} else {
		// Layer 3: plugin sub-command help (3+ levels deep).
		if delegated, derr := c.tryDelegatePluginHelp(ctx, args); delegated {
			return derr
		}
		return fmt.Errorf("too many arguments: %d", len(args))
	}
}

func (c *Commando) renderProjectedOriginalRequestHelp(
	ctx *cli.Context,
	args []string,
	document *machineHelpAPIDocument,
	options helpOptions,
	aiMode bool,
) error {
	var original bytes.Buffer
	captureCtx := cli.NewCommandContext(&original, ctx.Stderr())
	captureCtx.SetAgentName(ctx.AgentName())
	if cmd := ctx.Command(); cmd != nil {
		captureCtx.EnterCommand(cmd)
		cmd.PrintHead(captureCtx)
	}
	if err := c.printApiUsage(captureCtx, args[0], args[1]); err != nil {
		_, _ = io.Copy(ctx.Stdout(), &original)
		return err
	}

	projected, _ := projectOriginalRequestHelpText(original.String(), options, aiMode)
	if _, err := io.WriteString(ctx.Stdout(), projected); err != nil {
		return err
	}
	if err := renderRequestQueryExampleText(ctx.Stdout(), document.ResponseQuery); err != nil {
		return err
	}
	if !aiMode {
		return renderAIModeEnableHelpHint(ctx.Stdout())
	}
	return nil
}

func (c *Commando) complete(ctx *cli.Context, args []string) []string {
	w := ctx.Stdout()

	r := make([]string, 0)
	//
	// aliyun
	if len(args) == 0 {
		// Case insensitive strings.ToLower()
		ctx.Command().ExecuteComplete(ctx, args)
		for _, p := range c.library.GetProducts() {
			if !strings.HasPrefix(p.GetLowerCode(), strings.ToLower(ctx.Completion().Current)) {
				continue
			}
			cli.PrintfWithColor(w, "", "%s\n", p.GetLowerCode())
		}
		return r
	}

	product, ok := c.library.GetProduct(args[0])
	if !ok {
		return r
	}

	if product.ApiStyle == "rpc" {
		if len(args) == 1 {
			kebabCase := c.shouldCompleteKebabCaseAPINames(product)
			for _, completionName := range c.library.GetAPINamesForCompletion(product, kebabCase) {
				if !strings.HasPrefix(strings.ToLower(completionName), strings.ToLower(ctx.Completion().Current)) {
					continue
				}
				cli.PrintfWithColor(w, "", "%s\n", completionName)
			}
			return r
		}
		canonicalApi := c.library.GetCanonicalApi(product.Code, product.Version, args[1])
		if canonicalApi != nil {
			canonicalApi.ForeachLegacyParameter(func(s string, v *canonicalmeta.LegacyParameterView) {
				pos := v.LegacyPosition()
				if pos == "Domain" || pos == "Header" {
					return
				}
				if strings.HasPrefix("--"+strings.ToLower(s), strings.ToLower(ctx.Completion().Current)) {
					cli.Printf(ctx.Stdout(), "--%s\n", s)
				}
			})
		}
	} else if product.ApiStyle == "restful" {
		if len(args) == 1 {
			cli.PrintfWithColor(w, "", "GET\n")
			cli.PrintfWithColor(w, "", "POST\n")
			cli.PrintfWithColor(w, "", "DELETE\n")
			cli.PrintfWithColor(w, "", "PUT\n")

			return r
		}
	}

	return r
}

func (c *Commando) shouldCompleteKebabCaseAPINames(product meta.Product) bool {
	if productHelpEnvEnabled(originalProductHelpEnv) {
		return false
	}
	if productHelpEnvEnabled(baselineProductHelpEnv) {
		return true
	}
	installed, _, err := plugin.IsPluginInstalled(product.Code)
	return err == nil && installed
}

func apiNameToKebab(name string) string {
	var b strings.Builder
	runes := []rune(name)
	for i, r := range runes {
		if r == '_' || unicode.IsSpace(r) {
			if b.Len() > 0 {
				b.WriteRune('-')
			}
			continue
		}
		if i > 0 && unicode.IsUpper(r) {
			prev := runes[i-1]
			var next rune
			if i+1 < len(runes) {
				next = runes[i+1]
			}
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && next != 0 && unicode.IsLower(next)) {
				b.WriteRune('-')
			}
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

func (c *Commando) printUsage(ctx *cli.Context) {
	cmd := ctx.Command()
	cmd.PrintHead(ctx)
	cmd.PrintUsage(ctx)
	cmd.PrintSubCommands(ctx)
	cmd.PrintFlags(ctx)
	cmd.PrintSample(ctx)
	cmd.PrintTail(ctx)
	// fmt.Println("printUsage", cmd.Name)
}

func (c *Commando) CheckApiParamWithBuildInArgs(ctx *cli.Context, api *canonicalmeta.API) {
	if api == nil {
		return
	}
	ctx.SetParsedFlagValidator(legacyParameterFlagValidator(api))
	for _, p := range api.LegacyTopLevelParameters() {
		// 如果参数中包含了known参数，且 known参数已经被赋值，则将 known 参数拷贝给 unknown 参数
		if ep, ok := ctx.Flags().GetValue(p.LegacyName()); ok {
			if p.LegacyPosition() != "Query" {
				continue
			}
			var flagNew = &cli.Flag{
				Name: p.LegacyName(),
			}
			flagNew.SetValue(ep)
			flagNew.SetAssigned(true)
			ctx.UnknownFlags().Add(flagNew)
		}
	}
}

// ["fc", "create-alias"] -> "fc create-alias"
func buildCommandName(args []string) string {
	if len(args) == 0 {
		return ""
	}
	if len(args) == 1 {
		return args[0]
	}
	return strings.Join(args[:2], " ")
}

func (c *Commando) findAndInstallPlugin(ctx *cli.Context, commandName, productCode string) (string, error) {
	mgr, err := plugin.NewManager()
	if err != nil {
		return "", err
	}

	pluginName, err := mgr.FindPluginByCommand(commandName)
	if err != nil {
		return "", nil
	}

	enablePre := c.profile.AutoPluginInstallEnablePre
	if c.profile.AutoPluginInstall {
		return c.autoInstallPlugin(ctx, mgr, pluginName, commandName, enablePre)
	}

	if !isInteractiveInput() {
		return c.promptInstallInNonInteractiveMode(ctx, pluginName, commandName)
	}

	return c.interactiveInstallPlugin(ctx, mgr, pluginName, commandName, enablePre)
}

func (c *Commando) autoInstallPlugin(ctx *cli.Context, mgr *plugin.Manager, pluginName, commandName string, enablePre bool) (string, error) {
	cli.Printf(ctx.Stderr(), "Plugin '%s' is required for command '%s' but not installed.\n", pluginName, commandName)

	if enablePre {
		cli.Printf(ctx.Stderr(), "Auto-installing plugin '%s' (including pre-release versions)...\n", pluginName)
	} else {
		cli.Printf(ctx.Stderr(), "Auto-installing plugin '%s'...\n", pluginName)
	}

	// Installation is a prerequisite here; reserve stdout for the requested command.
	err := mgr.Install(cli.NewCommandContext(ctx.Stderr(), ctx.Stderr()), pluginName, "", enablePre)
	if err != nil {
		c.handleInstallError(ctx, err, pluginName, enablePre)
		return "", fmt.Errorf("failed to install plugin '%s': %w", pluginName, err)
	}

	return pluginName, nil
}

func (c *Commando) promptInstallInNonInteractiveMode(ctx *cli.Context, pluginName, commandName string) (string, error) {
	cli.Printf(ctx.Stderr(), "Plugin '%s' is required for command '%s' but not installed.\n", pluginName, commandName)
	cli.Printf(ctx.Stderr(), "Install it with: aliyun plugin install --names %s\n", pluginName)
	cli.Printf(ctx.Stderr(), "Note: If the above fails (no stable version available), try with pre-release versions:\n")
	cli.Printf(ctx.Stderr(), "  aliyun plugin install --names %s --enable-pre\n", pluginName)
	return "", nil
}

func (c *Commando) interactiveInstallPlugin(ctx *cli.Context, mgr *plugin.Manager, pluginName, commandName string, enablePre bool) (string, error) {
	cli.Printf(ctx.Stderr(), "Plugin '%s' is required for command '%s' but not installed.\n", pluginName, commandName)
	cli.Printf(ctx.Stderr(), "Tip: Run 'aliyun configure set --auto-plugin-install true' to skip this prompt.\n")
	cli.Printf(ctx.Stderr(), "Do you want to install it? [Y/n]: ")

	reader := bufio.NewReader(stdin)
	response, err := reader.ReadString('\n')
	if err != nil {
		return "", fmt.Errorf("failed to read user input: %w", err)
	}

	response = strings.TrimSpace(strings.ToLower(response))
	if response != "" && response != "y" && response != "yes" {
		cli.Printf(ctx.Stderr(), "Installation cancelled.\n")
		return "", nil
	}

	if enablePre {
		cli.Printf(ctx.Stderr(), "Installing plugin '%s' (including pre-release versions)...\n", pluginName)
	} else {
		cli.Printf(ctx.Stderr(), "Installing plugin '%s'...\n", pluginName)
	}

	err = mgr.Install(cli.NewCommandContext(ctx.Stderr(), ctx.Stderr()), pluginName, "", enablePre)
	if err != nil {
		c.handleInstallError(ctx, err, pluginName, enablePre)
		return "", fmt.Errorf("failed to install plugin '%s': %w", pluginName, err)
	}

	return pluginName, nil
}

func (c *Commando) handleInstallError(ctx *cli.Context, err error, pluginName string, enablePre bool) {
	// If "no stable version available" error and enablePre is false
	if strings.Contains(err.Error(), "no stable version available") && !enablePre {
		cli.Printf(ctx.Stderr(), "%s\n\n", err.Error())
		cli.Printf(ctx.Stderr(), "Tip: This command may require a pre-release version. Enable automatic installation with:\n")
		cli.Printf(ctx.Stderr(), "  aliyun configure set --auto-plugin-install-enable-pre true\n\n")
		cli.Printf(ctx.Stderr(), "Or install manually with:\n")
		cli.Printf(ctx.Stderr(), "  aliyun plugin install --names %s --enable-pre\n", pluginName)
	}
}

func (c *Commando) checkSafetyPolicy(ctx *cli.Context, productCode string, apiOrMethod string, path string) error {
	configDir := config.GetConfigDir(ctx)
	policy, err := safety.LoadEffectivePolicy(configDir)
	if err != nil {
		return fmt.Errorf("load safety policy failed: %w", err)
	}
	cmd := safety.CommandInfo{
		Product:     productCode,
		ApiOrMethod: apiOrMethod,
		Path:        path,
	}
	// --yes / -y or ALIBABA_CLOUD_SAFETY_SKIP_CONFIRM=1: skip confirm prompt for agent/non-interactive
	skipConfirm := YesFlag(ctx.Flags()).IsAssigned() ||
		os.Getenv("ALIBABA_CLOUD_SAFETY_SKIP_CONFIRM") == "1" ||
		strings.EqualFold(os.Getenv("ALIBABA_CLOUD_SAFETY_SKIP_CONFIRM"), "true")
	return safety.CheckAndConfirm(ctx, policy, cmd, skipConfirm)
}

func (c *Commando) setLangEnv(ctx *cli.Context) {
	if ctx == nil {
		return
	}

	// 优先级：--language flag > profile.Language > i18n 全局兜底
	lang := config.LanguageFlag(ctx.Flags()).GetStringOrDefault(c.profile.Language)
	if lang == "" {
		lang = i18n.GetLanguage()
	}

	var langEnv string
	switch lang {
	case "zh":
		langEnv = "zh_CN.UTF-8"
	case "en":
		langEnv = "en_US.UTF-8"
	default:
		// Default to en_US.UTF-8 if language is not recognized
		langEnv = "en_US.UTF-8"
	}

	envs := ctx.GetRuntimeEnvs()
	if envs == nil {
		envs = make(map[string]string)
	}
	envs["LANG"] = langEnv
	ctx.SetRuntimeEnvs(envs)
}
