package computenestutil

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func stubUpgradeEnvironment(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	oldGet := getConfigurePathFunc
	getConfigurePathFunc = func() string { return dir }
	oldGOOS, oldGOARCH := runtimeGOOSFunc, runtimeGOARCHFunc
	runtimeGOOSFunc = func() string { return "linux" }
	runtimeGOARCHFunc = func() string { return "amd64" }
	oldTransport := http.DefaultTransport
	http.DefaultTransport = pythonDownloadTransport(func(*http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("simulated offline")
	})
	t.Cleanup(func() {
		getConfigurePathFunc = oldGet
		runtimeGOOSFunc, runtimeGOARCHFunc = oldGOOS, oldGOARCH
		http.DefaultTransport = oldTransport
	})

	embedded := filepath.Join(dir, embeddedPythonDirName, "python", "bin", "python3")
	require.NoError(t, os.MkdirAll(filepath.Dir(embedded), 0o755))
	require.NoError(t, os.WriteFile(embedded, []byte("python"), 0o755))
	venvPython := filepath.Join(dir, venvDirName, "bin", "python3")
	require.NoError(t, os.MkdirAll(filepath.Dir(venvPython), 0o755))
	require.NoError(t, os.WriteFile(venvPython, []byte("python"), 0o755))

	oldExec := execCommandFunc
	execCommandFunc = func(string, ...string) *exec.Cmd { return exec.Command("true") }
	t.Cleanup(func() { execCommandFunc = oldExec })
	return dir
}

func TestUpgradeInstallsPackageAndReportsVersion(t *testing.T) {
	dir := stubUpgradeEnvironment(t)
	distInfo := filepath.Join(dir, venvDirName, "lib", "python3.11", "site-packages", pipPackageNameUnderscore+"-1.4.2.dist-info")
	require.NoError(t, os.MkdirAll(distInfo, 0o755))

	ctx, out, _ := newOriginCtx()
	require.NoError(t, Upgrade(ctx))
	require.Contains(t, out.String(), "computenest-cli updated to 1.4.2.")
}

func TestUpgradeWithoutInstallMetadataReportsGenericSuccess(t *testing.T) {
	stubUpgradeEnvironment(t)

	ctx, out, _ := newOriginCtx()
	require.NoError(t, Upgrade(ctx))
	require.Contains(t, out.String(), "computenest-cli updated.")
	require.NotContains(t, out.String(), "updated to")
}

func TestUpgradeCreatesVenvWhenMissing(t *testing.T) {
	dir := stubUpgradeEnvironment(t)
	require.NoError(t, os.RemoveAll(filepath.Join(dir, venvDirName)))

	ctx, _, errOut := newOriginCtx()
	require.NoError(t, Upgrade(ctx))
	require.Contains(t, errOut.String(), "Setting up computenest-cli environment...")
}

func TestUpgradeReportsVenvCreationFailure(t *testing.T) {
	dir := stubUpgradeEnvironment(t)
	require.NoError(t, os.RemoveAll(filepath.Join(dir, venvDirName)))
	execCommandFunc = func(string, ...string) *exec.Cmd { return exec.Command("false") }

	ctx, _, _ := newOriginCtx()
	require.ErrorContains(t, Upgrade(ctx), "failed to create venv at")
}

func TestUpgradeReportsPipFailure(t *testing.T) {
	stubUpgradeEnvironment(t)
	execCommandFunc = func(string, ...string) *exec.Cmd { return exec.Command("false") }

	ctx, _, _ := newOriginCtx()
	err := Upgrade(ctx)
	require.ErrorContains(t, err, "failed to install computenest-cli: both OSS and PyPI failed")
	require.True(t, strings.Contains(err.Error(), "simulated offline"))
}

func TestUpgradeReportsPythonBootstrapFailure(t *testing.T) {
	dir := stubUpgradeEnvironment(t)
	require.NoError(t, os.RemoveAll(filepath.Join(dir, embeddedPythonDirName)))
	t.Setenv("PATH", t.TempDir())

	ctx, _, _ := newOriginCtx()
	require.ErrorContains(t, Upgrade(ctx), "failed to download Python runtime")
}

func newVersionCheckContext(t *testing.T) *Context {
	t.Helper()
	// Neutralize any machine-level pip mirror so the state key is stable.
	t.Setenv("PIP_INDEX_URL", "https://pypi.org/simple")
	originCtx, _, _ := newOriginCtx()
	c := NewContext(originCtx)
	require.NoError(t, c.InitBasicInfo())
	return c
}

func stubHTTPVersion(t *testing.T, status int, body string, failure error) {
	t.Helper()
	original := http.DefaultTransport
	http.DefaultTransport = pythonDownloadTransport(func(*http.Request) (*http.Response, error) {
		if failure != nil {
			return nil, failure
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = original })
}

func TestEnsureVenvAndPackageAddsNoOutputOrChecks(t *testing.T) {
	dir := t.TempDir()
	oldGet := getConfigurePathFunc
	getConfigurePathFunc = func() string { return dir }
	t.Cleanup(func() { getConfigurePathFunc = oldGet })

	c := newVersionCheckContext(t)
	require.NoError(t, os.MkdirAll(filepath.Dir(c.venvPythonPath), 0o755))
	require.NoError(t, os.WriteFile(c.venvPythonPath, []byte("python"), 0o755))
	c.installed = true
	distInfo := filepath.Join(dir, venvDirName, "lib", "python3.11", "site-packages", pipPackageNameUnderscore+"-1.0.0.dist-info")
	require.NoError(t, os.MkdirAll(distInfo, 0o755))
	before := c.originCtx.Stderr().(interface{ String() string }).String()

	requests := 0
	original := http.DefaultTransport
	http.DefaultTransport = pythonDownloadTransport(func(*http.Request) (*http.Response, error) {
		requests++
		return nil, fmt.Errorf("a successful command must not check for updates")
	})
	t.Cleanup(func() { http.DefaultTransport = original })

	pipCalls := 0
	oldExec := execCommandFunc
	execCommandFunc = func(string, ...string) *exec.Cmd { pipCalls++; return exec.Command("true") }
	t.Cleanup(func() { execCommandFunc = oldExec })

	require.NoError(t, c.EnsureVenvAndPackage())
	require.Zero(t, pipCalls, "a successful command must never reinstall the package")
	require.Zero(t, requests, "a successful command must not perform update checks")
	require.Equal(t, before, c.originCtx.Stderr().(interface{ String() string }).String(),
		"a successful command must add no output")
}

func TestPublishedVersionResolution(t *testing.T) {
	c := newVersionCheckContext(t)
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })

	stub := func(fn func(*http.Request) (*http.Response, error)) {
		http.DefaultTransport = pythonDownloadTransport(fn)
	}
	ok := func(body string) func(*http.Request) (*http.Response, error) {
		return func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
		}
	}

	stub(ok("1.1.0\n"))
	got, err := c.publishedVersion(context.Background())
	require.NoError(t, err)
	require.Equal(t, "1.1.0", got, "the OSS pin wins when available")

	var urls []string
	stub(func(req *http.Request) (*http.Response, error) {
		urls = append(urls, req.URL.String())
		if strings.Contains(req.URL.Path, "/version.txt") {
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"info":{"version":"1.2.0"}}`)), Header: make(http.Header)}, nil
	})
	got, err = c.publishedVersion(context.Background())
	require.NoError(t, err)
	require.Equal(t, "1.2.0", got, "a missing OSS version.txt falls back to PyPI")
	require.Len(t, urls, 2, "OSS is tried first, PyPI second")
	require.Contains(t, urls[1], pypiPackageName)

	stub(func(req *http.Request) (*http.Response, error) {
		if strings.Contains(req.URL.Path, "/version.txt") {
			return ok("  \n")(req)
		}
		return ok(`{"info":{"version":"1.3.0"}}`)(req)
	})
	got, err = c.publishedVersion(context.Background())
	require.NoError(t, err)
	require.Equal(t, "1.3.0", got, "an empty OSS version.txt falls back to PyPI")

	stub(func(*http.Request) (*http.Response, error) { return nil, fmt.Errorf("offline") })
	_, err = c.publishedVersion(context.Background())
	require.ErrorContains(t, err, "offline", "a failing PyPI lookup surfaces its own error")
}

func TestFetchPyPIVersionReportsRegistryFailures(t *testing.T) {
	t.Setenv("PIP_INDEX_URL", "https://pypi.org/simple")
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"status", http.StatusBadGateway, "", "PyPI HTTP 502"},
		{"malformed", http.StatusOK, "{", "unexpected EOF"},
		{"empty", http.StatusOK, `{"info":{"version":"  "}}`, "returned no version"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			http.DefaultTransport = pythonDownloadTransport(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body)), Header: make(http.Header)}, nil
			})
			_, err := fetchPyPIVersion(context.Background(), pypiPackageName)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

// The published-version check reads the same PyPI source pip install would fall
// back to, and must never run an install to resolve it.
func TestSpecLatestUsesSameSourcesAsInstall(t *testing.T) {
	t.Setenv("PIP_INDEX_URL", "https://pypi.org/simple")
	requests := 0
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = pythonDownloadTransport(func(req *http.Request) (*http.Response, error) {
		requests++
		if strings.Contains(req.URL.Path, "/version.txt") {
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"info":{"version":"9.9.9"}}`)), Header: make(http.Header)}, nil
	})

	installs := 0
	oldExec := execCommandFunc
	execCommandFunc = func(string, ...string) *exec.Cmd { installs++; return exec.Command("true") }
	t.Cleanup(func() { execCommandFunc = oldExec })

	got, err := Spec().Latest(context.Background())
	require.NoError(t, err)
	require.Equal(t, "9.9.9", got)
	require.Equal(t, 2, requests, "OSS is tried first, then the PyPI source pip install would use")
	require.Zero(t, installs, "the version check must stay read-only")
}

func TestLocalVersionReadsPlatformLayouts(t *testing.T) {
	dir := t.TempDir()
	oldGet := getConfigurePathFunc
	getConfigurePathFunc = func() string { return dir }
	t.Cleanup(func() { getConfigurePathFunc = oldGet })
	c := newVersionCheckContext(t)
	c.osType = "linux"
	require.Empty(t, c.localVersion(), "a missing install must report an empty version")

	distInfo := filepath.Join(dir, venvDirName, "lib", "python3.11", "site-packages", pipPackageNameUnderscore+"-1.4.2.dist-info")
	require.NoError(t, os.MkdirAll(distInfo, 0o755))
	require.Equal(t, "1.4.2", c.localVersion())

	c.osType = "windows"
	windowsDistInfo := filepath.Join(dir, venvDirName, "Lib", "site-packages", pipPackageNameUnderscore+"-2.0.0.dist-info")
	require.NoError(t, os.MkdirAll(windowsDistInfo, 0o755))
	require.Equal(t, "2.0.0", c.localVersion())
}

func TestPublishedVersionHonorsContext(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		<-release
	}))
	t.Cleanup(func() {
		close(release)
		server.Close()
	})
	originalBase := downloadBaseURL
	downloadBaseURL = server.URL
	t.Cleanup(func() { downloadBaseURL = originalBase })

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := newVersionCheckContext(t).publishedVersion(ctx)
	require.Error(t, err)
	require.Less(t, time.Since(start), 5*time.Second,
		"a stalled endpoint must not outlive the check context")
}

func TestGetWithContextRejectsInvalidAddress(t *testing.T) {
	if _, err := getWithContext(context.Background(), "http://[::1"); err == nil {
		t.Fatal("an unparsable address must fail")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := getWithContext(ctx, "http://127.0.0.1:1/"); err == nil {
		t.Fatal("a canceled context must fail")
	}
}
