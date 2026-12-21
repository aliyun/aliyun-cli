// Copyright (c) 2009-present, Alibaba Cloud All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package openapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/alibabacloud-go/tea/tea"
	credentialsv2 "github.com/aliyun/credentials-go/credentials"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/aliyun/aliyun-cli/v3/meta"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/aimode"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/telemetry"
)

type oauthFailingCredential struct{ err error }

func (c *oauthFailingCredential) GetAccessKeyId() (*string, error) { return tea.String("id"), c.err }
func (c *oauthFailingCredential) GetAccessKeySecret() (*string, error) {
	return tea.String("secret"), c.err
}
func (c *oauthFailingCredential) GetSecurityToken() (*string, error) {
	return tea.String("token"), c.err
}
func (c *oauthFailingCredential) GetBearerToken() *string { return nil }
func (c *oauthFailingCredential) GetType() *string        { return tea.String("sts") }
func (c *oauthFailingCredential) GetCredential() (*credentialsv2.CredentialModel, error) {
	if c.err != nil {
		return nil, c.err
	}
	return nil, nil
}

func newOAuthInitClientFailure(t *testing.T) error {
	t.Helper()
	oauthErr := &config.OAuthTokenError{
		Stage:       "failed to refresh token",
		StatusCode:  400,
		Code:        "invalid_grant",
		Description: "invalid refreshToken",
	}
	_, fetchErr := config.WrapCredentialFetch(&oauthFailingCredential{err: oauthErr}).GetCredential()
	require.Error(t, fetchErr)
	require.Equal(t, telemetry.LocalErrorCredentialFetchFailed, codedLocalErrorCode(fetchErr))
	return newInitClientError(fetchErr)
}

// HttpContext.Init must apply the init boundary marker so the v1/camel path can
// be told apart from already-JSON OAuth paths during error normalization.
func TestHttpContextInitFailureCarriesInitMarker(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "")
	ctx := newEndpointSuffixTestContext(t)
	// An empty region fails inside GetOpenapiClient before any network I/O.
	profile := &config.Profile{Mode: config.AK}

	err := NewHttpContext(profile).Init(ctx, &meta.Product{})
	require.Error(t, err)
	require.True(t, errors.As(err, new(*initClientError)))
	require.Equal(t, "init openapi client failed, default RegionId is empty! run `aliyun configure` first", err.Error())
}

// A failing OAuth refresh surfaced through HttpContext.Init must keep the plain
// stderr text and exit 1 in both modes (base behavior), while telemetry still
// records CREDENTIAL_FETCH_FAILED.
func TestInitClientOAuthFailureKeepsPlainTextInBothModes(t *testing.T) {
	wrapped := newOAuthInitClientFailure(t)

	// Telemetry observes the raw error before normalization.
	rawEvent, buildErr := telemetry.BuildEvent(telemetry.BuildInput{Err: wrapped})
	require.NoError(t, buildErr)
	assert.Equal(t, "Failure", rawEvent.Result)
	assert.Equal(t, telemetry.LocalErrorCredentialFetchFailed, rawEvent.LocalErrorCode)

	const wantMessage = "init openapi client failed, failed to refresh token, status code: 400, error: invalid_grant, description: invalid refreshToken"

	for _, aiMode := range []string{"false", "true"} {
		t.Run("ai="+aiMode, func(t *testing.T) {
			testHome := t.TempDir()
			defer setTestHomeDir(t, testHome)()
			writeMinimalConfigJSON(t, testHome)
			t.Setenv(aimode.EnvAIMode, aiMode)
			t.Setenv("NO_COLOR", "1")

			stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
			cmd := &cli.Command{Name: "aliyun", EnableUnknownFlag: true}
			config.AddFlags(cmd.Flags())
			AddFlags(cmd.Flags())
			commando := NewCommando(stdout, config.Profile{Language: "en"})
			commando.InitWithCommand(cmd)
			// Must be assigned after InitWithCommand, which installs its own route.
			cmd.BeforeParseRoute = func(*cli.Context, []string) (bool, error) {
				return true, wrapped
			}
			ctx := cli.NewCommandContext(stdout, stderr)
			ctx.EnterCommand(cmd)
			cli.DisableExitCode()
			defer cli.EnableExitCode()

			cmd.Execute(ctx, []string{"sls", "ListProject"})

			assert.Empty(t, stdout.String())
			assert.Contains(t, stderr.String(), "ERROR: "+wantMessage)
			assert.False(t, json.Valid(stderr.Bytes()), "plain text expected, not the OAuth re-authentication envelope")
			assert.NotContains(t, stderr.String(), "reauthenticate")
		})
	}
}

// A malformed credentials_uri is classified locally but still surfaces as a
// url.Error, so the transport sanitizer must not turn it into endpoint
// recovery (exit 2) in AI mode.
func TestCredentialsURIParseFailureRendersConfigurationEnvelopeInAIMode(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "")
	t.Setenv("ALIBABA_CLOUD_CREDENTIALS_URI", "")
	t.Setenv(config.EnvDisableExternalProcess, "")

	cp := config.NewProfile("baduri")
	cp.Mode = config.CredentialsURI
	cp.RegionId = "cn-hangzhou"
	cp.CredentialsURI = "http://[invalid"
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	_, err := cp.GetCredential(ctx, nil)
	require.Error(t, err)
	require.Equal(t, telemetry.LocalErrorAuthFieldInvalid, codedLocalErrorCode(err))

	rawEvent, buildErr := telemetry.BuildEvent(telemetry.BuildInput{Err: err})
	require.NoError(t, buildErr)
	assert.Equal(t, "UserFault", rawEvent.Result)
	assert.Equal(t, telemetry.LocalErrorAuthFieldInvalid, rawEvent.LocalErrorCode)

	sanitized := sanitizeNetworkTransportError(err)
	assert.Contains(t, sanitized.Error(), "missing ']' in host")
	require.Equal(t, telemetry.LocalErrorAuthFieldInvalid, codedLocalErrorCode(sanitized))
	var plainErr *cli.AgentError
	require.False(t, errors.As(sanitized, &plainErr), "non-AI rendering stays plain")

	for _, args := range [][]string{{"sls", "ListProject"}, {"sls", "list-project"}} {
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
		assert.NotContains(t, string(versioned), "http://[invalid")

		event, eventErr := telemetry.BuildEvent(telemetry.BuildInput{Err: got})
		require.NoError(t, eventErr)
		assert.Equal(t, "UserFault", event.Result)
		assert.Equal(t, telemetry.LocalErrorAuthFieldInvalid, event.LocalErrorCode)
		assert.Empty(t, event.APIErrorCode)
		assert.Zero(t, event.HTTPStatusCode)
	}
}

// Other OAuth paths keep their established JSON envelope and exit code 2; only
// the HttpContext.Init boundary changes rendering.
func TestNonInitOAuthFailureStillRendersOAuthEnvelope(t *testing.T) {
	_, fetchErr := config.WrapCredentialFetch(&oauthFailingCredential{err: &config.OAuthTokenError{
		Stage:       "failed to refresh token",
		StatusCode:  400,
		Code:        "invalid_grant",
		Description: "invalid refreshToken",
	}}).GetCredential()
	require.Error(t, fetchErr)

	got := normalizeAgentErrorWithSearch(fmt.Errorf("init client failed: %w", fetchErr), []string{"sts", "GetCallerIdentity"}, nil)
	var agentErr *cli.AgentError
	require.ErrorAs(t, got, &agentErr)
	assert.Equal(t, 2, agentErr.ExitCode())
	envelope := agentErr.Envelope()
	assert.Equal(t, "reauthenticate", envelope.Recovery.Action)
	assert.Equal(t, "invalid_grant", envelope.ErrorCode)
	assert.Equal(t, 400, envelope.StatusCode)
}
