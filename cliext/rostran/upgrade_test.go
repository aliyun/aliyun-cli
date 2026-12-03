package rostran

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUpgradeReportsAlreadyUpToDate(t *testing.T) {
	useSupportedTestPlatform(t)
	dir := t.TempDir()
	oldGet := getConfigurePathFunc
	getConfigurePathFunc = func() string { return dir }
	t.Cleanup(func() { getConfigurePathFunc = oldGet })
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "rostran"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "rostran", "rostran"), []byte("fake"), 0755))

	oldLatest := getLatestRostranVersionFunc
	getLatestRostranVersionFunc = func() (string, error) { return "0.1.0", nil }
	t.Cleanup(func() { getLatestRostranVersionFunc = oldLatest })

	oldExec, oldExecContext := execCommandFunc, execCommandContextFunc
	execCommandContextFunc = func(_ context.Context, name string, args ...string) *exec.Cmd {
		return exec.Command("echo", "0.1.0")
	}
	t.Cleanup(func() { execCommandFunc, execCommandContextFunc = oldExec, oldExecContext })

	installs := 0
	oldDownload := downloadAndExtractFunc
	downloadAndExtractFunc = func(url, dest, installDir string) error {
		installs++
		return nil
	}
	t.Cleanup(func() { downloadAndExtractFunc = oldDownload })

	ctx, out, _ := newOriginCtx()
	require.NoError(t, Upgrade(ctx))
	require.Zero(t, installs, "an up-to-date installation must not be replaced")
	require.Contains(t, out.String(), "Already up to date.")
}

func TestUpgradeReportsUnsupportedPlatform(t *testing.T) {
	oldGOOS, oldGOARCH := runtimeGOOSFunc, runtimeGOARCHFunc
	runtimeGOOSFunc = func() string { return "plan9" }
	runtimeGOARCHFunc = func() string { return "mips" }
	t.Cleanup(func() { runtimeGOOSFunc, runtimeGOARCHFunc = oldGOOS, oldGOARCH })

	oldGet := getConfigurePathFunc
	getConfigurePathFunc = func() string { return t.TempDir() }
	t.Cleanup(func() { getConfigurePathFunc = oldGet })

	oldLatest := getLatestRostranVersionFunc
	getLatestRostranVersionFunc = func() (string, error) { return "0.1.0", nil }
	t.Cleanup(func() { getLatestRostranVersionFunc = oldLatest })

	ctx, _, _ := newOriginCtx()
	require.ErrorContains(t, Upgrade(ctx), "your os type plan9 and arch mips is not supported now")
}

func TestUpgradePropagatesVersionFetchFailure(t *testing.T) {
	useSupportedTestPlatform(t)
	oldGet := getConfigurePathFunc
	getConfigurePathFunc = func() string { return t.TempDir() }
	t.Cleanup(func() { getConfigurePathFunc = oldGet })

	oldLatest := getLatestRostranVersionFunc
	getLatestRostranVersionFunc = func() (string, error) { return "", errors.New("release index unavailable") }
	t.Cleanup(func() { getLatestRostranVersionFunc = oldLatest })

	ctx, _, _ := newOriginCtx()
	require.ErrorContains(t, Upgrade(ctx), "release index unavailable")
}
