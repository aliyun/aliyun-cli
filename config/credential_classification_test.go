// Copyright (c) 2009-present, Alibaba Cloud All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package config

import (
	"bytes"
	"errors"
	"io"
	"path/filepath"
	"testing"
	"time"

	credentialsv2 "github.com/aliyun/credentials-go/credentials"
	"github.com/stretchr/testify/require"

	"github.com/alibabacloud-go/tea/tea"
	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/telemetry"
)

type stubCredential struct {
	model *credentialsv2.CredentialModel
	err   error
}

func (s *stubCredential) GetAccessKeyId() (*string, error)     { return tea.String("id"), s.err }
func (s *stubCredential) GetAccessKeySecret() (*string, error) { return tea.String("secret"), s.err }
func (s *stubCredential) GetSecurityToken() (*string, error)   { return tea.String("token"), s.err }
func (s *stubCredential) GetBearerToken() *string              { return nil }
func (s *stubCredential) GetType() *string                     { return tea.String("access_key") }
func (s *stubCredential) GetCredential() (*credentialsv2.CredentialModel, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.model, nil
}

func newTestContext() *cli.Context {
	return cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
}

func requireUserFaultEvent(t *testing.T, err error, code string) {
	t.Helper()
	require.Equal(t, code, localCode(err))
	event, buildErr := telemetry.BuildEvent(telemetry.BuildInput{Err: err})
	require.NoError(t, buildErr)
	require.Equal(t, "UserFault", event.Result)
	require.Equal(t, code, event.LocalErrorCode)
}

// Finding 265872668: local "please re-authenticate" states must not be reported
// as provider failures.
func TestOAuthLocalChecksClassifyAsUserFault(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "")

	cases := []struct {
		name   string
		cp     Profile
		action func(w io.Writer, p *Profile) error
		want   string
	}{
		{
			name:   "invalid-site-type",
			cp:     Profile{Name: "p", Mode: OAuth, RegionId: "cn-hangzhou", OAuthSiteType: "US"},
			action: exchangeFromOAuth,
			want:   codeAuthFieldInvalid,
		},
		{
			name:   "missing-site-type",
			cp:     Profile{Name: "p", Mode: OAuth, RegionId: "cn-hangzhou"},
			action: exchangeFromOAuth,
			want:   codeAuthFieldMissing,
		},
		{
			name:   "no-login-tokens",
			cp:     Profile{Name: "p", Mode: OAuth, RegionId: "cn-hangzhou", OAuthSiteType: "CN"},
			action: exchangeFromOAuth,
			want:   codeProfileNotConfigured,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			origin := exchangeFromOAuthFunc
			exchangeFromOAuthFunc = c.action
			defer func() { exchangeFromOAuthFunc = origin }()

			cp := c.cp
			cred, err := cp.GetCredential(newTestContext(), nil)
			require.Nil(t, cred)
			require.Error(t, err)
			requireUserFaultEvent(t, err, c.want)
		})
	}
}

// Finding 265872668: genuinely remote/provider failures keep Failure and never
// leak a nested provider response into the business API fields.
func TestOAuthExchangeProviderFailureKeepsProviderClassification(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "")

	origin := exchangeFromOAuthFunc
	defer func() { exchangeFromOAuthFunc = origin }()

	providerErr := &tea.SDKError{
		Code:       tea.String("InvalidAccessKeyId.NotFound"),
		StatusCode: tea.Int(404),
	}
	exchangeFromOAuthFunc = func(io.Writer, *Profile) error {
		return errors.New("exchange endpoint unreachable: connection refused")
	}
	cp := Profile{Name: "p", Mode: OAuth, RegionId: "cn-hangzhou", OAuthSiteType: "CN"}
	_, err := cp.GetCredential(newTestContext(), nil)
	require.Equal(t, codeCredentialFetchFailed, localCode(err))
	event, buildErr := telemetry.BuildEvent(telemetry.BuildInput{Err: err})
	require.NoError(t, buildErr)
	require.Equal(t, "Failure", event.Result)

	// A coded local error from the exchange is preserved verbatim instead of
	// being masked as a provider failure.
	exchangeFromOAuthFunc = func(io.Writer, *Profile) error {
		return withCode(codeProfileNotConfigured, errors.New("please re-login"))
	}
	_, err = cp.GetCredential(newTestContext(), nil)
	requireUserFaultEvent(t, err, codeProfileNotConfigured)

	// Real exchange endpoint/credential rejections stay provider failures, and
	// the provider's own API error details are suppressed for that code.
	exchangeFromOAuthFunc = func(io.Writer, *Profile) error { return providerErr }
	_, err = cp.GetCredential(newTestContext(), nil)
	require.Equal(t, codeCredentialFetchFailed, localCode(err))
	event, buildErr = telemetry.BuildEvent(telemetry.BuildInput{Err: err})
	require.NoError(t, buildErr)
	require.Empty(t, event.APIErrorCode)
	require.Zero(t, event.HTTPStatusCode)
}

// Finding 265872619: CloudSSO account id / access config gaps are local
// configuration errors.
func TestCloudSSOConfigurationGapsAreUserFault(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "")

	cp := Profile{Name: "p", Mode: CloudSSO, RegionId: "cn-hangzhou"}
	cred, err := cp.GetCredential(newTestContext(), nil)
	require.Nil(t, cred)
	requireUserFaultEvent(t, err, codeAuthFieldMissing)
}

// Finding 265990345: the remaining local auth validation branches (CloudSSO
// SSO session name, BearerToken header key) must carry a stable reason code
// and classify as UserFault while keeping the original message and chain.
func TestLocalAuthValidationBranchesAreCoded(t *testing.T) {
	cases := []struct {
		name    string
		profile Profile
		wantMsg string
	}{
		{
			name:    "cloudsso-invalid-sso-session",
			profile: Profile{Name: "p", Mode: CloudSSO, RegionId: "cn-hangzhou", SSOSession: "../invalid-session"},
			wantMsg: `invalid SSO session name "../invalid-session"`,
		},
		{
			name:    "bearertoken-invalid-header-key",
			profile: Profile{Name: "p", Mode: BearerToken, RegionId: "cn-hangzhou", BearerTokenValue: "tok", BearerTokenHeaderKey: "bad:header"},
			wantMsg: "bearer_token_header_key must not contain space, tab, or colon",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := c.profile
			err := p.Validate()
			require.Error(t, err)
			require.Contains(t, err.Error(), c.wantMsg)
			requireUserFaultEvent(t, err, codeAuthFieldInvalid)
		})
	}
}

// Finding 265990345: the same validation branches reached through the profile
// loading path used by commands keep the code and UserFault classification.
func TestInvalidLocalAuthConfigThroughLoadProfileIsCoded(t *testing.T) {
	isolatedConfigurationLifecycle(t)
	t.Setenv("ALIBABA_CLOUD_IGNORE_PROFILE", "")
	t.Setenv("ALIBABACLOUD_IGNORE_PROFILE", "")
	origin := hookLoadOrCreateConfiguration
	defer func() { hookLoadOrCreateConfiguration = origin }()

	cases := []struct {
		name    string
		profile Profile
	}{
		{"cloudsso-invalid-sso-session", Profile{Name: "default", Mode: CloudSSO, RegionId: "cn-hangzhou", SSOSession: "../invalid-session"}},
		{"bearertoken-invalid-header-key", Profile{Name: "default", Mode: BearerToken, RegionId: "cn-hangzhou", BearerTokenValue: "tok", BearerTokenHeaderKey: "bad:header"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			hookLoadOrCreateConfiguration = func(func(string) (*Configuration, error)) func(string) (*Configuration, error) {
				return func(string) (*Configuration, error) {
					return &Configuration{CurrentProfile: "default", Profiles: []Profile{c.profile}}, nil
				}
			}
			ctx := newTestContext()
			AddFlags(ctx.Flags())
			ProfileFlag(ctx.Flags()).SetValue("default")
			ProfileFlag(ctx.Flags()).SetAssigned(true)
			_, err := LoadProfileWithContext(ctx)
			require.Error(t, err)
			requireUserFaultEvent(t, err, codeAuthFieldInvalid)
		})
	}
}

// Finding 265872619: an invalid OAuth site type is a local field error too,
// distinguished from a missing one.
func TestOAuthSiteTypeValidateCodes(t *testing.T) {
	missing := Profile{Name: "p", Mode: OAuth, RegionId: "cn-hangzhou"}
	requireUserFaultEvent(t, missing.Validate(), codeAuthFieldMissing)

	invalid := Profile{Name: "p", Mode: OAuth, RegionId: "cn-hangzhou", OAuthSiteType: "EU"}
	requireUserFaultEvent(t, invalid.Validate(), codeAuthFieldInvalid)
}

// Finding 929c42aa: configure set must keep the Validate reason code.
func TestConfigureSetValidateFailureKeepsReasonCode(t *testing.T) {
	isolatedConfigurationLifecycle(t)
	ctx := newTestContext()
	AddFlags(ctx.Flags())

	originLoad := hookLoadOrCreateConfiguration
	defer func() { hookLoadOrCreateConfiguration = originLoad }()
	hookLoadOrCreateConfiguration = func(func(string) (*Configuration, error)) func(string) (*Configuration, error) {
		return func(string) (*Configuration, error) {
			return &Configuration{CurrentProfile: "default", Profiles: []Profile{{
				Name: "default", Mode: AK, RegionId: "cn-hangzhou", AccessKeyId: "id-only",
			}}}, nil
		}
	}

	err := doConfigureSet(ctx)
	require.ErrorContains(t, err, "fail to set configuration: ")
	requireUserFaultEvent(t, err, codeAuthFieldMissing)
}

// Finding 265872581: the deferred provider fetch behind GetCredential must
// carry a code without being fetched eagerly.
func TestWrapCredentialFetchCodesDeferredFailure(t *testing.T) {
	sentinel := errors.New("token file missing")
	wrapped := WrapCredentialFetch(&stubCredential{err: sentinel})
	_, err := wrapped.GetCredential()
	require.Equal(t, codeCredentialFetchFailed, localCode(err))
	require.True(t, errors.Is(err, sentinel))

	event, buildErr := telemetry.BuildEvent(telemetry.BuildInput{Err: err})
	require.NoError(t, buildErr)
	require.Equal(t, "Failure", event.Result)
	require.Equal(t, codeCredentialFetchFailed, event.LocalErrorCode)

	// Already coded errors are preserved and the wrapper is idempotent/nil-safe.
	require.Equal(t, codeAuthFieldMissing, localCode(withCode(codeAuthFieldMissing, sentinel)))
	require.Nil(t, WrapCredentialFetch(nil))
	once := WrapCredentialFetch(&stubCredential{err: sentinel})
	require.Same(t, once, WrapCredentialFetch(once))

	// Successful retrieval stays transparent for every material.
	model := &credentialsv2.CredentialModel{}
	ok := WrapCredentialFetch(&stubCredential{model: model})
	got, err := ok.GetCredential()
	require.NoError(t, err)
	require.Same(t, model, got)
	id, err := ok.GetAccessKeyId()
	require.NoError(t, err)
	require.Equal(t, "id", *id)
	require.Equal(t, "access_key", *ok.GetType())
	require.Nil(t, ok.GetBearerToken())
}

// Finding 265872581: real deferred OIDC/RamRoleArn/ECS failures reach the host
// with CREDENTIAL_FETCH_FAILED through both the plugin env and client paths.
func TestDeferredOIDCFetchFailureIsCoded(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_OIDC_TOKEN", "")
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "")
	cp := Profile{
		Name:            "p",
		Mode:            OIDC,
		RegionId:        "cn-hangzhou",
		OIDCProviderARN: "acs:ram::1234567890:oidc-provider/test",
		OIDCTokenFile:   filepath.Join(t.TempDir(), "absent-token"),
		RamRoleArn:      "acs:ram::1234567890:role/test",
		RoleSessionName: "session",
		ExpiredSeconds:  3600,
	}

	ctx := newTestContext()
	_, envErr := cp.GetRuntimeEnv(ctx)
	require.Equal(t, codeCredentialFetchFailed, localCode(envErr))
	require.ErrorContains(t, envErr, cp.OIDCTokenFile)

	cred, err := cp.GetCredential(ctx, nil)
	require.NoError(t, err)
	// GetCredential already wraps the provider, so callers that only hold the
	// returned credential get the code without wrapping it again.
	_, fetchErr := cred.GetCredential()
	require.Equal(t, codeCredentialFetchFailed, localCode(fetchErr))
	require.ErrorContains(t, fetchErr, cp.OIDCTokenFile)
	require.Same(t, cred, WrapCredentialFetch(cred))

	event, buildErr := telemetry.BuildEvent(telemetry.BuildInput{Err: fetchErr})
	require.NoError(t, buildErr)
	require.Equal(t, "Failure", event.Result)
	require.Equal(t, codeCredentialFetchFailed, event.LocalErrorCode)
}

// Cached STS reuse must not trigger an exchange and must keep working.
func TestOAuthCachedSTSSkipsExchange(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "")
	origin := exchangeFromOAuthFunc
	defer func() { exchangeFromOAuthFunc = origin }()
	exchangeFromOAuthFunc = func(io.Writer, *Profile) error {
		t.Fatal("exchange must not run for cached STS")
		return nil
	}
	cp := Profile{
		Name: "p", Mode: OAuth, RegionId: "cn-hangzhou", OAuthSiteType: "CN",
		AccessKeyId: "ak", AccessKeySecret: "sk", StsToken: "sts",
		StsExpiration: time.Now().Unix() + 3600,
	}
	cred, err := cp.GetCredential(newTestContext(), nil)
	require.NoError(t, err)
	require.NotNil(t, cred)
}
