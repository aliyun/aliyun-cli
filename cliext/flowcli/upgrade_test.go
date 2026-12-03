package flowcli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func stubFlowUpgradeEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	oldGet := getConfigurePathFunc
	getConfigurePathFunc = func() string { return dir }
	t.Cleanup(func() { getConfigurePathFunc = oldGet })

	oldGOOS := runtimeGOOSFunc
	runtimeGOOSFunc = func() string { return "linux" }
	t.Cleanup(func() { runtimeGOOSFunc = oldGOOS })

	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_EXEC_PATH", "")
	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_NODE_PATH", "/fake/node")
	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_NPM_PATH", "/fake/npm")
	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_VERSION", "1.2.3")

	oldLook := lookPathFunc
	lookPathFunc = func(name string) (string, error) {
		t.Fatalf("lookPathFunc(%q) should not be called when paths are configured", name)
		return "", exec.ErrNotFound
	}
	t.Cleanup(func() { lookPathFunc = oldLook })

	oldExec := execCommandFunc
	execCommandFunc = func(name string, args ...string) *exec.Cmd {
		require.Equal(t, "/fake/npm", name)
		require.Contains(t, args, npmPackageName+"@1.2.3")
		return exec.Command("true")
	}
	t.Cleanup(func() { execCommandFunc = oldExec })
	return dir
}

func TestUpgradeInstallsPublishedPackage(t *testing.T) {
	dir := stubFlowUpgradeEnv(t)
	pkgJSON := filepath.Join(dir, prefixDirName, "lib", "node_modules", filepath.FromSlash(npmPackageName), "package.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(pkgJSON), 0o755))
	require.NoError(t, os.WriteFile(pkgJSON, []byte(`{"version":"1.2.3"}`), 0o644))

	ctx, out, _ := newOriginCtx()
	require.NoError(t, Upgrade(ctx))
	require.Contains(t, out.String(), "flow-cli updated to 1.2.3.")
}

func TestUpgradeWithoutPackageMetadataReportsGenericSuccess(t *testing.T) {
	stubFlowUpgradeEnv(t)

	ctx, out, _ := newOriginCtx()
	require.NoError(t, Upgrade(ctx))
	require.Contains(t, out.String(), "flow-cli updated.")
	require.NotContains(t, out.String(), "updated to")
}

func TestUpgradeRejectsExternallyManagedBinary(t *testing.T) {
	stubFlowUpgradeEnv(t)
	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_EXEC_PATH", "/opt/external/flow-cli")

	originCtx, _, _ := newOriginCtx()
	require.ErrorContains(t, Upgrade(originCtx), "ALIBABA_CLOUD_FLOW_CLI_EXEC_PATH")
}

func TestUpgradeReportsNpmInstallFailure(t *testing.T) {
	stubFlowUpgradeEnv(t)
	oldExec := execCommandFunc
	execCommandFunc = func(string, ...string) *exec.Cmd { return exec.Command("false") }
	t.Cleanup(func() { execCommandFunc = oldExec })

	originCtx, _, _ := newOriginCtx()
	require.ErrorContains(t, Upgrade(originCtx), "failed to install")
}

func TestUpgradeReportsPrefixCreationFailure(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, prefixDirName), []byte("file"), 0o644))
	oldGet := getConfigurePathFunc
	getConfigurePathFunc = func() string { return dir }
	t.Cleanup(func() { getConfigurePathFunc = oldGet })
	oldGOOS := runtimeGOOSFunc
	runtimeGOOSFunc = func() string { return "linux" }
	t.Cleanup(func() { runtimeGOOSFunc = oldGOOS })
	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_EXEC_PATH", "")
	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_NODE_PATH", "/fake/node")
	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_NPM_PATH", "/fake/npm")

	originCtx, _, _ := newOriginCtx()
	require.ErrorContains(t, Upgrade(originCtx), "failed to create prefix")
}

func stubFlowVersionCheck(t *testing.T) (*Context, *bytes.Buffer) {
	t.Helper()
	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_EXEC_PATH", "")
	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_VERSION", "")
	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_NO_UPDATE_CHECK", "")

	originCtx, _, errOut := newOriginCtx()
	c := NewContext(originCtx)
	require.NoError(t, c.InitBasicInfo())
	return c, errOut
}

func TestEnsurePrefixAndPackageAddsNoOutputOrChecks(t *testing.T) {
	dir := t.TempDir()
	oldGet := getConfigurePathFunc
	getConfigurePathFunc = func() string { return dir }
	t.Cleanup(func() { getConfigurePathFunc = oldGet })

	c, errOut := stubFlowVersionCheck(t)
	require.NoError(t, os.MkdirAll(filepath.Dir(c.execFilePath), 0o755))
	require.NoError(t, os.WriteFile(c.execFilePath, []byte("#!/bin/sh\n"), 0o755))
	c.installed = true
	pkgJSON := filepath.Join(c.prefixPath, "lib", "node_modules", filepath.FromSlash(npmPackageName), "package.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(pkgJSON), 0o755))
	require.NoError(t, os.WriteFile(pkgJSON, []byte(`{"version":"1.0.0"}`), 0o644))

	requests := 0
	oldGetHTTP := httpGetFunc
	httpGetFunc = func(context.Context, string) (*http.Response, error) {
		requests++
		return nil, errors.New("a successful command must not check for updates")
	}
	t.Cleanup(func() { httpGetFunc = oldGetHTTP })

	installs := 0
	oldExec := execCommandFunc
	execCommandFunc = func(string, ...string) *exec.Cmd { installs++; return exec.Command("true") }
	t.Cleanup(func() { execCommandFunc = oldExec })

	require.NoError(t, c.EnsurePrefixAndPackage())
	require.Zero(t, installs, "a successful command must never reinstall the package")
	require.Zero(t, requests, "a successful command must not perform update checks")
	require.Empty(t, errOut.String(), "a successful command must add no output")
}

func TestSpecLatestFallsBackToNpmRegistry(t *testing.T) {
	dir := t.TempDir()
	oldGet := getConfigurePathFunc
	getConfigurePathFunc = func() string { return dir }
	t.Cleanup(func() { getConfigurePathFunc = oldGet })
	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_VERSION", "")
	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_NPM_REGISTRY", "")

	var urls []string
	oldGetHTTP := httpGetFunc
	httpGetFunc = func(_ context.Context, u string) (*http.Response, error) {
		urls = append(urls, u)
		if strings.HasSuffix(u, "/version.txt") {
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"version":"3.1.4"}`))}, nil
	}
	t.Cleanup(func() { httpGetFunc = oldGetHTTP })

	installs := 0
	oldExec := execCommandFunc
	execCommandFunc = func(string, ...string) *exec.Cmd { installs++; return exec.Command("true") }
	t.Cleanup(func() { execCommandFunc = oldExec })

	v, err := Spec().Latest(context.Background())
	require.NoError(t, err)
	require.Equal(t, "3.1.4", v)
	require.Len(t, urls, 2, "OSS is tried first, npm registry second")
	require.Contains(t, urls[1], strings.ReplaceAll(npmPackageName, "/", "%2F")+"/latest")
	require.Zero(t, installs, "the version check must stay read-only")
}

func TestPublishedVersionResolution(t *testing.T) {
	dir := t.TempDir()
	oldGet := getConfigurePathFunc
	getConfigurePathFunc = func() string { return dir }
	t.Cleanup(func() { getConfigurePathFunc = oldGet })
	c, _ := stubFlowVersionCheck(t)

	oldGetHTTP := httpGetFunc
	t.Cleanup(func() { httpGetFunc = oldGetHTTP })

	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_NPM_REGISTRY", "")
	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_VERSION", "2.0.0")
	v, err := c.publishedVersion(context.Background())
	require.NoError(t, err)
	require.Equal(t, "2.0.0", v)

	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_VERSION", "")

	httpGetFunc = func(context.Context, string) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("1.1.0\n"))}, nil
	}
	v, err = c.publishedVersion(context.Background())
	require.NoError(t, err)
	require.Equal(t, "1.1.0", v, "the OSS pin wins when available")

	httpGetFunc = func(_ context.Context, u string) (*http.Response, error) {
		if strings.HasSuffix(u, "/version.txt") {
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"version":"1.2.0"}`))}, nil
	}
	v, err = c.publishedVersion(context.Background())
	require.NoError(t, err)
	require.Equal(t, "1.2.0", v, "an OSS failure falls back to the npm registry")

	httpGetFunc = func(_ context.Context, u string) (*http.Response, error) {
		if strings.HasSuffix(u, "/version.txt") {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("  \n"))}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"version":"1.3.0"}`))}, nil
	}
	v, err = c.publishedVersion(context.Background())
	require.NoError(t, err)
	require.Equal(t, "1.3.0", v, "an empty OSS version.txt falls back to the npm registry")

	httpGetFunc = func(context.Context, string) (*http.Response, error) { return nil, errors.New("network down") }
	_, err = c.publishedVersion(context.Background())
	require.ErrorContains(t, err, "network down", "a failing npm lookup surfaces its own error")
}

func TestFetchNpmVersionReportsRegistryFailures(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "")
	oldGetHTTP := httpGetFunc
	t.Cleanup(func() { httpGetFunc = oldGetHTTP })

	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"status", http.StatusInternalServerError, "", "npm registry HTTP 500"},
		{"malformed", http.StatusOK, "{", "unexpected EOF"},
		{"empty", http.StatusOK, `{"version":"   "}`, "returned no version"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			httpGetFunc = func(_ context.Context, u string) (*http.Response, error) {
				if strings.HasSuffix(u, "/version.txt") {
					return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader(""))}, nil
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			}
			_, err := Spec().Latest(context.Background())
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestLocalVersionReadsPlatformLayouts(t *testing.T) {
	dir := t.TempDir()
	oldGet := getConfigurePathFunc
	getConfigurePathFunc = func() string { return dir }
	t.Cleanup(func() { getConfigurePathFunc = oldGet })
	c, _ := stubFlowVersionCheck(t)
	c.osType = "linux"

	require.Empty(t, c.localVersion(), "a missing package must report an empty version")
	pkgJSON := filepath.Join(c.prefixPath, "lib", "node_modules", filepath.FromSlash(npmPackageName), "package.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(pkgJSON), 0o755))
	require.NoError(t, os.WriteFile(pkgJSON, []byte("not json"), 0o644))
	require.Empty(t, c.localVersion(), "an unreadable package.json must report an empty version")
	require.NoError(t, os.WriteFile(pkgJSON, []byte(`{"version":"1.2.3"}`), 0o644))
	require.Equal(t, "1.2.3", c.localVersion())

	c.osType = "windows"
	windowsJSON := filepath.Join(c.prefixPath, "node_modules", filepath.FromSlash(npmPackageName), "package.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(windowsJSON), 0o755))
	require.NoError(t, os.WriteFile(windowsJSON, []byte(`{"version":"4.5.6"}`), 0o644))
	require.Equal(t, "4.5.6", c.localVersion())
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
