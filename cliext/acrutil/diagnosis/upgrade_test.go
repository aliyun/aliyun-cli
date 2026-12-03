package diagnosis

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/stretchr/testify/require"
)

func isolateDiagnosisConfigDir(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("HOMEDRIVE", "")
	t.Setenv("HOMEPATH", "")
	t.Setenv("USERPROFILE", home)
}

func withDiagnosisBaseURL(t *testing.T, baseURL string) {
	t.Helper()
	original := diagnosisConfig
	diagnosisConfig = original
	diagnosisConfig.BaseURL = baseURL
	t.Cleanup(func() { diagnosisConfig = original })
}

func serveDiagnosisRelease(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/latest/version.txt":
			_, _ = w.Write([]byte("v3.3.3\n"))
		case strings.HasPrefix(r.URL.Path, "/v3.3.3/acr-diagnosis-"):
			_, _ = w.Write([]byte("cr-diagnosis binary"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestUpgradeInstallsLatestRelease(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("acr-diagnosis publishes no windows build")
	}
	isolateDiagnosisConfigDir(t)
	withDiagnosisBaseURL(t, serveDiagnosisRelease(t).URL+"/")

	var out, errOut bytes.Buffer
	require.NoError(t, Upgrade(cli.NewCommandContext(&out, &errOut)))
	require.Contains(t, out.String(), "acr-diagnosis updated to v3.3.3.")
}

func TestUpgradeReportsVersionResolutionFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("acr-diagnosis publishes no windows build")
	}
	isolateDiagnosisConfigDir(t)
	withDiagnosisBaseURL(t, "http://127.0.0.1:1/")

	var out, errOut bytes.Buffer
	err := Upgrade(cli.NewCommandContext(&out, &errOut))
	require.ErrorContains(t, err, "failed to resolve the latest acr-diagnosis version")
}

// TestUpgradeRejectsUnsupportedPlatform runs on every platform, including the
// Windows build where acr-diagnosis has no release: an OS/arch outside
// PlatformPaths must fail before any download is attempted.
func TestUpgradeRejectsUnsupportedPlatform(t *testing.T) {
	isolateDiagnosisConfigDir(t)
	original := diagnosisConfig
	diagnosisConfig.PlatformPaths = map[string]struct{}{}
	t.Cleanup(func() { diagnosisConfig = original })

	var out, errOut bytes.Buffer
	err := Upgrade(cli.NewCommandContext(&out, &errOut))
	require.ErrorContains(t, err, "is not supported now")
}
