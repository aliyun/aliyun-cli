package skill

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

func serveSkillRelease(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/latest/version.txt":
			_, _ = w.Write([]byte("v9.9.9\n"))
		case strings.HasPrefix(r.URL.Path, "/v9.9.9/acr-skill-"):
			_, _ = w.Write([]byte("acr-skill binary"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func isolateSkillConfigDir(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("HOMEDRIVE", "")
	t.Setenv("HOMEPATH", "")
	t.Setenv("USERPROFILE", home)
}

func withSkillBaseURL(t *testing.T, baseURL string) {
	t.Helper()
	original := skillConfig
	skillConfig = original
	skillConfig.BaseURL = baseURL
	t.Cleanup(func() { skillConfig = original })
}

func TestUpgradeInstallsLatestRelease(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("acr-skill publishes no windows build")
	}
	isolateSkillConfigDir(t)
	withSkillBaseURL(t, serveSkillRelease(t).URL+"/")

	var out, errOut bytes.Buffer
	require.NoError(t, Upgrade(cli.NewCommandContext(&out, &errOut)))
	require.Contains(t, out.String(), "acr-skill updated to v9.9.9.")
}

func TestUpgradeReportsVersionResolutionFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("acr-skill publishes no windows build")
	}
	isolateSkillConfigDir(t)
	withSkillBaseURL(t, "http://127.0.0.1:1/")

	var out, errOut bytes.Buffer
	err := Upgrade(cli.NewCommandContext(&out, &errOut))
	require.ErrorContains(t, err, "failed to resolve the latest acr-skill version")
}

// TestUpgradeRejectsUnsupportedPlatform runs on every platform, including the
// Windows build where acr-skill has no release: an OS/arch outside
// PlatformPaths must fail before any download is attempted.
func TestUpgradeRejectsUnsupportedPlatform(t *testing.T) {
	isolateSkillConfigDir(t)
	original := skillConfig
	skillConfig.PlatformPaths = map[string]struct{}{}
	t.Cleanup(func() { skillConfig = original })

	var out, errOut bytes.Buffer
	err := Upgrade(cli.NewCommandContext(&out, &errOut))
	require.ErrorContains(t, err, "is not supported now")
}
