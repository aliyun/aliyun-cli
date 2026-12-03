package iact3

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUpgradeInstallsLatestVersion(t *testing.T) {
	useSupportedTestPlatform(t)
	oldGet := getConfigurePathFunc
	getConfigurePathFunc = func() string { return t.TempDir() }
	t.Cleanup(func() { getConfigurePathFunc = oldGet })

	oldLatest := getLatestIact3VersionFunc
	getLatestIact3VersionFunc = func() (string, error) { return "0.1.13", nil }
	t.Cleanup(func() { getLatestIact3VersionFunc = oldLatest })

	var downloaded string
	oldDownload := downloadAndExtractFunc
	downloadAndExtractFunc = func(url, dest, exe string) error {
		downloaded = url
		return os.WriteFile(exe, []byte("fake"), 0755)
	}
	t.Cleanup(func() { downloadAndExtractFunc = oldDownload })

	ctx, out, _ := newOriginCtx()
	require.NoError(t, Upgrade(ctx))
	require.Equal(t, iact3BaseUrl+"0.1.13/iact3-0.1.13-linux-amd64.tar.gz", downloaded)
	require.Contains(t, out.String(), "iact3 upgraded to 0.1.13 successfully.")
}

func TestUpgradeReportsUnsupportedPlatform(t *testing.T) {
	oldGOOS, oldGOARCH := runtimeGOOSFunc, runtimeGOARCHFunc
	runtimeGOOSFunc = func() string { return "plan9" }
	runtimeGOARCHFunc = func() string { return "mips" }
	t.Cleanup(func() { runtimeGOOSFunc, runtimeGOARCHFunc = oldGOOS, oldGOARCH })

	oldGet := getConfigurePathFunc
	getConfigurePathFunc = func() string { return t.TempDir() }
	t.Cleanup(func() { getConfigurePathFunc = oldGet })

	oldLatest := getLatestIact3VersionFunc
	getLatestIact3VersionFunc = func() (string, error) { return "0.1.13", nil }
	t.Cleanup(func() { getLatestIact3VersionFunc = oldLatest })

	ctx, _, _ := newOriginCtx()
	require.ErrorContains(t, Upgrade(ctx), "your os type plan9 and arch mips is not supported now")
}

func TestUpgradePropagatesVersionAndInstallFailures(t *testing.T) {
	useSupportedTestPlatform(t)
	oldGet := getConfigurePathFunc
	getConfigurePathFunc = func() string { return t.TempDir() }
	t.Cleanup(func() { getConfigurePathFunc = oldGet })

	oldLatest := getLatestIact3VersionFunc
	getLatestIact3VersionFunc = func() (string, error) { return "", errors.New("version index unavailable") }
	t.Cleanup(func() { getLatestIact3VersionFunc = oldLatest })

	ctx, _, _ := newOriginCtx()
	require.ErrorContains(t, Upgrade(ctx), "version index unavailable")

	getLatestIact3VersionFunc = func() (string, error) { return "0.1.13", nil }
	oldDownload := downloadAndExtractFunc
	downloadAndExtractFunc = func(url, dest, exe string) error { return errors.New("download failed") }
	t.Cleanup(func() { downloadAndExtractFunc = oldDownload })

	err := Upgrade(ctx)
	require.ErrorContains(t, err, "failed to download and extract iact3")
	require.True(t, strings.Contains(err.Error(), "download failed"))
}

func TestUpgradeLeavesExistingInstallationIntactOnFailure(t *testing.T) {
	useSupportedTestPlatform(t)
	dir := t.TempDir()
	oldGet := getConfigurePathFunc
	getConfigurePathFunc = func() string { return dir }
	t.Cleanup(func() { getConfigurePathFunc = oldGet })
	existing := filepath.Join(dir, "iact3")
	require.NoError(t, os.WriteFile(existing, []byte("old"), 0755))

	oldLatest := getLatestIact3VersionFunc
	getLatestIact3VersionFunc = func() (string, error) { return "0.1.13", nil }
	t.Cleanup(func() { getLatestIact3VersionFunc = oldLatest })
	oldExec := execCommandFunc
	execCommandFunc = func(name string, args ...string) *exec.Cmd {
		return successfulTestCommand()
	}
	t.Cleanup(func() { execCommandFunc = oldExec })
	oldDownload := downloadAndExtractFunc
	downloadAndExtractFunc = func(url, dest, exe string) error { return errors.New("download failed") }
	t.Cleanup(func() { downloadAndExtractFunc = oldDownload })

	ctx, _, _ := newOriginCtx()
	require.Error(t, Upgrade(ctx))
	content, err := os.ReadFile(existing)
	require.NoError(t, err)
	require.Equal(t, "old", string(content))
}
