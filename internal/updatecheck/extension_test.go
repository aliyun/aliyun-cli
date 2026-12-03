package updatecheck

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/cli/upgrade"
	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
	"github.com/aliyun/aliyun-cli/v3/internal/localstate"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/updatenotifier"
	"github.com/stretchr/testify/require"
)

func extensionSpec(name, owner, installed, latest string) extension.Spec {
	return extension.Spec{
		Name:      name,
		Owner:     owner,
		Command:   "aliyun extension update --name " + name,
		Installed: func(context.Context) (string, bool, bool) { return installed, true, installed != "" },
		Latest:    func(context.Context) (string, error) { return latest, nil },
	}
}

func TestCheckExtensionsReportsEveryState(t *testing.T) {
	s := testService(t)
	s.Extensions = []extension.Spec{
		extensionSpec("up-to-date", "", "1.0.0", "1.0.0"),
		{Name: "no-callbacks"},
		{Name: "disabled", Enabled: func() bool { return false }, Latest: func(context.Context) (string, error) {
			t.Fatal("disabled extensions must not be queried")
			return "", nil
		}},
		{Name: "not-installed", Installed: func(context.Context) (string, bool, bool) { return "", true, false }},
		{Name: "external", Installed: func(context.Context) (string, bool, bool) { return "1.0.0", false, true }},
		extensionSpec("outdated", "ecctl", "1.0.0", "2.0.0"),
		{Name: "unknown", Installed: func(context.Context) (string, bool, bool) { return "1.0.0", true, true }, Latest: func(context.Context) (string, error) {
			return "  ", nil
		}},
		// An installed binary with a missing version file must not be reported
		// as up to date: the pair cannot be ordered.
		{Name: "missing-local", Installed: func(context.Context) (string, bool, bool) { return "", true, true }, Latest: func(context.Context) (string, error) {
			return "2.0.0", nil
		}},
		{Name: "invalid-local", Installed: func(context.Context) (string, bool, bool) { return "latest-build", true, true }, Latest: func(context.Context) (string, error) {
			return "2.0.0", nil
		}},
		{Name: "invalid-latest", Installed: func(context.Context) (string, bool, bool) { return "1.0.0", true, true }, Latest: func(context.Context) (string, error) {
			return "nightly", nil
		}},
		{Name: "broken", Installed: func(context.Context) (string, bool, bool) { return "1.0.0", true, true }, Latest: func(context.Context) (string, error) {
			return "", errors.New("registry unavailable")
		}},
	}
	report, err := s.checkExtensions(context.Background())
	require.ErrorContains(t, err, "broken: registry unavailable")
	require.Equal(t, "partial", report.Status)
	statuses := map[string]ExtensionStatus{}
	for _, entry := range report.Extensions {
		statuses[entry.Name] = entry
	}
	require.Equal(t, "up_to_date", statuses["up-to-date"].Status)
	require.Equal(t, "not_installed", statuses["no-callbacks"].Status)
	require.Equal(t, "disabled", statuses["disabled"].Status)
	require.Equal(t, "not_installed", statuses["not-installed"].Status)
	require.Equal(t, "external", statuses["external"].Status)
	require.Equal(t, "update_available", statuses["outdated"].Status)
	require.Equal(t, "1.0.0", statuses["outdated"].Installed)
	require.Equal(t, "2.0.0", statuses["outdated"].Latest)
	require.Equal(t, "ecctl", statuses["outdated"].Owner)
	require.Equal(t, "aliyun extension update --name outdated", statuses["outdated"].Command)
	require.Equal(t, "unknown_version", statuses["unknown"].Status)
	require.Equal(t, "unknown_version", statuses["missing-local"].Status)
	require.Equal(t, "unknown_version", statuses["invalid-local"].Status)
	require.Equal(t, "unknown_version", statuses["invalid-latest"].Status)
	require.Equal(t, "check_failed", statuses["broken"].Status)
	require.Contains(t, statuses["broken"].Error, "registry unavailable")
	require.Equal(t, "broken", report.Extensions[0].Name, "results are sorted by name")
	require.Equal(t, "disabled", report.Extensions[1].Owner, "owner defaults to the extension name")
}

// Every extension declares how installed and latest are compared so reports
// never present a fingerprint as a semantic version.
func TestCheckExtensionsRecordsVersionKind(t *testing.T) {
	s := testService(t)
	s.Extensions = []extension.Spec{
		extensionSpec("semver", "", "1.0.0", "2.0.0"),
		{
			Name:        "acr-skill",
			VersionKind: extension.VersionKindVersionCommit,
			Installed:   func(context.Context) (string, bool, bool) { return "1.0.0-aaa", true, true },
			Latest:      func(context.Context) (string, error) { return "1.0.0-bbb", nil },
		},
		{
			Name:        "mseutil",
			VersionKind: extension.VersionKindFingerprint,
			Installed:   func(context.Context) (string, bool, bool) { return "etag-a", true, true },
			Latest:      func(context.Context) (string, error) { return "etag-b", nil },
			Compare:     extension.FingerprintCompare,
		},
	}
	report, err := s.checkExtensions(context.Background())
	require.NoError(t, err)
	byName := map[string]ExtensionStatus{}
	for _, entry := range report.Extensions {
		byName[entry.Name] = entry
	}
	require.Equal(t, extension.VersionKindSemver, byName["semver"].VersionKind)
	require.Equal(t, extension.VersionKindVersionCommit, byName["acr-skill"].VersionKind)
	require.Equal(t, extension.VersionKindFingerprint, byName["mseutil"].VersionKind)
	require.Equal(t, "update_available", byName["mseutil"].Status)

	payload, err := json.Marshal(report)
	require.NoError(t, err)
	require.Contains(t, string(payload), `"version_kind":"fingerprint"`)
	require.Contains(t, string(payload), `"version_kind":"semver"`)
	require.Contains(t, string(payload), `"version_kind":"version_commit"`)
}

func TestCheckExtensionsSkipsWithoutSpecs(t *testing.T) {
	s := testService(t)
	report, err := s.checkExtensions(context.Background())
	require.NoError(t, err)
	require.Equal(t, ExtensionReport{Status: "skipped"}, report)
}

func TestExtensionOwnerMatchesHostCommand(t *testing.T) {
	specs := []extension.Spec{{Name: "ecctl"}, {Name: "acr-skill", Owner: "acrutil"}}
	owner, ok := extensionOwner([]string{"acrutil", "diagnose"}, specs)
	require.True(t, ok)
	require.Equal(t, "acrutil", owner)
	_, ok = extensionOwner([]string{"ecs", "DescribeRegions"}, specs)
	require.False(t, ok)
	_, ok = extensionOwner(nil, specs)
	require.False(t, ok)
}

func extensionSnapshot(t *testing.T, s *Service, entries ...ExtensionStatus) cache {
	t.Helper()
	snapshot := cache{
		Extensions:          &ExtensionReport{Status: "complete", Extensions: entries},
		ExtensionValidUntil: s.Now().Add(time.Hour),
	}
	require.NoError(t, writeJSON(s.path(".json"), snapshot))
	return snapshot
}

func TestProviderReportsCachedExtensionUpdate(t *testing.T) {
	s := testService(t)
	var out, stderr bytes.Buffer
	ctx := cli.NewCommandContext(&out, &stderr)
	ctx.SetUpdateOwner("cliext", "ecctl")
	snapshot := extensionSnapshot(t, s, ExtensionStatus{
		Name: "ecctl", Owner: "ecctl", Status: "update_available",
		Installed: "1.0.0", Latest: "2.0.0",
	}, ExtensionStatus{
		Name: "acr-skill", Owner: "acrutil", Status: "update_available",
		Installed: "1.0.0", Latest: "2.0.0",
	})
	notices, complete := s.provider(ctx, snapshot)()
	require.Len(t, notices, 1, "only the owning extension is reported")
	require.Equal(t, "ecctl", notices[0].Component)
	require.Equal(t, "aliyun extension update --name ecctl", notices[0].Command,
		"missing command falls back to the standard update command")
	complete(true)
	require.FileExists(t, s.path(".reminders.json"))
	notices, _ = s.provider(ctx, snapshot)()
	require.Empty(t, notices, "a provider snapshot is used once per process")
}

func TestProviderIgnoresStaleOrUnrelatedExtensionState(t *testing.T) {
	s := testService(t)
	var out bytes.Buffer
	ctx := cli.NewCommandContext(&out, &out)
	ctx.SetUpdateOwner("cliext", "ecctl")
	expired := extensionSnapshot(t, s, ExtensionStatus{Name: "ecctl", Owner: "ecctl", Status: "update_available", Installed: "1.0.0", Latest: "2.0.0"})
	expired.ExtensionValidUntil = s.Now().Add(-time.Minute)
	notices, _ := s.provider(ctx, expired)()
	require.Empty(t, notices)

	current := extensionSnapshot(t, s,
		ExtensionStatus{Name: "ecctl", Owner: "ecctl", Status: "up_to_date", Installed: "2.0.0", Latest: "2.0.0"},
		ExtensionStatus{Name: "acr-skill", Owner: "acrutil", Status: "update_available", Installed: "1.0.0", Latest: "2.0.0"},
	)
	notices, _ = s.provider(ctx, current)()
	require.Empty(t, notices)
}

func TestProviderMatchesExtensionByOwnerOverrides(t *testing.T) {
	s := testService(t)
	s.Extensions = []extension.Spec{{Name: "decoy"}, {Name: "acr-skill", Owner: "acrutil"}}
	var out bytes.Buffer
	ctx := cli.NewCommandContext(&out, &out)
	ctx.SetUpdateOwner("cliext", "acrutil")
	notices, _ := s.provider(ctx, extensionSnapshot(t, s, ExtensionStatus{
		Name: "acr-skill", Owner: "acrutil", Status: "update_available", Installed: "1.0.0", Latest: "2.0.0",
		Command: "aliyun extension update --name acr-skill",
	}))()
	require.Len(t, notices, 1)
	require.Equal(t, "acr-skill", notices[0].Component)
	require.Equal(t, "aliyun extension update --name acr-skill", notices[0].Command)
}

func TestProviderReleasesReminderLockBeforeRender(t *testing.T) {
	s := testService(t)
	var out bytes.Buffer
	ctx := cli.NewCommandContext(&out, &out)
	snapshot := cache{CLI: &upgrade.UpdateResult{Target: "99.0.0"}, CLIValidUntil: s.Now().Add(time.Hour)}
	require.NoError(t, os.MkdirAll(s.dir(), 0700))
	notices, _ := s.provider(ctx, snapshot)()
	require.Len(t, notices, 1)
	lockCtx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	unlock, err := localstate.Lock(lockCtx, s.path(".reminders.lock"))
	require.NoError(t, err, "the reminder lock must not be held while the caller renders")
	unlock()
}

func TestCheckExtensionsUsesConfiguredComparison(t *testing.T) {
	s := testService(t)
	fingerprint := func(name, installed, latest string) extension.Spec {
		return extension.Spec{
			Name:      name,
			Command:   "aliyun extension update --name " + name,
			Installed: func(context.Context) (string, bool, bool) { return installed, true, installed != "" },
			Latest:    func(context.Context) (string, error) { return latest, nil },
			Compare:   extension.FingerprintCompare,
		}
	}
	s.Extensions = []extension.Spec{
		fingerprint("mseutil", "etag-a", "etag-b"),
		fingerprint("current", "etag-a", "etag-a"),
		{Name: "missing-local", Installed: func(context.Context) (string, bool, bool) { return "", true, true }, Latest: func(context.Context) (string, error) {
			return "etag-b", nil
		}, Compare: extension.FingerprintCompare},
	}
	report, err := s.checkExtensions(context.Background())
	require.NoError(t, err)
	require.Equal(t, "complete", report.Status)
	statuses := map[string]ExtensionStatus{}
	for _, entry := range report.Extensions {
		statuses[entry.Name] = entry
	}
	require.Equal(t, "update_available", statuses["mseutil"].Status,
		"a different fingerprint means a newer build is published")
	require.Equal(t, "up_to_date", statuses["current"].Status)
	require.Equal(t, "unknown_version", statuses["missing-local"].Status,
		"a missing fingerprint cannot be classified")
}

func TestProviderUsesConfiguredComparison(t *testing.T) {
	for _, tc := range []struct {
		name      string
		installed string
		want      int
	}{
		{"different-fingerprint", "etag-a", 1},
		{"equal-fingerprint", "etag-b", 0},
		{"missing-fingerprint", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testService(t)
			s.Extensions = []extension.Spec{{
				Name:      "mseutil",
				Installed: func(context.Context) (string, bool, bool) { return tc.installed, true, tc.installed != "" },
				Latest:    func(context.Context) (string, error) { return "etag-b", nil },
				Compare:   extension.FingerprintCompare,
			}}
			var out bytes.Buffer
			ctx := cli.NewCommandContext(&out, &out)
			ctx.SetUpdateOwner("cliext", "mseutil")
			notices, _ := s.provider(ctx, extensionSnapshot(t, s, ExtensionStatus{
				Name: "mseutil", Owner: "mseutil", Status: "update_available", Installed: "etag-a", Latest: "etag-b",
			}))()
			require.Len(t, notices, tc.want)
			if tc.want > 0 {
				require.Equal(t, "etag-a", notices[0].Current)
			}
		})
	}
}

func TestProviderFallsBackToSemverForUnknownExtension(t *testing.T) {
	s := testService(t)
	var out bytes.Buffer
	ctx := cli.NewCommandContext(&out, &out)
	ctx.SetUpdateOwner("cliext", "legacy")
	notices, _ := s.provider(ctx, extensionSnapshot(t, s, ExtensionStatus{
		Name: "legacy", Owner: "legacy", Status: "update_available", Installed: "1.0.0", Latest: "2.0.0",
	}))()
	require.Len(t, notices, 1, "extensions without a registered spec must keep semantic ordering")
}

func TestRunCheckIncludesExtensionReport(t *testing.T) {
	s := testService(t)
	s.Extensions = []extension.Spec{extensionSpec("ecctl", "", "1.0.0", "2.0.0")}
	ctx := cli.NewCommandContext(io.Discard, io.Discard)
	ctx.EnterCommand(upgrade.NewUpgradeCommand())
	ctx.Flags().Add(&cli.Flag{Name: cli.CLIOutputFlagName, AssignedMode: cli.AssignedOnce})
	require.NoError(t, s.runCheck(ctx))
	var snapshot cache
	require.NoError(t, readJSON(s.path(".json"), &snapshot))
	require.NotNil(t, snapshot.Extensions)
	require.Equal(t, "complete", snapshot.Extensions.Status)
	require.Equal(t, "update_available", snapshot.Extensions.Extensions[0].Status)
}

func TestCheckExtensionsHonorsDeadline(t *testing.T) {
	s := testService(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	s.Extensions = []extension.Spec{
		{Name: "stalled", Installed: func(context.Context) (string, bool, bool) { return "1.0.0", true, true }, Latest: func(context.Context) (string, error) {
			<-release
			return "2.0.0", nil
		}},
		extensionSpec("quick", "", "1.0.0", "2.0.0"),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	report, err := s.checkExtensions(ctx)
	require.Less(t, time.Since(start), 5*time.Second, "a stalled callback must not block the check")
	require.ErrorContains(t, err, "stalled")
	require.Equal(t, "partial", report.Status)
	statuses := map[string]ExtensionStatus{}
	for _, entry := range report.Extensions {
		statuses[entry.Name] = entry
	}
	require.Equal(t, "check_failed", statuses["stalled"].Status)
	require.Contains(t, statuses["stalled"].Error, "canceled")
	require.Equal(t, "update_available", statuses["quick"].Status)
}

func TestCheckExtensionsBoundsStalledLocalQuery(t *testing.T) {
	s := testService(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	s.Extensions = []extension.Spec{
		{Name: "stalled-local", Installed: func(context.Context) (string, bool, bool) {
			<-release
			return "1.0.0", true, true
		}, Latest: func(context.Context) (string, error) { return "2.0.0", nil }},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	report, err := s.checkExtensions(ctx)
	require.Less(t, time.Since(start), 5*time.Second, "a stalled local query must not block the check")
	require.ErrorContains(t, err, "stalled-local")
	require.Equal(t, "partial", report.Status)
	require.Equal(t, "check_failed", report.Extensions[0].Status)
	require.Contains(t, report.Extensions[0].Error, "canceled")
}

func TestCheckExtensionsTimesOutStalledLocalQuery(t *testing.T) {
	old := localVersionTimeout
	localVersionTimeout = 50 * time.Millisecond
	t.Cleanup(func() { localVersionTimeout = old })
	s := testService(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	s.Extensions = []extension.Spec{{
		Name: "stalled-local",
		Installed: func(context.Context) (string, bool, bool) {
			<-release
			return "1.0.0", true, true
		},
		Latest: func(context.Context) (string, error) { return "2.0.0", nil },
	}}
	report, err := s.checkExtensions(context.Background())
	require.ErrorContains(t, err, "timed out")
	require.Equal(t, "partial", report.Status)
	require.Equal(t, "check_failed", report.Extensions[0].Status)
	require.Contains(t, report.Extensions[0].Error, "timed out")
}

func TestProviderSkipsReminderWhenLocalQueryStalls(t *testing.T) {
	old := localVersionTimeout
	localVersionTimeout = 50 * time.Millisecond
	t.Cleanup(func() { localVersionTimeout = old })
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	s := testService(t)
	s.Extensions = []extension.Spec{{
		Name:      "ecctl",
		Installed: func(context.Context) (string, bool, bool) { <-release; return "1.0.0", true, true },
		Latest:    func(context.Context) (string, error) { return "2.0.0", nil },
	}}
	var out bytes.Buffer
	ctx := cli.NewCommandContext(&out, &out)
	ctx.SetUpdateOwner("cliext", "ecctl")
	snapshot := extensionSnapshot(t, s, ExtensionStatus{
		Name: "ecctl", Owner: "ecctl", Status: "update_available",
		Installed: "1.0.0", Latest: "2.0.0",
	})
	start := time.Now()
	notices, done := s.provider(ctx, snapshot)()
	done(true)
	require.Less(t, time.Since(start), 5*time.Second, "a stalled local query must not block notice rendering")
	require.Empty(t, notices)
}

func TestProviderRevalidatesLocalExtensionState(t *testing.T) {
	for _, tc := range []struct {
		name      string
		enabled   func() bool
		installed func(context.Context) (string, bool, bool)
		want      bool
	}{
		{"upgraded", nil, func(context.Context) (string, bool, bool) { return "2.0.0", true, true }, false},
		{"disabled", func() bool { return false }, func(context.Context) (string, bool, bool) { return "1.0.0", true, true }, false},
		{"external", nil, func(context.Context) (string, bool, bool) { return "", false, true }, false},
		{"uninstalled", nil, func(context.Context) (string, bool, bool) { return "", true, false }, false},
		{"still-outdated", nil, func(context.Context) (string, bool, bool) { return "1.0.0", true, true }, true},
		{"no-installed-callback", nil, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testService(t)
			s.Extensions = []extension.Spec{{
				Name:      "ecctl",
				Enabled:   tc.enabled,
				Installed: tc.installed,
				Latest:    func(context.Context) (string, error) { return "2.0.0", nil },
			}}
			var out bytes.Buffer
			ctx := cli.NewCommandContext(&out, &out)
			ctx.SetUpdateOwner("cliext", "ecctl")
			snapshot := extensionSnapshot(t, s, ExtensionStatus{
				Name: "ecctl", Owner: "ecctl", Status: "update_available",
				Installed: "1.0.0", Latest: "2.0.0",
			})
			notices, done := s.provider(ctx, snapshot)()
			done(true)
			if !tc.want {
				require.Empty(t, notices, "stale cached state must not produce a notice")
				return
			}
			require.Len(t, notices, 1)
			require.Equal(t, "1.0.0", notices[0].Current)
		})
	}
}

func TestInvalidateExtensionDropsCachedEntry(t *testing.T) {
	s := testService(t)
	extensionSnapshot(t, s,
		ExtensionStatus{Name: "ecctl", Owner: "ecctl", Status: "update_available", Installed: "1.0.0", Latest: "2.0.0"},
		ExtensionStatus{Name: "acr-skill", Owner: "acrutil", Status: "update_available", Installed: "1.0.0", Latest: "2.0.0"},
	)
	InvalidateExtension(s.ConfigDir, "ecctl")
	var state cache
	require.NoError(t, readJSON(s.path(".json"), &state))
	require.NotNil(t, state.Extensions)
	require.Len(t, state.Extensions.Extensions, 1)
	require.Equal(t, "acr-skill", state.Extensions.Extensions[0].Name)
	InvalidateExtension(s.ConfigDir, "missing")
	require.NoError(t, readJSON(s.path(".json"), &state))
	require.Len(t, state.Extensions.Extensions, 1, "an unknown name must not drop entries")
}

func TestBeginRegistersExtensionOwnerAndRendersNotice(t *testing.T) {
	s := testService(t)
	// Begin builds its own Service with the real clock, so the cached entry
	// must be valid against wall time rather than the frozen test clock.
	require.NoError(t, writeJSON(s.path(".json"), cache{
		Extensions: &ExtensionReport{Status: "complete", Extensions: []ExtensionStatus{{
			Name: "ecctl", Owner: "ecctl", Status: "update_available",
			Installed: "1.0.0", Latest: "2.0.0",
			Command: "aliyun extension update --name ecctl",
		}}},
		ExtensionValidUntil: time.Now().Add(time.Hour),
	}))
	specs := []extension.Spec{extensionSpec("ecctl", "", "1.0.0", "2.0.0")}
	require.NoError(t, updatenotifier.Save(s.ConfigDir, true))
	var out, stderr bytes.Buffer
	ctx := cli.NewCommandContext(&out, &stderr)
	Begin(s.ConfigDir, ctx, []string{"ecctl", "update"}, specs)
	cli.DisableExitCode()
	t.Cleanup(cli.EnableExitCode)
	cmd := &cli.Command{Name: "aliyun", Run: func(*cli.Context, []string) error { return errors.New("extension failed") }}
	cmd.Execute(ctx, nil)
	require.Contains(t, stderr.String(), "extension failed")
	require.Contains(t, stderr.String(), "aliyun extension update --name ecctl",
		"the owning extension notice must be rendered on failure")
}

// The reminder path must not run a version probe subprocess: with a cheap
// StateKey it shows the cached result while the state is unchanged.
func TestProviderUsesCheapStateWithoutLocalProbe(t *testing.T) {
	s := testService(t)
	var out bytes.Buffer
	ctx := cli.NewCommandContext(&out, &out)
	ctx.SetUpdateOwner("cliext", "ossutil")
	s.Extensions = []extension.Spec{{
		Name: "ossutil",
		Installed: func(context.Context) (string, bool, bool) {
			t.Fatal("the reminder path must not probe the installed version")
			return "", false, false
		},
		Latest:   func(context.Context) (string, error) { return "2.0.0", nil },
		StateKey: func() string { return "managed|/bin/ossutil:10:1" },
	}}
	snapshot := extensionSnapshot(t, s, ExtensionStatus{
		Name: "ossutil", Owner: "ossutil", Status: "update_available",
		Installed: "1.0.0", Latest: "2.0.0", StateKey: "managed|/bin/ossutil:10:1",
	})
	notices, done := s.provider(ctx, snapshot)()
	done(true)
	require.Len(t, notices, 1)
	require.Equal(t, "1.0.0", notices[0].Current)
	require.Equal(t, "2.0.0", notices[0].Latest)
}

// A version pin, registry or install-state change between the check and the
// failure must discard the cached notice instead of advertising the old target.
func TestProviderDropsNoticeWhenSourceStateChanges(t *testing.T) {
	for _, tc := range []struct{ name, cached, current string }{
		{"version-pin-changed", "pin:2.0.0", "pin:1.0.0"},
		{"registry-changed", "registry:a", "registry:b"},
		{"local-state-changed", "managed|/bin/flow-cli:10:1", "managed|/bin/flow-cli:11:2"},
		{"missing-cached-key", "", "managed|/bin/flow-cli:10:1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testService(t)
			var out bytes.Buffer
			ctx := cli.NewCommandContext(&out, &out)
			ctx.SetUpdateOwner("cliext", "flow-cli")
			current := tc.current
			s.Extensions = []extension.Spec{{
				Name:      "flow-cli",
				Installed: func(context.Context) (string, bool, bool) { return "1.0.0", true, true },
				Latest:    func(context.Context) (string, error) { return "2.0.0", nil },
				StateKey:  func() string { return current },
			}}
			snapshot := extensionSnapshot(t, s, ExtensionStatus{
				Name: "flow-cli", Owner: "flow-cli", Status: "update_available",
				Installed: "1.0.0", Latest: "2.0.0", StateKey: tc.cached,
			})
			notices, done := s.provider(ctx, snapshot)()
			done(false)
			require.Empty(t, notices, "a changed source or local state must not reuse the cached notice")
		})
	}
}

func TestCheckExtensionsRecordsStateKey(t *testing.T) {
	s := testService(t)
	s.Extensions = []extension.Spec{{
		Name:      "ecctl",
		Installed: func(context.Context) (string, bool, bool) { return "1.0.0", true, true },
		Latest:    func(context.Context) (string, error) { return "2.0.0", nil },
		StateKey:  func() string { return "managed|/bin/ecctl:10:1" },
	}}
	report, err := s.checkExtensions(context.Background())
	require.NoError(t, err)
	require.Len(t, report.Extensions, 1)
	require.Equal(t, "update_available", report.Extensions[0].Status)
	require.Equal(t, "managed|/bin/ecctl:10:1", report.Extensions[0].StateKey)
}

// The extension state key is persisted in the update cache and printed by
// `aliyun upgrade --check --output json`, so a configured source URL must never
// reach either output, even when it embeds credentials.
func TestCheckExtensionsNeverPersistsConfiguredSource(t *testing.T) {
	s := testService(t)
	secret := "https://deploy:qa-secret-token-9f3a2b@private.pypi.example/simple"
	s.Extensions = []extension.Spec{{
		Name:      "private-source",
		Command:   "aliyun extension update --name private-source",
		Installed: func(context.Context) (string, bool, bool) { return "1.0.0", true, true },
		Latest:    func(context.Context) (string, error) { return "2.0.0", nil },
		StateKey:  func() string { return extension.InstallState(nil, false, secret) },
	}}

	report, err := s.Check(context.Background(), true)
	require.NoError(t, err)
	require.Len(t, report.Extensions.Extensions, 1)
	require.Equal(t, "update_available", report.Extensions.Extensions[0].Status)
	require.Len(t, report.Extensions.Extensions[0].StateKey, 64)

	payload, err := json.Marshal(report)
	require.NoError(t, err)
	require.NotContains(t, string(payload), "qa-secret-token", "the JSON report must not carry credentials")
	require.NotContains(t, string(payload), "private.pypi.example")

	entries, err := os.ReadDir(s.dir())
	require.NoError(t, err)
	require.NotEmpty(t, entries)
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(s.dir(), entry.Name()))
		require.NoError(t, err)
		require.NotContains(t, string(data), "qa-secret-token", entry.Name())
		require.NotContains(t, string(data), "private.pypi.example", entry.Name())
	}
}

// Extension check errors are persisted to update-notifier-cache and printed by
// `aliyun upgrade --check`. http.Client only masks the password part of a URL,
// so a token used as the user name or a signed query string would otherwise
// reach the cache, the JSON report and the terminal.
func TestCheckExtensionsRedactsCredentialedTransportErrors(t *testing.T) {
	s := testService(t)
	const npmToken = "qa-npm-token-4c8d1e"
	const signature = "qa-signature-9f8e"
	npmURL := "https://" + npmToken + "@127.0.0.1:1/esa-cli/latest"
	signedURL := "https://bucket.example/mseutil/linux/x86_64/mseutil?OSSAccessKeyId=qa-key&Expires=1&Signature=" + signature
	s.Extensions = []extension.Spec{
		{
			Name:      "esa-cli",
			Command:   "aliyun extension update --name esa-cli",
			Installed: func(context.Context) (string, bool, bool) { return "1.0.0", true, true },
			Latest: func(context.Context) (string, error) {
				return "", &url.Error{Op: "Get", URL: npmURL, Err: errors.New("dial tcp 127.0.0.1:1: connect: connection refused")}
			},
		},
		{
			Name:      "mseutil",
			Command:   "aliyun extension update --name mseutil",
			Installed: func(context.Context) (string, bool, bool) { return "abc123", true, true },
			Latest: func(context.Context) (string, error) {
				return "", &url.Error{Op: "Get", URL: signedURL, Err: errors.New("read tcp: connection reset by peer")}
			},
			Compare: extension.FingerprintCompare,
		},
	}

	report, err := s.Check(context.Background(), true)
	require.Error(t, err, "failed extension checks must still surface an error")
	for _, secret := range []string{npmToken, signature, "qa-key"} {
		require.NotContains(t, err.Error(), secret, "the check error must not echo credentials")
	}
	require.Contains(t, err.Error(), "127.0.0.1:1/esa-cli/latest", "host and path must stay diagnosable")
	require.Contains(t, err.Error(), "bucket.example/mseutil/linux/x86_64/mseutil")

	payload, err := json.Marshal(report)
	require.NoError(t, err)
	for _, secret := range []string{npmToken, signature, "OSSAccessKeyId"} {
		require.NotContains(t, string(payload), secret, "the JSON report must not carry credentials")
	}
	byName := map[string]ExtensionStatus{}
	for _, status := range report.Extensions.Extensions {
		require.Equal(t, "check_failed", status.Status)
		byName[status.Name] = status
	}
	require.Contains(t, byName["esa-cli"].Error, "127.0.0.1:1/esa-cli/latest")
	require.Contains(t, byName["mseutil"].Error, "bucket.example/mseutil/linux/x86_64/mseutil")

	entries, err := os.ReadDir(s.dir())
	require.NoError(t, err)
	require.NotEmpty(t, entries)
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(s.dir(), entry.Name()))
		require.NoError(t, err)
		for _, secret := range []string{npmToken, signature, "OSSAccessKeyId"} {
			require.NotContains(t, string(data), secret, entry.Name())
		}
	}
}

func TestCheckExtensionsRedactsCredentialedURLs(t *testing.T) {
	s := testService(t)
	const (
		escapeToken = "qa-token-4c8d1e"
		slashToken  = "QaTokSlash"
		hashToken   = "QaTokHash"
		spaceToken  = "QaTokSpace"
		atToken     = "QaTok@At"
	)
	failing := func(name string, err error) extension.Spec {
		return extension.Spec{
			Name:      name,
			Command:   "aliyun extension update --name " + name,
			Installed: func(context.Context) (string, bool, bool) { return "1.0.0", true, true },
			Latest: func(context.Context) (string, error) {
				return "", err
			},
		}
	}
	s.Extensions = []extension.Spec{
		failing("esa-cli", &url.Error{Op: "Get", URL: "https://" + escapeToken + "%ZZ@127.0.0.1:1/esa-cli/latest", Err: errors.New(`invalid URL escape "%ZZ"`)}),
		failing("appmanager", &url.Error{Op: "Get", URL: "https://" + escapeToken + "@/esa-cli/latest", Err: errors.New("http: no Host in request URL")}),
		failing("slash-password", &url.Error{Op: "Get", URL: "https://user4:" + slashToken + "/Ab9XyZ@127.0.0.1:1/esa-cli/latest", Err: errors.New(`invalid port ":` + slashToken + `" after host`)}),
		failing("hash-password", &url.Error{Op: "Get", URL: "https://user5:" + hashToken + "#Ab9XyZ@127.0.0.1:1", Err: errors.New(`invalid port ":` + hashToken + `" after host`)}),
		failing("space-password", &url.Error{Op: "Get", URL: "https://user7:" + spaceToken + " ss@127.0.0.1:1/x", Err: errors.New(`invalid character " " in host name`)}),
		failing("at-password", &url.Error{Op: "Get", URL: "https://user9:" + atToken + "@127.0.0.1:1/x", Err: errors.New("boom")}),
	}

	report, err := s.Check(context.Background(), true)
	require.Error(t, err, "failed extension checks must still surface an error")
	for _, token := range []string{escapeToken, slashToken, hashToken, spaceToken, atToken} {
		require.NotContains(t, err.Error(), token, "credentialed URLs must be redacted")
	}
	require.Contains(t, err.Error(), redactedURL, "unparsable credentialed URLs must fail closed")
	require.Contains(t, err.Error(), "https:///esa-cli/latest", "a missing host must not restore the userinfo")
	require.Contains(t, err.Error(), "https://127.0.0.1:1/x", "a parseable userinfo URL keeps host and path")

	payload, err := json.Marshal(report)
	require.NoError(t, err)
	for _, token := range []string{escapeToken, slashToken, hashToken, spaceToken, atToken} {
		require.NotContains(t, string(payload), token, "the JSON report must not carry credentials")
	}

	entries, err := os.ReadDir(s.dir())
	require.NoError(t, err)
	require.NotEmpty(t, entries)
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(s.dir(), entry.Name()))
		require.NoError(t, err)
		for _, token := range []string{escapeToken, slashToken, hashToken, spaceToken, atToken} {
			require.NotContains(t, string(data), token, entry.Name())
		}
	}
}

// An extension upgraded while its published version is being fetched must not
// cache the previous installed version next to the new fingerprint: the result
// would keep recommending a version that is already installed.
func TestCheckExtensionsResamplesStateChangedDuringLatest(t *testing.T) {
	s := testService(t)
	var mu sync.Mutex
	state := "v1"
	stateKey := func() string {
		mu.Lock()
		defer mu.Unlock()
		return state
	}
	s.Extensions = []extension.Spec{{
		Name: "cli",
		Installed: func(context.Context) (string, bool, bool) {
			if stateKey() == "v1" {
				return "1.0.0", true, true
			}
			return "2.0.0", true, true
		},
		Latest: func(context.Context) (string, error) {
			mu.Lock()
			state = "v2"
			mu.Unlock()
			return "2.0.0", nil
		},
		StateKey: stateKey,
	}}
	report, err := s.checkExtensions(context.Background())
	require.NoError(t, err)
	require.Equal(t, "up_to_date", report.Extensions[0].Status)
	require.Equal(t, "2.0.0", report.Extensions[0].Installed)
	require.Equal(t, "v2", report.Extensions[0].StateKey)
}

// The local probe must receive the check context so a canceled check stops the
// child process instead of only abandoning the wait.
func TestCheckExtensionsCancelsLocalProbe(t *testing.T) {
	s := testService(t)
	observed := make(chan error, 1)
	s.Extensions = []extension.Spec{{
		Name: "probe",
		Installed: func(ctx context.Context) (string, bool, bool) {
			<-ctx.Done()
			observed <- ctx.Err()
			return "1.0.0", true, true
		},
		Latest: func(context.Context) (string, error) { return "2.0.0", nil },
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	report, err := s.checkExtensions(ctx)
	require.ErrorContains(t, err, "probe")
	require.Equal(t, "check_failed", report.Extensions[0].Status)
	select {
	case probeErr := <-observed:
		require.ErrorIs(t, probeErr, context.DeadlineExceeded)
	case <-time.After(2 * time.Second):
		t.Fatal("the local probe must observe the canceled context")
	}
}

// A re-sample after a mid-check state change must drop the cached latest
// version when the extension is no longer installed.
func TestCheckExtensionsResampleReportsRemovedInstall(t *testing.T) {
	s := testService(t)
	state := "v1"
	s.Extensions = []extension.Spec{{
		Name: "removed",
		Installed: func(context.Context) (string, bool, bool) {
			if state == "v1" {
				return "1.0.0", true, true
			}
			return "", true, false
		},
		Latest: func(context.Context) (string, error) {
			state = "removed"
			return "2.0.0", nil
		},
		StateKey: func() string { return state },
	}}
	report, err := s.checkExtensions(context.Background())
	require.NoError(t, err)
	require.Equal(t, "not_installed", report.Extensions[0].Status)
	require.Empty(t, report.Extensions[0].Latest)
	require.Empty(t, report.Extensions[0].Installed)
}

// A re-sample after a mid-check state change must report an EXEC_PATH-style
// external install instead of recommending the cached published version.
func TestCheckExtensionsResampleReportsExternalOverride(t *testing.T) {
	s := testService(t)
	state := "v1"
	s.Extensions = []extension.Spec{{
		Name: "external",
		Installed: func(context.Context) (string, bool, bool) {
			if state == "v1" {
				return "1.0.0", true, true
			}
			return "", false, true
		},
		Latest: func(context.Context) (string, error) {
			state = "override"
			return "2.0.0", nil
		},
		StateKey: func() string { return state },
	}}
	report, err := s.checkExtensions(context.Background())
	require.NoError(t, err)
	require.Equal(t, "external", report.Extensions[0].Status)
	require.Empty(t, report.Extensions[0].Installed)
	require.Empty(t, report.Extensions[0].Latest)
}

// A fingerprint that never stabilises must fail the check instead of pairing
// an arbitrary installed version with an arbitrary state key.
func TestCheckExtensionsFailsWhenLocalStateKeepsChanging(t *testing.T) {
	s := testService(t)
	calls := 0
	s.Extensions = []extension.Spec{{
		Name:      "changing",
		Installed: func(context.Context) (string, bool, bool) { return "1.0.0", true, true },
		Latest:    func(context.Context) (string, error) { return "2.0.0", nil },
		StateKey: func() string {
			calls++
			return "state-" + string(rune('0'+calls%10))
		},
	}}
	report, err := s.checkExtensions(context.Background())
	require.ErrorContains(t, err, "kept changing")
	require.Equal(t, "check_failed", report.Extensions[0].Status)
	require.Contains(t, report.Extensions[0].Error, "kept changing")
}

// A re-sample that cannot stabilise must fail the check with the sampling
// error instead of publishing a stale installed version.
func TestCheckExtensionsResampleUnstableFails(t *testing.T) {
	s := testService(t)
	phase := 1
	calls := 0
	s.Extensions = []extension.Spec{{
		Name:      "unstable",
		Installed: func(context.Context) (string, bool, bool) { return "1.0.0", true, true },
		Latest: func(context.Context) (string, error) {
			phase = 2
			return "2.0.0", nil
		},
		StateKey: func() string {
			if phase == 1 {
				return "v1"
			}
			calls++
			return "r" + string(rune('0'+calls%10))
		},
	}}
	report, err := s.checkExtensions(context.Background())
	require.ErrorContains(t, err, "kept changing")
	require.Equal(t, "check_failed", report.Extensions[0].Status)
	require.Contains(t, report.Extensions[0].Error, "kept changing")
}
