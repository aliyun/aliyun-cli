package sparksubmit

import (
	"bytes"
	"errors"
	"net/http"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUpgradeInstallsLatestToolPackage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("spark-submit publishes no windows build")
	}
	c, _, _ := sparkLifecycleContext(t)
	t.Setenv(EnvDownloadBaseURL, "https://download.example.invalid/spark/")
	originalLatest, originalGet := getLatestVersionFunc, httpGetFunc
	t.Cleanup(func() { getLatestVersionFunc, httpGetFunc = originalLatest, originalGet })
	getLatestVersionFunc = func(baseURL string) (string, error) {
		require.Equal(t, "https://download.example.invalid/spark", baseURL)
		return "1.18.0", nil
	}
	var stderr bytes.Buffer
	httpGetFunc = func(url string) (*http.Response, error) {
		require.Equal(t, "https://download.example.invalid/spark/emr-serverless-spark-tool-1.18.0-bin.zip", url)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       &sparkLifecycleBody{Reader: bytes.NewReader(sparkLifecycleZIP(t, "emr-serverless-spark-tool-1.18.0"))},
		}, nil
	}

	require.NoError(t, Upgrade(c.originCtx))
	require.FileExists(t, c.execFilePath)
	require.Equal(t, "1.18.0", c.readLocalVersion())
	require.False(t, c.cacheStale(), "an explicit update must refresh the check timestamp")
	require.NotContains(t, stderr.String(), "aliyun extension update")
}

func TestUpgradeRejectsExternallyManagedBinary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("spark-submit publishes no windows build")
	}
	c, _, _ := sparkLifecycleContext(t)
	t.Setenv(EnvExecPath, "/opt/external/spark-submit")

	err := Upgrade(c.originCtx)
	require.ErrorContains(t, err, EnvExecPath)
}

func TestUpgradePropagatesVersionAndDownloadFailures(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("spark-submit publishes no windows build")
	}
	c, _, _ := sparkLifecycleContext(t)
	originalLatest, originalGet := getLatestVersionFunc, httpGetFunc
	t.Cleanup(func() { getLatestVersionFunc, httpGetFunc = originalLatest, originalGet })

	getLatestVersionFunc = func(string) (string, error) { return "", errors.New("version index unavailable") }
	require.ErrorContains(t, Upgrade(c.originCtx), "version index unavailable")

	getLatestVersionFunc = func(string) (string, error) { return "1.18.0", nil }
	httpGetFunc = func(string) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusForbidden, Body: &sparkLifecycleBody{Reader: bytes.NewReader([]byte("denied"))}}, nil
	}
	require.ErrorContains(t, Upgrade(c.originCtx), "status 403")
	require.NoFileExists(t, c.execFilePath)
}

// TestUpgradeRejectsWindows covers the Windows guard that the install tests
// above skip: spark-submit has no Windows build, so Upgrade must fail fast
// instead of attempting a download.
func TestUpgradeRejectsWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows-only guard")
	}
	require.ErrorContains(t, Upgrade(nil), "not supported on Windows")
}
