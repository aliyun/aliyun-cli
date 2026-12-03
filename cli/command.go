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

package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/aliyun/aliyun-cli/v3/i18n"
)

type Command struct {
	// Command Name
	Name string

	// Short is the short description shown in the 'help' output.
	Short *i18n.Text

	// Long is the long message shown in the 'help <this-command>' output.
	Long *i18n.Text

	// Syntax for usage
	Usage string

	// Sample command
	Sample string

	// Enable unknown flags
	EnableUnknownFlag bool

	// enable suggest distance,
	// disable -1
	// 0: default distance
	SuggestDistance int

	// Hidden command
	Hidden bool

	// Run, command error will be catch
	Run func(ctx *Context, args []string) error

	// Help
	Help func(ctx *Context, args []string) error

	// auto compete
	AutoComplete func(ctx *Context, args []string) []string

	// BeforeExecute configures process-level behavior before parsing begins.
	BeforeExecute func(ctx *Context, args []string)

	// AfterExecute observes the final result before an error is rendered and
	// before processError may terminate the process.
	AfterExecute func(ctx *Context, args []string, err error)

	// BeforeParseRoute may consume an invocation before the generic flag parser
	// runs. It is intentionally a narrow root-command seam for routes that must
	// inspect the original argv, such as installed-plugin Help and parameter
	// Help ("--Parameter --help"). Returning handled=true prevents the parser
	// and Run callback from processing the invocation.
	BeforeParseRoute func(ctx *Context, args []string) (handled bool, err error)

	// CheckDetachedValue lets a command that consumes dynamic flags diagnose a
	// negative-looking value the generic parser did not pass through. Commands
	// that parse their own argv leave it unset or decline the diagnostic.
	CheckDetachedValue func(ctx *Context, positionals []string, flag, value string, parseErr error) error

	// NormalizeError adapts errors from both this command and nested commands
	// immediately before rendering.
	NormalizeError func(ctx *Context, args []string, err error) error

	parent      *Command
	subCommands []*Command
	flags       *FlagSet

	// Keep args
	KeepArgs bool

	// RawArgs delegates token parsing to Run while retaining host help routing.
	RawArgs bool
	// skip main process help
	SkipDefaultHelp bool

	// DisablePersistentFlags skip persistent flags from parent
	DisablePersistentFlags bool
}

func (c *Command) AddSubCommand(cmd *Command) {
	cmd.parent = c
	c.subCommands = append(c.subCommands, cmd)
}

func (c *Command) SubCommandNames() []string {
	if c == nil || len(c.subCommands) == 0 {
		return nil
	}
	names := make([]string, 0, len(c.subCommands))
	for _, sub := range c.subCommands {
		if sub == nil {
			continue
		}
		names = append(names, sub.Name)
	}
	return names
}

func (c *Command) Flags() *FlagSet {
	if c.flags == nil {
		c.flags = NewFlagSet()
	}
	return c.flags
}

func (c *Command) Execute(ctx *Context, args []string) {
	previousNoColorOverride := noColorOverride.Load()
	defer noColorOverride.Store(previousNoColorOverride)
	if ctx.completion != nil {
		args = ctx.completion.GetArgs()
	}
	ctx.SetInvocationArgs(args)
	ctx.errorNormalizer = nil
	ctx.SetErrorNormalizationArgs(args)
	if c.NormalizeError != nil {
		ctx.errorNormalizer = func(err error) error {
			return c.NormalizeError(ctx, append([]string(nil), ctx.errorNormalizeArgs...), err)
		}
	}
	if c.BeforeParseRoute != nil {
		handled, err := c.BeforeParseRoute(ctx, append([]string(nil), args...))
		if handled {
			if c.AfterExecute != nil {
				c.AfterExecute(ctx, args, err)
			}
			if err != nil {
				c.processError(ctx, err)
			}
			return
		}
	}
	if c.BeforeExecute != nil {
		c.BeforeExecute(ctx, args)
	}

	err := c.executeInner(ctx, args)
	if c.AfterExecute != nil {
		c.AfterExecute(ctx, args, err)
	}
	if err != nil {
		c.processError(ctx, err)
	}
}

func (c *Command) getName() string {
	if c.parent == nil {
		return c.Name
	}

	return c.parent.getName() + " " + c.Name
}

// CommandPath returns the registered command names below the root. It excludes
// invocation arguments, including unrecognized tokens passed to a Run callback.
func (c *Command) CommandPath() []string {
	var path []string
	for command := c; command != nil && command.parent != nil; command = command.parent {
		path = append(path, command.Name)
	}
	for left, right := 0, len(path)-1; left < right; left, right = left+1, right-1 {
		path[left], path[right] = path[right], path[left]
	}
	return path
}

type Metadata struct {
	Name   string                   `json:"name"`
	Short  map[string]string        `json:"short"`
	Long   map[string]string        `json:"long"`
	Usage  string                   `json:"usage"`
	Sample string                   `json:"sample"`
	Hidden bool                     `json:"hidden"`
	Flags  map[string]*MetadataFlag `json:"flags"`
}

type MetadataFlag struct {
	Name         string            `json:"name"`
	Shorthand    rune              `json:"shorthand"`
	Short        map[string]string `json:"short"`
	Long         map[string]string `json:"long"`
	DefaultValue string            `json:"default"`
	Required     bool              `json:"required"`
	Aliases      []string          `json:"aliases"`
	AssignedMode int               `json:"assign_mode"`
	Persistent   bool              `json:"persistent"`
	Hidden       bool              `json:"hidden"`
	Category     string            `json:"category"`
}

func (c *Command) GetMetadata(metadata map[string]*Metadata) {
	name := c.getName()

	meta := &Metadata{}
	meta.Name = name
	meta.Short = c.Short.GetData()
	if c.Long != nil {
		meta.Long = c.Long.GetData()
	}

	meta.Usage = c.Usage
	meta.Sample = c.Sample
	meta.Hidden = c.Hidden

	meta.Flags = make(map[string]*MetadataFlag)
	for _, flag := range c.Flags().Flags() {
		f := &MetadataFlag{}
		f.Name = flag.Name
		f.Shorthand = flag.Shorthand
		if flag.Short != nil {
			f.Short = flag.Short.GetData()
		}
		if flag.Long != nil {
			f.Long = flag.Long.GetData()
		}
		f.DefaultValue = flag.DefaultValue
		f.Required = flag.Required
		f.Aliases = flag.Aliases
		f.AssignedMode = int(flag.AssignedMode)
		f.Persistent = flag.Persistent
		f.Hidden = flag.Hidden
		f.Category = flag.Category

		// Flag can assigned with --flag field1=value1 field2=value2 value3 ...
		// must used with AssignedMode=AssignedRepeatable
		// Fields []Field

		// Flag can't appear with other flags, use Flag.Name
		// ExcludeWith []string

		meta.Flags[flag.Name] = f
	}
	metadata[name] = meta
	for _, cmd := range c.subCommands {
		cmd.GetMetadata(metadata)
	}
}

func (c *Command) GetSubCommand(s string) *Command {
	for _, cmd := range c.subCommands {
		if cmd.Name == s {
			return cmd
		}
	}
	return nil
}

func (c *Command) GetSuggestions(s string) []string {
	sr := NewSuggester(s, c.GetSuggestDistance())
	for _, cmd := range c.subCommands {
		sr.Apply(cmd.Name)
	}
	return sr.GetResults()
}

func (c *Command) GetSuggestDistance() int {
	if c.SuggestDistance < 0 {
		return 0
	} else if c.SuggestDistance == 0 {
		return DefaultSuggestDistance
	} else {
		return c.SuggestDistance
	}
}

func (c *Command) GetUsageWithParent() string {
	usage := c.Usage
	for p := c.parent; p != nil; p = p.parent {
		usage = p.Name + " " + usage
	}
	return usage
}

func (c *Command) ExecuteComplete(ctx *Context, args []string) {
	if strings.HasPrefix(ctx.completion.Current, "-") {
		for _, f := range ctx.flags.Flags() {
			if f.Hidden {
				continue
			}
			if !strings.HasPrefix("--"+f.Name, ctx.completion.Current) {
				continue
			}
			Printf(ctx.Stdout(), "--%s\n", f.Name)
		}
	} else {
		for _, sc := range c.subCommands {
			if sc.Hidden {
				continue
			}
			if !strings.HasPrefix(sc.Name, ctx.completion.Current) {
				continue
			}
			Printf(ctx.Stdout(), "%s\n", sc.Name)
		}
	}
}

func (c *Command) executeInner(ctx *Context, args []string) error {
	if c.RawArgs && ctx.completion == nil {
		if (ctx.help || rawArgsRequestHelp(ctx, args)) && !c.SkipDefaultHelp {
			return c.executeHelp(ctx, args)
		}
		return c.Run(ctx, args)
	}
	parser := NewParser(args, ctx)
	// allow unknown flags
	parser.SetAllowUnknown(c.EnableUnknownFlag)

	var current = parser.GetCurrent()
	// get next arg
	nextArg, _, err := parser.ReadNextArg()
	if err != nil {
		return err
	}

	// if next arg is help, run help
	if nextArg == "help" && !c.SkipDefaultHelp {
		ctx.help = true
		return c.executeInner(ctx, parser.GetRemains())
	}

	// if next args is not empty, try find sub commands
	if nextArg != "" {
		// if has sub command, run it
		subCommand := c.GetSubCommand(nextArg)
		if subCommand != nil {
			ctx.EnterCommand(subCommand)
			return subCommand.executeInner(ctx, parser.GetRemains())
		}

		// no sub command and command.Run == nil
		// raise error
		if c.Run == nil {
			// c.executeHelp(ctx, args, fmt.Errorf("unknown command: %s", nextArg))
			return NewInvalidCommandError(nextArg, ctx)
		}
	}

	var remainArgs []string
	if !c.KeepArgs {
		// cmd is find by args, try run cmd.Run
		// parse remain args
		remainArgs, err = parser.ReadAll()
		if diag := c.detachedValueDiagnostic(ctx, parser, nextArg, remainArgs, err); diag != nil {
			return diag
		}
		if err != nil {
			return fmt.Errorf("parse failed %s", err)
		}
	} else {
		remainArgs = args[current:]
	}

	// check flags
	err = ctx.CheckFlags()
	if err != nil {
		return err
	}

	if HelpFlag(ctx.Flags()).IsAssigned() {
		ctx.help = true
	}

	callArgs := make([]string, 0)
	if nextArg != "" {
		if !c.KeepArgs {
			callArgs = append(callArgs, nextArg)
		}
	}

	for _, s := range remainArgs {
		if s != "help" {
			callArgs = append(callArgs, s)
		} else {
			ctx.help = true
		}
	}

	if ctx.completion != nil {
		if c.AutoComplete != nil {
			ss := c.AutoComplete(ctx, callArgs)
			for _, s := range ss {
				Printf(ctx.Stdout(), "%s\n", s)
			}
		} else {
			c.ExecuteComplete(ctx, callArgs)
		}
		return nil
	}

	if ctx.help {
		if !c.SkipDefaultHelp {
			return c.executeHelp(ctx, callArgs)
		}
	} else if c.Run == nil {
		return c.executeHelp(ctx, callArgs)
	}

	return c.Run(ctx, callArgs)
}

func (c *Command) detachedValueDiagnostic(ctx *Context, p *Parser, first string, rest []string, parseErr error) error {
	if c.CheckDetachedValue == nil || first == "" || ctx.completion != nil || ctx.help || HelpFlag(ctx.Flags()).IsAssigned() {
		return nil
	}
	if parseErr != nil {
		// A repeated, unregistered numeric shorthand can itself stop parsing.
		// Every other parse error retains precedence.
		last := p.args[p.GetCurrent()-1]
		if len(last) != 2 || !negativeValuePrefix.MatchString(last) || ctx.Flags().GetByShorthand(rune(last[1])) != nil {
			return nil
		}
	}
	flag, value := ctx.detachedNegativeValue()
	if flag == "" {
		return nil
	}
	return c.CheckDetachedValue(ctx, append([]string{first}, rest...), flag, value, parseErr)
}

// rawArgsRequestHelp recognizes help only in option position, leaving values
// and everything following '--' to the command's own parser.
func rawArgsRequestHelp(ctx *Context, args []string) bool {
	for i := 0; i < len(args); i++ {
		token := args[i]
		if token == "--" {
			return false
		}
		if token == "--help" || token == "-h" {
			return true
		}
		key, _, inline := strings.Cut(token, "=")
		var flag *Flag
		if strings.HasPrefix(key, "--") {
			flag = ctx.Flags().Get(key[2:])
		} else if len(key) == 2 && key[0] == '-' {
			flag = ctx.Flags().GetByShorthand(rune(key[1]))
		}
		if flag != nil && flag.AssignedMode != AssignedNone && !inline {
			i++
		}
	}
	return false
}

func (c *Command) processError(ctx *Context, err error) {
	if ctx != nil && ctx.errorNormalizer != nil {
		err = ctx.errorNormalizer(err)
	}
	if e, ok := err.(StructuredError); ok {
		_ = e.RenderError(ctx.Stderr())
		Exit(e.ExitCode())
		return
	}

	var agentErr *AgentError
	if errors.As(err, &agentErr) {
		notices, complete := ctx.takeUpdateNotices()
		envelope := agentErr.Envelope()
		envelope.UpdateNotices = notices
		encodeErr := json.NewEncoder(ctx.Stderr()).Encode(envelope)
		complete(encodeErr == nil)
		Exit(agentErr.ExitCode())
		return
	}

	Errorf(ctx.Stderr(), "ERROR: %s\n", err.Error())
	exitCode := 1
	var suggestible SuggestibleError
	if errors.As(err, &suggestible) {
		PrintSuggestions(ctx, i18n.GetLanguage(), suggestible.GetSuggestions())
		exitCode = 2
	}
	// An error can be both suggestible and carry a tip (e.g. InvalidCommandError
	// prints "did you mean" suggestions and points to `<cmd> --help`). Print the
	// tip too, but keep the suggestible exit code when both apply.
	var withTip ErrorWithTip
	if errors.As(err, &withTip) {
		Noticef(ctx.Stderr(), "\n%s\n", withTip.GetTip(i18n.GetLanguage()))
		if exitCode == 1 {
			exitCode = 3
		}
	}
	if IsAIRecoveryEligible(err) {
		Printf(ctx.Stderr(), "\n%s\n", AIModeEnableTextHint)
	}
	ctx.RenderUpdateNotices(ctx.Stderr())
	Exit(exitCode)
}

func (c *Command) executeHelp(ctx *Context, args []string) error {
	if c.Help != nil {
		return c.Help(ctx, args)
	}

	c.PrintHead(ctx)
	c.PrintUsage(ctx)
	c.PrintSample(ctx)
	c.PrintSubCommands(ctx)
	c.PrintFlags(ctx)
	c.PrintTail(ctx)
	return nil
}
