package config

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/util"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCredentialPathModes(t *testing.T) {
	cases := []struct {
		mode AuthenticateMode
		want []string
	}{
		{AK, []string{"c", "a"}},
		{StsToken, []string{"c", "t"}},
		{RamRoleArn, []string{"c", "a", "r", "t"}},
		{EcsRamRole, []string{"i", "f", "t"}},
		{RamRoleArnWithEcs, []string{"i", "f", "t", "r", "t"}},
		{ChainableRamRoleArn, []string{"u", "r", "t"}},
		{RsaKeyPair, []string{"k", "q", "a"}},
		{CredentialsURI, []string{"h", "t"}},
		{External, []string{"x", "t"}},
		{CloudSSO, []string{"c", "l", "t"}},
		{OAuth, []string{"c", "v", "t"}},
		{OIDC, []string{"c", "o", "w", "t"}},
		{BearerToken, []string{"c", "b"}},
		{Anonymous, []string{"n"}},
	}
	for _, c := range cases {
		profile := Profile{Mode: c.mode}
		assert.Equal(t, c.want, profile.CredentialPath(), "mode %s", c.mode)
	}
	assert.Equal(t, []string{"u"}, (&Profile{}).CredentialPath(), "unset mode")
}

func TestMarkExternalMaterialSourcesAcceptsDecodedKeySpellings(t *testing.T) {
	cases := []struct {
		name       string
		output     string
		wantMarked bool
		wantAK     string
		wantBearer string
	}{
		{name: "json tag", output: `{"access_key_id":"ak"}`, wantMarked: true, wantAK: "x"},
		{name: "go field name", output: `{"AccessKeyId":"ak"}`, wantMarked: true, wantAK: "x"},
		{name: "case-insensitive tag", output: `{"ACCESS_KEY_ID":"ak"}`, wantMarked: true, wantAK: "x"},
		{name: "bearer go field name", output: `{"BearerTokenValue":"tok"}`, wantMarked: true, wantBearer: "x"},
		{name: "empty value", output: `{"AccessKeyId":""}`, wantMarked: false},
		{name: "non-string value", output: `{"AccessKeyId":42}`, wantMarked: false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cp := &Profile{}
			marked := markExternalMaterialSources(cp, []byte(c.output))
			assert.Equal(t, c.wantMarked, marked)
			assert.Equal(t, c.wantAK, cp.sourceAK)
			assert.Equal(t, c.wantBearer, cp.sourceBearer)
		})
	}
}

func TestCredentialPathRamRoleArnWithStsToken(t *testing.T) {
	profile := Profile{Mode: RamRoleArn, StsToken: "token"}
	assert.Equal(t, []string{"c", "t", "r", "t"}, profile.CredentialPath())
}

func TestCredentialPathChainableFollowsSourceProfile(t *testing.T) {
	cfg := &Configuration{
		Profiles: []Profile{
			{Name: "base", Mode: RamRoleArn, AccessKeyId: "ak", AccessKeySecret: "sk"},
		},
	}
	child := Profile{Name: "child", Mode: ChainableRamRoleArn, SourceProfile: "base", parent: cfg}
	assert.Equal(t, []string{"c", "a", "r", "t", "r", "t"}, child.CredentialPath())

	missing := Profile{Name: "missing", Mode: ChainableRamRoleArn, SourceProfile: "absent", parent: cfg}
	assert.Equal(t, []string{"u", "r", "t"}, missing.CredentialPath())

	orphan := Profile{Name: "orphan", Mode: ChainableRamRoleArn, SourceProfile: "base"}
	assert.Equal(t, []string{"u", "r", "t"}, orphan.CredentialPath(), "no parent configuration")
}

func TestCredentialPathCycleAndDepthGuards(t *testing.T) {
	cfg := &Configuration{}
	cfg.Profiles = []Profile{
		{Name: "a", Mode: ChainableRamRoleArn, SourceProfile: "b"},
		{Name: "b", Mode: ChainableRamRoleArn, SourceProfile: "a"},
	}
	cfg.Profiles[0].parent = cfg
	cfg.Profiles[1].parent = cfg
	assert.Equal(t, []string{"u", "r", "t", "r", "t"}, cfg.Profiles[0].CredentialPath(), "cycle terminates")

	var nilProfile *Profile
	assert.Equal(t, []string{"u"}, nilProfile.CredentialPath())
	assert.Equal(t, []string{"u"}, (&Profile{}).credentialPath(9, map[string]bool{}), "depth guard")
}

func TestCredentialPathNestedChainableKeepsParent(t *testing.T) {
	cfg := &Configuration{Profiles: []Profile{
		{Name: "base", Mode: AK, AccessKeyId: "ak", AccessKeySecret: "sk"},
		{Name: "middle", Mode: ChainableRamRoleArn, SourceProfile: "base"},
		{Name: "top", Mode: ChainableRamRoleArn, SourceProfile: "middle"},
	}}
	top := cfg.Profiles[2]
	top.parent = cfg
	assert.Equal(t, []string{"c", "a", "r", "t", "r", "t"}, top.CredentialPath())
}

func TestCredentialPathMixedFlagAndConfigSources(t *testing.T) {
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	AddFlags(ctx.Flags())
	profile := Profile{Mode: AK, AccessKeyId: "id", AccessKeySecret: "secret"}
	profile.OverwriteWithFlags(ctx)
	assert.Equal(t, []string{"c", "a"}, profile.CredentialPath())

	AccessKeyIdFlag(ctx.Flags()).SetAssigned(true)
	AccessKeyIdFlag(ctx.Flags()).SetValue("id")
	profile.OverwriteWithFlags(ctx)
	assert.Equal(t, []string{"m", "a"}, profile.CredentialPath(),
		"a flag AK with a config secret is mixed, not inferred from equal values")

	AccessKeySecretFlag(ctx.Flags()).SetAssigned(true)
	AccessKeySecretFlag(ctx.Flags()).SetValue("secret")
	profile.OverwriteWithFlags(ctx)
	assert.Equal(t, []string{"p", "a"}, profile.CredentialPath())
}

func TestCredentialPathRamRoleArnIgnoresRoleArnSource(t *testing.T) {
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	AddFlags(ctx.Flags())
	profile := Profile{
		Mode:            RamRoleArn,
		AccessKeyId:     "id",
		AccessKeySecret: "secret",
		RamRoleArn:      "acs:ram::123:role/example",
	}
	// The role ARN selects the target role; it is not base credential material,
	// so a flag-only ARN must not turn complete AK/SK config into mixed.
	RamRoleArnFlag(ctx.Flags()).SetAssigned(true)
	RamRoleArnFlag(ctx.Flags()).SetValue("acs:ram::123:role/other")
	profile.OverwriteWithFlags(ctx)
	assert.Equal(t, []string{"c", "a", "r", "t"}, profile.CredentialPath())
}

func TestCredentialPathPrefersRecordedMaterialization(t *testing.T) {
	profile := Profile{Mode: OIDC, OIDCTokenFile: "/tmp/token"}
	profile.resolvedCredentialPath = []string{"e", "w", "t"}
	got := profile.CredentialPath()
	assert.Equal(t, []string{"e", "w", "t"}, got)
	got[0] = "z"
	assert.Equal(t, []string{"e", "w", "t"}, profile.CredentialPath(),
		"callers receive a copy of the recorded chain")
}

func TestMaterializedCredentialPathUsesEnvFillForStaticSTS(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_ID", "")
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_SECRET", "")
	t.Setenv("ALIBABA_CLOUD_SECURITY_TOKEN", "env-token")
	profile := Profile{Mode: StsToken, AccessKeyId: "ak", AccessKeySecret: "sk"}
	// AK/SK come from the profile; only the token is filled from the env.
	assert.Equal(t, []string{"m", "t"}, profile.materializedCredentialPath())

	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_ID", "env-ak")
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_SECRET", "env-sk")
	empty := Profile{Mode: StsToken}
	assert.Equal(t, []string{"e", "t"}, empty.materializedCredentialPath())
}

func TestMaterializedCredentialPathOIDCInputPrecedence(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_OIDC_TOKEN", "env-token")
	t.Setenv("ALIBABA_CLOUD_OIDC_TOKEN_FILE", "")
	profile := Profile{Mode: OIDC, OIDCTokenFile: "/tmp/token"}
	// The env raw token wins before the configured file is read.
	assert.Equal(t, []string{"e", "w", "t"}, profile.materializedCredentialPath())

	t.Setenv("ALIBABA_CLOUD_OIDC_TOKEN", "")
	assert.Equal(t, []string{"c", "o", "w", "t"}, profile.materializedCredentialPath())
}

func TestChainableSourceCredentialPathUsesResolvedEnvInputs(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_SECURITY_TOKEN", "env-token")
	cfg := &Configuration{Profiles: []Profile{
		{Name: "source", Mode: StsToken, AccessKeyId: "ak", AccessKeySecret: "sk", RegionId: "cn-hangzhou"},
		{Name: "top", Mode: ChainableRamRoleArn, SourceProfile: "source", RamRoleArn: "acs:ram::123:role/final", RegionId: "cn-hangzhou"},
	}}
	for i := range cfg.Profiles {
		cfg.Profiles[i].parent = cfg
	}
	top := cfg.Profiles[1]
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	_, err := top.GetCredential(ctx, nil)
	require.NoError(t, err)
	// The source profile's token came from the env, so the source step is
	// mixed (m) rather than the config-only c the pre-resolution guess used.
	assert.Equal(t, []string{"m", "t", "r", "t"}, top.CredentialPath())
}

func TestExternalCredentialPathUsesResolvedOutputType(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script credential source")
	}
	script := filepath.Join(t.TempDir(), "cred.sh")
	require.NoError(t, os.WriteFile(script, []byte(
		"#!/bin/bash\necho '{\"Mode\":\"AK\",\"access_key_id\":\"id\",\"access_key_secret\":\"secret\"}'\n"), 0755))

	cfg := &Configuration{Profiles: []Profile{{
		Name:           "external",
		Mode:           External,
		ProcessCommand: script,
		RegionId:       "cn-hangzhou",
	}}}
	profile := cfg.Profiles[0]
	profile.parent = cfg
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	credential, err := profile.GetCredential(ctx, nil)
	require.NoError(t, err)
	require.NotNil(t, credential)
	// AK/SK-only output has no token, so the type stays a instead of the
	// pre-resolution x,t guess.
	assert.Equal(t, []string{"x", "a"}, profile.CredentialPath())
}

func TestMaterializedCredentialPathRamRoleArnUsesEnvFill(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_ID", "")
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_SECRET", "env-sk")
	t.Setenv("ALIBABA_CLOUD_SECURITY_TOKEN", "")
	// The ram_role_arn provider fills the missing secret from the env before
	// AssumeRole, so the base step is mixed rather than the configured `c`.
	profile := Profile{Mode: RamRoleArn, AccessKeyId: "ak"}
	assert.Equal(t, []string{"m", "a", "r", "t"}, profile.materializedCredentialPath())
	assert.Equal(t, []string{"m", "a", "r", "t"}, profile.CredentialPath())
}

func TestChainableSourceReusesRamRoleArnEnvFill(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_ID", "")
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_SECRET", "env-sk")
	t.Setenv("ALIBABA_CLOUD_SECURITY_TOKEN", "")
	cfg := &Configuration{Profiles: []Profile{
		{Name: "source", Mode: RamRoleArn, AccessKeyId: "ak", RamRoleArn: "acs:ram::1:role/base", RegionId: "cn-hangzhou"},
		{Name: "top", Mode: ChainableRamRoleArn, SourceProfile: "source", RamRoleArn: "acs:ram::1:role/final", RegionId: "cn-hangzhou"},
	}}
	for i := range cfg.Profiles {
		cfg.Profiles[i].parent = cfg
	}
	// The outer chain reuses the source profile's resolved (env-filled) step
	// instead of re-deriving it from raw configuration.
	cfg.Profiles[0].resolvedCredentialPath = cfg.Profiles[0].materializedCredentialPath()
	assert.Equal(t, []string{"m", "a", "r", "t", "r", "t"}, cfg.Profiles[1].CredentialPath())
}

func TestOAuthCachedSTSFlagOverrideUsesFlagSource(t *testing.T) {
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	AddFlags(ctx.Flags())
	for _, set := range []struct {
		flag *cli.Flag
		val  string
	}{
		{AccessKeyIdFlag(ctx.Flags()), "flag-ak"},
		{AccessKeySecretFlag(ctx.Flags()), "flag-sk"},
		{StsTokenFlag(ctx.Flags()), "flag-token"},
	} {
		set.flag.SetAssigned(true)
		set.flag.SetValue(set.val)
	}
	profile := Profile{
		Mode:            OAuth,
		StsExpiration:   util.GetCurrentUnixTime() + 3600,
		AccessKeyId:     "cache-ak",
		AccessKeySecret: "cache-sk",
		StsToken:        "cache-token",
	}
	profile.OverwriteWithFlags(ctx)
	_, err := profile.GetCredential(ctx, nil)
	require.NoError(t, err)
	// The flag triple replaced the whole cached STS, so the OAuth login step
	// must not be claimed.
	assert.Equal(t, []string{"p", "t"}, profile.CredentialPath())
}

func TestExternalCredentialPathMarksOnlyProvidedMaterial(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script credential source")
	}
	t.Run("process AK/SK with env token", func(t *testing.T) {
		t.Setenv("ALIBABA_CLOUD_SECURITY_TOKEN", "env-token")
		script := filepath.Join(t.TempDir(), "cred.sh")
		require.NoError(t, os.WriteFile(script, []byte(
			"#!/bin/bash\necho '{\"Mode\":\"StsToken\",\"access_key_id\":\"id\",\"access_key_secret\":\"secret\"}'\n"), 0755))
		cfg := &Configuration{Profiles: []Profile{{
			Name:           "external",
			Mode:           External,
			ProcessCommand: script,
			RegionId:       "cn-hangzhou",
		}}}
		profile := cfg.Profiles[0]
		profile.parent = cfg
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		_, err := profile.GetCredential(ctx, nil)
		require.NoError(t, err)
		// AK/SK come from the process, the token is filled from the env.
		assert.Equal(t, []string{"m", "t"}, profile.CredentialPath())
	})
	t.Run("process token file displaced by env token", func(t *testing.T) {
		t.Setenv("ALIBABA_CLOUD_OIDC_TOKEN", "env-token")
		t.Setenv("ALIBABA_CLOUD_OIDC_TOKEN_FILE", "")
		tokenFile := filepath.Join(t.TempDir(), "token")
		require.NoError(t, os.WriteFile(tokenFile, []byte("file-token"), 0600))
		script := filepath.Join(t.TempDir(), "cred.sh")
		require.NoError(t, os.WriteFile(script, []byte(
			"#!/bin/bash\necho '{\"Mode\":\"OIDC\",\"oidc_token_file\":\""+tokenFile+"\",\"ram_role_arn\":\"acs:ram::1:role/x\",\"oidc_provider_arn\":\"acs:ram::1:oidc-provider/foo\"}'\n"), 0755))
		cfg := &Configuration{Profiles: []Profile{{
			Name:           "external",
			Mode:           External,
			ProcessCommand: script,
			RegionId:       "cn-hangzhou",
		}}}
		profile := cfg.Profiles[0]
		profile.parent = cfg
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		_, err := profile.GetCredential(ctx, nil)
		require.NoError(t, err)
		// The env raw token wins before the process token file is read.
		assert.Equal(t, []string{"e", "w", "t"}, profile.CredentialPath())
	})
	t.Run("output without credential materials keeps external fallback", func(t *testing.T) {
		script := filepath.Join(t.TempDir(), "cred.sh")
		require.NoError(t, os.WriteFile(script, []byte(
			"#!/bin/bash\necho '{\"Mode\":\"Anonymous\"}'\n"), 0755))
		cfg := &Configuration{Profiles: []Profile{{
			Name:           "external",
			Mode:           External,
			ProcessCommand: script,
			RegionId:       "cn-hangzhou",
		}}}
		profile := cfg.Profiles[0]
		profile.parent = cfg
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		_, err := profile.GetCredential(ctx, nil)
		require.NoError(t, err)
		assert.Equal(t, []string{"x", "u"}, profile.CredentialPath())
	})
	t.Run("process role config only, env provides OIDC token", func(t *testing.T) {
		t.Setenv("ALIBABA_CLOUD_OIDC_TOKEN", "env-token")
		t.Setenv("ALIBABA_CLOUD_OIDC_TOKEN_FILE", "")
		script := filepath.Join(t.TempDir(), "cred.sh")
		require.NoError(t, os.WriteFile(script, []byte(
			"#!/bin/bash\necho '{\"Mode\":\"OIDC\",\"ram_role_arn\":\"acs:ram::1:role/x\",\"oidc_provider_arn\":\"acs:ram::1:oidc-provider/foo\"}'\n"), 0755))
		cfg := &Configuration{Profiles: []Profile{{
			Name:           "external",
			Mode:           External,
			ProcessCommand: script,
			RegionId:       "cn-hangzhou",
		}}}
		profile := cfg.Profiles[0]
		profile.parent = cfg
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		_, err := profile.GetCredential(ctx, nil)
		require.NoError(t, err)
		// The process supplies only the role config; the token comes from the env,
		// so the external `x` prefix must not overwrite the resolved source.
		assert.Equal(t, []string{"e", "w", "t"}, profile.CredentialPath())
	})
	t.Run("process full AK/SK stays external", func(t *testing.T) {
		script := filepath.Join(t.TempDir(), "cred.sh")
		require.NoError(t, os.WriteFile(script, []byte(
			"#!/bin/bash\necho '{\"Mode\":\"AK\",\"access_key_id\":\"id\",\"access_key_secret\":\"secret\"}'\n"), 0755))
		cfg := &Configuration{Profiles: []Profile{{
			Name:           "external",
			Mode:           External,
			ProcessCommand: script,
			RegionId:       "cn-hangzhou",
		}}}
		profile := cfg.Profiles[0]
		profile.parent = cfg
		ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
		_, err := profile.GetCredential(ctx, nil)
		require.NoError(t, err)
		assert.Equal(t, []string{"x", "a"}, profile.CredentialPath())
	})
}

func TestRamRoleArnIgnoresUnusedEnvToken(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_ID", "")
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_SECRET", "")
	t.Setenv("ALIBABA_CLOUD_SECURITY_TOKEN", "env-token")
	// Configured AK/SK with no profile token builds a StaticAK provider; the env
	// token is never read, so the base is c,a rather than mixed STS.
	profile := Profile{Mode: RamRoleArn, AccessKeyId: "ak", AccessKeySecret: "sk"}
	assert.Equal(t, []string{"c", "a", "r", "t"}, profile.materializedCredentialPath())
}

func TestRamRoleArnFillsSecretButNotTokenFromEnv(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_ID", "")
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_SECRET", "env-sk")
	t.Setenv("ALIBABA_CLOUD_SECURITY_TOKEN", "env-token")
	// The missing secret is filled from the env (mixed base a), but the unused
	// env token must not flip the kind to t.
	profile := Profile{Mode: RamRoleArn, AccessKeyId: "ak"}
	assert.Equal(t, []string{"m", "a", "r", "t"}, profile.materializedCredentialPath())
}

func TestChainableSourceRamRoleArnIgnoresUnusedEnvToken(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_ID", "")
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_SECRET", "")
	t.Setenv("ALIBABA_CLOUD_SECURITY_TOKEN", "env-token")
	cfg := &Configuration{Profiles: []Profile{
		{Name: "source", Mode: RamRoleArn, AccessKeyId: "ak", AccessKeySecret: "sk", RamRoleArn: "acs:ram::1:role/base", RegionId: "cn-hangzhou"},
		{Name: "top", Mode: ChainableRamRoleArn, SourceProfile: "source", RamRoleArn: "acs:ram::1:role/final", RegionId: "cn-hangzhou"},
	}}
	for i := range cfg.Profiles {
		cfg.Profiles[i].parent = cfg
	}
	cfg.Profiles[0].resolvedCredentialPath = cfg.Profiles[0].materializedCredentialPath()
	assert.Equal(t, []string{"c", "a", "r", "t", "r", "t"}, cfg.Profiles[1].CredentialPath())
}

func TestOAuthCachedSTSPartialFlagOverrideIsMixed(t *testing.T) {
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	AddFlags(ctx.Flags())
	flag := StsTokenFlag(ctx.Flags())
	flag.SetAssigned(true)
	flag.SetValue("flag-token")
	profile := Profile{
		Mode:            OAuth,
		StsExpiration:   util.GetCurrentUnixTime() + 3600,
		AccessKeyId:     "cache-ak",
		AccessKeySecret: "cache-sk",
		StsToken:        "cache-token",
	}
	profile.OverwriteWithFlags(ctx)
	_, err := profile.GetCredential(ctx, nil)
	require.NoError(t, err)
	// Cached AK/SK plus a flag token never went through the OAuth login exchange,
	// so the base is mixed rather than the c,v login chain.
	assert.Equal(t, []string{"m", "t"}, profile.CredentialPath())
}

func TestOAuthCachedSTSEnvTokenOverrideIsMixed(t *testing.T) {
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	AddFlags(ctx.Flags())
	// `--sts-token ''` clears the cached token, then the environment fills it
	// back, so the request signs with cached AK/SK plus an env token.
	flag := StsTokenFlag(ctx.Flags())
	flag.SetAssigned(true)
	flag.SetValue("")
	t.Setenv("ALIBABA_CLOUD_SECURITY_TOKEN", "env-token")
	profile := Profile{
		Mode:            OAuth,
		StsExpiration:   util.GetCurrentUnixTime() + 3600,
		AccessKeyId:     "cache-ak",
		AccessKeySecret: "cache-sk",
		StsToken:        "cache-token",
	}
	profile.OverwriteWithFlags(ctx)
	_, err := profile.GetCredential(ctx, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"m", "t"}, profile.CredentialPath())
}

func TestCloudSSOCachedSTSEnvTokenOverrideIsMixed(t *testing.T) {
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	AddFlags(ctx.Flags())
	flag := StsTokenFlag(ctx.Flags())
	flag.SetAssigned(true)
	flag.SetValue("")
	t.Setenv("ALIBABA_CLOUD_SECURITY_TOKEN", "env-token")
	now := util.GetCurrentUnixTime()
	profile := Profile{
		Mode:                      CloudSSO,
		StsExpiration:             now + 3600,
		CloudSSOSignInUrl:         "https://signin.example",
		CloudSSOAccountId:         "account",
		CloudSSOAccessConfig:      "config",
		CloudSSOAccessTokenExpire: now + 3600,
		AccessKeyId:               "cache-ak",
		AccessKeySecret:           "cache-sk",
		StsToken:                  "cache-token",
	}
	profile.OverwriteWithFlags(ctx)
	_, err := profile.GetCredential(ctx, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"m", "t"}, profile.CredentialPath())
}

func TestCloudSSOCachedSTSPartialFlagOverrideIsMixed(t *testing.T) {
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	AddFlags(ctx.Flags())
	flag := StsTokenFlag(ctx.Flags())
	flag.SetAssigned(true)
	flag.SetValue("flag-token")
	now := util.GetCurrentUnixTime()
	profile := Profile{
		Mode:                      CloudSSO,
		StsExpiration:             now + 3600,
		CloudSSOSignInUrl:         "https://signin.example",
		CloudSSOAccountId:         "account",
		CloudSSOAccessConfig:      "config",
		CloudSSOAccessTokenExpire: now + 3600,
		AccessKeyId:               "cache-ak",
		AccessKeySecret:           "cache-sk",
		StsToken:                  "cache-token",
	}
	profile.OverwriteWithFlags(ctx)
	_, err := profile.GetCredential(ctx, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"m", "t"}, profile.CredentialPath())
}

func TestOAuthCachedSTSFullReuseKeepsLoginChain(t *testing.T) {
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	AddFlags(ctx.Flags())
	profile := Profile{
		Mode:            OAuth,
		StsExpiration:   util.GetCurrentUnixTime() + 3600,
		AccessKeyId:     "cache-ak",
		AccessKeySecret: "cache-sk",
		StsToken:        "cache-token",
	}
	profile.OverwriteWithFlags(ctx)
	_, err := profile.GetCredential(ctx, nil)
	require.NoError(t, err)
	// No flag touched the cache, so the OAuth login chain is still accurate.
	assert.Equal(t, []string{"c", "v", "t"}, profile.CredentialPath())
}

func TestIsResolvedMaterialSource(t *testing.T) {
	for _, source := range []string{"e", "p", "c", "m", "i"} {
		assert.True(t, isResolvedMaterialSource(source), "resolved source %q", source)
	}
	for _, source := range []string{"", "x", "u", "n", "h", "v", "o", "w"} {
		assert.False(t, isResolvedMaterialSource(source), "unresolved source %q", source)
	}
}
