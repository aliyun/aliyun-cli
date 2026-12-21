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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/aliyun/aliyun-cli/v3/cloudsso"

	"github.com/alibabacloud-go/tea/tea"
	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/i18n"
	"github.com/aliyun/aliyun-cli/v3/util"
	"github.com/aliyun/aliyun-openapi-runtime/endpoint"
	credentialsv2 "github.com/aliyun/credentials-go/credentials"
)

var tryRefreshStsTokenFunc = cloudsso.TryRefreshStsToken

// 添加可以在测试中mock的exchangeFromOAuth函数变量
var exchangeFromOAuthFunc = exchangeFromOAuth

type AuthenticateMode string

const (
	AK         = AuthenticateMode("AK")
	StsToken   = AuthenticateMode("StsToken")
	RamRoleArn = AuthenticateMode("RamRoleArn")
	EcsRamRole = AuthenticateMode("EcsRamRole")
	// Deprecated: RsaKeyPair is deprecated
	RsaKeyPair = AuthenticateMode("RsaKeyPair")
	// Deprecated: RamRoleArnWithRoleName is deprecated, use ChainableRamRoleArn instead of
	RamRoleArnWithEcs   = AuthenticateMode("RamRoleArnWithRoleName")
	ChainableRamRoleArn = AuthenticateMode("ChainableRamRoleArn")
	External            = AuthenticateMode("External")
	CredentialsURI      = AuthenticateMode("CredentialsURI")
	OIDC                = AuthenticateMode("OIDC")
	CloudSSO            = AuthenticateMode("CloudSSO")
	OAuth               = AuthenticateMode("OAuth")
	BearerToken         = AuthenticateMode("BearerToken")
	// Anonymous mode skips AK/SK and accesses POP gateway anonymous APIs.
	Anonymous = AuthenticateMode("Anonymous")
)

// standard OpenAPI bearer token header used by darabonba-openapi.
const DefaultBearerTokenHeaderKey = "x-acs-bearer-token"

// EnvDisableExternalProcess blocks External process_command and CredentialsURI HTTP fetch.
// Set to "1" or "true" (case-insensitive) to disable.
const EnvDisableExternalProcess = "ALIBABA_CLOUD_DISABLE_EXTERNAL_PROCESS"

func isExternalCredentialSourceDisabled() bool {
	v := os.Getenv(EnvDisableExternalProcess)
	return v == "1" || strings.EqualFold(v, "true")
}

var knownModes = []AuthenticateMode{
	AK, StsToken, RamRoleArn, EcsRamRole, RsaKeyPair,
	RamRoleArnWithEcs, ChainableRamRoleArn, External,
	CredentialsURI, OIDC, CloudSSO, OAuth, BearerToken, Anonymous,
}

func NormalizeMode(mode string) AuthenticateMode {
	for _, m := range knownModes {
		if strings.EqualFold(mode, string(m)) {
			return m
		}
	}
	return AuthenticateMode(mode)
}

type Profile struct {
	Name                       string           `json:"name"`
	Mode                       AuthenticateMode `json:"mode"`
	AccessKeyId                string           `json:"access_key_id,omitempty"`
	AccessKeySecret            string           `json:"access_key_secret,omitempty"`
	StsToken                   string           `json:"sts_token,omitempty"`
	StsRegion                  string           `json:"sts_region,omitempty"`
	StsEndpoint                string           `json:"sts_endpoint,omitempty"`
	RamRoleName                string           `json:"ram_role_name,omitempty"`
	RamRoleArn                 string           `json:"ram_role_arn,omitempty"`
	RoleSessionName            string           `json:"ram_session_name,omitempty"`
	ExternalId                 string           `json:"external_id,omitempty"`
	SourceProfile              string           `json:"source_profile,omitempty"`
	PrivateKey                 string           `json:"private_key,omitempty"`
	KeyPairName                string           `json:"key_pair_name,omitempty"`
	ExpiredSeconds             int              `json:"expired_seconds,omitempty"`
	Verified                   string           `json:"verified,omitempty"`
	RegionId                   string           `json:"region_id,omitempty"`
	OutputFormat               string           `json:"output_format,omitempty"`
	Language                   string           `json:"language,omitempty"`
	Site                       string           `json:"site,omitempty"`
	ReadTimeout                int              `json:"read_timeout,omitempty"`
	ConnectTimeout             int              `json:"connect_timeout,omitempty"`
	RetryCount                 int              `json:"retry_count,omitempty"`
	ProcessCommand             string           `json:"process_command,omitempty"`
	CredentialsURI             string           `json:"credentials_uri,omitempty"`
	OIDCProviderARN            string           `json:"oidc_provider_arn,omitempty"`
	OIDCToken                  string           `json:"oidc_token,omitempty"`
	OIDCTokenFile              string           `json:"oidc_token_file,omitempty"`
	SSOSession                 string           `json:"sso_session,omitempty"`
	CloudSSOSignInUrl          string           `json:"cloud_sso_sign_in_url,omitempty"`
	AccessToken                string           `json:"access_token,omitempty"`                  // for CloudSSO, read only
	CloudSSOAccessTokenExpire  int64            `json:"cloud_sso_access_token_expire,omitempty"` // for CloudSSO, read only
	StsExpiration              int64            `json:"sts_expiration,omitempty"`                // for CloudSSO or OAuth, read only
	CloudSSOAccessConfig       string           `json:"cloud_sso_access_config,omitempty"`       // for CloudSSO
	CloudSSOAccountId          string           `json:"cloud_sso_account_id,omitempty"`          // for CloudSSO, read only
	OAuthAccessToken           string           `json:"oauth_access_token,omitempty"`
	OAuthRefreshToken          string           `json:"oauth_refresh_token,omitempty"`
	OAuthAccessTokenExpire     int64            `json:"oauth_access_token_expire,omitempty"`
	OAuthRefreshTokenExpire    int64            `json:"oauth_refresh_token_expire,omitempty"`
	OAuthSiteType              string           `json:"oauth_site_type,omitempty"` // CN or INTL
	EndpointType               string           `json:"endpoint_type,omitempty"`   // vpc or empty (default public)
	Endpoint                   string           `json:"endpoint,omitempty"`
	ExternalAccountType        string           `json:"external_account_type,omitempty"`
	AutoPluginInstall          bool             `json:"auto_plugin_install,omitempty"`            // automatically install plugins when not found
	AutoPluginInstallEnablePre bool             `json:"auto_plugin_install_enable_pre,omitempty"` // install latest version (including pre-release) when true
	BearerTokenValue           string           `json:"bearer_token,omitempty"`
	BearerTokenHeaderKey       string           `json:"bearer_token_header_key,omitempty"`
	SignatureVersion           string           `json:"signature_version,omitempty"` // empty (default) or "v4"
	parent                     *Configuration   //`json:"-"`
	// Material-level provenance for the User-Agent `cp` field. Sources are
	// recorded while flags/env are merged so the chain never guesses from
	// value equality.
	sourceAK, sourceSK, sourceSTS        string
	sourceOIDCToken, sourceOIDCTokenFile string
	sourceBearer, sourceRamRoleArn       string
	// resolvedCredentialPath is captured when the credential is actually
	// materialized. It reflects the inputs the credentials library really used
	// (env fill, external output type), so later reads do not re-derive an
	// inaccurate chain from a config that was never overlaid with them.
	resolvedCredentialPath []string
}

func NewProfile(name string) Profile {
	return Profile{
		Name:         name,
		Mode:         "",
		OutputFormat: "json",
		Language:     i18n.GetLanguage(),
	}
}

// UnmarshalJSON accepts both read_timeout (current) and legacy retry_timeout.
// configure set --read-timeout historically persisted as retry_timeout; keep loading those configs.
func (cp *Profile) UnmarshalJSON(data []byte) error {
	type profileAlias Profile
	aux := &struct {
		*profileAlias
		RetryTimeout *int `json:"retry_timeout"`
	}{
		profileAlias: (*profileAlias)(cp),
	}
	if err := json.Unmarshal(data, aux); err != nil {
		return err
	}
	if cp.ReadTimeout == 0 && aux.RetryTimeout != nil {
		cp.ReadTimeout = *aux.RetryTimeout
	}
	return nil
}

func (cp *Profile) Validate() error {
	if cp.RegionId == "" {
		return withCode(codeProfileNotConfigured, fmt.Errorf("region can't be empty"))
	}

	if !IsRegion(cp.RegionId) {
		return fmt.Errorf("invalid region %s", cp.RegionId)
	}

	if cp.Mode == "" {
		return withCode(codeProfileNotConfigured, fmt.Errorf("profile %s is not configure yet, run `aliyun configure --profile %s` first", cp.Name, cp.Name))
	}

	switch cp.Mode {
	case AK:
		return cp.ValidateAK()
	case StsToken:
		err := cp.ValidateAK()
		if err != nil {
			return err
		}
		if cp.StsToken == "" {
			return withCode(codeAuthFieldMissing, fmt.Errorf("sts_token is not configured for profile '%s'. Run `aliyun configure --profile %s --mode StsToken` to set it",
				cp.Name, cp.Name))
		}
	case RamRoleArn:
		err := cp.ValidateAK()
		if err != nil {
			return err
		}
		if cp.RamRoleArn == "" {
			return withCode(codeAuthFieldMissing, fmt.Errorf("ram_role_arn is not configured for profile '%s'. Run `aliyun configure --profile %s --mode RamRoleArn` to set it",
				cp.Name, cp.Name))
		}
		if cp.RoleSessionName == "" {
			return withCode(codeAuthFieldMissing, fmt.Errorf("role_session_name is not configured for profile '%s'. Run `aliyun configure --profile %s --mode RamRoleArn` to set it",
				cp.Name, cp.Name))
		}
	case EcsRamRole, RamRoleArnWithEcs:
	case RsaKeyPair:
		if cp.PrivateKey == "" {
			return withCode(codeAuthFieldMissing, fmt.Errorf("private_key is not configured for profile '%s'. Run `aliyun configure --profile %s --mode RsaKeyPair` to set it",
				cp.Name, cp.Name))
		}
		if cp.KeyPairName == "" {
			return withCode(codeAuthFieldMissing, fmt.Errorf("key_pair_name is not configured for profile '%s'. Run `aliyun configure --profile %s --mode RsaKeyPair` to set it",
				cp.Name, cp.Name))
		}
	case External:
		if cp.ProcessCommand == "" {
			return withCode(codeAuthFieldMissing, fmt.Errorf("process_command is not configured for profile '%s'. Run `aliyun configure --profile %s --mode External` to set it",
				cp.Name, cp.Name))
		}
	case CredentialsURI:
		if cp.CredentialsURI == "" {
			return withCode(codeAuthFieldMissing, fmt.Errorf("credentials_uri is not configured for profile '%s'. Run `aliyun configure --profile %s --mode CredentialsURI` or set ALIBABA_CLOUD_CREDENTIALS_URI environment variable",
				cp.Name, cp.Name))
		}
	case OIDC:
		if cp.OIDCProviderARN == "" {
			return withCode(codeAuthFieldMissing, fmt.Errorf("oidc_provider_arn is not configured for profile '%s'. Run `aliyun configure --profile %s --mode OIDC` to set it",
				cp.Name, cp.Name))
		}
		if cp.OIDCToken == "" && cp.OIDCTokenFile == "" {
			return withCode(codeAuthFieldMissing, fmt.Errorf("oidc_token or oidc_token_file is not configured for profile '%s'. Run `aliyun configure --profile %s --mode OIDC` to set it",
				cp.Name, cp.Name))
		}
		if cp.RamRoleArn == "" {
			return withCode(codeAuthFieldMissing, fmt.Errorf("ram_role_arn is not configured for profile '%s'. Run `aliyun configure --profile %s --mode OIDC` to set it",
				cp.Name, cp.Name))
		}
		if cp.RoleSessionName == "" {
			return withCode(codeAuthFieldMissing, fmt.Errorf("role_session_name is not configured for profile '%s'. Run `aliyun configure --profile %s --mode OIDC` to set it",
				cp.Name, cp.Name))
		}
	case ChainableRamRoleArn:
		if cp.SourceProfile == "" {
			return withCode(codeAuthFieldMissing, fmt.Errorf("source_profile is not configured for profile '%s'. Run `aliyun configure --profile %s --mode ChainableRamRoleArn` to set it",
				cp.Name, cp.Name))
		}
		if cp.RamRoleArn == "" {
			return withCode(codeAuthFieldMissing, fmt.Errorf("ram_role_arn is not configured for profile '%s'. Run `aliyun configure --profile %s --mode ChainableRamRoleArn` to set it",
				cp.Name, cp.Name))
		}
		if cp.RoleSessionName == "" {
			return withCode(codeAuthFieldMissing, fmt.Errorf("role_session_name is not configured for profile '%s'. Run `aliyun configure --profile %s --mode ChainableRamRoleArn` to set it",
				cp.Name, cp.Name))
		}
	case CloudSSO:
		if cp.SSOSession != "" {
			if err := validateSSOSessionName(cp.SSOSession); err != nil {
				return withCode(codeAuthFieldInvalid, err)
			}
		}
		if cp.CloudSSOSignInUrl == "" && cp.SSOSession == "" {
			return withCode(codeAuthFieldMissing, fmt.Errorf("cloud_sso_sign_in_url is not configured for profile '%s'. Run `aliyun configure --profile %s --mode CloudSSO` to set it",
				cp.Name, cp.Name))
		}
	case OAuth:
		if cp.OAuthSiteType != "CN" && cp.OAuthSiteType != "INTL" {
			return withCode(oauthSiteTypeReasonCode(cp.OAuthSiteType), fmt.Errorf("invalid oauth_site_type '%s' for profile '%s', should be CN or INTL. Run `aliyun configure --profile %s --mode OAuth` to set it",
				cp.OAuthSiteType, cp.Name, cp.Name))
		}
	case BearerToken:
		if err := cp.normalizeBearerTokenFields(); err != nil {
			return withCode(codeAuthFieldInvalid, err)
		}
		if cp.BearerTokenValue == "" {
			return withCode(codeAuthFieldMissing, fmt.Errorf("bearer_token is not configured for profile '%s'. Run `aliyun configure --profile %s --mode BearerToken` to set it",
				cp.Name, cp.Name))
		}
	case Anonymous:
		// Anonymous mode: no credential validation needed
	default:
		return withCode(codeAuthModeInvalid, fmt.Errorf("invalid mode: %s", cp.Mode))
	}
	return nil
}

func (cp *Profile) GetParent() *Configuration {
	return cp.parent
}

// applyExclusiveOIDCTokenSource keeps a saved token and token file unless this
// command explicitly sets one of them. Setting one clears the other, so a stale
// saved token cannot outrank a newly selected token file.
func applyExclusiveOIDCTokenSource(tokenFlag, fileFlag *cli.Flag, token, file string) (string, string) {
	tokenAssigned := tokenFlag != nil && tokenFlag.IsAssigned()
	fileAssigned := fileFlag != nil && fileFlag.IsAssigned()
	if tokenAssigned {
		token = tokenFlag.GetStringOrDefault("")
	}
	if fileAssigned {
		file = fileFlag.GetStringOrDefault("")
	}
	if tokenAssigned && !fileAssigned {
		file = ""
	}
	if fileAssigned && !tokenAssigned {
		token = ""
	}
	return token, file
}

func (cp *Profile) OverwriteWithFlags(ctx *cli.Context) {
	cp.markMaterialSources()
	modeFlag := ModeFlag(ctx.Flags())
	if modeFlag != nil && modeFlag.IsAssigned() {
		// Empty --mode is ignored so profile Mode is preserved.
		if mode := strings.TrimSpace(modeFlag.GetStringOrDefault("")); mode != "" {
			cp.Mode = NormalizeMode(mode)
		}
	}
	cp.AccessKeyId = AccessKeyIdFlag(ctx.Flags()).GetStringOrDefault(cp.AccessKeyId)
	cp.sourceAK = materialSourceAfterFlags(AccessKeyIdFlag(ctx.Flags()), cp.AccessKeyId, cp.sourceAK)
	cp.AccessKeySecret = AccessKeySecretFlag(ctx.Flags()).GetStringOrDefault(cp.AccessKeySecret)
	cp.sourceSK = materialSourceAfterFlags(AccessKeySecretFlag(ctx.Flags()), cp.AccessKeySecret, cp.sourceSK)
	cp.StsToken = StsTokenFlag(ctx.Flags()).GetStringOrDefault(cp.StsToken)
	cp.sourceSTS = materialSourceAfterFlags(StsTokenFlag(ctx.Flags()), cp.StsToken, cp.sourceSTS)
	cp.StsRegion = StsRegionFlag(ctx.Flags()).GetStringOrDefault(cp.StsRegion)
	cp.StsEndpoint = StsEndpointFlag(ctx.Flags()).GetStringOrDefault(cp.StsEndpoint)
	cp.RamRoleName = RamRoleNameFlag(ctx.Flags()).GetStringOrDefault(cp.RamRoleName)
	cp.RamRoleArn = RamRoleArnFlag(ctx.Flags()).GetStringOrDefault(cp.RamRoleArn)
	cp.sourceRamRoleArn = materialSourceAfterFlags(RamRoleArnFlag(ctx.Flags()), cp.RamRoleArn, cp.sourceRamRoleArn)
	cp.ExternalId = ExternalIdFlag(ctx.Flags()).GetStringOrDefault(cp.ExternalId)
	cp.RoleSessionName = RoleSessionNameFlag(ctx.Flags()).GetStringOrDefault(cp.RoleSessionName)
	cp.KeyPairName = KeyPairNameFlag(ctx.Flags()).GetStringOrDefault(cp.KeyPairName)
	cp.PrivateKey = PrivateKeyFlag(ctx.Flags()).GetStringOrDefault(cp.PrivateKey)
	cp.RegionId = RegionFlag(ctx.Flags()).GetStringOrDefault(cp.RegionId)
	cp.Language = LanguageFlag(ctx.Flags()).GetStringOrDefault(cp.Language)
	cp.ReadTimeout = ReadTimeoutFlag(ctx.Flags()).GetIntegerOrDefault(cp.ReadTimeout)
	cp.ConnectTimeout = ConnectTimeoutFlag(ctx.Flags()).GetIntegerOrDefault(cp.ConnectTimeout)
	cp.RetryCount = RetryCountFlag(ctx.Flags()).GetIntegerOrDefault(cp.RetryCount)
	cp.ExpiredSeconds = ExpiredSecondsFlag(ctx.Flags()).GetIntegerOrDefault(cp.ExpiredSeconds)
	cp.ProcessCommand = ProcessCommandFlag(ctx.Flags()).GetStringOrDefault(cp.ProcessCommand)
	cp.OIDCProviderARN = OIDCProviderARNFlag(ctx.Flags()).GetStringOrDefault(cp.OIDCProviderARN)
	oidcTokenFlag := OIDCTokenFlag(ctx.Flags())
	oidcFileFlag := OIDCTokenFileFlag(ctx.Flags())
	cp.OIDCToken, cp.OIDCTokenFile = applyExclusiveOIDCTokenSource(
		oidcTokenFlag, oidcFileFlag, cp.OIDCToken, cp.OIDCTokenFile)
	cp.sourceOIDCToken = materialSourceAfterFlags(oidcTokenFlag, cp.OIDCToken, cp.sourceOIDCToken)
	cp.sourceOIDCTokenFile = materialSourceAfterFlags(oidcFileFlag, cp.OIDCTokenFile, cp.sourceOIDCTokenFile)
	oldTarget := cloudSSOTarget(cp)
	if f := SSOSessionFlag(ctx.Flags()); f != nil {
		cp.SSOSession = f.GetStringOrDefault(cp.SSOSession)
	}
	cp.CloudSSOSignInUrl = CloudSSOSignInUrlFlag(ctx.Flags()).GetStringOrDefault(cp.CloudSSOSignInUrl)
	cp.CloudSSOAccessConfig = CloudSSOAccessConfigFlag(ctx.Flags()).GetStringOrDefault(cp.CloudSSOAccessConfig)
	cp.CloudSSOAccountId = CloudSSOAccountIdFlag(ctx.Flags()).GetStringOrDefault(cp.CloudSSOAccountId)
	if cp.Mode == CloudSSO && oldTarget != cloudSSOTarget(cp) {
		clearCloudSSOSTS(cp)
	}
	cp.EndpointType = EndpointTypeFlag(ctx.Flags()).GetStringOrDefault(cp.EndpointType)
	cp.Endpoint = EndpointFlag(ctx.Flags()).GetStringOrDefault(cp.Endpoint)
	cp.ExternalAccountType = ExternalAccountTypeFlag(ctx.Flags()).GetStringOrDefault(cp.ExternalAccountType)
	cp.BearerTokenValue = BearerTokenFlag(ctx.Flags()).GetStringOrDefault(cp.BearerTokenValue)
	cp.sourceBearer = materialSourceAfterFlags(BearerTokenFlag(ctx.Flags()), cp.BearerTokenValue, cp.sourceBearer)
	cp.BearerTokenHeaderKey = BearerTokenHeaderKeyFlag(ctx.Flags()).GetStringOrDefault(cp.BearerTokenHeaderKey)

	if cp.AccessKeyId == "" {
		if v := util.GetFromEnv("ALIBABA_CLOUD_ACCESS_KEY_ID", "ALIBABACLOUD_ACCESS_KEY_ID", "ALICLOUD_ACCESS_KEY_ID", "ACCESS_KEY_ID"); v != "" {
			cp.AccessKeyId = v
			cp.sourceAK = "e"
		}
	}

	if cp.AccessKeySecret == "" {
		if v := util.GetFromEnv("ALIBABA_CLOUD_ACCESS_KEY_SECRET", "ALIBABACLOUD_ACCESS_KEY_SECRET", "ALICLOUD_ACCESS_KEY_SECRET", "ACCESS_KEY_SECRET"); v != "" {
			cp.AccessKeySecret = v
			cp.sourceSK = "e"
		}
	}

	if cp.StsToken == "" {
		if v := util.GetFromEnv("ALIBABA_CLOUD_SECURITY_TOKEN", "ALIBABACLOUD_SECURITY_TOKEN", "ALICLOUD_SECURITY_TOKEN", "SECURITY_TOKEN"); v != "" {
			cp.StsToken = v
			cp.sourceSTS = "e"
		}
	}

	if cp.RegionId == "" {
		cp.RegionId = util.GetFromEnv("ALIBABA_CLOUD_REGION_ID", "ALIBABACLOUD_REGION_ID", "ALICLOUD_REGION_ID", "REGION_ID", "REGION")
	}

	if cp.StsEndpoint == "" {
		cp.StsEndpoint = os.Getenv("ALIBABA_CLOUD_STS_ENDPOINT")
	}

	if cp.EndpointType == "" {
		cp.EndpointType = util.GetFromEnv("ALIBABA_CLOUD_ENDPOINT_TYPE", "ALIBABACLOUD_ENDPOINT_TYPE", "ALICLOUD_ENDPOINT_TYPE", "ENDPOINT_TYPE")
	}

	if cp.Endpoint == "" {
		cp.Endpoint = util.GetFromEnv("ALIBABA_CLOUD_ENDPOINT")
	}

	if cp.ExternalAccountType == "" {
		cp.ExternalAccountType = util.GetFromEnv("ALIBABA_CLOUD_EXTERNAL_ACCOUNT_TYPE")
	}

	if cp.CredentialsURI == "" {
		cp.CredentialsURI = os.Getenv("ALIBABA_CLOUD_CREDENTIALS_URI")
	}

	if cp.BearerTokenValue == "" {
		if v := util.GetFromEnv("ALIBABA_CLOUD_BEARER_TOKEN"); v != "" {
			cp.BearerTokenValue = v
			cp.sourceBearer = "e"
		}
	}

	if cp.BearerTokenHeaderKey == "" {
		cp.BearerTokenHeaderKey = util.GetFromEnv("ALIBABA_CLOUD_BEARER_TOKEN_HEADER_KEY")
	}

	// Signature version: --cli-sign-version (including empty) > profile > env.
	// Explicit empty flag clears and is not backfilled by env.
	cp.applySignatureVersionFromFlags(ctx)

	if cp.OIDCProviderARN == "" {
		cp.OIDCProviderARN = util.GetFromEnv("ALIBABACLOUD_OIDC_PROVIDER_ARN", "ALIBABA_CLOUD_OIDC_PROVIDER_ARN")
	}

	if cp.OIDCToken == "" {
		if v := os.Getenv("ALIBABA_CLOUD_OIDC_TOKEN"); v != "" {
			cp.OIDCToken = v
			cp.sourceOIDCToken = "e"
		}
	}

	if cp.OIDCTokenFile == "" {
		if v := util.GetFromEnv("ALIBABACLOUD_OIDC_TOKEN_FILE", "ALIBABA_CLOUD_OIDC_TOKEN_FILE"); v != "" {
			cp.OIDCTokenFile = v
			cp.sourceOIDCTokenFile = "e"
		}
	}

	if cp.RamRoleArn == "" {
		if v := util.GetFromEnv("ALIBABACLOUD_ROLE_ARN", "ALIBABA_CLOUD_ROLE_ARN"); v != "" {
			cp.RamRoleArn = v
			cp.sourceRamRoleArn = "e"
		}
	}

	if cp.ExternalId == "" {
		cp.ExternalId = util.GetFromEnv("ALIBABACLOUD_EXTERNAL_ID", "ALIBABA_CLOUD_EXTERNAL_ID")
	}

	if cp.AutoPluginInstall == false {
		cp.AutoPluginInstall = os.Getenv("ALIBABA_CLOUD_CLI_PLUGIN_AUTO_INSTALL") == "true"
	}

	if cp.AutoPluginInstallEnablePre == false {
		cp.AutoPluginInstallEnablePre = os.Getenv("ALIBABA_CLOUD_CLI_PLUGIN_AUTO_INSTALL_ENABLE_PRE") == "true"
	}

	if cp.Mode == "" {
		if envMode := util.GetFromEnv("ALIBABA_CLOUD_PROFILE_MODE"); NormalizeMode(envMode) == Anonymous {
			cp.Mode = Anonymous
		}
	}

	AutoModeRecognition(cp)
}

func AutoModeRecognition(cp *Profile) {
	if cp.Mode != AuthenticateMode("") {
		return
	}
	if cp.AccessKeyId != "" && cp.AccessKeySecret != "" {
		cp.Mode = AK
		if cp.StsToken != "" {
			cp.Mode = StsToken
		} else if cp.RamRoleArn != "" {
			cp.Mode = RamRoleArn
		}
	} else if cp.PrivateKey != "" && cp.KeyPairName != "" {
		cp.Mode = RsaKeyPair
	} else if cp.RamRoleName != "" {
		cp.Mode = EcsRamRole
	} else if cp.ProcessCommand != "" {
		cp.Mode = External
	} else if cp.OIDCProviderARN != "" && (cp.OIDCToken != "" || cp.OIDCTokenFile != "") && cp.RamRoleArn != "" {
		cp.Mode = OIDC
	} else if cp.CloudSSOSignInUrl != "" || cp.SSOSession != "" {
		cp.Mode = CloudSSO
	} else if cp.BearerTokenValue != "" {
		cp.Mode = BearerToken
	}
}

func (cp *Profile) ValidateAK() error {
	if len(cp.AccessKeyId) == 0 {
		return withCode(codeAuthFieldMissing, fmt.Errorf("access_key_id is not configured for profile '%s'. Run `aliyun configure --profile %s --mode %s` to set it",
			cp.Name, cp.Name, cp.Mode))
	}
	if len(cp.AccessKeySecret) == 0 {
		return withCode(codeAuthFieldMissing, fmt.Errorf("access_key_secret is not configured for profile '%s'. Run `aliyun configure --profile %s --mode %s` to set it",
			cp.Name, cp.Name, cp.Mode))
	}
	return nil
}

func getSTSEndpoint(regionId string) string {
	if regionId != "" {
		return fmt.Sprintf("sts.%s.aliyuncs.com", regionId)
	}
	return "sts.aliyuncs.com"
}

func normalizeSTSEndpointHost(endpoint string) string {
	endpoint = strings.TrimSpace(endpoint)
	endpoint = strings.TrimPrefix(endpoint, "https://")
	endpoint = strings.TrimPrefix(endpoint, "http://")
	return strings.TrimSuffix(endpoint, "/")
}

func resolveSTSEndpoint(cp *Profile) string {
	if cp.StsEndpoint != "" {
		return endpoint.WithSuffix(normalizeSTSEndpointHost(cp.StsEndpoint))
	}
	return endpoint.WithSuffix(getSTSEndpoint(cp.StsRegion))
}

// mergeProfileAfterCredentialRefresh persists STS / OAuth token fields from the in-memory profile onto the on-disk profile.
// in-memory profile may include one-off CLI overrides(e.g. --endpoint) merged via OverwriteWithFlags; those must not overwrite stored settings.
func mergeProfileAfterCredentialRefresh(disk Profile, cp *Profile) Profile {
	out := disk
	if cp.Mode == CloudSSO && cloudSSOTarget(&disk) != cloudSSOTarget(cp) {
		return out
	}
	out.AccessKeyId = cp.AccessKeyId
	out.AccessKeySecret = cp.AccessKeySecret
	out.StsToken = cp.StsToken
	out.StsExpiration = cp.StsExpiration
	out.OAuthAccessToken = cp.OAuthAccessToken
	out.OAuthRefreshToken = cp.OAuthRefreshToken
	out.OAuthAccessTokenExpire = cp.OAuthAccessTokenExpire
	return out
}

// markMaterialSources records that credential material already present before
// flag/env merging came from the profile.
func (cp *Profile) markMaterialSources() {
	mark := func(value string, source *string) {
		if value != "" && *source == "" {
			*source = "c"
		}
	}
	mark(cp.AccessKeyId, &cp.sourceAK)
	mark(cp.AccessKeySecret, &cp.sourceSK)
	mark(cp.StsToken, &cp.sourceSTS)
	mark(cp.OIDCToken, &cp.sourceOIDCToken)
	mark(cp.OIDCTokenFile, &cp.sourceOIDCTokenFile)
	mark(cp.BearerTokenValue, &cp.sourceBearer)
	mark(cp.RamRoleArn, &cp.sourceRamRoleArn)
}

// materialSourceAfterFlags keeps the prior source when the flag did not
// replace a non-empty value; an assigned flag contributes p, including when it
// deliberately clears the value.
func materialSourceAfterFlags(flag *cli.Flag, value, current string) string {
	if flag != nil && flag.IsAssigned() {
		if value == "" {
			return ""
		}
		return "p"
	}
	if value == "" {
		return ""
	}
	if current == "" {
		return "c"
	}
	return current
}

func effectiveSource(source, value string) string {
	if value == "" {
		return ""
	}
	if source == "" {
		return "c"
	}
	return source
}

// mergeMaterialSources reports p/e/c when every contributing material shares
// one source, m when they are mixed, and u when nothing is known.
func mergeMaterialSources(pairs ...[2]string) string {
	base := ""
	for _, pair := range pairs {
		source := effectiveSource(pair[0], pair[1])
		if source == "" {
			continue
		}
		if base == "" {
			base = source
			continue
		}
		if base != source {
			return "m"
		}
	}
	if base == "" {
		return "c"
	}
	return base
}

// anyNonCacheSource reports whether a flag or environment value replaced any of
// the credentials that otherwise come straight from the profile.
func anyNonCacheSource(sources ...string) bool {
	for _, source := range sources {
		if source != "" && source != "c" {
			return true
		}
	}
	return false
}

// CredentialPath returns the ordered credential source/action/type chain for
// the User-Agent 1.0.0 `cp` field. Once the credential has been materialized,
// the recorded chain wins so env-filled inputs and external output types are
// not lost; before that it is derived from the current configuration.
func (cp *Profile) CredentialPath() []string {
	if cp != nil && len(cp.resolvedCredentialPath) > 0 {
		return append([]string(nil), cp.resolvedCredentialPath...)
	}
	return cp.credentialPath(0, map[string]bool{})
}

func (cp *Profile) credentialPath(depth int, visited map[string]bool) []string {
	if cp == nil || depth > 8 {
		return []string{"u"}
	}
	if cp.Name != "" {
		if visited[cp.Name] {
			return []string{"u"}
		}
		visited[cp.Name] = true
	}
	switch cp.Mode {
	case AK:
		return []string{mergeMaterialSources(
			[2]string{cp.sourceAK, cp.AccessKeyId},
			[2]string{cp.sourceSK, cp.AccessKeySecret},
		), "a"}
	case StsToken:
		return []string{mergeMaterialSources(
			[2]string{cp.sourceAK, cp.AccessKeyId},
			[2]string{cp.sourceSK, cp.AccessKeySecret},
			[2]string{cp.sourceSTS, cp.StsToken},
		), "t"}
	case RamRoleArn:
		// The role ARN, region and session name select the role; only the
		// AK/SK/token used to call AssumeRole contribute to the base source.
		return cp.ramRoleArnCredentialPath()
	case EcsRamRole:
		return []string{"i", "f", "t"}
	case RamRoleArnWithEcs:
		return []string{"i", "f", "t", "r", "t"}
	case ChainableRamRoleArn:
		base := []string{"u"}
		if cp.parent != nil && cp.SourceProfile != "" {
			if source, ok := cp.parent.GetProfile(cp.SourceProfile); ok {
				source.parent = cp.parent
				base = source.credentialPath(depth+1, visited)
			}
		}
		return append(base, "r", "t")
	case RsaKeyPair:
		return []string{"k", "q", "a"}
	case CredentialsURI:
		return []string{"h", "t"}
	case External:
		return []string{"x", "t"}
	case CloudSSO:
		return []string{"c", "l", "t"}
	case OAuth:
		return []string{"c", "v", "t"}
	case OIDC:
		// Raw token and token file are exclusive; only the source actually
		// selected for the request contributes `o`.
		if cp.OIDCToken != "" {
			return []string{effectiveSource(cp.sourceOIDCToken, cp.OIDCToken), "w", "t"}
		}
		if cp.OIDCTokenFile != "" {
			return []string{effectiveSource(cp.sourceOIDCTokenFile, cp.OIDCTokenFile), "o", "w", "t"}
		}
		source := cp.sourceOIDCToken
		if source == "" {
			source = "c"
		}
		return []string{source, "o", "w", "t"}
	case BearerToken:
		return []string{effectiveSource(cp.sourceBearer, "default"), "b"}
	case Anonymous:
		return []string{"n"}
	default:
		return []string{"u"}
	}
}

// materializedCredentialPath reports the chain for the credential the library
// actually built. Static STS and OIDC providers fill missing inputs from the
// environment, so a source profile that was never overlaid with env values
// still resolves them; the recorded chain must reflect that rather than the
// raw configuration.
func (cp *Profile) materializedCredentialPath() []string {
	switch cp.Mode {
	case StsToken:
		return []string{cp.staticSTSSource(), "t"}
	case RamRoleArn:
		return cp.ramRoleArnCredentialPath()
	case OIDC:
		return cp.oidcCredentialPath()
	default:
		return cp.credentialPath(0, map[string]bool{})
	}
}

// ramRoleArnCredentialPath mirrors the ram_role_arn provider: an empty AK/SK is
// filled from the environment before AssumeRole, exactly like the static
// providers, so reporting the configured-only source would claim `c` for a base
// credential the library actually built from mixed inputs. The security token is
// only used when the profile carries one: an empty profile token makes
// credentials-go build a StaticAK provider, which never reads
// ALIBABA_CLOUD_SECURITY_TOKEN, so an env token must not be counted here.
func (cp *Profile) ramRoleArnCredentialPath() []string {
	ak := envFillMaterial(cp.sourceAK, cp.AccessKeyId, "ALIBABA_CLOUD_ACCESS_KEY_ID")
	sk := envFillMaterial(cp.sourceSK, cp.AccessKeySecret, "ALIBABA_CLOUD_ACCESS_KEY_SECRET")
	sts := [2]string{cp.sourceSTS, cp.StsToken}
	kind := "a"
	if cp.StsToken != "" {
		kind = "t"
	}
	return []string{mergeMaterialSources(ak, sk, sts), kind, "r", "t"}
}

// staticSTSSource mirrors the static STS provider: an empty AK/SK/token is
// filled from the environment before the credential is built.
func (cp *Profile) staticSTSSource() string {
	return mergeMaterialSources(
		envFillMaterial(cp.sourceAK, cp.AccessKeyId, "ALIBABA_CLOUD_ACCESS_KEY_ID"),
		envFillMaterial(cp.sourceSK, cp.AccessKeySecret, "ALIBABA_CLOUD_ACCESS_KEY_SECRET"),
		envFillMaterial(cp.sourceSTS, cp.StsToken, "ALIBABA_CLOUD_SECURITY_TOKEN"),
	)
}

// oidcCredentialPath mirrors the OIDC provider order: explicit raw token, then
// env raw token, then the configured file, then the env file. When the env raw
// token wins the configured file is never read, so it adds no `o` step.
func (cp *Profile) oidcCredentialPath() []string {
	if cp.OIDCToken != "" {
		return []string{effectiveSource(cp.sourceOIDCToken, cp.OIDCToken), "w", "t"}
	}
	if os.Getenv("ALIBABA_CLOUD_OIDC_TOKEN") != "" {
		return []string{"e", "w", "t"}
	}
	if cp.OIDCTokenFile != "" {
		return []string{effectiveSource(cp.sourceOIDCTokenFile, cp.OIDCTokenFile), "o", "w", "t"}
	}
	if os.Getenv("ALIBABA_CLOUD_OIDC_TOKEN_FILE") != "" {
		return []string{"e", "o", "w", "t"}
	}
	return []string{"u", "w", "t"}
}

func envFillMaterial(source, value, env string) [2]string {
	if value == "" {
		if v := os.Getenv(env); v != "" {
			return [2]string{"e", v}
		}
	}
	return [2]string{source, value}
}

// externalCredentialPath keeps the external process as the source for every
// material it produced while preserving the actions/type the resolved
// credential actually used (for example AK/SK output without a token is x,a).
func externalCredentialPath(inner []string) []string {
	if len(inner) > 1 {
		return append([]string{"x"}, inner[1:]...)
	}
	return []string{"x", "u"}
}

// isResolvedMaterialSource reports whether a cp base source was resolved by the
// credentials library from env, flag, config or instance metadata. Such a source
// must not be overwritten by the external `x` prefix when the process supplied no
// material of its own.
func isResolvedMaterialSource(source string) bool {
	switch source {
	case "e", "p", "c", "m", "i":
		return true
	}
	return false
}

// markExternalMaterialSources marks the credential materials present in the
// external process output as `x` before the recursive resolution, so the
// recorded chain combines the process with any env fill instead of guessing.
// Returns true when at least one material was supplied by the process.
func markExternalMaterialSources(cp *Profile, output []byte) bool {
	var delivered map[string]json.RawMessage
	if err := json.Unmarshal(output, &delivered); err != nil {
		return false
	}
	// encoding/json matches object keys case-insensitively against either the
	// json tag or the Go field name, so a provider printing AccessKeyId is
	// decoded like access_key_id. The marker must accept the same spellings.
	provided := func(tag, field string) bool {
		for key, raw := range delivered {
			if !strings.EqualFold(key, tag) && !strings.EqualFold(key, field) {
				continue
			}
			var value string
			return json.Unmarshal(raw, &value) == nil && value != ""
		}
		return false
	}
	marked := false
	for _, material := range []struct {
		tag    string
		field  string
		source *string
	}{
		{"access_key_id", "AccessKeyId", &cp.sourceAK},
		{"access_key_secret", "AccessKeySecret", &cp.sourceSK},
		{"sts_token", "StsToken", &cp.sourceSTS},
		{"oidc_token", "OIDCToken", &cp.sourceOIDCToken},
		{"oidc_token_file", "OIDCTokenFile", &cp.sourceOIDCTokenFile},
		{"bearer_token", "BearerTokenValue", &cp.sourceBearer},
	} {
		if provided(material.tag, material.field) {
			*material.source = "x"
			marked = true
		}
	}
	return marked
}

func (cp *Profile) GetCredential(ctx *cli.Context, proxyHost *string) (cred credentialsv2.Credential, err error) {
	if err = endpoint.Validate(); err != nil {
		return nil, err
	}
	config := new(credentialsv2.Config)
	var resolvedPath []string
	// usedCachedSTS records that OAuth/CloudSSO reused an unexpired cached STS
	// triple instead of exchanging a token, so the cache login step (v/l) is
	// only claimed when the cache materials were actually used.
	usedCachedSTS := false
	// The AK, StsToken are direct credential
	// Others are indirect credential
	cp.Validate()
	switch cp.Mode {
	case AK:
		if cp.AccessKeyId == "" || cp.AccessKeySecret == "" {
			err = withCode(codeAuthFieldMissing, fmt.Errorf("AccessKeyId/AccessKeySecret is empty! run `aliyun configure` first"))
			return
		}

		if cp.RegionId == "" {
			err = withCode(codeProfileNotConfigured, fmt.Errorf("default RegionId is empty! run `aliyun configure` first"))
			return
		}

		config.SetType("access_key").
			SetAccessKeyId(cp.AccessKeyId).
			SetAccessKeySecret(cp.AccessKeySecret)

	case StsToken:
		config.SetType("sts").
			SetAccessKeyId(cp.AccessKeyId).
			SetAccessKeySecret(cp.AccessKeySecret).
			SetSecurityToken(cp.StsToken)

	case RamRoleArn:
		config.SetType("ram_role_arn").
			SetAccessKeyId(cp.AccessKeyId).
			SetAccessKeySecret(cp.AccessKeySecret).
			SetRoleArn(cp.RamRoleArn).
			SetRoleSessionName(cp.RoleSessionName).
			SetRoleSessionExpiration(cp.ExpiredSeconds).
			SetExternalId(cp.ExternalId).
			SetSTSEndpoint(resolveSTSEndpoint(cp))

		if cp.StsToken != "" {
			config.SetSecurityToken(cp.StsToken)
		}

	case EcsRamRole:
		config.SetType("ecs_ram_role").
			SetRoleName(cp.RamRoleName)

	case RsaKeyPair:
		config.SetType("rsa_key_pair").
			SetPrivateKeyFile(cp.PrivateKey).
			SetPublicKeyId(cp.KeyPairName).
			SetSessionExpiration(cp.ExpiredSeconds).
			SetSTSEndpoint(resolveSTSEndpoint(cp))

	case RamRoleArnWithEcs:
		config.SetType("ecs_ram_role").
			SetRoleName(cp.RamRoleName)
		client, err := credentialsv2.NewCredential(config)
		if err != nil {
			return nil, withCode(codeCredentialFetchFailed, err)
		}
		// 从 ECS RAM Role 获取中间 STS
		model, err := client.GetCredential()
		if err != nil {
			return nil, withCode(codeCredentialFetchFailed, err)
		}

		// 扮演最终角色
		config.SetType("ram_role_arn").
			SetAccessKeyId(*model.AccessKeyId).
			SetAccessKeySecret(*model.AccessKeySecret).
			SetSecurityToken(*model.SecurityToken).
			SetRoleArn(cp.RamRoleArn).
			SetRoleSessionName(cp.RoleSessionName).
			SetRoleSessionExpiration(cp.ExpiredSeconds).
			SetSTSEndpoint(resolveSTSEndpoint(cp))

	case ChainableRamRoleArn:
		profileName := cp.SourceProfile

		// 从 configuration 中重新获取 source profile
		source, loaded := cp.parent.GetProfile(profileName)
		if !loaded {
			err = withCode(codeProfileNotFound, fmt.Errorf("can not load the source profile: %s", profileName))
			return
		}
		source.parent = cp.parent
		source.parent.CurrentProfile = profileName

		middle, err2 := source.GetCredential(ctx, proxyHost)
		if err2 != nil {
			err = err2
			return
		}

		// 从上游处获得中间 AK/STS
		model, err3 := middle.GetCredential()

		if err3 != nil {
			err = credentialFetchError(err3)
			return
		}

		// Record the chain on the actual materialization: the source profile's
		// own resolved path (which reflects env fill it relied on) plus this
		// assume-role step. Do not re-derive the source path from raw config.
		sourceChain := source.CredentialPath()
		resolvedPath = append(append([]string{}, sourceChain...), "r", "t")

		// 扮演最终角色
		config.SetType("ram_role_arn").
			SetAccessKeyId(*model.AccessKeyId).
			SetAccessKeySecret(*model.AccessKeySecret).
			SetRoleArn(cp.RamRoleArn).
			SetRoleSessionName(cp.RoleSessionName).
			SetRoleSessionExpiration(cp.ExpiredSeconds).
			SetExternalId(cp.ExternalId).
			SetSTSEndpoint(resolveSTSEndpoint(cp))

		if model.SecurityToken != nil {
			config.SetSecurityToken(*model.SecurityToken)
		}

	case External:
		if isExternalCredentialSourceDisabled() {
			return nil, fmt.Errorf("external credential source is disabled by %s (External mode)", EnvDisableExternalProcess)
		}

		args, err := splitProcessCommand(cp.ProcessCommand)
		if err != nil {
			return nil, withCode(codeAuthFieldInvalid, fmt.Errorf("profile %s: %s", cp.Name, err.Error()))
		}
		cmd := exec.Command(args[0], args[1:]...)

		// 创建一个buffer来捕获标准输出
		var stdoutBuf bytes.Buffer
		cmd.Stdout = &stdoutBuf

		// 将标准错误输出直接传递到终端
		cmd.Stderr = os.Stderr
		cmd.Stdin = os.Stdin

		// 执行命令
		err = cmd.Run()
		if err != nil {
			return nil, withCode(codeCredentialFetchFailed, err)
		}

		// 只解析标准输出
		buf := stdoutBuf.Bytes()

		// 解析得到新的 profile 配置
		err = json.Unmarshal(buf, cp)
		if err != nil {
			fmt.Println(cp.ProcessCommand)
			fmt.Println(string(buf))
			return nil, withCode(codeCredentialFetchFailed, err)
		}
		// Only the materials the process actually printed came from it. Inputs
		// the credentials library fills from the environment must keep `e` (or
		// the configured source): a blind `x` prefix would report `x,t` for
		// AK/SK output plus an env token, and `x,w,t` for an env raw OIDC token
		// that displaced the process's token file.
		markedExternalMaterial := markExternalMaterialSources(cp, buf)
		cred, credErr := cp.GetCredential(ctx, proxyHost)
		if credErr != nil {
			return nil, credErr
		}
		if !markedExternalMaterial {
			// The process supplied no material of its own. Keep any base source
			// the library already resolved from env/config/instance (for example
			// an OIDC token from ALIBABA_CLOUD_OIDC_TOKEN -> e,w,t); only fall
			// back to the external `x` classification when the base is a
			// process-carried carrier (credentials URI), anonymous, or unknown.
			if len(cp.resolvedCredentialPath) == 0 || !isResolvedMaterialSource(cp.resolvedCredentialPath[0]) {
				cp.resolvedCredentialPath = externalCredentialPath(cp.resolvedCredentialPath)
			}
		}
		return cred, nil

	case CredentialsURI:
		if isExternalCredentialSourceDisabled() {
			return nil, fmt.Errorf("external credential source is disabled by %s (CredentialsURI mode)", EnvDisableExternalProcess)
		}

		uri := cp.CredentialsURI

		if uri == "" {
			uri = os.Getenv("ALIBABA_CLOUD_CREDENTIALS_URI")
		}

		if uri == "" {
			return nil, withCode(codeAuthFieldMissing, fmt.Errorf("invalid credentials uri"))
		}

		res, err := endpoint.HTTPGet(uri)
		if err != nil {
			if isCredentialsURISyntaxError(err) || credentialsURIStructureError(uri) != nil {
				return nil, withCode(codeAuthFieldInvalid, err)
			}
			return nil, withCode(codeCredentialFetchFailed, err)
		}

		if res.StatusCode != 200 {
			return nil, withCode(codeCredentialFetchFailed, fmt.Errorf("get credentials from %s failed, status code %d", uri, res.StatusCode))
		}

		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			return nil, withCode(codeCredentialFetchFailed, err)
		}

		type Response struct {
			Code            string
			AccessKeyId     string
			AccessKeySecret string
			SecurityToken   string
			Expiration      string
		}
		var response Response
		err = json.Unmarshal(body, &response)
		if err != nil {
			return nil, withCode(codeCredentialFetchFailed, fmt.Errorf("unmarshal credentials failed, the body %s", string(body)))
		}

		if response.Code != "Success" {
			return nil, withCode(codeCredentialFetchFailed, fmt.Errorf("get sts token err, Code is not Success"))
		}

		config.SetType("sts").
			SetAccessKeyId(response.AccessKeyId).
			SetAccessKeySecret(response.AccessKeySecret).
			SetSecurityToken(response.SecurityToken)

	case OIDC:
		config.SetType("oidc_role_arn").
			SetOIDCProviderArn(cp.OIDCProviderARN).
			SetOIDCToken(cp.OIDCToken).
			SetOIDCTokenFilePath(cp.OIDCTokenFile).
			SetRoleArn(cp.RamRoleArn).
			SetRoleSessionName(cp.RoleSessionName).
			SetSTSEndpoint(resolveSTSEndpoint(cp)).
			SetSessionExpiration(3600)

	case CloudSSO:
		if cp.SSOSession != "" {
			session, loadErr := loadSSOSession(ctx, cp.SSOSession)
			if loadErr != nil {
				return nil, loadErr
			}
			if session.AccessToken == "" || session.ExpiresAt <= util.GetCurrentUnixTime() {
				return nil, withCode(codeProfileNotConfigured, ssoLoginRequired(cp.SSOSession))
			}
			cp.CloudSSOSignInUrl, cp.AccessToken, cp.CloudSSOAccessTokenExpire = session.SignInURL, session.AccessToken, session.ExpiresAt
		}
		// check sts expiration
		stsExpiration := cp.StsExpiration
		currentUnixTime := util.GetCurrentUnixTime()
		httpClient := util.NewHttpClient()
		// check access token expiration
		if cp.CloudSSOSignInUrl == "" || cp.CloudSSOAccountId == "" || cp.CloudSSOAccessConfig == "" {
			reLoginCommand := fmt.Sprintf("aliyun configure --profile %s --mode CloudSSO", cp.Name)
			return nil, withCode(codeAuthFieldMissing, fmt.Errorf(i18n.T(
				"CloudSSO sign in url or account id or access config is empty, please configure with command: %s",
				"CloudSSO登录链接或账号ID或访问配置无效，请通过命令：%s 重新完成配置").GetMessage(), reLoginCommand))
		}
		if cp.CloudSSOAccessTokenExpire == 0 || cp.CloudSSOAccessTokenExpire <= currentUnixTime {
			// not support refresh access token yet, need to re-login
			var reLoginCommand string
			reLoginCommand = fmt.Sprintf("aliyun configure --profile %s", cp.Name)
			return nil, withCode(codeProfileNotConfigured, fmt.Errorf(i18n.T(
				"CloudSSO access token is expired, please re-login with command: %s",
				"CloudSSO访问令牌已过期，请通过命令：%s 重新登录").GetMessage(), reLoginCommand))

		}
		if stsExpiration == 0 || stsExpiration <= currentUnixTime ||
			cp.AccessKeyId == "" || cp.AccessKeySecret == "" || cp.StsToken == "" {
			token, err := tryRefreshStsTokenFunc(&cp.CloudSSOSignInUrl,
				&cp.AccessToken, &cp.CloudSSOAccessConfig, &cp.CloudSSOAccountId, httpClient)
			if err != nil {
				println(i18n.T("Create STS from CloudSSO failed", "从 CloudSSO 接口创建STS凭证失败，请重试或检查配置是否错误").GetMessage())
				return nil, withCode(codeCredentialFetchFailed, err)
			}
			// update
			cp.AccessKeyId = token.AccessKeyId
			cp.AccessKeySecret = token.AccessKeySecret
			cp.StsToken = token.SecurityToken
			// update expiration
			cp.StsExpiration = token.ExpirationInt64 - 5
			// The fresh CloudSSO STS replaced the whole triple; drop any stale
			// flag/env sources so a later cached read reports the login chain
			// (c,l,t) instead of a mixed m.
			cp.sourceAK, cp.sourceSK, cp.sourceSTS = "c", "c", "c"
			// flush back
			conf, err := hookLoadOrCreateConfiguration(LoadOrCreateConfiguration)(getConfigurePath(ctx))
			if err != nil {
				return nil, err
			}
			for i, profile := range conf.Profiles {
				if profile.Name == cp.Name {
					conf.Profiles[i] = mergeProfileAfterCredentialRefresh(profile, cp)
					break
				}
			}
			err = saveConfigurationFunc(ctx, conf)
			if err != nil {
				return nil, err
			}
		} else {
			usedCachedSTS = true
		}
		config.SetType("sts").
			SetAccessKeyId(cp.AccessKeyId).
			SetAccessKeySecret(cp.AccessKeySecret).
			SetSecurityToken(cp.StsToken)
	case BearerToken:
		config.SetType("bearer").
			SetBearerToken(cp.BearerTokenValue)

	case Anonymous:
		// Anonymous mode: no credential needed
		return nil, nil

	case OAuth:
		// check sts expiration
		stsExpiration := cp.StsExpiration
		currentUnixTime := util.GetCurrentUnixTime()
		// if sts not expired, and all sts info not empty, just return
		if stsExpiration > currentUnixTime &&
			cp.AccessKeyId != "" && cp.AccessKeySecret != "" && cp.StsToken != "" {
			usedCachedSTS = true
			config.SetType("sts").
				SetAccessKeyId(cp.AccessKeyId).
				SetAccessKeySecret(cp.AccessKeySecret).
				SetSecurityToken(cp.StsToken)
		} else {
			// 尝试刷新
			err := exchangeFromOAuthFunc(ctx.Stdout(), cp)
			if err != nil {
				if hasLocalErrorCode(err) {
					return nil, err
				}
				return nil, withCode(codeCredentialFetchFailed, err)
			}
			// The exchange replaced the whole STS triple with fresh materials from
			// the OAuth login chain, so a flag/env token that was overlaid before
			// the refresh no longer signs the request. Reset the material sources
			// to the login base; otherwise a later cached GetCredential sees the
			// stale "p"/"e" marker and misreports the chain (m,t instead of c,v,t).
			cp.sourceAK, cp.sourceSK, cp.sourceSTS = "c", "c", "c"
			conf, err := hookLoadOrCreateConfiguration(LoadOrCreateConfiguration)(getConfigurePath(ctx))
			if err != nil {
				return nil, err
			}
			for i, profile := range conf.Profiles {
				if profile.Name == cp.Name {
					conf.Profiles[i] = mergeProfileAfterCredentialRefresh(profile, cp)
					break
				}
			}
			err = saveConfigurationFunc(ctx, conf)
			if err != nil {
				return nil, err
			}
			config.SetType("sts").
				SetAccessKeyId(cp.AccessKeyId).
				SetAccessKeySecret(cp.AccessKeySecret).
				SetSecurityToken(cp.StsToken)
		}

	default:
		return nil, withCode(codeAuthModeInvalid, fmt.Errorf("unexcepted certificate mode: %s", cp.Mode))
	}

	if proxyHost != nil {
		config.SetProxy(*proxyHost)
	} else {
		proxy := util.GetFromEnv("HTTPS_PROXY", "https_proxy")
		if proxy != "" {
			config.SetProxy(proxy)
		}
	}

	cred, credErr := credentialsv2.NewCredential(config)
	if credErr != nil {
		return nil, withCode(codeCredentialFetchFailed, credErr)
	}
	if resolvedPath == nil {
		resolvedPath = cp.materializedCredentialPath()
		if usedCachedSTS && anyNonCacheSource(cp.sourceAK, cp.sourceSK, cp.sourceSTS) {
			// A flag or environment value replaced part of the cached STS without
			// going through the OAuth/CloudSSO login exchange, so claiming the
			// login step (v/l) would misattribute provenance. Report the merged
			// source of the three materials that actually signed: any partial
			// override is m, a complete flag triple is p. A fully reused cache
			// keeps the login chain from materializedCredentialPath above.
			resolvedPath = []string{mergeMaterialSources(
				[2]string{cp.sourceAK, cp.AccessKeyId},
				[2]string{cp.sourceSK, cp.AccessKeySecret},
				[2]string{cp.sourceSTS, cp.StsToken},
			), "t"}
		}
	}
	cp.resolvedCredentialPath = resolvedPath
	return WrapCredentialFetch(cred), nil
}

var saveConfigurationFunc = SaveConfigurationWithContext

// isCredentialsURISyntaxError reports a URL that fails to parse while the
// request is being built, before any network I/O. A malformed credentials_uri
// is a local configuration error, not a provider fetch failure.
func isCredentialsURISyntaxError(err error) bool {
	var urlErr *url.Error
	return errors.As(err, &urlErr) && urlErr.Op == "parse"
}

// credentialsURIStructureError reports a credentials_uri that cannot form an
// HTTP(S) request from its own structure: no scheme, a non-HTTP(S) scheme, or
// no host. Such values fail locally before any network I/O, so they are local
// configuration errors rather than credential provider fetch failures.
func credentialsURIStructureError(uri string) error {
	u, err := url.Parse(uri)
	if err != nil {
		return err
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		if u.Host == "" {
			return fmt.Errorf("credentials_uri has no host")
		}
		return nil
	case "":
		return fmt.Errorf("credentials_uri has no scheme")
	default:
		return fmt.Errorf("credentials_uri uses unsupported scheme %q", u.Scheme)
	}
}

func (cp *Profile) GetRuntimeEnv(ctx *cli.Context) (map[string]string, error) {
	if err := endpoint.Validate(); err != nil {
		return nil, err
	}
	envs := map[string]string{
		"ALIBABA_CLOUD_REGION_ID": cp.RegionId,
	}

	if cp.Mode == Anonymous {
		// Anonymous mode: do not resolve any credential; just propagate the switch to plugin subprocesses.
		envs["ALIBABA_CLOUD_PROFILE_MODE"] = "Anonymous"
	} else if cp.Mode == BearerToken {
		if err := cp.Validate(); err != nil {
			return nil, err
		}
		envs["ALIBABA_CLOUD_BEARER_TOKEN"] = cp.BearerTokenValue
		if cp.BearerTokenHeaderKey != "" {
			envs["ALIBABA_CLOUD_BEARER_TOKEN_HEADER_KEY"] = cp.BearerTokenHeaderKey
		}
	} else {
		cred, err := cp.GetCredential(ctx, nil)
		if err != nil {
			return nil, err
		}
		m, err := cred.GetCredential()
		if err != nil {
			return nil, credentialFetchError(err)
		}
		envs["ALIBABA_CLOUD_ACCESS_KEY_ID"] = *m.AccessKeyId
		envs["ALIBABA_CLOUD_ACCESS_KEY_SECRET"] = *m.AccessKeySecret
		if m.SecurityToken != nil {
			envs["ALIBABA_CLOUD_SECURITY_TOKEN"] = *m.SecurityToken
		}
	}

	// 添加 API 调用配置
	if cp.Language != "" {
		envs["ALIBABA_CLOUD_LANGUAGE"] = cp.Language
	}
	if cp.RegionId != "" {
		envs["ALIBABA_CLOUD_REGION_ID"] = cp.RegionId
	}
	if cp.EndpointType != "" {
		envs["ALIBABA_CLOUD_ENDPOINT_TYPE"] = cp.EndpointType
	}
	if cp.Endpoint != "" {
		envs["ALIBABA_CLOUD_ENDPOINT"] = endpoint.WithSuffix(cp.Endpoint)
	}
	if cp.StsEndpoint != "" {
		envs["ALIBABA_CLOUD_STS_ENDPOINT"] = endpoint.WithSuffix(cp.StsEndpoint)
	}
	if cp.ExternalAccountType != "" {
		envs["ALIBABA_CLOUD_EXTERNAL_ACCOUNT_TYPE"] = cp.ExternalAccountType
	}
	if cp.ReadTimeout > 0 {
		envs["ALIBABA_CLOUD_READ_TIMEOUT"] = strconv.Itoa(cp.ReadTimeout)
	}
	if cp.ConnectTimeout > 0 {
		envs["ALIBABA_CLOUD_CONNECT_TIMEOUT"] = strconv.Itoa(cp.ConnectTimeout)
	}
	if cp.RetryCount > 0 {
		envs["ALIBABA_CLOUD_RETRY_COUNT"] = strconv.Itoa(cp.RetryCount)
	}

	envs["ALIBABA_CLOUD_CLI_VERSION"] = cli.GetVersion()

	// Forward the already-resolved profile.SignatureVersion (OverwriteWithFlags
	// applied flag > profile > env). Always set the key so an explicit empty
	// clear overrides a parent-process env v4 when launching plugins.
	if err := cp.ValidateSignatureVersion(); err != nil {
		return nil, err
	}
	envs[EnvSignatureVersion] = cp.SignatureVersion

	return envs, nil
}

// Intentionally NOT included (compare with GetRuntimeEnv above):
//   - access keys, STS tokens, bearer tokens — host-side credentials must never be silently forwarded; the plugin is expected to resolve auth itself (registered CredentialResolver, ALIBABA_CLOUD_BEARER_TOKEN, ...)
//   - any field that would only exist on a Profile (endpoint type, timeouts, retry count, external account type).
func BuildBaselineEnv(ctx *cli.Context) map[string]string {
	envs := map[string]string{
		"ALIBABA_CLOUD_CLI_VERSION": cli.GetVersion(),
	}
	if region, ok := RegionFlag(ctx.Flags()).GetValue(); ok && region != "" {
		envs["ALIBABA_CLOUD_REGION_ID"] = region
	} else if v := util.GetFromEnv("ALIBABA_CLOUD_REGION_ID"); v != "" {
		envs["ALIBABA_CLOUD_REGION_ID"] = v
	}
	if value, ok := EndpointFlag(ctx.Flags()).GetValue(); ok && value != "" {
		envs["ALIBABA_CLOUD_ENDPOINT"] = endpoint.WithSuffix(value)
	} else if v := util.GetFromEnv("ALIBABA_CLOUD_ENDPOINT"); v != "" {
		envs["ALIBABA_CLOUD_ENDPOINT"] = endpoint.WithSuffix(v)
	}
	if lang, ok := LanguageFlag(ctx.Flags()).GetValue(); ok && lang != "" {
		envs["ALIBABA_CLOUD_LANGUAGE"] = lang
	} else if v := util.GetFromEnv("ALIBABA_CLOUD_LANGUAGE"); v != "" {
		envs["ALIBABA_CLOUD_LANGUAGE"] = v
	}
	// No-profile fallback: flag (including empty) > env > default.
	cliValue, cliAssigned := "", false
	if ctx != nil {
		cliValue, cliAssigned = CliSignVersionFromFlags(ctx.Flags())
	}
	if resolved, err := ResolveSignatureVersion(cliValue, cliAssigned, ""); err == nil {
		envs[EnvSignatureVersion] = resolved
	} else if cliAssigned {
		envs[EnvSignatureVersion] = strings.TrimSpace(cliValue)
	} else if v, ok := os.LookupEnv(EnvSignatureVersion); ok {
		envs[EnvSignatureVersion] = strings.TrimSpace(v)
	}
	return envs
}

func IsRegion(region string) bool {
	if match, _ := regexp.MatchString("^[a-zA-Z0-9-]*$", region); !match {
		return false
	}
	return true
}

func ErrBearerTokenRequiresPlugin(productCode string) error {
	code := strings.ToLower(strings.TrimSpace(productCode))
	if code != "" {
		return fmt.Errorf(
			"profile uses BearerToken mode: built-in product %q is not supported; use the product plugin instead, e.g. `aliyun %s <cmd-name> ...` (install with `aliyun plugin install --name %s` if needed)",
			code, code, code)
	}
	return fmt.Errorf(
		"profile uses BearerToken mode: built-in OpenAPI metadata (legacy SDK) does not support this authentication; use the corresponding product plugin, e.g. `aliyun devops <cmd-name> ...`")
}

func NormalizeBearerTokenHeaderKey(key string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", nil
	}
	if strings.ContainsAny(key, "\r\n\x00") {
		return "", fmt.Errorf("bearer_token_header_key contains invalid control characters")
	}
	if strings.ContainsAny(key, " \t:") {
		return "", fmt.Errorf("bearer_token_header_key must not contain space, tab, or colon")
	}
	for _, r := range key {
		if r > unicode.MaxASCII || !unicode.IsPrint(r) {
			return "", fmt.Errorf("bearer_token_header_key must be printable ASCII only")
		}
	}
	return key, nil
}

func SanitizeBearerTokenValue(raw string) string {
	if raw == "" {
		return raw
	}
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c != '\r' && c != '\n' && c != 0 {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func (cp *Profile) normalizeBearerTokenFields() error {
	if cp.BearerTokenHeaderKey != "" {
		normalized, err := NormalizeBearerTokenHeaderKey(cp.BearerTokenHeaderKey)
		if err != nil {
			return err
		}
		cp.BearerTokenHeaderKey = normalized
	}
	cp.BearerTokenValue = SanitizeBearerTokenValue(cp.BearerTokenValue)
	return nil
}

func (cp *Profile) OpenAPIAuthType() string {
	if cp.Mode == Anonymous {
		return "Anonymous"
	}
	if cp.Mode == BearerToken && cp.BearerTokenHeaderKey != "" {
		return "Anonymous"
	}
	if cp.Mode == BearerToken {
		return "bearer"
	}
	return "AK"
}

func (cp *Profile) InjectBearerTokenHeader(headers map[string]*string) {
	if cp.Mode != BearerToken || cp.BearerTokenValue == "" || cp.BearerTokenHeaderKey == "" {
		return
	}
	if headers == nil {
		return
	}
	headers[cp.BearerTokenHeaderKey] = tea.String(SanitizeBearerTokenValue(cp.BearerTokenValue))
}
