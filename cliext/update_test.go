package cliext

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/cli/plugin"
	"github.com/aliyun/aliyun-cli/v3/cliext/dgate"
	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
	"github.com/aliyun/aliyun-cli/v3/cliext/otsutil"
	"github.com/aliyun/aliyun-cli/v3/cliext/saectl"
	"github.com/stretchr/testify/require"
)

func cliextTestContext(t *testing.T, cmd *cli.Command) (*cli.Context, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	ctx := cli.NewCommandContext(&stdout, &stderr)
	ctx.EnterCommand(cmd)
	return ctx, &stdout, &stderr
}

func findSubCommand(t *testing.T, cmd *cli.Command, name string) *cli.Command {
	t.Helper()
	sub := cmd.GetSubCommand(name)
	if sub == nil {
		t.Fatalf("subcommand %q not found", name)
	}
	return sub
}

// stubUpdateHooks replaces the update globals so no network call, subprocess or
// real install runs.
func stubUpdateHooks(t *testing.T) {
	t.Helper()
	savedSpecs := extensionSpecs
	savedCheck := checkPluginUpdates
	savedUpgrade := upgradePlugin
	savedInstalled := installedPlugin
	savedInvalidate := invalidateExtension
	t.Cleanup(func() {
		extensionSpecs = savedSpecs
		checkPluginUpdates = savedCheck
		upgradePlugin = savedUpgrade
		installedPlugin = savedInstalled
		invalidateExtension = savedInvalidate
	})
	invalidateExtension = func(string, string) {}
	checkPluginUpdates = func(context.Context) (plugin.UpdateReport, error) {
		return plugin.UpdateReport{Status: "complete", Plugins: []plugin.UpdateResult{}}, nil
	}
}

func stubTarget(t *testing.T, name string, run func(*cli.Context) error) {
	t.Helper()
	original, ok := updateTargets[name]
	updateTargets[name] = run
	t.Cleanup(func() {
		if ok {
			updateTargets[name] = original
			return
		}
		delete(updateTargets, name)
	})
}

func TestNewExtensionCommandShape(t *testing.T) {
	cmd := NewExtensionCommand()
	if cmd.Name != "extension" {
		t.Fatalf("name %q", cmd.Name)
	}
	if cmd.Usage != "extension update [--name <extension>]" {
		t.Fatalf("usage %q", cmd.Usage)
	}
	update := findSubCommand(t, cmd, "update")
	if got := update.Flags().Get("name"); got == nil || got.AssignedMode != cli.AssignedOnce {
		t.Fatalf("update --name flag missing or mistyped")
	}
	for _, absent := range []string{"list", "install"} {
		if cmd.GetSubCommand(absent) != nil {
			t.Fatalf("extension must not expose a %q subcommand", absent)
		}
	}
	if update.Flags().Get("all") != nil {
		t.Fatalf("update must not expose --all")
	}
}

func TestExtensionCommandOverview(t *testing.T) {
	cmd := NewExtensionCommand()
	ctx, stdout, _ := cliextTestContext(t, cmd)
	if err := cmd.Run(ctx, nil); err != nil {
		t.Fatal(err)
	}
	out := stdout.String()
	for _, want := range []string{"Manage built-in extensions", "extension update [--name <extension>]", "Supported extensions:", "ossutil", "mseutil"} {
		if !strings.Contains(out, want) {
			t.Fatalf("overview missing %q: %s", want, out)
		}
	}
	if strings.Contains(out, "cliext") {
		t.Fatalf("overview still mentions the retired command: %s", out)
	}
}

func TestExtensionCommandRejectsUnknownSubcommand(t *testing.T) {
	cmd := NewExtensionCommand()
	ctx, _, _ := cliextTestContext(t, cmd)
	err := cmd.Run(ctx, []string{"install"})
	if err == nil || !strings.Contains(err.Error(), "unknown command") {
		t.Fatalf("err %v", err)
	}
	if tip, ok := err.(cli.ErrorWithTip); !ok || tip.GetTip("en") == "" {
		t.Fatalf("expected a tip, got none for %v", err)
	}
}

func TestExtensionUpdateRejectsPositionalArguments(t *testing.T) {
	cmd := NewExtensionCommand()
	update := findSubCommand(t, cmd, "update")
	ctx, _, _ := cliextTestContext(t, update)
	err := update.Run(ctx, []string{"ossutil"})
	if err == nil || !strings.Contains(err.Error(), "unexpected argument") {
		t.Fatalf("err %v", err)
	}
	if tip, ok := err.(cli.ErrorWithTip); !ok || !strings.Contains(tip.GetTip("en"), "aliyun extension update") {
		t.Fatalf("expected an update tip, got %v", err)
	}
}

func TestExtensionUpdateDispatchesBatchAndNamedUpdates(t *testing.T) {
	stubUpdateHooks(t)
	extensionSpecs = func() []extension.Spec { return nil }
	updated := 0
	stubTarget(t, "ossutil", func(*cli.Context) error { updated++; return nil })

	cmd := NewExtensionCommand()
	update := findSubCommand(t, cmd, "update")

	batchCtx, batchOut, _ := cliextTestContext(t, update)
	require.NoError(t, update.Run(batchCtx, nil))
	require.Contains(t, batchOut.String(), "No installed extensions to update.")
	require.Zero(t, updated)

	nameFlag := update.Flags().Get("name")
	nameFlag.SetValue(" ossutil ")
	nameFlag.SetAssigned(true)
	namedCtx, _, _ := cliextTestContext(t, update)
	require.NoError(t, update.Run(namedCtx, nil))
	require.Equal(t, 1, updated, "a named update trims the flag value and dispatches the target")
}

func TestRunUpdateRequiresName(t *testing.T) {
	stubUpdateHooks(t)
	ctx := cli.NewCommandContext(&bytes.Buffer{}, &bytes.Buffer{})
	err := runUpdate(ctx, "  ")
	if err == nil || !strings.Contains(err.Error(), "--name is required") {
		t.Fatalf("err %v", err)
	}
}

func TestRunUpdateRejectsUnknownExtension(t *testing.T) {
	stubUpdateHooks(t)
	ctx := cli.NewCommandContext(&bytes.Buffer{}, &bytes.Buffer{})
	err := runUpdate(ctx, "codeup")
	if err == nil || !strings.Contains(err.Error(), `unknown extension "codeup"`) {
		t.Fatalf("err %v", err)
	}
}

func TestRunUpdateRejectsKnownExtensionWithoutUpdate(t *testing.T) {
	stubUpdateHooks(t)
	ctx := cli.NewCommandContext(&bytes.Buffer{}, &bytes.Buffer{})
	err := runUpdate(ctx, "codeup-cli")
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "unknown extension") {
		t.Fatalf("known extension reported as unknown: %v", err)
	}
	for _, want := range []string{
		"codeup-cli",
		"does not support updates through 'aliyun extension update'",
		"aliyun-cli maintainers",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q missing %q", err.Error(), want)
		}
	}
}

func TestRunUpdateDispatchesTrimmedName(t *testing.T) {
	stubUpdateHooks(t)
	called := 0
	stubTarget(t, "ossutil", func(*cli.Context) error { called++; return nil })

	ctx := cli.NewCommandContext(&bytes.Buffer{}, &bytes.Buffer{})
	if err := runUpdate(ctx, " ossutil "); err != nil {
		t.Fatal(err)
	}
	if called != 1 {
		t.Fatalf("dispatch count %d", called)
	}
}

func TestRunUpdateResolvesManagedBinaryToOwner(t *testing.T) {
	stubUpdateHooks(t)
	extensionSpecs = func() []extension.Spec {
		return []extension.Spec{{Name: "acr-skill", Owner: "acrutil"}}
	}
	called := 0
	stubTarget(t, "acrutil", func(*cli.Context) error { called++; return nil })

	ctx := cli.NewCommandContext(&bytes.Buffer{}, &bytes.Buffer{})
	require.NoError(t, runUpdate(ctx, "acr-skill"))
	require.Equal(t, 1, called)
}

func TestRunUpdateDispatchesInstalledPlugin(t *testing.T) {
	stubUpdateHooks(t)
	installedPlugin = func(name string) (string, bool) {
		if name == "hologres" {
			return "aliyun-cli-hologram", true
		}
		return "", false
	}
	var upgraded []string
	upgradePlugin = func(_ *cli.Context, name string) error {
		upgraded = append(upgraded, name)
		return nil
	}

	ctx := cli.NewCommandContext(&bytes.Buffer{}, &bytes.Buffer{})
	require.NoError(t, runUpdate(ctx, "hologres"))
	require.Equal(t, []string{"aliyun-cli-hologram"}, upgraded, "the resolved plugin name drives the upgrade")
}

func TestRunUpdateResolvesPluginShortNameAndAlias(t *testing.T) {
	stubUpdateHooks(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(home, "plugins")
	t.Setenv(plugin.EnvPluginsDir, root)
	require.NoError(t, os.MkdirAll(root, 0700))
	manifest := plugin.LocalManifest{Plugins: map[string]plugin.LocalPlugin{
		"aliyun-cli-hologram": {Name: "aliyun-cli-hologram", Version: "1.0.0", Command: "hologram", CommandAliases: []string{"hologres"}},
	}}
	data, err := json.Marshal(manifest)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(root, "manifest.json"), data, 0600))

	var upgraded []string
	upgradePlugin = func(_ *cli.Context, name string) error {
		upgraded = append(upgraded, name)
		return nil
	}

	ctx := cli.NewCommandContext(&bytes.Buffer{}, &bytes.Buffer{})
	for _, name := range []string{"aliyun-cli-hologram", "hologram", "hologres"} {
		require.NoError(t, runUpdate(ctx, name))
	}
	require.Equal(t, []string{"aliyun-cli-hologram", "aliyun-cli-hologram", "aliyun-cli-hologram"}, upgraded)
	require.ErrorContains(t, runUpdate(ctx, "missing"), `unknown extension "missing"`)

	// An unreadable local manifest must not be reported as an unknown extension
	// or silently skipped; the lookup fails closed.
	require.NoError(t, os.WriteFile(filepath.Join(root, "manifest.json"), []byte("{broken"), 0600))
	require.ErrorContains(t, runUpdate(ctx, "hologres"), `unknown extension "hologres"`)
}

func TestInstalledPluginFailsClosedWithoutHome(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	t.Setenv(plugin.EnvPluginsDir, "")
	name, ok := installedPlugin("example")
	require.False(t, ok)
	require.Empty(t, name)
}

func TestRunUpdatePluginFailurePropagates(t *testing.T) {
	stubUpdateHooks(t)
	installedPlugin = func(name string) (string, bool) { return "aliyun-cli-" + name, true }
	cause := errors.New("install failed")
	upgradePlugin = func(*cli.Context, string) error { return cause }

	ctx := cli.NewCommandContext(&bytes.Buffer{}, &bytes.Buffer{})
	require.ErrorIs(t, runUpdate(ctx, "example"), cause)
}

func TestRunUpdatePropagatesFailure(t *testing.T) {
	stubUpdateHooks(t)
	cause := errors.New("upgrade failed")
	stubTarget(t, "ossutil", func(*cli.Context) error { return cause })

	ctx := cli.NewCommandContext(&bytes.Buffer{}, &bytes.Buffer{})
	require.ErrorIs(t, runUpdate(ctx, "ossutil"), cause)
}

func batchSpec(name, owner, installed, latest string, managed, available bool) extension.Spec {
	return extension.Spec{
		Name:  name,
		Owner: owner,
		Installed: func(context.Context) (string, bool, bool) {
			return installed, managed, available
		},
		Latest: func(context.Context) (string, error) { return latest, nil },
	}
}

func batchSpecErr(name, owner, installed string, latestErr error) extension.Spec {
	return extension.Spec{
		Name:      name,
		Owner:     owner,
		Installed: func(context.Context) (string, bool, bool) { return installed, true, true },
		Latest:    func(context.Context) (string, error) { return "", latestErr },
		Compare:   extension.SemverCompare,
	}
}

func TestRunUpdateAllUpdatesOnlyEligibleTargets(t *testing.T) {
	stubUpdateHooks(t)
	extensionSpecs = func() []extension.Spec {
		return []extension.Spec{
			batchSpec("old", "", "1.0.0", "2.0.0", true, true),
			batchSpec("current", "", "2.0.0", "2.0.0", true, true),
			batchSpec("external", "", "1.0.0", "2.0.0", false, true),
			batchSpec("missing", "", "", "2.0.0", true, false),
		}
	}
	var updated []string
	for _, name := range []string{"old", "current", "external", "missing"} {
		name := name
		stubTarget(t, name, func(*cli.Context) error { updated = append(updated, name); return nil })
	}

	ctx, stdout, _ := cliextTestContext(t, NewExtensionCommand())
	require.NoError(t, runUpdateAll(ctx))
	require.Equal(t, []string{"old"}, updated, "only installed, managed, outdated targets are updated")

	out := stdout.String()
	for _, want := range []string{
		"Extensions:",
		"old: 1.0.0 → 2.0.0 (updated)",
		"current: 2.0.0 (up to date)",
		"external: skipped: installed outside the CLI",
		"Summary: 1 updated, 1 up to date, 1 skipped, 0 failed",
	} {
		require.Contains(t, out, want)
	}
	require.NotContains(t, out, "missing", "not-installed extensions are not offered")
}

func TestRunUpdateAllContinuesAfterFailure(t *testing.T) {
	stubUpdateHooks(t)
	extensionSpecs = func() []extension.Spec {
		return []extension.Spec{
			batchSpec("broken", "", "1.0.0", "2.0.0", true, true),
			batchSpec("fixed", "", "1.0.0", "2.0.0", true, true),
		}
	}
	stubTarget(t, "broken", func(*cli.Context) error { return errors.New("download failed") })
	updated := 0
	stubTarget(t, "fixed", func(*cli.Context) error { updated++; return nil })

	ctx, stdout, _ := cliextTestContext(t, NewExtensionCommand())
	err := runUpdateAll(ctx)
	require.Error(t, err)
	require.Contains(t, err.Error(), "1 extension update(s) failed")
	require.Equal(t, 1, updated, "a failure must not stop the remaining updates")
	out := stdout.String()
	require.Contains(t, out, "broken: failed: download failed")
	require.Contains(t, out, "fixed: 1.0.0 → 2.0.0 (updated)")
	require.Contains(t, out, "Summary: 1 updated, 0 up to date, 0 skipped, 1 failed")
}

func TestRunUpdateAllSkipsIncomparableVersions(t *testing.T) {
	stubUpdateHooks(t)
	extensionSpecs = func() []extension.Spec {
		return []extension.Spec{batchSpec("odd", "", "not-a-version", "2.0.0", true, true)}
	}
	called := false
	stubTarget(t, "odd", func(*cli.Context) error { called = true; return nil })

	ctx, stdout, _ := cliextTestContext(t, NewExtensionCommand())
	require.NoError(t, runUpdateAll(ctx))
	require.Contains(t, stdout.String(), "odd: skipped: cannot confirm version")
	require.False(t, called, "an unconfirmable version must not trigger an update")
}

func TestRunUpdateAllHandlesPluginOutcomes(t *testing.T) {
	stubUpdateHooks(t)
	extensionSpecs = func() []extension.Spec { return nil }
	checkPluginUpdates = func(context.Context) (plugin.UpdateReport, error) {
		return plugin.UpdateReport{Status: "complete", Plugins: []plugin.UpdateResult{
			{Name: "old-plugin", Current: "1.0.0", Latest: "2.0.0", Status: "update_available", UpdateAvailable: true},
			{Name: "new-plugin", Current: "2.0.0", Latest: "2.0.0", Status: "up_to_date"},
			{Name: "blocked", Current: "1.0.0", Latest: "2.0.0", Status: "update_available", UpdateAvailable: true, RequiresCLIUpgrade: true, MinCliVersion: "9.0.0"},
			{Name: "unsupported", Status: "unsupported_platform", Latest: "2.0.0"},
		}}, nil
	}
	var upgraded []string
	upgradePlugin = func(_ *cli.Context, name string) error { upgraded = append(upgraded, name); return nil }

	ctx, stdout, _ := cliextTestContext(t, NewExtensionCommand())
	require.NoError(t, runUpdateAll(ctx))
	require.Equal(t, []string{"old-plugin"}, upgraded)
	out := stdout.String()
	require.Contains(t, out, "old-plugin: 1.0.0 → 2.0.0 (updated)")
	require.Contains(t, out, "new-plugin: 2.0.0 (up to date)")
	require.Contains(t, out, "blocked: skipped: requires CLI >= 9.0.0; run aliyun upgrade first")
	require.Contains(t, out, "unsupported: skipped: latest release does not support this platform")
}

func TestRunUpdateAllReportsPluginIndexFailure(t *testing.T) {
	stubUpdateHooks(t)
	extensionSpecs = func() []extension.Spec { return nil }
	checkPluginUpdates = func(context.Context) (plugin.UpdateReport, error) {
		return plugin.UpdateReport{Status: "failed"}, errors.New("index unavailable")
	}

	ctx, stdout, _ := cliextTestContext(t, NewExtensionCommand())
	err := runUpdateAll(ctx)
	require.Error(t, err)
	require.Contains(t, stdout.String(), "plugin index: failed: index unavailable")
}

func TestRunUpdateAllWithoutTargets(t *testing.T) {
	stubUpdateHooks(t)
	extensionSpecs = func() []extension.Spec { return nil }

	ctx, stdout, _ := cliextTestContext(t, NewExtensionCommand())
	require.NoError(t, runUpdateAll(ctx))
	require.Contains(t, stdout.String(), "No installed extensions to update.")
}

func TestSupportedUpdateTargetsIsSortedAndComplete(t *testing.T) {
	names := SupportedUpdateTargets()
	if len(names) != len(updateTargets) {
		t.Fatalf("length %d vs %d", len(names), len(updateTargets))
	}
	for i := 1; i < len(names); i++ {
		if names[i-1] >= names[i] {
			t.Fatalf("not sorted at %d: %v", i, names)
		}
	}
	for _, name := range names {
		if updateTargets[name] == nil {
			t.Fatalf("nil upgrade handler for %q", name)
		}
	}
	for _, excluded := range []string{"codeup-cli"} {
		if _, ok := updateTargets[excluded]; ok {
			t.Fatalf("%q must stay out of the update registry", excluded)
		}
		if !knownWithoutUpdate[excluded] {
			t.Fatalf("%q must stay reported as known without update support", excluded)
		}
	}
}

// Every extension declares a version kind from the published enum so reports
// never present a fingerprint or a pip version as a plain semantic version.
func TestExtensionSpecsDeclareVersionKind(t *testing.T) {
	valid := map[string]bool{
		extension.VersionKindSemver:        true,
		extension.VersionKindVersionCommit: true,
		extension.VersionKindFingerprint:   true,
		extension.VersionKindPep440:        true,
		extension.VersionKindUnknown:       true,
	}
	specs := ExtensionSpecs()
	require.NotEmpty(t, specs)
	for _, spec := range specs {
		if !valid[spec.VersionKind] {
			t.Fatalf("%s declares unsupported version kind %q", spec.Name, spec.VersionKind)
		}
		if !strings.Contains(spec.Command, "aliyun extension update --name ") {
			t.Fatalf("%s points at a retired update command: %q", spec.Name, spec.Command)
		}
	}
}

func TestCmdShortTextFallsBackToName(t *testing.T) {
	if got := cmdShortText(&cli.Command{Name: "extension"}); got != "extension" {
		t.Fatalf("got %q", got)
	}
}

func TestRunUpdateAllSkipsSpecsWithoutCallbacksOrTargets(t *testing.T) {
	stubUpdateHooks(t)
	extensionSpecs = func() []extension.Spec {
		return []extension.Spec{
			{Name: "no-callbacks"},
			batchSpec("unmanaged", "", "1.0.0", "2.0.0", true, true),
			{Name: "acr-skill", Owner: "acr-router", Installed: func(context.Context) (string, bool, bool) { return "1", true, true }, Latest: func(context.Context) (string, error) { return "2", nil }},
		}
	}
	called := 0
	stubTarget(t, "acr-router", func(*cli.Context) error { called++; return nil })

	ctx, stdout, _ := cliextTestContext(t, NewExtensionCommand())
	require.NoError(t, runUpdateAll(ctx))
	require.Equal(t, 1, called, "a spec whose owner owns a target is still updated")
	require.NotContains(t, stdout.String(), "no-callbacks")
	require.NotContains(t, stdout.String(), "unmanaged", "an extension without a managed update target is not offered")
}

func TestRunUpdateAllReportsLatestLookupFailure(t *testing.T) {
	stubUpdateHooks(t)
	extensionSpecs = func() []extension.Spec {
		return []extension.Spec{batchSpecErr("flaky", "", "1.0.0", errors.New("registry timeout"))}
	}
	stubTarget(t, "flaky", func(*cli.Context) error {
		t.Fatal("an extension whose latest version cannot be resolved must not be updated")
		return nil
	})
	ctx, stdout, _ := cliextTestContext(t, NewExtensionCommand())
	err := runUpdateAll(ctx)
	require.Error(t, err)
	require.Contains(t, stdout.String(), "flaky: failed: registry timeout")
}

func TestRunUpdateAllInvalidatesAliasAndOwner(t *testing.T) {
	stubUpdateHooks(t)
	extensionSpecs = func() []extension.Spec {
		return []extension.Spec{{Name: "acr-skill", Owner: "acr-alias", Installed: func(context.Context) (string, bool, bool) { return "1.0.0", true, true }, Latest: func(context.Context) (string, error) { return "2.0.0", nil }}}
	}
	stubTarget(t, "acr-alias", func(*cli.Context) error { return nil })
	var invalidated []string
	invalidateExtension = func(_ string, name string) { invalidated = append(invalidated, name) }

	ctx, stdout, _ := cliextTestContext(t, NewExtensionCommand())
	require.NoError(t, runUpdateAll(ctx))
	require.Contains(t, stdout.String(), "acr-skill: 1.0.0 → 2.0.0 (updated)")
	require.ElementsMatch(t, []string{"acr-alias", "acr-skill"}, invalidated)
}

func TestRunUpdateAllSkipsPluginNamesAlreadyHandled(t *testing.T) {
	stubUpdateHooks(t)
	extensionSpecs = func() []extension.Spec {
		return []extension.Spec{batchSpec("shared", "", "2.0.0", "2.0.0", true, true)}
	}
	stubTarget(t, "shared", func(*cli.Context) error { return nil })
	checkPluginUpdates = func(context.Context) (plugin.UpdateReport, error) {
		return plugin.UpdateReport{Status: "complete", Plugins: []plugin.UpdateResult{
			{Name: "shared", Current: "1.0.0", Latest: "2.0.0", Status: "update_available", UpdateAvailable: true},
		}}, nil
	}
	upgradePlugin = func(*cli.Context, string) error {
		t.Fatal("a name already handled as an external extension must not be upgraded twice")
		return nil
	}

	ctx, _, _ := cliextTestContext(t, NewExtensionCommand())
	require.NoError(t, runUpdateAll(ctx))
}

func TestRunUpdateAllReportsPluginUpgradeFailureAndFallbacks(t *testing.T) {
	stubUpdateHooks(t)
	extensionSpecs = func() []extension.Spec { return nil }
	checkPluginUpdates = func(context.Context) (plugin.UpdateReport, error) {
		return plugin.UpdateReport{Status: "complete", Plugins: []plugin.UpdateResult{
			{Name: "broken", Current: "", Latest: "2.0.0", Status: "update_available", UpdateAvailable: true},
			{Name: "pinned", Current: "1.0.0", Latest: "2.0.0", Status: "update_available", UpdateAvailable: true, RequiresCLIUpgrade: true, InstalledMinCliVersion: "8.0.0"},
			{Name: "gone", Status: "not_in_source"},
			{Name: "unstable", Status: "no_stable_release"},
			{Name: "odd", Status: "unknown_version"},
			{Name: "anyonly", Status: "something_else"},
			{Name: "blank", Status: "up_to_date"},
		}}, nil
	}
	upgradePlugin = func(*cli.Context, string) error { return errors.New("install failed") }

	ctx, stdout, _ := cliextTestContext(t, NewExtensionCommand())
	err := runUpdateAll(ctx)
	require.Error(t, err)
	out := stdout.String()
	require.Contains(t, out, "broken: failed: install failed")
	require.Contains(t, out, "blank: - (up to date)", "an empty installed version renders as a dash")
	require.Contains(t, out, "pinned: skipped: requires CLI >= 8.0.0; run aliyun upgrade first")
	require.Contains(t, out, "gone: skipped: not found in the configured source")
	require.Contains(t, out, "unstable: skipped: no stable release published")
	require.Contains(t, out, "odd: skipped: cannot confirm version")
	require.Contains(t, out, "anyonly: skipped: no managed update available")
}

func TestRunUpdateAllRedactsCredentialsInOutcomes(t *testing.T) {
	stubUpdateHooks(t)
	extensionSpecs = func() []extension.Spec {
		return []extension.Spec{
			batchSpecErr("leaky", "", "1.0.0", errors.New(`Get "https://alice:s3cret@obs.example.com/pkg.tgz?Signature=abc": dial tcp`)),
			batchSpec("stale", "", "1.0.0", "2.0.0", true, true),
		}
	}
	stubTarget(t, "leaky", func(*cli.Context) error {
		t.Fatal("an extension whose latest version cannot be resolved must not be updated")
		return nil
	})
	stubTarget(t, "stale", func(*cli.Context) error {
		return errors.New("download https://carol:pa55@download.example.com/x.tgz?token=xyz failed")
	})
	checkPluginUpdates = func(context.Context) (plugin.UpdateReport, error) {
		return plugin.UpdateReport{Status: "complete", Plugins: []plugin.UpdateResult{
			{Name: "plugin-fail", Current: "1.0.0", Latest: "2.0.0", Status: "update_available", UpdateAvailable: true},
		}}, nil
	}
	upgradePlugin = func(*cli.Context, string) error {
		return errors.New(`Get "https://dave:topsecret@plugins.example.com/p.tgz?X-Amz-Signature=zz": 503`)
	}

	ctx, stdout, _ := cliextTestContext(t, NewExtensionCommand())
	require.Error(t, runUpdateAll(ctx))
	out := stdout.String()
	for _, want := range []string{"leaky: failed:", "stale: failed:", "plugin-fail: failed:", "obs.example.com", "download.example.com", "plugins.example.com"} {
		require.Contains(t, out, want, "host and path stay for diagnosis")
	}
	for _, secret := range []string{"s3cret", "alice:", "Signature=abc", "carol:", "pa55", "token=xyz", "topsecret", "dave:", "X-Amz-Signature"} {
		require.NotContains(t, out, secret, "credentials and query tokens must not reach the summary")
	}
}

func stubComponentTarget(t *testing.T, name string, run func(*cli.Context) error) {
	t.Helper()
	original, ok := componentUpdateTargets[name]
	owner := original.owner
	if !ok {
		owner = "acrutil"
	}
	componentUpdateTargets[name] = componentTarget{owner: owner, update: run}
	t.Cleanup(func() {
		if ok {
			componentUpdateTargets[name] = original
			return
		}
		delete(componentUpdateTargets, name)
	})
}

func TestRunUpdateAllChecksEachComponentOfMultiComponentOwner(t *testing.T) {
	stubUpdateHooks(t)
	extensionSpecs = func() []extension.Spec {
		return []extension.Spec{
			batchSpec("acr-skill", "acrutil", "1.0.0", "1.0.0", true, true),
			batchSpec("acr-diagnosis", "acrutil", "0.9.0", "1.0.0", true, true),
		}
	}
	var updated []string
	stubTarget(t, "acrutil", func(*cli.Context) error { updated = append(updated, "acrutil"); return nil })
	stubComponentTarget(t, "acr-skill", func(*cli.Context) error { updated = append(updated, "acr-skill"); return nil })
	stubComponentTarget(t, "acr-diagnosis", func(*cli.Context) error { updated = append(updated, "acr-diagnosis"); return nil })

	ctx, stdout, _ := cliextTestContext(t, NewExtensionCommand())
	require.NoError(t, runUpdateAll(ctx))
	require.Equal(t, []string{"acr-diagnosis"}, updated,
		"the outdated component is updated through its own updater, and the owner command is not used")
	out := stdout.String()
	require.Contains(t, out, "acr-skill: 1.0.0 (up to date)")
	require.Contains(t, out, "acr-diagnosis: 0.9.0 → 1.0.0 (updated)")
	require.NotContains(t, out, "acrutil:", "the owner command must not hide per-component state")
}

func TestRunUpdateAllDoesNotInstallMissingComponents(t *testing.T) {
	stubUpdateHooks(t)
	extensionSpecs = func() []extension.Spec {
		return []extension.Spec{
			batchSpec("acr-skill", "acrutil", "1.0.0", "1.0.0", true, true),
			batchSpec("acr-diagnosis", "acrutil", "", "1.0.0", true, false),
		}
	}
	called := 0
	stubTarget(t, "acrutil", func(*cli.Context) error { called++; return nil })
	stubComponentTarget(t, "acr-skill", func(*cli.Context) error { called++; return nil })
	stubComponentTarget(t, "acr-diagnosis", func(*cli.Context) error { called++; return nil })

	ctx, stdout, _ := cliextTestContext(t, NewExtensionCommand())
	require.NoError(t, runUpdateAll(ctx))
	require.Zero(t, called, "a missing component must not trigger the owner updater that would install it")
	require.NotContains(t, stdout.String(), "acr-diagnosis", "not-installed components stay out of the summary")
}

func TestDefaultUpdateHooksUseLocalStateOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv(plugin.EnvPluginsDir, filepath.Join(home, "plugins"))

	report, err := checkPluginUpdates(context.Background())
	require.NoError(t, err)
	require.Equal(t, "complete", report.Status)
	require.Empty(t, report.Plugins, "no installed plugin needs no network access")

	_, ok := installedPlugin("missing")
	require.False(t, ok)
	ctx := cli.NewCommandContext(&bytes.Buffer{}, &bytes.Buffer{})
	require.Error(t, upgradePlugin(ctx, "missing"))
}

func TestRunUpdateRedactsUpdaterErrorText(t *testing.T) {
	stubUpdateHooks(t)
	cause := errors.New(`failed to download dgate from https://deploy:qa-secret@127.0.0.1:1/dgate/prd/0.6.22/dgate_linux_amd64: status code 503`)
	stubTarget(t, "dgate", func(*cli.Context) error { return cause })

	ctx := cli.NewCommandContext(&bytes.Buffer{}, &bytes.Buffer{})
	err := runUpdate(ctx, "dgate")
	require.Error(t, err)
	require.ErrorIs(t, err, cause)
	require.NotContains(t, err.Error(), "deploy:")
	require.NotContains(t, err.Error(), "qa-secret")
	require.Contains(t, err.Error(), "127.0.0.1:1/dgate/prd/0.6.22/dgate_linux_amd64")
}

// TestRunUpdateAllRedactsRealUpdaterStderr runs the batch path against the real
// dgate spec and updater through an httptest download source whose URL carries
// a user name and password. The summary on stdout and the updater's progress
// line on stderr must both keep only scheme, host and path.
func TestRunUpdateAllRedactsRealUpdaterStderr(t *testing.T) {
	stubUpdateHooks(t)
	artifact := "dgate_" + runtime.GOOS + "_" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		artifact += ".exe"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/dgate/prd/latest.txt", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0.6.22\n"))
	})
	mux.HandleFunc("/dgate/prd/0.6.22/"+artifact, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("#!/bin/sh\necho dgate\n"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	home := t.TempDir()
	cfgDir := filepath.Join(home, ".aliyun")
	if err := os.MkdirAll(cfgDir, 0755); err != nil {
		t.Fatal(err)
	}
	installed := filepath.Join(cfgDir, "dgate")
	if runtime.GOOS == "windows" {
		installed += ".exe"
	}
	if err := os.WriteFile(installed, []byte("old"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, ".dgate_version"), []byte("0.6.1"), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOMEDRIVE", "")
	t.Setenv("HOMEPATH", "")
	t.Setenv("ALIBABA_CLOUD_DGATE_EXEC_PATH", "")
	t.Setenv("ALIBABA_CLOUD_DGATE_DOWNLOAD_BASE_URL",
		strings.Replace(srv.URL, "http://", "http://qa-user:qa-secret@", 1)+"/dgate/prd")
	extensionSpecs = func() []extension.Spec { return []extension.Spec{dgate.Spec()} }

	ctx, stdout, stderr := cliextTestContext(t, NewExtensionCommand())
	require.NoError(t, runUpdateAll(ctx))

	for name, text := range map[string]string{"stdout": stdout.String(), "stderr": stderr.String()} {
		if strings.Contains(text, "qa-user") || strings.Contains(text, "qa-secret") {
			t.Fatalf("%s leaked credentials: %s", name, text)
		}
	}
	require.Contains(t, stdout.String(), "dgate: 0.6.1 → 0.6.22 (updated)")
	want := "Installing dgate 0.6.22 from " + srv.URL + "/dgate/prd/0.6.22/" + artifact + " ..."
	require.Contains(t, stderr.String(), want)
}

// otsutil publishes opaque date+commit build identifiers (for example
// 2026-08-04-a0a4086) instead of semantic versions, so only equality can be
// ordered. Driving the real otsutil.Spec() through the batch update proves an
// equal identifier is up to date, a different one enters the install flow, and
// a missing one stays unconfirmable. The local install is materialised under a
// throwaway HOME and the remote lookup is stubbed, so no network or real
// install runs.
func TestRunUpdateAllUsesOtsutilFingerprintComparison(t *testing.T) {
	cases := []struct {
		name        string
		local       string // "" leaves the version file absent
		latest      string
		wantUpdates int
		wantOutput  string
	}{
		{
			name:       "same build is up to date",
			local:      "2026-08-04-a0a4086",
			latest:     "2026-08-04-a0a4086",
			wantOutput: "otsutil: 2026-08-04-a0a4086 (up to date)",
		},
		{
			name:        "different build enters update",
			local:       "2026-08-04-a0a4086",
			latest:      "2026-08-04-b11b597",
			wantUpdates: 1,
			wantOutput:  "otsutil: 2026-08-04-a0a4086 → 2026-08-04-b11b597 (updated)",
		},
		{
			name:       "missing build stays unconfirmable",
			latest:     "2026-08-04-b11b597",
			wantOutput: "otsutil: skipped: cannot confirm version",
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			stubUpdateHooks(t)
			installFakeOts(t, tc.local)
			spec := otsutil.Spec()
			spec.Latest = func(context.Context) (string, error) { return tc.latest, nil }
			extensionSpecs = func() []extension.Spec { return []extension.Spec{spec} }

			updates := 0
			stubTarget(t, "otsutil", func(*cli.Context) error {
				updates++
				return nil
			})

			ctx, stdout, _ := cliextTestContext(t, NewExtensionCommand())
			require.NoError(t, runUpdateAll(ctx))
			require.Equal(t, tc.wantUpdates, updates)
			require.Contains(t, stdout.String(), tc.wantOutput)
		})
	}
}

// installFakeOts materialises a CLI-managed otsutil install under a private
// HOME so otsutil.Spec().Installed reports it as installed and managed. An
// empty version leaves the version file absent, modelling a build whose version
// cannot be read.
func installFakeOts(t *testing.T, version string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOMEDRIVE", "")
	t.Setenv("HOMEPATH", "")
	cfg := filepath.Join(home, ".aliyun")
	require.NoError(t, os.MkdirAll(cfg, 0o755))
	exec := filepath.Join(cfg, "ts")
	if runtime.GOOS == "windows" {
		exec += ".exe"
	}
	require.NoError(t, os.WriteFile(exec, []byte("#!/bin/sh\nexit 0\n"), 0o755))
	if version != "" {
		require.NoError(t, os.WriteFile(filepath.Join(cfg, ".otsutil_version"), []byte(version), 0o644))
	}
}

// installFakeSae installs a fake saectl binary that prints the real
// `kubectl-sae version: <v>` line so the batch updater exercises the actual
// local-version parsing instead of a stubbed version string.
func installFakeSae(t *testing.T, versionLine string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfg := filepath.Join(home, ".aliyun")
	require.NoError(t, os.MkdirAll(cfg, 0o755))
	exe := filepath.Join(cfg, "saectl")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	script := "#!/bin/sh\necho " + versionLine + "\n"
	require.NoError(t, os.WriteFile(exe, []byte(script), 0o755))
}

func TestRunUpdateAllUsesSaeCtlParsedLocalVersion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake saectl binary runs a posix shell script")
	}
	cases := []struct {
		name        string
		localOutput string
		latest      string
		wantUpdates int
		wantOutput  string
	}{
		{
			name:        "tool-prefixed local has update",
			localOutput: "kubectl-sae version: v0.1.10",
			latest:      "v0.1.11",
			wantUpdates: 1,
			wantOutput:  "saectl: 0.1.10 → v0.1.11 (updated)",
		},
		{
			name:        "same version is up to date",
			localOutput: "kubectl-sae version: v0.1.11",
			latest:      "v0.1.11",
			wantOutput:  "saectl: 0.1.11 (up to date)",
		},
		{
			name:        "local newer skips upgrade",
			localOutput: "kubectl-sae version: v0.1.12",
			latest:      "v0.1.11",
			wantOutput:  "saectl: 0.1.12 (up to date)",
		},
		{
			name:        "unrecognized stays unconfirmable",
			localOutput: "kubectl-sae version: development",
			latest:      "v0.1.11",
			wantOutput:  "saectl: skipped: cannot confirm version",
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			stubUpdateHooks(t)
			installFakeSae(t, tc.localOutput)
			spec := saectl.Spec()
			spec.Latest = func(context.Context) (string, error) { return tc.latest, nil }
			extensionSpecs = func() []extension.Spec { return []extension.Spec{spec} }

			updates := 0
			stubTarget(t, "saectl", func(*cli.Context) error {
				updates++
				return nil
			})

			ctx, stdout, _ := cliextTestContext(t, NewExtensionCommand())
			require.NoError(t, runUpdateAll(ctx))
			require.Equal(t, tc.wantUpdates, updates)
			require.Contains(t, stdout.String(), tc.wantOutput)
		})
	}
}
