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
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/aliyun/aliyun-cli/v3/i18n"
)

//
// default help flag

func HelpFlag(fs *FlagSet) *Flag {
	return fs.Get("help")
}

func NewHelpFlag() *Flag {
	return &Flag{
		Name:         "help",
		Shorthand:    'h',
		Short:        i18n.T("print help", "打印帮助信息"),
		AssignedMode: AssignedNone,
	}
}

// CLI Command Context
type Context struct {
	help                bool
	flags               *FlagSet
	unknownFlags        *FlagSet
	command             *Command
	completion          *Completion
	stdout              io.Writer
	stderr              io.Writer
	errorNormalizer     func(error) error
	errorNormalizeArgs  []string
	invocationArgs      []string
	parsedFlags         []parsedFlagName
	parsedFlagValidator func(string) bool
	inConfigureMode     bool
	hasPluginSubCmd     bool
	hasPluginSubCmdSet  bool
	// agentName is detected once at process startup and propagated through the
	// command context. An empty value means the current environment was not
	// recognized as an agent environment.
	agentName string
	// use http instead of https
	insecure             bool
	runtimeEnvs          map[string]string
	updateNoticeProvider func() ([]UpdateNotice, func(bool))
	updateOwnerKind      string
	updateOwnerName      string
	compatibilityNotices []UpdateNotice
}

// SetInvocationArgs records the original argv passed to the root command.
// The copy remains available after generic parsing has consumed flags and is
// used by provider-first Help routing to preserve plugin and parameter tokens.
func (ctx *Context) SetInvocationArgs(args []string) {
	if ctx == nil {
		return
	}
	ctx.invocationArgs = append(ctx.invocationArgs[:0], args...)
	ctx.parsedFlags = nil
	ctx.parsedFlagValidator = nil
}

type parsedFlagName struct {
	name       string
	index      int
	registered bool
}

// ParsedFlagNames returns names matched to registered flags by the real parser,
// plus dynamic flags confirmed by the current command's parameter schema.
// A negative limit includes the entire invocation; otherwise only argv positions
// before limit are returned. Spelling, order, and repetitions are preserved.
func (ctx *Context) ParsedFlagNames(limit int) []string {
	if ctx == nil {
		return nil
	}
	var names []string
	for _, flag := range ctx.parsedFlags {
		if (limit < 0 || flag.index < limit) && (flag.registered ||
			ctx.parsedFlagValidator != nil && ctx.parsedFlagValidator(flag.name)) {
			names = append(names, flag.name)
		}
	}
	return names
}

// SetParsedFlagValidator binds the already loaded command parameter schema to
// dynamic flag occurrences. It affects observation only, never flag parsing.
// SetInvocationArgs clears the validator before the next invocation.
func (ctx *Context) SetParsedFlagValidator(validator func(string) bool) {
	if ctx != nil {
		ctx.parsedFlagValidator = validator
	}
}

func (ctx *Context) recordParsedFlag(name string, index, tailLength int, registered bool) {
	// Command parsers consume suffixes of the invocation as they enter children.
	ctx.parsedFlags = append(ctx.parsedFlags, parsedFlagName{
		name: name, index: len(ctx.invocationArgs) - tailLength + index, registered: registered,
	})
}

var negativeValuePrefix = regexp.MustCompile(`^-[0-9]`)

// Only consider separate values following dynamic long flags actually seen by
// the parser. Registered flags and their aliases keep their own value grammar.
func (ctx *Context) detachedNegativeValue() (string, string) {
	for i, f := range ctx.parsedFlags {
		if f.registered || !strings.HasPrefix(f.name, "--") || f.index < 0 || f.index+1 >= len(ctx.invocationArgs) ||
			ctx.invocationArgs[f.index] != f.name { // excludes --name=value and --name:value
			continue
		}
		value := ctx.invocationArgs[f.index+1]
		if !negativeValuePrefix.MatchString(value) {
			continue
		}
		if i+1 < len(ctx.parsedFlags) && ctx.parsedFlags[i+1].index == f.index+1 && ctx.parsedFlags[i+1].registered {
			continue // a declared shorthand is a flag, not a detached value
		}
		return f.name, value
	}
	return "", ""
}

// InvocationArgs returns a defensive copy of the root invocation argv.
func (ctx *Context) InvocationArgs() []string {
	if ctx == nil {
		return nil
	}
	return append([]string(nil), ctx.invocationArgs...)
}

func (ctx *Context) SetAgentName(name string) {
	if ctx == nil {
		return
	}
	ctx.agentName = strings.TrimSpace(name)
}

func (ctx *Context) AgentName() string {
	if ctx == nil {
		return ""
	}
	return ctx.agentName
}

func (ctx *Context) IsAgent() bool {
	return ctx != nil && ctx.agentName != ""
}

func (ctx *Context) Insecure() bool {
	return ctx.insecure
}

func (ctx *Context) SetInsecure(insecure bool) {
	ctx.insecure = insecure
}

func (ctx *Context) SetRuntimeEnvs(envs map[string]string) {
	ctx.runtimeEnvs = envs
}

func (ctx *Context) GetRuntimeEnvs() map[string]string {
	return ctx.runtimeEnvs
}

func (ctx *Context) InConfigureMode() bool {
	return ctx.inConfigureMode
}

func NewCommandContext(stdout io.Writer, stderr io.Writer) *Context {
	return &Context{
		flags:        NewFlagSet(),
		unknownFlags: nil,
		stdout:       stdout,
		stderr:       stderr,
		runtimeEnvs:  make(map[string]string),
	}
}

func (ctx *Context) SetUnknownFlags(flags *FlagSet) {
	ctx.unknownFlags = flags
}

func (ctx *Context) IsHelp() bool {
	return ctx.help
}

func (ctx *Context) Command() *Command {
	return ctx.command
}

func (ctx *Context) Completion() *Completion {
	return ctx.completion
}

func (ctx *Context) Flags() *FlagSet {
	return ctx.flags
}

func (ctx *Context) Stdout() io.Writer {
	return ctx.stdout
}

func (ctx *Context) Stderr() io.Writer {
	return ctx.stderr
}

// SetErrorNormalizationArgs records the parsed command identity used by a
// root error adapter. Values are copied so callers cannot mutate the context.
func (ctx *Context) SetErrorNormalizationArgs(args []string) {
	ctx.errorNormalizeArgs = append(ctx.errorNormalizeArgs[:0], args...)
}

func (ctx *Context) UnknownFlags() *FlagSet {
	return ctx.unknownFlags
}

func (ctx *Context) SetCompletion(completion *Completion) {
	ctx.completion = completion
}

// Before go into the sub command, we need traverse flags and merge with parent
func (ctx *Context) EnterCommand(cmd *Command) {
	ctx.command = cmd
	if !cmd.EnableUnknownFlag {
		ctx.unknownFlags = nil
	} else if ctx.unknownFlags == nil {
		ctx.unknownFlags = NewFlagSet()
	}

	if cmd.DisablePersistentFlags {
		ctx.flags = cmd.Flags().mergeWith(nil, nil) // disable persistent flags from parent, for plugin command
	} else {
		ctx.flags = cmd.Flags().mergeWith(ctx.flags, func(f *Flag) bool {
			return f.Persistent
		})
	}
	ctx.flags.Add(NewHelpFlag())
}

func (ctx *Context) CheckFlags() error {
	for _, f := range ctx.flags.Flags() {
		if !f.IsAssigned() {
			if f.Required {
				return fmt.Errorf("missing flag --%s", f.Name)
			}
		} else {
			if err := f.checkFields(); err != nil {
				return err
			}
			if len(f.ExcludeWith) > 0 {
				for _, es := range f.ExcludeWith {
					if _, ok := ctx.flags.GetValue(es); ok {
						cause := fmt.Errorf("flag --%s is exclusive with --%s", f.Name, es)
						return &InvalidOptionCombinationError{
							Options: []string{"--" + f.Name, "--" + es},
							Err:     cause,
						}
					}
				}
			}
		}
	}
	return nil
}

func (ctx *Context) detectFlag(name string) (*Flag, error) {
	flag := ctx.flags.Get(name)

	if flag != nil {
		return flag, nil
	}
	if ctx.unknownFlags != nil {
		if ctx.HasPluginSubCommand() {
			if f := ctx.unknownFlags.Get(name); f != nil {
				return f, nil
			}
			f, err := ctx.unknownFlags.AddByName(name)
			if err != nil {
				return nil, err
			}
			f.dynamicUnknown = true
			f.allowRepeatedUnknown = true
			return f, nil
		}
		f, err := ctx.unknownFlags.AddByName(name)
		if err != nil {
			return nil, err
		}
		f.dynamicUnknown = true
		return f, nil
	}
	return nil, NewInvalidFlagError(name, ctx)
}

func (ctx *Context) detectFlagByShorthand(ch rune) (*Flag, error) {
	flag := ctx.flags.GetByShorthand(ch)
	if flag != nil {
		return flag, nil
	}
	if ctx.command != nil && ctx.command.EnableUnknownFlag && ctx.unknownFlags != nil {
		shName := string(ch)
		if ctx.HasPluginSubCommand() {
			if f := ctx.unknownFlags.Get(shName); f != nil {
				return f, nil
			}
			f, err := ctx.unknownFlags.AddByName(shName)
			if err != nil {
				return nil, err
			}
			f.dynamicUnknown = true
			f.allowRepeatedUnknown = true
			return f, nil
		}
		f, err := ctx.unknownFlags.AddByName(shName)
		if err != nil {
			return nil, err
		}
		f.dynamicUnknown = true
		return f, nil
	}
	return nil, fmt.Errorf("unknown flag -%s", string(ch))
}

// HasPluginSubCommand checks whether the current invocation targets a plugin subcommand.
// The result is computed once from os.Args and cached.
// Plugin subcommands are all lowercase (e.g. "list-tag-resources"),
// as opposed to OpenAPI PascalCase (e.g. "DescribeInstances").
// Pattern: aliyun [help] <product> <subcommand> [flags...]
func (ctx *Context) HasPluginSubCommand() bool {
	if ctx.hasPluginSubCmdSet {
		return ctx.hasPluginSubCmd
	}
	ctx.hasPluginSubCmdSet = true
	ctx.hasPluginSubCmd = detectPluginSubCommand()
	return ctx.hasPluginSubCmd
}

func detectPluginSubCommand() bool {
	return isPluginSubCommandArgs(os.Args[1:])
}

func isPluginSubCommandArgs(args []string) bool {
	if len(args) > 0 && args[0] == "help" {
		args = args[1:]
	}
	if len(args) < 2 {
		return false
	}
	if strings.HasPrefix(args[0], "-") {
		return false
	}
	subCmd := args[1]
	if strings.HasPrefix(subCmd, "-") {
		return false
	}
	if strings.ToLower(subCmd) != subCmd {
		return false
	}
	upper := strings.ToUpper(subCmd)
	return upper != "GET" && upper != "POST" && upper != "PUT" && upper != "DELETE"
}

func (ctx *Context) SetInConfigureMode(mode bool) {
	ctx.inConfigureMode = mode
}

func (ctx *Context) SetCommand(cmd *Command) {
	ctx.command = cmd
	if ctx.command == nil {
		ctx.flags = NewFlagSet()
	} else {
		if cmd.DisablePersistentFlags {
			ctx.flags = cmd.Flags().mergeWith(nil, nil) // disable persistent flags from parent, for plugin command
		} else {
			ctx.flags = ctx.command.Flags().mergeWith(ctx.flags, func(f *Flag) bool {
				return f.Persistent
			})
		}
		ctx.flags.Add(NewHelpFlag())
	}
	if !ctx.command.EnableUnknownFlag {
		ctx.unknownFlags = nil
	} else if ctx.unknownFlags == nil {
		ctx.unknownFlags = NewFlagSet()
	}
}
