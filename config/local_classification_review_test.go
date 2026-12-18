package config

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/aliyun/aliyun-cli/v3/sysconfig/telemetry"
)

// A malformed credentials_uri fails while the request is built, before any
// network I/O: it is a local configuration error, not a provider fetch failure.
// The message and exit code stay unchanged.
func TestCredentialsURILocalFormatErrorIsAuthFieldInvalid(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "")
	t.Setenv("ALIBABA_CLOUD_CREDENTIALS_URI", "")
	t.Setenv(EnvDisableExternalProcess, "")

	cp := Profile{Name: "p", Mode: CredentialsURI, RegionId: "cn-hangzhou", CredentialsURI: "http://[invalid"}
	cred, err := cp.GetCredential(newTestContext(), nil)
	require.Nil(t, cred)
	require.Error(t, err)
	require.Contains(t, err.Error(), "parse")
	requireUserFaultEvent(t, err, codeAuthFieldInvalid)
}

// A provider response failure is still a credential fetch failure and never a
// local configuration error.
func TestCredentialsURIProviderStatusStaysCredentialFetchFailed(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "")
	t.Setenv("ALIBABA_CLOUD_CREDENTIALS_URI", "")
	t.Setenv(EnvDisableExternalProcess, "")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	cp := Profile{Name: "p", Mode: CredentialsURI, RegionId: "cn-hangzhou", CredentialsURI: server.URL}
	_, err := cp.GetCredential(newTestContext(), nil)
	require.Equal(t, codeCredentialFetchFailed, localCode(err))
	event, buildErr := telemetry.BuildEvent(telemetry.BuildInput{Err: err})
	require.NoError(t, buildErr)
	require.Equal(t, "Failure", event.Result)
	require.Equal(t, codeCredentialFetchFailed, event.LocalErrorCode)
}

// CloudSSO sessions are local configuration files: a missing file means the
// profile is unconfigured, a corrupt file is a parse failure, and an invalid
// name or incomplete session is an invalid local field.
func TestLoadSSOSessionReasonCodes(t *testing.T) {
	ctx := sharedSSOContext(t)
	path := ssoSessionPath(ctx, "company")

	_, err := loadSSOSession(ctx, "company")
	require.Equal(t, codeProfileNotConfigured, localCode(err))
	require.Contains(t, err.Error(), "does not exist")

	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte("{broken"), 0o600))
	_, err = loadSSOSession(ctx, "company")
	require.Equal(t, codeConfigParseFailed, localCode(err))
	require.Contains(t, err.Error(), "invalid SSO session")

	require.NoError(t, os.WriteFile(path, []byte(`{"name":"other","sign_in_url":"https://example.invalid"}`), 0o600))
	_, err = loadSSOSession(ctx, "company")
	require.Equal(t, codeAuthFieldInvalid, localCode(err))

	_, err = loadSSOSession(ctx, "Bad Name")
	require.Equal(t, codeAuthFieldInvalid, localCode(err))
}

// A CloudSSO profile that references a session file that does not exist fails
// locally with PROFILE_NOT_CONFIGURED instead of an unclassified provider
// failure.
func TestCloudSSOMissingSessionIsProfileNotConfigured(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "")
	ctx := sharedSSOContext(t)
	cp := Profile{Name: "p", Mode: CloudSSO, RegionId: "cn-hangzhou", SSOSession: "company"}
	cred, err := cp.GetCredential(ctx, nil)
	require.Nil(t, cred)
	require.Error(t, err)
	require.Equal(t, codeProfileNotConfigured, localCode(err))
	require.Contains(t, err.Error(), "does not exist")
	requireUserFaultEvent(t, err, codeProfileNotConfigured)
}

// An unbalanced quote in an External process_command is an invalid local
// configuration value while the message stays unchanged.
func TestExternalInvalidProcessCommandIsAuthFieldInvalid(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "")
	t.Setenv(EnvDisableExternalProcess, "")

	cp := Profile{Name: "badquote", Mode: External, RegionId: "cn-hangzhou", ProcessCommand: `"C:\Program Files\tool.exe`}
	_, err := cp.GetCredential(newTestContext(), nil)
	require.Equal(t, codeAuthFieldInvalid, localCode(err))
	require.Contains(t, err.Error(), "profile badquote")
	require.Contains(t, err.Error(), "unclosed quote")
	requireUserFaultEvent(t, err, codeAuthFieldInvalid)
}
