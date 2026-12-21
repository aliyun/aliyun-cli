package config

import (
	"net"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/aliyun/aliyun-cli/v3/sysconfig/telemetry"
)

// A credentials_uri that cannot form an HTTP(S) request (missing scheme,
// missing host or a non-HTTP(S) scheme) is resolved locally before any network
// I/O: it must report UserFault / AUTH_FIELD_INVALID while the original message
// and exit code stay unchanged.
func TestCredentialsURIStructuralFormatErrorsAreAuthFieldInvalid(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "")
	t.Setenv("ALIBABA_CLOUD_CREDENTIALS_URI", "")
	t.Setenv(EnvDisableExternalProcess, "")

	cases := map[string]string{
		"missing scheme":    "credentials.invalid/token",
		"missing host":      "http:///token",
		"non-HTTP(S) proto": "ftp://127.0.0.1:9/token",
	}
	for name, uri := range cases {
		t.Run(name, func(t *testing.T) {
			cp := Profile{Name: "p", Mode: CredentialsURI, RegionId: "cn-hangzhou", CredentialsURI: uri}
			cred, err := cp.GetCredential(newTestContext(), nil)
			require.Nil(t, cred)
			require.Error(t, err)
			requireUserFaultEvent(t, err, codeAuthFieldInvalid)
		})
	}
}

// A structurally valid credentials_uri whose endpoint refuses the connection is
// a credential provider fetch failure and must never become a local config
// error.
func TestCredentialsURIConnectionRefusedStaysCredentialFetchFailed(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "")
	t.Setenv("ALIBABA_CLOUD_CREDENTIALS_URI", "")
	t.Setenv(EnvDisableExternalProcess, "")

	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := l.Addr().String()
	require.NoError(t, l.Close())

	cp := Profile{Name: "p", Mode: CredentialsURI, RegionId: "cn-hangzhou", CredentialsURI: "http://" + addr + "/token"}
	cred, err := cp.GetCredential(newTestContext(), nil)
	require.Nil(t, cred)
	require.Error(t, err)
	require.Equal(t, codeCredentialFetchFailed, localCode(err))
	event, buildErr := telemetry.BuildEvent(telemetry.BuildInput{Err: err})
	require.NoError(t, buildErr)
	require.Equal(t, "Failure", event.Result)
	require.Equal(t, codeCredentialFetchFailed, event.LocalErrorCode)
}

// The structure helper itself must report an unparseable URI, an empty URI and
// accept a well-formed HTTP(S) URI.
func TestCredentialsURIStructureErrorHelper(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "")
	require.Error(t, credentialsURIStructureError("http://[invalid"))
	require.Error(t, credentialsURIStructureError(""))
	require.NoError(t, credentialsURIStructureError("https://example.invalid/token"))
}
