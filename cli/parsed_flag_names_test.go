package cli

import (
	"errors"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCommandDetachedValueErrorPrecedence(t *testing.T) {
	diagnostic := errors.New("detached value rejected")
	for _, tc := range []struct {
		name     string
		tail     []string
		value    string
		parseErr bool
	}{
		{"range reaches diagnostic", []string{"--PortRange", "-1/-1"}, "-1/-1", false},
		{"repeated digit reaches diagnostic with original error", []string{"--PortRange", "-1", "--Other", "-1"}, "-1", true},
		{"inline value reaches command", []string{"--PortRange=-1/-1"}, "", false},
		{"unrelated parse error takes priority", []string{"--PortRange", "-1/-1", "--"}, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := &Command{Name: "aliyun", EnableUnknownFlag: true, Run: func(*Context, []string) error { return nil }}
			root.CheckDetachedValue = func(_ *Context, args []string, flag, value string, err error) error {
				require.Equal(t, []string{"ecs", "AuthorizeSecurityGroup"}, args)
				require.Equal(t, "--PortRange", flag)
				require.Equal(t, tc.value, value)
				require.Equal(t, tc.parseErr, err != nil)
				return diagnostic
			}
			ctx := NewCommandContext(io.Discard, io.Discard)
			ctx.EnterCommand(root)
			args := append([]string{"ecs", "AuthorizeSecurityGroup"}, tc.tail...)
			ctx.SetInvocationArgs(args)
			err := root.executeInner(ctx, args)
			switch {
			case tc.value != "":
				require.ErrorIs(t, err, diagnostic)
			case tc.parseErr:
				require.ErrorContains(t, err, "not support '--'")
			default:
				require.NoError(t, err)
			}
		})
	}
}

func TestDetachedNegativeValueFollowsActualFlagParsing(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  []string
		flag  string
		value string
	}{
		{"separate integer", []string{"--Count", "-2"}, "--Count", "-2"},
		{"separate range", []string{"--Tag.5.Value", "-1/-1"}, "--Tag.5.Value", "-1/-1"},
		{"negative decimal", []string{"--Ratio", "-0.25"}, "--Ratio", "-0.25"},
		{"equals is unambiguous", []string{"--Count=-1", "-2"}, "", ""},
		{"colon is unambiguous", []string{"--Count:-1", "-2"}, "", ""},
		{"registered flag owns its value", []string{"--declared", "-1/-1"}, "", ""},
		{"registered numeric shorthand wins", []string{"--Count", "-7"}, "", ""},
		{"non numeric dash", []string{"--Name", "-abc"}, "", ""},
		{"embedded negative", []string{"--Body", `{"v":-2}`}, "", ""},
		{"certificate is data", []string{"--Body", "---private", "-2"}, "", ""},
		{"positional", []string{"somewhere", "-2"}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := NewCommandContext(io.Discard, io.Discard)
			root := &Command{Name: "aliyun", EnableUnknownFlag: true}
			root.Flags().Add(&Flag{Name: "declared", AssignedMode: AssignedOnce})
			root.Flags().Add(&Flag{Name: "seven", Shorthand: '7', AssignedMode: AssignedNone})
			ctx.EnterCommand(root)
			ctx.SetInvocationArgs(append([]string{"ecs", "DescribeInstances"}, tc.args...))
			p := NewParser(tc.args, ctx)
			p.SetAllowUnknown(true)
			_, err := p.ReadAll()
			require.NoError(t, err)
			flag, value := ctx.detachedNegativeValue()
			require.Equal(t, tc.flag, flag)
			require.Equal(t, tc.value, value)
		})
	}
}

func TestParsedFlagNamesFollowActualParser(t *testing.T) {
	for _, test := range []struct {
		name  string
		args  []string
		want  []string
		fails bool
	}{
		{"case aliases and repeats", []string{"--Name=private", "--alias:private", "-n", "private", "--Name", "private"}, []string{"--Name", "--alias", "-n", "--Name"}, false},
		{"dash leading scalar", []string{"--Name", "-private-value"}, []string{"--Name"}, false},
		{"unknown dynamic names", []string{"--Name", "private", "--private-business-value", "private"}, []string{"--Name"}, false},
		{"assignment failure retains name", []string{"--Name", "one", "--Name", "two"}, []string{"--Name", "--Name"}, true},
		{"value assignment failure retains name", []string{"--switch=private"}, []string{"--switch"}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewCommandContext(io.Discard, io.Discard)
			command := &Command{Name: "aliyun", EnableUnknownFlag: true}
			mode := AssignedRepeatable
			if test.name == "assignment failure retains name" {
				mode = AssignedOnce
			}
			command.Flags().Add(&Flag{Name: "Name", Aliases: []string{"alias"}, Shorthand: 'n', AssignedMode: mode})
			command.Flags().Add(&Flag{Name: "switch", AssignedMode: AssignedNone})
			ctx.EnterCommand(command)
			ctx.SetInvocationArgs(test.args)
			parser := NewParser(test.args, ctx)
			_, err := parser.ReadAll()
			if err == nil {
				err = ctx.CheckFlags()
			}
			if test.fails {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, test.want, ctx.ParsedFlagNames(-1))
			names := ctx.ParsedFlagNames(-1)
			names[0] = "mutated"
			require.Equal(t, test.want, ctx.ParsedFlagNames(-1))
			ctx.SetInvocationArgs(nil)
			require.Empty(t, ctx.ParsedFlagNames(-1))
		})
	}
}

func TestParsedFlagNamesTrackNestedCommandPositions(t *testing.T) {
	root := &Command{Name: "aliyun"}
	root.Flags().Add(&Flag{Name: "profile", AssignedMode: AssignedOnce, Persistent: true})
	group := &Command{Name: "group"}
	group.Flags().Add(&Flag{Name: "region", AssignedMode: AssignedOnce, Persistent: true})
	leaf := &Command{Name: "leaf", Run: func(*Context, []string) error { return nil }}
	leaf.Flags().Add(&Flag{Name: "Name", AssignedMode: AssignedRepeatable})
	leaf.Flags().Add(&Flag{Name: "debug", AssignedMode: AssignedNone})
	group.AddSubCommand(leaf)
	root.AddSubCommand(group)
	ctx := NewCommandContext(io.Discard, io.Discard)
	ctx.EnterCommand(root)
	args := []string{"--profile", "private", "group", "--region=private", "leaf", "--Name:private", "--debug"}
	ctx.SetInvocationArgs(args)
	require.NoError(t, root.executeInner(ctx, args))
	require.Equal(t, []string{"--profile", "--region", "--Name", "--debug"}, ctx.ParsedFlagNames(-1))
	require.Equal(t, []string{"--profile"}, ctx.ParsedFlagNames(2))
	require.Equal(t, []string{"--profile", "--region"}, ctx.ParsedFlagNames(5))
}
