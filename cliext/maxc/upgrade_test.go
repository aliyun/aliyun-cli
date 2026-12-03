package maxc

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUpgradeInstallsLatestVersion(t *testing.T) {
	c := withCtx(t, "linux-amd64")
	stageTarball(t, c, "0.3.0")
	withGetLatestStub(t, func(*Context) (string, error) { return "0.3.0", nil })

	ctx := newOriginCtx()
	require.NoError(t, Upgrade(ctx))
	require.FileExists(t, c.execFilePath)
	require.False(t, c.cacheStale(), "an explicit update must refresh the check timestamp")
}

func TestUpgradeRejectsExternallyManagedBinary(t *testing.T) {
	withCtx(t, "linux-amd64")
	t.Setenv("ALIBABA_CLOUD_MAXC_EXEC_PATH", filepath.Join(t.TempDir(), "maxc"))

	err := Upgrade(newOriginCtx())
	require.ErrorContains(t, err, "ALIBABA_CLOUD_MAXC_EXEC_PATH")
}

func TestUpgradeReportsUnsupportedPlatform(t *testing.T) {
	withCtx(t, "freebsd-amd64")

	err := Upgrade(newOriginCtx())
	require.ErrorContains(t, err, "your os type freebsd and arch amd64 is not supported")
}

func TestUpgradePropagatesVersionAndDownloadFailures(t *testing.T) {
	c := withCtx(t, "linux-amd64")
	withGetLatestStub(t, func(*Context) (string, error) { return "", errors.New("version endpoint unavailable") })
	require.ErrorContains(t, Upgrade(newOriginCtx()), "version endpoint unavailable")

	withGetLatestStub(t, func(*Context) (string, error) { return "9.9.9", nil })
	oss := newFakeOSS(t, map[string][]byte{})
	t.Setenv("ALIBABA_CLOUD_MAXC_DOWNLOAD_BASE_URL", oss.srv.URL)
	require.ErrorContains(t, Upgrade(newOriginCtx()), "download tarball")
	require.NoFileExists(t, c.execFilePath, "a failed update must not create a binary")
}

func TestUpgradePreservesExistingInstallationOnFailure(t *testing.T) {
	c := withCtx(t, "linux-amd64")
	require.NoError(t, os.MkdirAll(c.installDir, 0o755))
	require.NoError(t, os.WriteFile(c.execFilePath, []byte("OLD"), 0o755))
	withGetLatestStub(t, func(*Context) (string, error) { return "9.9.9", nil })
	oss := newFakeOSS(t, map[string][]byte{})
	t.Setenv("ALIBABA_CLOUD_MAXC_DOWNLOAD_BASE_URL", oss.srv.URL)

	require.Error(t, Upgrade(newOriginCtx()))
	data, err := os.ReadFile(c.execFilePath)
	require.NoError(t, err)
	require.Equal(t, "OLD", string(data))
}
