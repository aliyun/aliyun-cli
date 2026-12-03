package updatecheck

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/cli/plugin"
	"github.com/aliyun/aliyun-cli/v3/cli/upgrade"
	"github.com/aliyun/aliyun-cli/v3/i18n"
	"github.com/stretchr/testify/require"
)

func TestExplicitCheckTextAndJSONPreservePartialResults(t *testing.T) {
	previous := i18n.GetLanguage()
	i18n.SetLanguage("en")
	t.Cleanup(func() { i18n.SetLanguage(previous) })
	for _, cached := range []bool{false, true} {
		for _, useJSON := range []bool{false, true} {
			t.Run(fmtCase(cached, useJSON), func(t *testing.T) {
				s := testService(t)
				s.CLI = func(context.Context, string) (upgrade.UpdateResult, error) {
					return upgrade.UpdateResult{Current: "3.5.3", Latest: "3.9.0", Target: "3.6.0", Status: "update_available", UpdateAvailable: true, Command: "aliyun upgrade"}, nil
				}
				refreshErr := errors.New("plugin index refresh failed")
				s.Plugins = func(context.Context, string, plugin.UpdateScope) (plugin.UpdateReport, error) {
					r := plugin.UpdateReport{Status: "complete", Fresh: true, Plugins: []plugin.UpdateResult{{
						Name: "example", Current: "1.0.0", Latest: "2.0.0", Status: "update_available", UpdateAvailable: true,
						Command: "aliyun plugin update --name example", InstalledMinCliVersion: "3.0.0", MinCliVersion: "3.8.0", RequiresCLIUpgrade: true,
					}}}
					if cached {
						r.Status, r.Fresh = "cached", false
						return r, refreshErr
					}
					return r, nil
				}
				var out, stderr bytes.Buffer
				ctx := cli.NewCommandContext(&out, &stderr)
				ctx.EnterCommand(upgrade.NewUpgradeCommand())
				ctx.Flags().Add(&cli.Flag{Name: cli.CLIOutputFlagName, AssignedMode: cli.AssignedOnce})
				ctx.Flags().Get(cli.CLIOutputFlagName).SetAssigned(useJSON)
				ctx.Flags().Get(cli.CLIOutputFlagName).SetValue("json")
				err := s.runCheck(ctx)
				if cached {
					require.ErrorIs(t, err, refreshErr)
				} else {
					require.NoError(t, err)
				}
				require.Empty(t, stderr.String()) // The command framework renders returned errors.
				require.NoFileExists(t, s.path(".reminders.json"))
				if useJSON {
					var report Report
					require.NoError(t, json.Unmarshal(out.Bytes(), &report))
					require.Contains(t, out.String(), "\n  \"schema_version\": 1,")
					require.Equal(t, "3.6.0", report.CLI.Target)
					require.Len(t, report.Plugins.Plugins, 1)
					require.True(t, report.Plugins.Plugins[0].RequiresCLIUpgrade)
					require.Equal(t, "aliyun extension update --name example", report.Plugins.Plugins[0].Command,
						"a cached legacy plugin command is rewritten to the unified guidance in JSON too")
					if cached {
						require.Equal(t, "partial", report.Status)
						require.Equal(t, "cached", report.Plugins.Status)
					} else {
						require.Equal(t, "complete", report.Status)
					}
					return
				}
				require.False(t, json.Valid(out.Bytes()))
				for _, want := range []string{"Current version: 3.5.3", "Latest version: 3.9.0", "Upgrade target: 3.6.0", "Upgrade again", "Current version: 1.0.0; latest version: 2.0.0", "requires CLI >= 3.8.0", "Upgrade the CLI first", "aliyun extension update --name example"} {
					require.Contains(t, out.String(), want)
				}
				require.NotContains(t, out.String(), "aliyun plugin update --name example")
				if cached {
					require.Contains(t, out.String(), "Incomplete; some checks failed")
					require.Contains(t, out.String(), "Using verified cache; remote refresh failed")
				} else {
					require.Contains(t, out.String(), "Update check: Complete")
				}
			})
		}
	}
}

func fmtCase(cached, json bool) string {
	name := "complete"
	if cached {
		name = "cached"
	}
	if json {
		return name + "/json"
	}
	return name + "/text"
}

func TestCheckSummaryDistinguishesEmptyFailedAndUnsupportedPlugins(t *testing.T) {
	previous := i18n.GetLanguage()
	i18n.SetLanguage("en")
	t.Cleanup(func() { i18n.SetLanguage(previous) })
	for _, tc := range []struct {
		name, status, want string
		plugins            []plugin.UpdateResult
	}{
		{name: "empty", status: "complete", want: "No extensions installed."},
		{name: "failed", status: "failed", want: "Extension update check failed."},
		{name: "unsupported", status: "complete", want: "Latest release does not support this platform", plugins: []plugin.UpdateResult{{Name: "other", Current: "1.0.0", Latest: "2.0.0", Status: "unsupported_platform"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			ctx := cli.NewCommandContext(&out, io.Discard)
			r := Report{Status: "partial", CLI: upgrade.UpdateResult{Status: "failed"}, Plugins: plugin.UpdateReport{Status: tc.status, Plugins: tc.plugins}}
			require.NoError(t, writeCheckReport(ctx, r))
			require.Contains(t, out.String(), tc.want)
			require.NotContains(t, out.String(), "Upgrade command:")
			if tc.status != "complete" {
				require.NotContains(t, out.String(), "No extensions installed.")
			}
		})
	}
}

func TestCheckSummaryChinese(t *testing.T) {
	previous := i18n.GetLanguage()
	i18n.SetLanguage("zh")
	t.Cleanup(func() { i18n.SetLanguage(previous) })
	var out bytes.Buffer
	ctx := cli.NewCommandContext(&out, io.Discard)
	r := Report{Status: "complete", CLI: upgrade.UpdateResult{Current: "3.5.3", Latest: "3.5.3", Status: "up_to_date"}, Plugins: plugin.UpdateReport{Status: "complete"}}
	require.NoError(t, writeCheckReport(ctx, r))
	require.Contains(t, out.String(), "更新检查：完成")
	require.Contains(t, out.String(), "当前版本：3.5.3")
	require.Contains(t, out.String(), "已是最新版本")
	require.Contains(t, out.String(), "未安装扩展。")
}

func TestCheckJSONMergesBothExtensionKinds(t *testing.T) {
	previous := i18n.GetLanguage()
	i18n.SetLanguage("en")
	t.Cleanup(func() { i18n.SetLanguage(previous) })
	var out, stderr bytes.Buffer
	ctx := cli.NewCommandContext(&out, &stderr)
	ctx.EnterCommand(upgrade.NewUpgradeCommand())
	ctx.Flags().Add(&cli.Flag{Name: cli.CLIOutputFlagName, AssignedMode: cli.AssignedOnce})
	ctx.Flags().Get(cli.CLIOutputFlagName).SetAssigned(true)
	ctx.Flags().Get(cli.CLIOutputFlagName).SetValue("json")
	checkedAt := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	r := Report{
		SchemaVersion: 1,
		Status:        "complete",
		CheckedAt:     checkedAt,
		Plugins: plugin.UpdateReport{Status: "complete", Fresh: true, Plugins: []plugin.UpdateResult{{
			Name: "fc", Type: plugin.PluginTypeGo, Current: "1.0.0", Latest: "2.0.0",
			Status: "update_available", UpdateAvailable: true, Command: "aliyun plugin update --name fc",
		}}},
		Extensions: ExtensionReport{Status: "complete", Extensions: []ExtensionStatus{
			{Name: "ecctl", Owner: "ecctl", Status: "update_available", Installed: "1.0.0", Latest: "2.0.0", VersionKind: "semver", Command: "aliyun extension update --name ecctl"},
			{Name: "missing", Status: "not_installed"},
			{Name: "broken", Status: "check_failed", Error: "registry unavailable", VersionKind: "fingerprint"},
		}},
	}
	require.NoError(t, writeCheckReport(ctx, r))

	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(out.Bytes(), &fields))
	require.Len(t, fields, 5, "the report keeps exactly schema_version/status/checked_at/cli/plugins")
	require.NotContains(t, fields, "extensions")

	var report Report
	require.NoError(t, json.Unmarshal(out.Bytes(), &report))
	require.Equal(t, "complete", report.Plugins.Status)
	require.True(t, report.Plugins.Fresh)
	require.Equal(t, checkedAt, report.Plugins.CheckedAt)
	byName := map[string]plugin.UpdateResult{}
	for _, entry := range report.Plugins.Plugins {
		byName[entry.Name] = entry
	}
	require.Len(t, byName, 3, "not-installed extensions are omitted from the unified list")
	require.Equal(t, "semver", byName["fc"].VersionKind, "self-managed plugins declare their version kind too")
	require.Equal(t, plugin.PluginTypeExternal, byName["ecctl"].Type)
	require.Equal(t, "ecctl", byName["ecctl"].Owner)
	require.Equal(t, "1.0.0", byName["ecctl"].Current)
	require.Equal(t, "2.0.0", byName["ecctl"].Latest)
	require.Equal(t, "aliyun extension update --name ecctl", byName["ecctl"].Command)
	require.True(t, byName["ecctl"].UpdateAvailable)
	require.Equal(t, "registry unavailable", byName["broken"].Error)
	require.Equal(t, "fingerprint", byName["broken"].VersionKind)
}
