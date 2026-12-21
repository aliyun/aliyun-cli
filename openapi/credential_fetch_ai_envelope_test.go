package openapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/telemetry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func refusedCredentialFetchError(t *testing.T) (string, error) {
	t.Helper()
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "")
	t.Setenv(config.EnvDisableExternalProcess, "")
	t.Setenv("HTTP_PROXY", "")
	t.Setenv("HTTPS_PROXY", "")
	t.Setenv("ALL_PROXY", "")
	t.Setenv("NO_PROXY", "127.0.0.1")

	listener, listenErr := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, listenErr)
	address := listener.Addr().String()
	require.NoError(t, listener.Close())

	cp := config.NewProfile("tf")
	cp.Mode = config.CredentialsURI
	cp.RegionId = "cn-hangzhou"
	cp.CredentialsURI = "http://" + address + "/creds?AccessKeyId=REAL-AK&Signature=leak"

	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	_, fetchErr := cp.GetCredential(ctx, nil)
	require.Error(t, fetchErr)
	require.Equal(t, telemetry.LocalErrorCredentialFetchFailed, codedLocalErrorCode(fetchErr))
	return address, fmt.Errorf("init openapi client failed, %w", fetchErr)
}

// The credential service is not the business API endpoint: a provider
// connection failure must still render an AI envelope with exit code 1 and
// recovery guidance for the credential service, not business endpoint advice.
func TestCredentialFetchTransportFailureRendersCredentialServiceEnvelope(t *testing.T) {
	address, wrapped := refusedCredentialFetchError(t)
	sanitized := sanitizeNetworkTransportError(wrapped)
	require.Contains(t, sanitized.Error(), "request to "+address+" failed")
	require.NotContains(t, sanitized.Error(), "REAL-AK")

	for _, args := range [][]string{{"ecs", "DescribeRegions"}, {"ecs", "describe-regions"}} {
		got := normalizeAgentErrorWithSearch(sanitized, args, nil)
		var agentErr *cli.AgentError
		require.ErrorAs(t, got, &agentErr, "credential fetch failure must render a structured agent error in AI mode")

		envelope := agentErr.Envelope()
		assert.Equal(t, 1, agentErr.ExitCode())
		assert.Equal(t, telemetry.LocalErrorCredentialFetchFailed, codedLocalErrorCode(got))
		assert.Contains(t, envelope.Message, "request to "+address+" failed")
		assert.NotContains(t, envelope.Message, "REAL-AK")
		assert.NotContains(t, envelope.Message, "Signature")
		assert.NotContains(t, envelope.Message, "/creds")
		assert.Equal(t, "check_credential_service", envelope.Recovery.Action)
		assert.Equal(t, "The credential service could not be reached. Check the credential provider configuration, service availability and network connectivity, then retry. The business API was not called.", envelope.Recovery.Hint)
		assert.NotContains(t, envelope.Recovery.Hint, "credentials_uri")
		assert.Empty(t, envelope.ErrorCode)
		assert.Zero(t, envelope.StatusCode)

		versioned, marshalErr := json.Marshal(agentErr.WithSchemaVersion().Envelope())
		require.NoError(t, marshalErr)
		assert.Contains(t, string(versioned), `"schemaVersion":"v1"`)
		assert.NotContains(t, string(versioned), "REAL-AK")

		event, buildErr := telemetry.BuildEvent(telemetry.BuildInput{Err: got})
		require.NoError(t, buildErr)
		assert.Equal(t, "Failure", event.Result)
		assert.Equal(t, telemetry.LocalErrorCredentialFetchFailed, event.LocalErrorCode)
		assert.Empty(t, event.APIErrorCode)
		assert.Zero(t, event.HTTPStatusCode)
	}
}

// A malformed credentials_uri is a local configuration failure even though it
// surfaces as a transport error; AI mode renders the configuration envelope
// with exit code 1 while other non-provider coded errors stay plain.
func TestAuthFieldInvalidCodedTransportRendersConfigurationEnvelopeInAIMode(t *testing.T) {
	raw := &url.Error{Op: "Get", URL: "credentials.invalid/token", Err: errors.New("unsupported protocol scheme")}
	coded := &codedTransportError{code: telemetry.LocalErrorAuthFieldInvalid, err: newTransportError(raw)}

	got := normalizeAgentErrorWithSearch(coded, []string{"ecs", "DescribeRegions"}, nil)
	var agentErr *cli.AgentError
	require.ErrorAs(t, got, &agentErr)
	assert.Equal(t, 1, agentErr.ExitCode())
	assert.Equal(t, telemetry.LocalErrorAuthFieldInvalid, codedLocalErrorCode(got))

	envelope := agentErr.Envelope()
	assert.Equal(t, "profile configuration failed", envelope.Message)
	assert.Equal(t, "ConfigurationError", envelope.ErrorCode)
	assert.Equal(t, "check_configuration", envelope.Recovery.Action)
	assert.Equal(t, "aliyun configure", envelope.Recovery.Command)
	assert.Contains(t, envelope.Recovery.Hint, "aliyun configure list")
	assert.Zero(t, envelope.StatusCode)

	event, buildErr := telemetry.BuildEvent(telemetry.BuildInput{Err: got})
	require.NoError(t, buildErr)
	assert.Equal(t, "UserFault", event.Result)
	assert.Equal(t, telemetry.LocalErrorAuthFieldInvalid, event.LocalErrorCode)
	assert.Empty(t, event.APIErrorCode)
	assert.Zero(t, event.HTTPStatusCode)
}

// Coded transport errors without a dedicated envelope keep the accepted plain
// rendering; only credential-provider and malformed credentials_uri codes gain
// structured output.
func TestOtherCodedTransportStaysPlainInAIMode(t *testing.T) {
	raw := &url.Error{Op: "Get", URL: "https://api.example.invalid/", Err: errors.New("connection reset")}
	coded := &codedTransportError{code: "OTHER_LOCAL_CODE", err: newTransportError(raw)}

	got := normalizeAgentErrorWithSearch(coded, []string{"ecs", "DescribeRegions"}, nil)
	var agentErr *cli.AgentError
	require.False(t, errors.As(got, &agentErr))
	require.Equal(t, "OTHER_LOCAL_CODE", codedLocalErrorCode(got))
	assert.Equal(t, coded.Error(), got.Error())
}

// Every malformed credentials_uri shape that fails locally before any network
// I/O must keep structured AI output, exit code 1 and UserFault telemetry for
// both camel and kebab OpenAPI commands; normal mode keeps the sanitized plain
// error.
func TestCredentialsURIFormatErrorsRenderConfigurationEnvelopeInAIMode(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "")
	t.Setenv("ALIBABA_CLOUD_CREDENTIALS_URI", "")
	t.Setenv(config.EnvDisableExternalProcess, "")

	cases := []struct {
		name string
		uri  string
	}{
		{name: "missing host", uri: "http:///token"},
		{name: "missing scheme", uri: "credentials.invalid/token"},
		{name: "non-HTTP(S) scheme", uri: "ftp://127.0.0.1:9/token"},
		{name: "parse failure", uri: "http://[invalid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cp := config.NewProfile("baduri")
			cp.Mode = config.CredentialsURI
			cp.RegionId = "cn-hangzhou"
			cp.CredentialsURI = tc.uri
			ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
			_, fetchErr := cp.GetCredential(ctx, nil)
			require.Error(t, fetchErr)
			require.Equal(t, telemetry.LocalErrorAuthFieldInvalid, codedLocalErrorCode(fetchErr))

			sanitized := sanitizeNetworkTransportError(fetchErr)
			require.Equal(t, telemetry.LocalErrorAuthFieldInvalid, codedLocalErrorCode(sanitized))
			var plainErr *cli.AgentError
			require.False(t, errors.As(sanitized, &plainErr), "normal mode rendering stays a plain sanitized error")
			require.NotContains(t, sanitized.Error(), "ftp://127.0.0.1:9/token")

			for _, args := range [][]string{{"ecs", "DescribeRegions"}, {"ecs", "describe-regions"}} {
				got := normalizeAgentErrorWithSearch(sanitized, args, nil)
				var agentErr *cli.AgentError
				require.ErrorAs(t, got, &agentErr, "malformed credentials_uri must render the configuration envelope in AI mode")
				assert.Equal(t, 1, agentErr.ExitCode())
				assert.Equal(t, telemetry.LocalErrorAuthFieldInvalid, codedLocalErrorCode(got))

				envelope := agentErr.Envelope()
				assert.Equal(t, "profile configuration failed", envelope.Message)
				assert.Equal(t, "ConfigurationError", envelope.ErrorCode)
				assert.Equal(t, "check_configuration", envelope.Recovery.Action)
				assert.Equal(t, "aliyun configure", envelope.Recovery.Command)
				assert.Contains(t, envelope.Recovery.Hint, "aliyun configure list")
				assert.Zero(t, envelope.StatusCode)

				versioned, marshalErr := json.Marshal(agentErr.WithSchemaVersion().Envelope())
				require.NoError(t, marshalErr)
				assert.Contains(t, string(versioned), `"schemaVersion":"v1"`)
				assert.NotContains(t, string(versioned), tc.uri)

				event, buildErr := telemetry.BuildEvent(telemetry.BuildInput{Err: got})
				require.NoError(t, buildErr)
				assert.Equal(t, "UserFault", event.Result)
				assert.Equal(t, telemetry.LocalErrorAuthFieldInvalid, event.LocalErrorCode)
				assert.Empty(t, event.APIErrorCode)
				assert.Zero(t, event.HTTPStatusCode)
			}
		})
	}
}

// Go plugin hosts wrap profile credential failures with a configure tip; after
// transport sanitization the malformed credentials_uri still renders the
// configuration envelope with exit code 1, matching its normal-mode status.
func TestPluginWrappedMalformedCredentialsURIRendersConfigurationEnvelopeInAIMode(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "")
	t.Setenv("ALIBABA_CLOUD_CREDENTIALS_URI", "")
	t.Setenv(config.EnvDisableExternalProcess, "")

	cp := config.NewProfile("baduri")
	cp.Mode = config.CredentialsURI
	cp.RegionId = "cn-hangzhou"
	cp.CredentialsURI = "http:///token"
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	_, fetchErr := cp.GetCredential(ctx, nil)
	require.Error(t, fetchErr)

	wrapped := cli.NewErrorWithTip(&credentialConfigurationError{Err: fetchErr},
		"profile %q: failed to resolve credentials", cp.Name)
	got := normalizeAgentErrorWithSearch(sanitizeNetworkTransportError(wrapped), []string{"ecs", "DescribeRegions"}, nil)
	var agentErr *cli.AgentError
	require.ErrorAs(t, got, &agentErr)
	assert.Equal(t, 1, agentErr.ExitCode())
	assert.Equal(t, telemetry.LocalErrorAuthFieldInvalid, codedLocalErrorCode(got))
	assert.Equal(t, "check_configuration", agentErr.Envelope().Recovery.Action)

	event, buildErr := telemetry.BuildEvent(telemetry.BuildInput{Err: got})
	require.NoError(t, buildErr)
	assert.Equal(t, "UserFault", event.Result)
	assert.Equal(t, telemetry.LocalErrorAuthFieldInvalid, event.LocalErrorCode)
}

// OAuth exchange failures also reach the credential-service envelope and use
// no credentials_uri setting, so the hint must stay provider-agnostic.
func TestCredentialServiceHintIsProviderAgnosticForOAuthFailure(t *testing.T) {
	raw := &url.Error{Op: "Post", URL: "https://oauth.example.com/token?refresh_token=REAL-RT", Err: errors.New("connection refused")}
	coded := &codedTransportError{code: telemetry.LocalErrorCredentialFetchFailed, err: newTransportError(raw)}

	got := normalizeAgentErrorWithSearch(coded, []string{"sts", "GetCallerIdentity"}, nil)
	var agentErr *cli.AgentError
	require.ErrorAs(t, got, &agentErr)

	envelope := agentErr.Envelope()
	assert.Equal(t, 1, agentErr.ExitCode())
	assert.Equal(t, "check_credential_service", envelope.Recovery.Action)
	assert.Equal(t, "The credential service could not be reached. Check the credential provider configuration, service availability and network connectivity, then retry. The business API was not called.", envelope.Recovery.Hint)
	assert.NotContains(t, envelope.Recovery.Hint, "credentials_uri")
	assert.NotContains(t, envelope.Message, "REAL-RT")

	event, buildErr := telemetry.BuildEvent(telemetry.BuildInput{Err: got})
	require.NoError(t, buildErr)
	assert.Equal(t, "Failure", event.Result)
	assert.Equal(t, telemetry.LocalErrorCredentialFetchFailed, event.LocalErrorCode)
	assert.Empty(t, event.APIErrorCode)
	assert.Zero(t, event.HTTPStatusCode)
}
