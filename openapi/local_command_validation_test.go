package openapi

import (
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/stretchr/testify/require"
)

func TestLegacyDetachedValueDiagnostic(t *testing.T) {
	const flag = "--AcceptLanguage"
	for _, tc := range []struct {
		name   string
		before []string
		value  string
		after  []string
		hint   string
		exit   int
	}{
		{"range", []string{"demo", "DescribeRegions"}, "-1/-1", nil, flag + "=-1/-1", 2},
		{"single digit", []string{"demo", "DescribeRegions"}, "-2", nil, flag + "=-2", 2},
		{"repeated digit on dynamic flags", []string{"demo", "DescribeRegions"}, "-1", []string{"--Tags.1.Key", "-1"}, flag + "=-1", 1},
		{"registered body consumes its own negative value", []string{"demo", "DescribeRegions"}, "-1", []string{"--body", "-1"}, flag + "=-1", 2},
		{"force masks arbitrary values", []string{"demo", "MissingAPI", "--force"}, "-123private", nil, flag + "=-1", 2},
		{"earlier unknown flag takes precedence", []string{"demo", "DescribeRegions", "--Typo", "x"}, "-2", nil, "", 0},
		{"unknown API takes precedence", []string{"demo", "MissingAPI"}, "-2", nil, "", 0},
		{"kebab owns its arguments", []string{"demo", "describe-regions"}, "-2", nil, "", 0},
		{"raw HTTP owns its arguments", []string{"demo", "PATCH"}, "-2", nil, "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd, ctx, _, _ := newCanonicalHelpTestContext(t)
			ctx.Command().EnableUnknownFlag = true
			ctx.SetUnknownFlags(cli.NewFlagSet())
			args := append(append(tc.before, flag, tc.value), tc.after...)
			ctx.SetInvocationArgs(args)
			parser := cli.NewParser(args, ctx)
			parser.SetAllowUnknown(true)
			positionals, parseErr := parser.ReadAll()
			require.Equal(t, tc.exit == 1, parseErr != nil, "only a repeated digit should fail in the parser")
			err := cmd.checkLegacyDetachedValue(ctx, positionals, flag, tc.value, parseErr)
			if tc.hint == "" {
				require.NoError(t, err)
				return
			}
			var invalid *InvalidArgumentError
			require.ErrorAs(t, err, &invalid)
			require.Equal(t, flag, invalid.Flag)
			require.ErrorContains(t, err, tc.hint)
			require.NotContains(t, err.Error(), "private")
			if tc.value == "-2" {
				var suggest cli.SuggestibleError
				require.ErrorAs(t, err, &suggest)
				require.Empty(t, suggest.GetSuggestions())
			}
			var agent *cli.AgentError
			require.ErrorAs(t, normalizeAgentError(err, positionals), &agent)
			require.Equal(t, tc.exit, agent.ExitCode())
			require.Contains(t, agent.Envelope().Message, tc.hint)
		})
	}
}
