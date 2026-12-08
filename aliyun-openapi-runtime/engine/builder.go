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

// Package engine is the meta-driven command core: it turns a raw argv
// tail into a resolved API call and renders the result. It is
// deliberately free of any CLI-framework, config, or i18n dependency
// so the whole aliyun-openapi-runtime module can be published standalone.
//
// The embedding application (aliyun-cli) wraps Engine.Dispatch in its
// own cli.Command and supplies a runtime.Host for credentials;
// see openapi/runtimehost in the main module.
package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/jmespath/go-jmespath"

	"github.com/aliyun/aliyun-openapi-runtime/argparser"
	redact "github.com/aliyun/aliyun-openapi-runtime/internal"
	"github.com/aliyun/aliyun-openapi-runtime/loader"
	"github.com/aliyun/aliyun-openapi-runtime/meta"
	"github.com/aliyun/aliyun-openapi-runtime/runtime"
	"github.com/aliyun/aliyun-openapi-runtime/source"
)

// Engine dispatches OpenAPI commands against a lazy Loader. It carries only immutable wiring/parser configuration;
// each call passes its own host and presentation state in Request.
type Engine struct {
	loaderFunc    func() (loader.Loader, error)
	executor      runtime.Executor
	externalFlags []argparser.ExternalFlagSpec

	once   sync.Once
	loader loader.Loader
	lodErr error
}

const listAPIVersionsCommand = "list-api-versions"

func NewEngine(loaderFunc func() (loader.Loader, error), executor runtime.Executor) *Engine {
	return NewEngineWithOptions(loaderFunc, executor, Options{})
}

// Options configures immutable parser extensions for an Engine.
type Options struct {
	ExternalFlags []argparser.ExternalFlagSpec
}

func NewEngineWithOptions(loaderFunc func() (loader.Loader, error), executor runtime.Executor, opts Options) *Engine {
	if executor == nil {
		executor = runtime.NewExecutor()
	}
	return &Engine{
		loaderFunc:    loaderFunc,
		executor:      executor,
		externalFlags: append([]argparser.ExternalFlagSpec(nil), opts.ExternalFlags...),
	}
}

func (e *Engine) getLoader() (loader.Loader, error) {
	e.once.Do(func() { e.loader, e.lodErr = e.loaderFunc() })
	return e.loader, e.lodErr
}

// Loader exposes the lazy loader for host-side read-only projections such as
// Machine Help. Callers must not mutate loader state.
func (e *Engine) Loader() (loader.Loader, error) {
	return e.getLoader()
}

// Resolvable reports whether the engine can handle "<product> <command>" (i.e. it resolves to a known API in baseline or a user meta plugin).
// It is used by the host router to decide, for products WITHOUT an installed Go plugin, whether to route here or fall back to legacy handling.
// Resolves only the requested product on first call.
func (e *Engine) Resolvable(product, command string) bool {
	ldr, err := e.getLoader()
	if err != nil {
		return false
	}
	if err := ldr.EnsureProduct(product); err != nil {
		return false
	}
	if command == listAPIVersionsCommand {
		p := ldr.LookupProduct(product)
		return p != nil && len(p.Versions) > 1
	}
	// Check across all of the product's versions, not just the default,
	// so a command that lives only in a non-default version is still routed to the engine (the user can then select it via --api-version).
	return ldr.CommandExists(product, command)
}

// Request carries one engine call. Shared by Dispatch, ProductHelp, and APIHelp:
//
//	Dispatch:     Args = "<product> <command> [--flag ...]" (Host usually required)
//	ProductHelp:  Args = "<product> [--api-version ...]"    (Host unused)
//	APIHelp:      Args = "<product> <command> [--api-version ...]" (Host unused)
type Request struct {
	Args []string
	Out  io.Writer
	// AIMode enables metadata constraint validation for agent-driven calls.
	AIMode bool
	// Lang selects help and local-message locale ("zh" / "en"). Calls fall
	// back to Host.Settings().Language when empty, then to English.
	Lang string
	// Host supplies region + credentials. May be nil for help or dry-run that needs neither (endpoint then resolves region-less).
	Host runtime.Host
	// OnCommandResolved observes the original product and command spelling after
	// loading the API selected by its version or recognizing a built-in command.
	// Dispatch and APIHelp notify before parameter validation.
	// It receives no parameter tokens and is called at most once per entry point.
	// Product Help and unresolved commands do not invoke it.
	OnCommandResolved func(product, command string)
	// OnParameterNames observes only option names confirmed by the parser for
	// this call, including on parsing failure. Original spelling, order, and
	// repetitions are preserved; option values are never included.
	OnParameterNames func([]string)
}

func (req *Request) notifyCommandResolved() {
	if req.OnCommandResolved == nil {
		return
	}
	observer := req.OnCommandResolved
	// Requests are passed by value. Clear only this call's copy so a subsequent
	// Help builder does not notify again and callers can safely reuse a request.
	req.OnCommandResolved = nil
	observer(req.Args[0], req.Args[1])
}

func (e *Engine) HasProduct(product string) bool {
	ldr, err := e.getLoader()
	if err != nil {
		return false
	}
	return ldr.EnsureProduct(product) == nil
}

// ProductCommands returns the sorted, de-duplicated kebab command names
// exposed by any available version of product. It returns nil when the
// product cannot be loaded.
func (e *Engine) ProductCommands(product string) []string {
	ldr, err := e.getLoader()
	if err != nil || ldr.EnsureProduct(product) != nil {
		return nil
	}
	return productCommands(ldr, product)
}

// ProductCommandImportance reads only the owning source and selected version.
func (e *Engine) ProductCommandImportance(product string, args []string) map[string]float64 {
	ldr, err := e.getLoader()
	if err != nil || ldr.EnsureProduct(product) != nil {
		return nil
	}
	version, err := ldr.ResolveVersion(product, scanAPIVersion(args))
	if err != nil {
		return nil
	}
	index, err := ldr.GetAPIIndex(product, version)
	if err != nil || index == nil {
		return nil
	}
	scores := map[string]float64{}
	for _, entry := range index.Entries {
		if value := meta.NewImportanceScore(entry.ImportanceScore); value != nil && entry.CmdName != "" {
			scores[entry.CmdName] = *value.Value()
		}
	}
	return scores
}

func productCommands(ldr loader.Loader, product string) []string {
	productMeta := ldr.LookupProduct(product)
	if productMeta == nil {
		return nil
	}

	commands := make(map[string]struct{})
	for _, version := range productMeta.Versions {
		if version == "" {
			continue
		}
		index, err := ldr.GetAPIIndex(product, version)
		if err != nil || index == nil {
			continue
		}
		for _, entry := range index.Entries {
			if command := strings.TrimSpace(entry.CmdName); command != "" {
				commands[command] = struct{}{}
			}
		}
	}
	if len(commands) == 0 {
		return nil
	}

	result := make([]string, 0, len(commands))
	for command := range commands {
		result = append(result, command)
	}
	sort.Strings(result)
	return result
}

func (e *Engine) ProductHelp(req Request) error {
	if len(req.Args) < 1 {
		return errors.New("product is required")
	}
	productCode := strings.ToLower(strings.TrimSpace(req.Args[0]))
	if productCode == "" {
		return errors.New("product is required")
	}
	parsed, err := argparser.ParseWithOptions(nil, req.Args[1:], argparser.ParseOptions{
		ExternalFlags:    e.externalFlags,
		OnParameterNames: req.OnParameterNames,
	})
	if err != nil {
		return &UsageError{Code: "INVALID_ARGUMENT", Err: err}
	}
	if err := validateReservedHelp(parsed.Reserved, true); err != nil {
		return &UsageError{Code: "INVALID_OPTION_COMBINATION", Err: err}
	}
	options := helpOptionsFromReserved(req, parsed.Reserved)
	document, buildErr := e.BuildProductHelp(req, options)
	if buildErr != nil {
		return buildErr
	}
	return RenderHelp(req.Out, document, options)
}

func (e *Engine) APIHelp(req Request) error {
	ldr, err := e.getLoader()
	if err != nil {
		return fmt.Errorf("openapi-runtime loader: %w", err)
	}
	if len(req.Args) < 2 {
		return errors.New("expected <product> <command>")
	}
	product, command := req.Args[0], req.Args[1]
	if err := ldr.EnsureProduct(product); err != nil {
		return err
	}
	if command == listAPIVersionsCommand {
		productMeta := ldr.LookupProduct(product)
		if productMeta != nil && len(productMeta.Versions) > 1 {
			req.notifyCommandResolved()
			return printAPIVersionsHelp(req.Out, productMeta, req.Lang)
		}
	}
	_, api, err := resolveDispatchAPI(ldr, product, command, req.Args[2:])
	if err != nil {
		return err
	}
	req.notifyCommandResolved()
	if handled, parameterErr := e.tryParameterHelp(req, api.Parameters, req.Args[2:]); handled {
		return parameterErr
	}
	parsed, err := argparser.ParseWithOptions(api.Parameters, req.Args[2:], argparser.ParseOptions{
		ExternalFlags:    e.externalFlags,
		OnParameterNames: req.OnParameterNames,
	})
	if err != nil {
		return &UsageError{Code: "INVALID_ARGUMENT", Err: err}
	}
	if err := validateReservedHelp(parsed.Reserved, false); err != nil {
		return &UsageError{Code: "INVALID_OPTION_COMBINATION", Err: err}
	}
	options := helpOptionsFromReserved(req, parsed.Reserved)
	document, buildErr := e.BuildAPIHelp(req, options)
	if buildErr != nil {
		return buildErr
	}
	return RenderHelp(req.Out, document, options)
}

func (e *Engine) Dispatch(req Request) error {
	ldr, err := e.getLoader()
	if err != nil {
		return fmt.Errorf("openapi-runtime loader: %w", err)
	}

	args := req.Args
	if len(args) < 2 {
		return &UsageError{Code: "MISSING_COMMAND", Err: errors.New("expected <product> <command>")}
	}
	product := args[0]
	if err := ldr.EnsureProduct(product); err != nil {
		return err
	}
	cmdName := args[1]
	// deal with internal commands
	if handled, err := e.dispatchBuiltin(req, ldr, product, cmdName); handled {
		return err
	}

	ref, api, err := resolveDispatchAPI(ldr, product, cmdName, args[2:])
	if err != nil {
		return err
	}
	req.notifyCommandResolved()

	if handled, parameterErr := e.tryParameterHelp(req, api.Parameters, args[2:]); handled {
		return parameterErr
	}
	res, err := argparser.ParseWithOptions(api.Parameters, args[2:], argparser.ParseOptions{
		ExternalFlags:    e.externalFlags,
		OnParameterNames: req.OnParameterNames,
	})
	if err != nil {
		var ufe *argparser.UnknownFlagError
		if errors.As(err, &ufe) {
			return &UsageError{
				Code: "UNKNOWN_FLAG",
				Err:  fmt.Errorf("%w (run `aliyun %s %s --help` for accepted flags)", err, product, cmdName),
			}
		}
		return &UsageError{Code: "INVALID_ARGUMENT", Err: err}
	}

	if res.Reserved.Help {
		if err := validateReservedHelp(res.Reserved, false); err != nil {
			return &UsageError{Code: "INVALID_OPTION_COMBINATION", Err: err}
		}
		options := helpOptionsFromReserved(req, res.Reserved)
		document, buildErr := e.BuildAPIHelp(req, options)
		if buildErr != nil {
			return buildErr
		}
		return RenderHelp(req.Out, document, options)
	}
	if res.Reserved.HelpOutput != "" {
		return &UsageError{
			Code: "INVALID_OPTION_COMBINATION",
			Err:  errors.New("--cli-output is only valid for Help"),
		}
	}

	if err := runtime.ValidateRequired(api, res.Args, res.Reserved.BodySet || res.Reserved.BodyFileSet); err != nil {
		return &UsageError{
			Code: "MISSING_REQUIRED_PARAMETER",
			Err:  err,
		}
	}
	if req.AIMode {
		if err := runtime.ValidateDocRequired(api, res.Args, res.Reserved.BodySet || res.Reserved.BodyFileSet); err != nil {
			return &UsageError{Code: "MISSING_REQUIRED_PARAMETER", Err: err}
		}
		if err := runtime.ValidateConstraints(api, res.Args, res.Reserved.BodySet || res.Reserved.BodyFileSet); err != nil {
			return &UsageError{Code: "INVALID_PARAMETER_VALUE", Err: err}
		}
	}

	if err := validateDispatchOptions(res); err != nil {
		return &UsageError{Code: "INVALID_OPTION_COMBINATION", Err: err}
	}

	ec, err := buildExecContext(req, api, res)
	if err != nil {
		return err
	}
	applyMetadataPluginProvenance(ec, ldr.Provenance(ref.Product))

	runtime.InitLogger(res.Reserved.LogLevel, res.Reserved.DryRun)
	runtime.LogArgs(res.Args)

	if runtime.PriceModeEnabled(res.Reserved.EstimateCost) {
		return e.executeEstimateCost(req.Out, ec, res)
	}

	if api.IsSSE && !ec.DryRun {
		return e.executeSSE(req.Out, ec, res, req.AIMode)
	}
	return e.executeStandard(req.Out, ref.Product, ec, res, req.AIMode)
}

func (e *Engine) dispatchBuiltin(req Request, ldr loader.Loader, product, command string) (bool, error) {
	productMeta := ldr.LookupProduct(product)
	if command != listAPIVersionsCommand || productMeta == nil || len(productMeta.Versions) <= 1 {
		return false, nil
	}
	req.notifyCommandResolved()
	res, err := argparser.ParseWithOptions(nil, req.Args[2:], argparser.ParseOptions{
		ExternalFlags:    e.externalFlags,
		OnParameterNames: req.OnParameterNames,
	})
	if err != nil {
		return true, &UsageError{Code: "INVALID_ARGUMENT", Err: err}
	}
	if res.Reserved.Help {
		return true, printAPIVersionsHelp(req.Out, productMeta, req.Lang)
	}
	return true, printAPIVersions(req.Out, productMeta, req.Lang)
}

func resolveDispatchAPI(ldr loader.Loader, product, command string, tail []string) (meta.APIRef, *meta.API, error) {
	requestedVersion := scanAPIVersion(tail)
	ref, err := ldr.ResolveCommandVersion(product, command, requestedVersion)
	if err != nil {
		if errors.Is(err, loader.ErrCommandNotFound) {
			if versions := ldr.FindCommandVersions(product, command); len(versions) > 0 {
				currentVersion, resolveErr := ldr.ResolveVersion(product, requestedVersion)
				if resolveErr != nil {
					return meta.APIRef{}, nil, resolveErr
				}
				return meta.APIRef{}, nil, commandVersionError(product, command, currentVersion, versions)
			}
			return meta.APIRef{}, nil, &UnknownCommandError{
				Product:    product,
				Command:    command,
				Candidates: productCommands(ldr, product),
			}
		}
		return meta.APIRef{}, nil, err
	}
	api, err := ldr.GetAPI(ref.Product, ref.Version, ref.Name)
	if err != nil {
		return meta.APIRef{}, nil, fmt.Errorf("load api %s: %w", ref, err)
	}
	return ref, api, nil
}

func buildExecContext(req Request, api *meta.API, res *argparser.Result) (*runtime.ExecContext, error) {
	ec := &runtime.ExecContext{
		API:        api,
		Language:   req.Lang,
		Args:       res.Args,
		Region:     res.Reserved.Region,
		Endpoint:   res.Reserved.Endpoint,
		Version:    res.Reserved.Version,
		DryRun:     res.Reserved.DryRun,
		ForceHTTPS: res.Reserved.Secure,
		ForceHTTP:  res.Reserved.Insecure,
	}
	if len(res.Reserved.Headers) > 0 {
		ec.ExtraHeaders = map[string]string{}
		for _, header := range res.Reserved.Headers {
			name, value, ok := strings.Cut(header, "=")
			if !ok || strings.TrimSpace(name) == "" {
				return nil, &UsageError{
					Code: "INVALID_HEADER",
					Err: &InvalidHeaderError{
						Input:          header,
						ExpectedFormat: "Name=Value",
						Err:            fmt.Errorf("invalid header format %q, expected Name=Value", header),
					},
				}
			}
			ec.ExtraHeaders[strings.TrimSpace(name)] = strings.TrimSpace(value)
		}
	}
	if res.Reserved.BodySet {
		ec.RawBody = res.Reserved.Body
	} else if res.Reserved.BodyFileSet {
		var body []byte
		var err error
		if res.Reserved.BodyFile == "-" {
			body, err = io.ReadAll(os.Stdin)
		} else {
			body, err = os.ReadFile(res.Reserved.BodyFile)
		}
		if err != nil {
			return nil, &UsageError{Code: "INVALID_BODY_FILE", Err: &InvalidBodyFileError{
				Path: res.Reserved.BodyFile,
				Err:  fmt.Errorf("--body-file: %w", err),
			}}
		}
		ec.RawBody = string(body)
	}

	if req.Host != nil {
		if ec.Region == "" {
			ec.Region = req.Host.Region()
		}
		settings := req.Host.Settings()
		if ec.Language == "" {
			ec.Language = settings.Language
		}
		ec.ReadTimeout = settings.ReadTimeout
		ec.ConnectTimeout = settings.ConnectTimeout
		ec.RetryCount = settings.RetryCount
		ec.UseVPC = settings.UseVPC()
		if ec.Endpoint == "" {
			ec.Endpoint = settings.Endpoint
		}
		ec.SkipSecureVerify = settings.SkipSecureVerify
		ec.CLIVersion = settings.CLIVersion
		ec.UserAgent = settings.UserAgent
		ec.UserAgentFunc = settings.UserAgentFunc
		ec.UserAgentForEndpoint = settings.UserAgentForEndpoint
		ec.HostManagesUserAgentHeader = settings.HostManagesUserAgentHeader
		ec.SignatureVersion = settings.SignatureVersion
		ec.Transport = req.Host.TransportOptions()
	}
	if !ec.DryRun || res.Reserved.EstimateCost {
		if req.Host == nil {
			return nil, &CredentialError{Err: errors.New("no credential source configured; run `aliyun configure` or pass --cli-dry-run")}
		}
		credential, err := req.Host.Credential()
		if err != nil {
			return nil, &CredentialError{Err: fmt.Errorf("resolve credential: %w", err)}
		}
		ec.Credential = credential
		// Settings() ran before credential resolution, so the first block may
		// describe what the profile promised (for example External `x,t`)
		// rather than what the library built (`x,a`). Rebuild it once with the
		// materialized provenance.
		ec.RefreshUserAgent()
	}
	return ec, nil
}

func applyMetadataPluginProvenance(ec *runtime.ExecContext, provenance *source.Provenance) {
	if ec == nil || provenance == nil {
		return
	}
	ec.MetadataPluginName = provenance.PluginName
	ec.MetadataPluginVersion = provenance.PluginVersion
}

func validateDispatchOptions(res *argparser.Result) error {
	if len(res.Reserved.EstimateCostContext) > 0 && !res.Reserved.EstimateCost {
		return newInvalidOptionCombinationError(
			[]string{"--estimate-cost-context", "--estimate-cost"},
			"--estimate-cost-context requires --estimate-cost",
		)
	}
	if !res.Reserved.DryRunJSON {
		return nil
	}
	if res.Reserved.Pager != nil {
		return newInvalidOptionCombinationError(
			[]string{"--cli-dry-run-json", "--pager"},
			"--cli-dry-run-json cannot be used with --pager",
		)
	}
	if res.Reserved.Waiter != nil {
		return newInvalidOptionCombinationError(
			[]string{"--cli-dry-run-json", "--waiter"},
			"--cli-dry-run-json cannot be used with --waiter",
		)
	}
	if res.Reserved.Quiet {
		return newInvalidOptionCombinationError(
			[]string{"--cli-dry-run-json", "--quiet"},
			"--cli-dry-run-json cannot be used with --quiet",
		)
	}
	return nil
}

func newInvalidOptionCombinationError(options []string, message string) error {
	return &InvalidOptionCombinationError{
		Options: append([]string(nil), options...),
		Err:     errors.New(message),
	}
}

func (e *Engine) executeEstimateCost(out io.Writer, ec *runtime.ExecContext, res *argparser.Result) error {
	assembled, err := runtime.Assemble(ec)
	if err != nil {
		return err
	}
	// API DryRun=true is an upstream validation call; CLI dry-run is unrelated.
	if runtime.IsAPIDryRunRequested(assembled) {
		callEC := *ec
		callEC.DryRun = false
		// The precheck is its own call; the quote below must not reuse its id.
		callEC.RefreshUserAgent()
		if _, callErr := e.executor.Execute(&callEC); callErr != nil && !runtime.IsDryRunPassError(callErr) {
			return callErr
		}
		runtime.StripAPIDryRun(assembled)
	}
	context := map[string]string{}
	for _, item := range res.Reserved.EstimateCostContext {
		name, value, ok := strings.Cut(item, "=")
		if !ok || strings.TrimSpace(name) == "" {
			return fmt.Errorf("invalid --estimate-cost-context %q, expected Key=Value", item)
		}
		context[strings.TrimSpace(name)] = strings.TrimSpace(value)
	}
	quote, err := runtime.EstimateCost(ec, assembled, context)
	if err != nil {
		return err
	}
	resultErr := runtime.PricingResponseError(quote)
	var business *runtime.PricingBusinessError
	if resultErr != nil && !errors.As(resultErr, &business) {
		return resultErr
	}
	if !res.Reserved.Quiet {
		response := &runtime.Response{Raw: []byte(quote)}
		if res.Reserved.OutputTable != nil {
			err = renderOutputTable(out, nil, response.Raw, res.Reserved.OutputTable)
		} else {
			err = renderResponse(out, response, res.Reserved.CliQuery, false)
		}
		if err != nil {
			return err
		}
	}
	return resultErr
}

func (e *Engine) executeSSE(out io.Writer, ec *runtime.ExecContext, res *argparser.Result, compact bool) error {
	if res.Reserved.Pager != nil {
		return errors.New("--pager is not supported for SSE APIs")
	}
	if res.Reserved.Waiter != nil {
		return errors.New("--waiter is not supported for SSE APIs")
	}
	sseExecutor, ok := e.executor.(runtime.SSEExecutor)
	if !ok {
		return errors.New("configured executor does not support SSE APIs")
	}

	aggregate := res.Reserved.NoStream || res.Reserved.CliQuery != "" || res.Reserved.OutputTable != nil
	events := make([]runtime.SSEEvent, 0)
	var writeErr error
	err := sseExecutor.ExecuteSSE(ec, func(event runtime.SSEEvent) {
		if aggregate {
			events = append(events, append(runtime.SSEEvent(nil), event...))
			return
		}
		if !res.Reserved.Quiet && writeErr == nil {
			_, writeErr = fmt.Fprintln(out, string(event))
		}
	})
	if err != nil {
		return err
	}
	if writeErr != nil {
		return writeErr
	}
	if !aggregate || res.Reserved.Quiet || len(events) == 0 {
		return nil
	}
	resp, err := aggregateSSEResponse(events)
	if err != nil {
		return err
	}
	if res.Reserved.OutputTable != nil {
		return renderOutputTable(out, resp.Parsed, resp.Raw, res.Reserved.OutputTable)
	}
	return renderResponse(out, resp, res.Reserved.CliQuery, compact)
}

func (e *Engine) executeStandard(out io.Writer, product string, ec *runtime.ExecContext, res *argparser.Result, compact bool) error {
	var resp *runtime.Response
	var err error
	switch {
	case res.Reserved.Pager != nil:
		resp, err = runtime.CallWithPager(e.executor, ec, res.Reserved.Pager)
	case res.Reserved.Waiter != nil:
		resp, err = runtime.CallWithWaiter(e.executor, ec, res.Reserved.Waiter)
	default:
		resp, err = e.executor.Execute(ec)
	}
	if err != nil {
		return err
	}
	if res.Reserved.DryRun {
		return renderDryRun(out, product, resp.Assembled, res.Reserved.DryRunJSON, ec.MetadataPluginName != "")
	}
	if res.Reserved.Quiet {
		return nil
	}
	if res.Reserved.OutputTable != nil {
		return renderOutputTable(out, resp.Parsed, resp.Raw, res.Reserved.OutputTable)
	}
	return renderResponse(out, resp, res.Reserved.CliQuery, compact)
}

func aggregateSSEResponse(events []runtime.SSEEvent) (*runtime.Response, error) {
	if len(events) == 0 {
		return &runtime.Response{}, nil
	}
	var raw []byte
	if len(events) == 1 {
		raw = append([]byte(nil), events[0]...)
	} else {
		values := make([]json.RawMessage, len(events))
		for i := range events {
			values[i] = json.RawMessage(events[i])
		}
		var err error
		raw, err = json.Marshal(values)
		if err != nil {
			return nil, err
		}
	}
	var parsed any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&parsed); err != nil {
		return nil, err
	}
	return &runtime.Response{Raw: raw, Parsed: parsed}, nil
}

func commandVersionError(product, command, currentVersion string, versions []string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "command %q is not available in API version %q for product %q", command, currentVersion, product)
	fmt.Fprintf(&b, "\navailable versions for this command: %s", strings.Join(versions, ", "))
	b.WriteString("\nuse an API version explicitly:")
	for _, version := range versions {
		fmt.Fprintf(&b, "\n  aliyun %s %s --api-version %s", product, command, version)
	}
	return errors.New(b.String())
}

// scanAPIVersion extracts the value of --api-version from a raw argv tail, supporting both "--api-version X" and "--api-version=X" forms.
func scanAPIVersion(args []string) string {
	const flag = "--api-version"
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == flag {
			if i+1 < len(args) {
				return args[i+1]
			}
			return ""
		}
		if strings.HasPrefix(a, flag+"=") {
			return a[len(flag)+1:]
		}
	}
	return ""
}

// ============================================================================
// dry-run rendering
// ============================================================================
type cliDryRunOutput struct {
	// Legacy metadata fields retained for backward-compatible consumers.
	Product string `json:"product"`
	API     string `json:"api"`
	Region  string `json:"region,omitempty"`

	Style      string            `json:"style"`
	Endpoint   string            `json:"endpoint"`
	Method     string            `json:"method"`
	Headers    map[string]string `json:"headers"`
	Query      map[string]string `json:"query,omitempty"`
	Body       string            `json:"body,omitempty"`
	BodyFormat string            `json:"bodyFormat,omitempty"`

	Pathname string `json:"pathname,omitempty"`

	Action  string `json:"action,omitempty"`
	Version string `json:"version,omitempty"`
}

func sanitizeDryRunValues(values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	for key, value := range values {
		out[key] = redact.MaskKV(key, value)
	}
	return out
}

func dryRunBody(body any, reqBodyType string, formatHints ...string) (value, format string, err error) {
	if body == nil {
		return "", "", nil
	}
	declaredFormat := ""
	if len(formatHints) > 0 {
		declaredFormat = formatHints[0]
	}
	if data, ok := body.(string); ok {
		format = dryRunBodyFormat(reqBodyType, declaredFormat, "raw")
		return redact.MaskBodyFull(data), format, nil
	}
	if data, ok := body.([]byte); ok {
		format = dryRunBodyFormat(reqBodyType, declaredFormat, "binary")
		return redact.MaskBodyFull(string(data)), format, nil
	}
	b, err := json.Marshal(body)
	if err != nil {
		return "", "", err
	}
	format = dryRunBodyFormat(reqBodyType, declaredFormat, "json")
	return redact.MaskBodyFull(string(b)), format, nil
}

func dryRunBodyFormat(reqBodyType, declaredFormat, fallback string) string {
	format := strings.TrimSpace(declaredFormat)
	if format == "" {
		format = strings.TrimSpace(reqBodyType)
	}
	if format == "" {
		format = fallback
	}
	switch {
	case strings.EqualFold(format, "formData"):
		return "form"
	case strings.EqualFold(format, "byte"), strings.EqualFold(format, "bytes"), strings.EqualFold(format, "binary"):
		return "binary"
	default:
		return format
	}
}

func buildCliDryRunOutput(product string, req *runtime.AssembledRequest) (*cliDryRunOutput, error) {
	body, bodyFormat, err := dryRunBody(
		req.Body,
		req.ReqBodyType,
		req.DeclaredReqBodyType,
	)
	if err != nil {
		return nil, err
	}
	out := &cliDryRunOutput{
		Product:    product,
		API:        req.Action,
		Region:     req.Region,
		Style:      req.Style,
		Endpoint:   stripScheme(req.Endpoint),
		Method:     req.Method,
		Headers:    sanitizeDryRunValues(req.Headers),
		Query:      sanitizeDryRunValues(req.Query),
		Body:       body,
		BodyFormat: bodyFormat,
		Action:     req.Action,
		Version:    req.Version,
		Pathname:   req.Pathname,
	}
	if out.Pathname == "" {
		// darabonba-openapi sends an empty pathname as "/".
		out.Pathname = "/"
	}
	return out, nil
}

// renderDryRun prints the assembled request.
// jsonMeta selects the one-line full request form (--cli-dry-run-json); otherwise a
// human-readable multi-line dump (--cli-dry-run) matching the plugin
// engine's layout, with a runtime-labelled footer for diff identification.
func renderDryRun(w io.Writer, product string, req *runtime.AssembledRequest, jsonMeta bool, metadataPlugin bool) error {
	if req == nil {
		return fmt.Errorf("dry-run produced no request")
	}
	output, err := buildCliDryRunOutput(product, req)
	if err != nil {
		return err
	}
	if jsonMeta {
		b, err := json.Marshal(output)
		if err != nil {
			return err
		}
		fmt.Fprintln(w, string(b))
		return nil
	}

	const bar = "============================================================"
	fmt.Fprintf(w, "%s\nDRY-RUN MODE: Request Details (No actual API call)\n%s\n", bar, bar)
	fmt.Fprintf(w, "Method: %s\n", req.Method)
	fmt.Fprintf(w, "URL: %s\n", req.Pathname)
	if req.Endpoint != "" {
		fmt.Fprintf(w, "Endpoint: %s\n", req.Endpoint)
	}
	if req.Version != "" {
		fmt.Fprintf(w, "API Version: %s\n", req.Version)
	}
	if req.Action != "" {
		fmt.Fprintf(w, "API Action: %s\n", req.Action)
	}
	if req.Protocol != "" {
		fmt.Fprintf(w, "Protocol: %s\n", req.Protocol)
	}
	if req.Style != "" {
		fmt.Fprintf(w, "Style: %s\n", req.Style)
	}
	printSortedKV(w, "Headers", req.Headers)
	printSortedKV(w, "Query Parameters", req.Query)
	if req.Body != nil {
		fmt.Fprintf(w, "Body:\n  %s\n", output.Body)
	}
	fmt.Fprintf(w, "%s\nRequest NOT sent (dry-run mode)\n%s\n", bar, bar)
	fmt.Fprintln(w, "{")
	if metadataPlugin {
		fmt.Fprintln(w, "\t\"message\": \"aliyun-openapi-runtime meta plugin dry-run mode - no request sent\"")
	} else {
		fmt.Fprintln(w, "\t\"message\": \"aliyun-openapi-runtime baseline dry-run mode - no request sent\"")
	}
	fmt.Fprintln(w, "}")
	return nil
}

func printSortedKV(w io.Writer, title string, m map[string]string) {
	if len(m) == 0 {
		return
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Fprintf(w, "%s:\n", title)
	for _, k := range keys {
		fmt.Fprintf(w, "  %s: %s\n", k, redact.MaskKV(k, m[k]))
	}
}

func stripScheme(ep string) string {
	ep = strings.TrimPrefix(strings.TrimPrefix(ep, "https://"), "http://")
	return strings.TrimSuffix(ep, "/")
}

// ============================================================================
// output helpers
// ============================================================================

func renderResponse(w io.Writer, resp *runtime.Response, filter string, compact bool) error {
	// Start from the precision-preserving parsed value when available;
	// fall back to the raw bytes otherwise.
	var data any = resp.Parsed
	if data == nil && len(resp.Raw) > 0 {
		if err := json.Unmarshal(resp.Raw, &data); err != nil {
			// Not JSON: emit raw and stop.
			fmt.Fprintln(w, string(resp.Raw))
			return nil
		}
	}

	if filter != "" {
		out, err := jmespath.Search(filter, data)
		if err != nil {
			return &QueryFilterError{Expr: filter, Err: err}
		}
		data = out
	}

	return writeJSON(w, data, resp.Raw, filter, compact)
}

func writeJSON(w io.Writer, data any, raw []byte, filtered string, compact bool) error {
	// Prefer re-encoding the original raw bytes when no filter was applied,
	// so key order and numeric precision survive. Fall back to Marshal(Indent)
	// on the parsed value (filtered results, or missing raw). compact drops
	// the indentation for AI-mode consumers.
	if filtered == "" && len(raw) > 0 {
		var buf bytes.Buffer
		if compact {
			if err := json.Compact(&buf, raw); err != nil {
				// Not valid JSON: emit raw and stop.
				fmt.Fprintln(w, string(raw))
				return nil
			}
			fmt.Fprintln(w, buf.String())
			return nil
		}
		if err := json.Indent(&buf, raw, "", "\t"); err == nil {
			fmt.Fprintln(w, buf.String())
			return nil
		}
		// Not valid JSON: emit raw and stop.
		fmt.Fprintln(w, string(raw))
		return nil
	}
	var b []byte
	var err error
	if compact {
		b, err = json.Marshal(data)
	} else {
		b, err = json.MarshalIndent(data, "", "\t")
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(w, string(b))
	return nil
}
