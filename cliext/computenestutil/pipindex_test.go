package computenestutil

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPipIndexURLPrecedence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", "")
	t.Setenv("PIP_CONFIG_FILE", "")
	t.Setenv("PIP_INDEX_URL", "")

	conf := filepath.Join(home, "pip.conf")
	require.NoError(t, os.WriteFile(conf, []byte(strings.Join([]string{
		"[install]",
		"index-url=https://install.example.com",
		"[global]",
		"; comment",
		"index-url = https://global.example.com/simple",
	}, "\n")), 0o644))
	t.Setenv("PIP_CONFIG_FILE", conf)
	require.Equal(t, "https://global.example.com/simple", pipIndexURL(),
		"PIP_CONFIG_FILE is exclusive and only the global section applies")

	t.Setenv("PIP_INDEX_URL", "https://env.example.com/simple")
	require.Equal(t, "https://env.example.com/simple", pipIndexURL(),
		"PIP_INDEX_URL wins over every configuration file")

	t.Setenv("PIP_INDEX_URL", "")
	t.Setenv("PIP_CONFIG_FILE", "")
	userConf := filepath.Join(home, ".config", "pip", "pip.conf")
	require.NoError(t, os.MkdirAll(filepath.Dir(userConf), 0o755))
	require.NoError(t, os.WriteFile(userConf, []byte("[global]\nindex-url=https://user.example.com/simple\n"), 0o644))
	require.Equal(t, "https://user.example.com/simple", pipIndexURL())
}

// A private pip index selects where pip installs from, and its latest version
// cannot be resolved reliably from the public PyPI API, so the check reports
// that the version cannot be confirmed instead of querying pypi.org.
func TestFetchPyPIVersionSkipsCustomIndex(t *testing.T) {
	t.Setenv("PIP_INDEX_URL", "https://mirror.example.com/simple")
	original := http.DefaultTransport
	http.DefaultTransport = pythonDownloadTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("a configured mirror must not be silently replaced by a pypi.org request")
		return nil, nil
	})
	t.Cleanup(func() { http.DefaultTransport = original })

	_, err := fetchPyPIVersion(context.Background(), pypiPackageName)
	require.ErrorContains(t, err, "cannot confirm latest version")
	require.ErrorContains(t, err, "mirror.example.com")
}

func TestFetchPyPIVersionRedactsIndexCredentials(t *testing.T) {
	t.Setenv("PIP_INDEX_URL", "https://user:s3cret@mirror.example.com/simple?token=abc#frag")

	_, err := fetchPyPIVersion(context.Background(), pypiPackageName)
	require.ErrorContains(t, err, "cannot confirm latest version")
	require.ErrorContains(t, err, "https://mirror.example.com/simple")
	for _, secret := range []string{"s3cret", "user:", "token=abc", "frag"} {
		require.NotContains(t, err.Error(), secret, "the configured index must not leak credentials or tokens")
	}
}

func TestRedactIndexURL(t *testing.T) {
	require.Equal(t, "https://mirror.example.com/simple",
		redactIndexURL("https://user:pw@mirror.example.com/simple?token=x#frag"))
	require.Equal(t, "<configured pip index>", redactIndexURL("not-a-url"))
}
