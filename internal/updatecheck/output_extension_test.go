package updatecheck

import (
	"bytes"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/i18n"
	"github.com/stretchr/testify/require"
)

func renderExtensionReport(t *testing.T, report ExtensionReport) string {
	t.Helper()
	previous := i18n.GetLanguage()
	i18n.SetLanguage("en")
	t.Cleanup(func() { i18n.SetLanguage(previous) })
	var out, stderr bytes.Buffer
	ctx := cli.NewCommandContext(&out, &stderr)
	require.NoError(t, writeCheckReport(ctx, Report{SchemaVersion: 1, Status: report.Status, Extensions: report}))
	return out.String()
}

func TestExtensionReportTextRendersEveryStatus(t *testing.T) {
	text := renderExtensionReport(t, ExtensionReport{Status: "complete", Extensions: []ExtensionStatus{
		{Name: "ecctl", Status: "update_available", Installed: "1.0.0", Latest: "2.0.0", Command: "aliyun extension update --name ecctl"},
		{Name: "outdated", Status: "update_available", Installed: "", Latest: "2.0.0"},
		{Name: "current", Status: "up_to_date", Installed: "2.0.0"},
		{Name: "missing", Status: "not_installed"},
		{Name: "external", Status: "external"},
		{Name: "off", Status: "disabled"},
		{Name: "unknown", Status: "unknown_version"},
		{Name: "broken", Status: "check_failed", Error: "registry unavailable"},
		{Name: "unlisted", Status: "not_in_source"},
		{Name: "prerelease", Status: "no_stable_release"},
		{Name: "silent", Status: "check_failed"},
		{Name: "slow", Status: "pending"},
		{Name: "", Status: "unexpected"},
	}})
	for _, want := range []string{
		"Extensions",
		"ecctl\n    Current version: 1.0.0; latest version: 2.0.0",
		"Status: Update available",
		"Upgrade command: aliyun extension update --name ecctl",
		"outdated\n    Current version: -; latest version: 2.0.0",
		"current\n    Current version: 2.0.0; latest version: -",
		"Status: Up to date",
		"external\n    Current version: -; latest version: -",
		"Status: Installed outside the CLI; skipped",
		"off\n    Current version: -; latest version: -",
		"Status: Check disabled",
		"unknown\n    Current version: -; latest version: -",
		"Status: Cannot confirm version",
		"broken\n    Current version: -; latest version: -",
		"Status: Check failed: registry unavailable",
		"Status: Not found in the configured source",
		"Status: No stable release",
		"Status: Check failed\n",
		"Status: Check did not finish",
		"-\n    Current version: -; latest version: -",
		"Status: Unknown",
	} {
		require.Contains(t, text, want)
	}
	require.NotContains(t, text, "missing", "not-installed extensions are not listed")
}

func TestExtensionReportTextLabelsNonSemanticVersions(t *testing.T) {
	text := renderExtensionReport(t, ExtensionReport{Status: "complete", Extensions: []ExtensionStatus{
		{Name: "mseutil", Status: "update_available", Installed: "etag-a", Latest: "etag-b", VersionKind: "fingerprint"},
		{Name: "acr-skill", Status: "up_to_date", Installed: "1.0.0-abc", VersionKind: "version_commit"},
		{Name: "appmanager", Status: "up_to_date", Installed: "1.0.0", VersionKind: "pep440"},
		{Name: "ecctl", Status: "up_to_date", Installed: "2.0.0", VersionKind: "semver"},
	}})
	require.Contains(t, text, "mseutil [fingerprint]")
	require.Contains(t, text, "acr-skill [version_commit]")
	require.Contains(t, text, "appmanager [pep440]")
	require.Contains(t, text, "ecctl\n    Current version: 2.0.0", "a semantic version needs no label")
}

func TestExtensionReportTextRendersEmptyAndFailedSections(t *testing.T) {
	empty := renderExtensionReport(t, ExtensionReport{Status: "complete"})
	require.Contains(t, empty, "No extensions installed.")

	partial := renderExtensionReport(t, ExtensionReport{Status: "partial"})
	require.Contains(t, partial, "Incomplete; some extension checks failed.")

	skipped := renderExtensionReport(t, ExtensionReport{Status: "skipped"})
	require.Contains(t, skipped, "No extensions installed.",
		"a skipped extension check with no installed extension has nothing to report")
}
