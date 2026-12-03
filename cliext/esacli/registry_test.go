package esacli

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/internal/updatecheck"
	"github.com/stretchr/testify/require"
)

func isolateNpmConfig(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ALIBABA_CLOUD_ESA_CLI_NPM_REGISTRY", "")
	t.Setenv("NPM_CONFIG_REGISTRY", "")
	t.Setenv("NPM_CONFIG_USERCONFIG", "")
	t.Setenv("NPM_CONFIG_GLOBALCONFIG", "")
	return home
}

func TestRegistryFromNpmrcParsesRegistryEntry(t *testing.T) {
	home := isolateNpmConfig(t)
	path := filepath.Join(home, ".npmrc")
	require.NoError(t, os.WriteFile(path, []byte(strings.Join([]string{
		"# comment",
		"; another comment",
		"",
		"fund=false",
		"registry = https://registry.npmmirror.com/",
		"@scope:registry=https://scope.example.com",
	}, "\n")), 0o644))

	require.Equal(t, "https://registry.npmmirror.com/", registryFromNpmrc(path))
	require.Empty(t, registryFromNpmrc(filepath.Join(home, "missing.npmrc")))
}

func TestRegistryFromNpmrcExpandsEnvironment(t *testing.T) {
	home := isolateNpmConfig(t)
	t.Setenv("ESA_TEST_REGISTRY", "https://private.example.com")
	path := filepath.Join(home, ".npmrc")
	require.NoError(t, os.WriteFile(path, []byte("registry=${ESA_TEST_REGISTRY}/npm\n"), 0o644))

	require.Equal(t, "https://private.example.com/npm", registryFromNpmrc(path))
}

func TestNpmRegistryPrecedence(t *testing.T) {
	home := isolateNpmConfig(t)
	require.NoError(t, os.WriteFile(filepath.Join(home, ".npmrc"), []byte("registry=https://user.example.com\n"), 0o644))
	c := NewContext(nil)

	require.Equal(t, "https://user.example.com", c.npmRegistry(), "user .npmrc must win over the public default")

	t.Setenv("NPM_CONFIG_REGISTRY", "https://env.example.com")
	require.Equal(t, "https://env.example.com", c.npmRegistry(), "npm environment config wins over user .npmrc")

	t.Setenv("ALIBABA_CLOUD_ESA_CLI_NPM_REGISTRY", "https://cli.example.com")
	require.Equal(t, "https://cli.example.com", c.npmRegistry(), "the CLI override wins over npm configuration")
}

func TestNpmRegistryFallsBackToPublicRegistry(t *testing.T) {
	isolateNpmConfig(t)
	require.Equal(t, defaultNpmRegistry, NewContext(nil).npmRegistry())
}

// npmInstall runs `npm install -g --prefix`, which ignores a project .npmrc, so
// the check must ignore it as well instead of reporting versions from a source
// the install would never use.
func TestNpmRegistryIgnoresProjectNpmrc(t *testing.T) {
	home := isolateNpmConfig(t)
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".npmrc"), []byte("registry=https://project.example.com\n"), 0o644))
	previous, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(dir))
	t.Cleanup(func() { _ = os.Chdir(previous) })

	require.Equal(t, defaultNpmRegistry, NewContext(nil).npmRegistry(),
		"the global install does not read the project .npmrc")

	require.NoError(t, os.WriteFile(filepath.Join(home, ".npmrc"), []byte("registry=https://user.example.com\n"), 0o644))
	require.Equal(t, "https://user.example.com", NewContext(nil).npmRegistry(),
		"the user configuration still applies to global installs")
}

// The version check falls back to the same npm registry npmInstall would use,
// so a configured registry is queried instead of the public default.
func TestFetchNpmVersionUsesConfiguredRegistry(t *testing.T) {
	isolateNpmConfig(t)
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "")
	t.Setenv("ALIBABA_CLOUD_ESA_CLI_VERSION", "")
	t.Setenv("NPM_CONFIG_REGISTRY", "https://env.example.com/")
	oldGet := httpGetFunc
	httpGetFunc = func(_ context.Context, url string) (*http.Response, error) {
		if url != "https://env.example.com/"+npmPackageName+"/latest" {
			t.Fatalf("unexpected url: %s", url)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"version":"2.1.0"}`)),
		}, nil
	}
	t.Cleanup(func() { httpGetFunc = oldGet })

	version, err := NewContext(nil).fetchNpmVersion(context.Background())
	require.NoError(t, err)
	require.Equal(t, "2.1.0", version)
}

// Redaction applies only to reported errors: the npm request itself must still
// use the configured registry, userinfo included, exactly as npm would.
func TestFetchNpmVersionDoesNotRewriteConfiguredRegistry(t *testing.T) {
	isolateNpmConfig(t)
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "")
	const registry = "https://qa-npm-token-4c8d1e@registry.example.com/"
	t.Setenv("ALIBABA_CLOUD_ESA_CLI_NPM_REGISTRY", registry)
	oldGet := httpGetFunc
	var seen string
	httpGetFunc = func(_ context.Context, url string) (*http.Response, error) {
		seen = url
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"version":"2.1.0"}`)),
		}, nil
	}
	t.Cleanup(func() { httpGetFunc = oldGet })

	version, err := NewContext(nil).fetchNpmVersion(context.Background())
	require.NoError(t, err)
	require.Equal(t, "2.1.0", version)
	require.Contains(t, seen, "qa-npm-token-4c8d1e@registry.example.com", "the configured registry must reach the client unchanged")
	require.True(t, strings.HasSuffix(seen, "/"+npmPackageName+"/latest"), "unexpected request path: %s", seen)
}

// The state key is written to the result cache and to the JSON update report,
// so the resolved npm registry must be hashed before it is stored, while a
// source change must still invalidate the cached result.
func TestSpecStateKeyHidesNpmCredentialsAndTracksSource(t *testing.T) {
	home := isolateNpmConfig(t)
	t.Setenv("ALIBABA_CLOUD_ESA_CLI_NPM_REGISTRY", "https://ci:qa-npm-token-4c8d1e@npm.private.example/")

	key := Spec().StateKey()
	require.Len(t, key, 64, "the state key must be an irreversible digest")
	for _, leaked := range []string{"qa-npm-token", "npm.private.example"} {
		require.NotContains(t, key, leaked)
	}

	payload, err := json.Marshal(updatecheck.ExtensionStatus{Name: "esa-cli", Status: "update_available", StateKey: key})
	require.NoError(t, err)
	require.NotContains(t, string(payload), "qa-npm-token", "the cached status must not carry credentials")
	require.NotContains(t, string(payload), "npm.private.example")

	t.Setenv("ALIBABA_CLOUD_ESA_CLI_NPM_REGISTRY", "")
	require.NotEqual(t, key, Spec().StateKey(), "an environment registry change must invalidate the cached result")

	require.NoError(t, os.WriteFile(filepath.Join(home, ".npmrc"), []byte("registry=https://user.example.com\n"), 0o644))
	require.NotEqual(t, key, Spec().StateKey(), "a user .npmrc registry must invalidate the cached result")
}

// npm resolves `install -g --prefix` against the global npmrc
// (NPM_CONFIG_GLOBALCONFIG or <prefix>/etc/npmrc); the check must query the
// same registry instead of falling back to the public one.
func TestNpmRegistryReadsGlobalNpmrc(t *testing.T) {
	home := isolateNpmConfig(t)
	globalNpmrc := filepath.Join(home, "global.npmrc")
	require.NoError(t, os.WriteFile(globalNpmrc, []byte("registry=https://global.example.com\n"), 0o644))
	t.Setenv("NPM_CONFIG_GLOBALCONFIG", globalNpmrc)

	require.Equal(t, "https://global.example.com", NewContext(nil).npmRegistry(),
		"the global npmrc applies to global installs")

	require.NoError(t, os.WriteFile(filepath.Join(home, ".npmrc"), []byte("registry=https://user.example.com\n"), 0o644))
	require.Equal(t, "https://user.example.com", NewContext(nil).npmRegistry(),
		"the user configuration still wins over the global one")
}
