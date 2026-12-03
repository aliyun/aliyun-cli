package binmgr

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func newUpgradeManager(t *testing.T) (*Manager, *bytes.Buffer) {
	t.Helper()
	ctx, out, _ := newOriginCtx()
	m := New(testConfig(), ctx)
	tmp := t.TempDir()
	m.getConfigurePathFn = func() string { return tmp }
	m.runtimeGOOSFn = func() string { return "linux" }
	m.runtimeGOARCHFn = func() string { return "amd64" }
	m.timeNowFn = func() time.Time { return time.Unix(999999999, 0) }
	require.NoError(t, m.InitializeAndValidatePlatform())
	return m, out
}

func TestManagerUpgradeInstallsLatestRelease(t *testing.T) {
	m, out := newUpgradeManager(t)
	downloads := 0
	m.downloadBinaryFn = func(ctx context.Context, url, exe string) error {
		downloads++
		require.Equal(t, "https://example.invalid/test-bin/v2.0.0/test-bin-linux-amd64", url)
		return os.WriteFile(exe, []byte("new"), 0755)
	}
	m.getLatestVersionFn = func(ctx context.Context, base string) (string, error) { return "v2.0.0", nil }

	require.NoError(t, m.Upgrade())
	require.Equal(t, 1, downloads)
	require.True(t, m.installed)
	require.Equal(t, "v2.0.0", m.versionLocal)
	version, err := os.ReadFile(m.versionFilePath)
	require.NoError(t, err)
	require.Equal(t, "v2.0.0", strings.TrimSpace(string(version)))
	require.Contains(t, out.String(), "test-bin updated to v2.0.0.")
}

func TestManagerUpgradeReplacesOlderInstallation(t *testing.T) {
	m, _ := newUpgradeManager(t)
	require.NoError(t, os.MkdirAll(filepath.Dir(m.execFilePath), 0755))
	require.NoError(t, os.WriteFile(m.execFilePath, []byte("old"), 0755))
	m.installed = true
	m.downloadBinaryFn = func(ctx context.Context, url, exe string) error {
		return os.WriteFile(exe, []byte("new"), 0755)
	}
	m.getLatestVersionFn = func(ctx context.Context, base string) (string, error) { return "v2.0.0", nil }

	require.NoError(t, m.Upgrade())
	content, err := os.ReadFile(m.execFilePath)
	require.NoError(t, err)
	require.Equal(t, "new", string(content))
}

func TestManagerUpgradeReportsVersionResolutionFailure(t *testing.T) {
	m, _ := newUpgradeManager(t)
	m.getLatestVersionFn = func(ctx context.Context, base string) (string, error) {
		return "", errors.New("version service down")
	}

	err := m.Upgrade()
	require.ErrorContains(t, err, "failed to resolve the latest test-bin version")
	require.ErrorContains(t, err, "version service down")
}

func TestManagerUpgradeReportsDownloadFailure(t *testing.T) {
	m, _ := newUpgradeManager(t)
	m.getLatestVersionFn = func(ctx context.Context, base string) (string, error) { return "v2.0.0", nil }
	m.downloadBinaryFn = func(ctx context.Context, url, exe string) error {
		return errors.New("download failed")
	}

	err := m.Upgrade()
	require.ErrorContains(t, err, "failed to download test-bin")
	require.False(t, m.installed)
}
