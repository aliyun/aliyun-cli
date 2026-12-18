package config

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/sysconfig"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/aimode"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func isolateHelloUA(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOMEDRIVE", "")
	t.Setenv("HOMEPATH", "")
	t.Setenv("DEBUG", "")
	t.Setenv("ALIBABA_CLOUD_VENDOR", "")
	t.Setenv(sysconfig.EnvUserAgent, "")
	t.Setenv("ALIYUN_USER_AGENT", "")
	t.Setenv("ALIBABA_CLOUD_CLI_AI_MODE", "false")
	t.Setenv("ALIBABA_CLOUD_CLI_AI_USER_AGENT", "")
	t.Setenv("ALIBABA_CLOUD_CLI_AGENT_INTEGRATION", "")
	t.Setenv("ALIBABA_CLOUD_INNER_MCP_CALL", "")
	t.Setenv("ALIBABA_CLOUD_INNER_MCP_CALL_ID", "")
	for _, env := range []string{
		"ALIBABA_CLOUD_ACCESS_KEY_ID", "ALIBABACLOUD_ACCESS_KEY_ID", "ALICLOUD_ACCESS_KEY_ID", "ACCESS_KEY_ID",
		"ALIBABA_CLOUD_ACCESS_KEY_SECRET", "ALIBABACLOUD_ACCESS_KEY_SECRET", "ALICLOUD_ACCESS_KEY_SECRET", "ACCESS_KEY_SECRET",
		"ALIBABA_CLOUD_SECURITY_TOKEN", "ALIBABACLOUD_SECURITY_TOKEN", "ALICLOUD_SECURITY_TOKEN", "SECURITY_TOKEN",
		"ALIBABA_CLOUD_REGION_ID", "ALIBABACLOUD_REGION_ID", "ALICLOUD_REGION_ID", "REGION_ID", "REGION",
		"ALIBABA_CLOUD_STS_ENDPOINT", "ALIBABA_CLOUD_ENDPOINT", "ALIBABA_CLOUD_BEARER_TOKEN",
		"ALIBABA_CLOUD_OIDC_TOKEN", "ALIBABA_CLOUD_OIDC_TOKEN_FILE", "ALIBABA_CLOUD_CREDENTIALS_URI",
		"AGENT", "CURSOR_AGENT", "CLAUDECODE", "CLAUDE_CODE", "GEMINI_CLI",
		"AUGMENT_AGENT", "OPENCODE", "OPENCODE_CLIENT", "CLINE_ACTIVE",
		"CODEX_SHELL", "CODEX_SANDBOX", "QODER_AGENT", "QODER_CLI",
		"QODERCN_CLI", "WORKBUDDY_APP_NAME", "TRAE_BRAND_NAME", "HERMES_AGENT",
		"PI_CODING_AGENT", "KIRO_SESSION_ID", "ANTIGRAVITY_AGENT",
		"AMP_CURRENT_THREAD_ID", "COPILOT_CLI", "QWENWORK_BASE_URL",
		"QODERWORK_EXECUTION_ENV", "QODER_WORK_INTEGRATION_PRODUCT",
		"QWENPAW_LOG_LEVEL", "DSH_SHELL", "MAVIS_SESSION_TRANSFER_CLIENT",
		"KIMI_AGENT_CLIENT_ID", "ZCODE_APP_VERSION", "ALIBABA_CLOUD_OPEN_AGENT",
		"ALIBABA_CLOUD_SAFETY_SKIP_CONFIRM",
	} {
		t.Setenv(env, "")
	}
}

func newHelloTestContext() (*cli.Context, *bytes.Buffer) {
	out := new(bytes.Buffer)
	ctx := cli.NewCommandContext(out, new(bytes.Buffer))
	AddFlags(ctx.Flags())
	return ctx, out
}

type helloBoundaryRequest struct {
	method    string
	path      string
	query     url.Values
	userAgent string
	headers   http.Header
}

type helloBoundary struct {
	mu       sync.Mutex
	requests []helloBoundaryRequest
	status   int
	body     string
	server   *httptest.Server
}

func (b *helloBoundary) record(r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.requests = append(b.requests, helloBoundaryRequest{
		method:    r.Method,
		path:      r.URL.Path,
		query:     r.URL.Query(),
		userAgent: r.UserAgent(),
		headers:   r.Header.Clone(),
	})
}

func (b *helloBoundary) Call(req *http.Request, _ *http.Transport) (*http.Response, error) {
	out := req.Clone(req.Context())
	target, err := url.Parse(b.server.URL)
	if err != nil {
		return nil, err
	}
	out.URL.Scheme = target.Scheme
	out.URL.Host = target.Host
	out.Host = target.Host
	return b.server.Client().Transport.RoundTrip(out)
}

func (b *helloBoundary) last(t *testing.T) helloBoundaryRequest {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	require.NotEmpty(t, b.requests, "expected at least one HTTPS request")
	return b.requests[len(b.requests)-1]
}

func installHelloBoundary(t *testing.T, status int, body string) *helloBoundary {
	t.Helper()
	b := &helloBoundary{status: status, body: body}
	b.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.record(r)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(b.status)
		_, _ = io.WriteString(w, b.body)
	}))
	t.Cleanup(b.server.Close)

	old := newHelloClient
	t.Cleanup(func() { newHelloClient = old })
	newHelloClient = func(cfg *openapi.Config) (*openapi.Client, error) {
		cfg.HttpClient = b
		return openapi.NewClient(cfg)
	}
	return b
}

func parseHelloUserAgent(t *testing.T, ua string) (legacy string, fields map[string]string, customer string) {
	t.Helper()
	const marker = "acua/1.0.0 ("
	idx := strings.Index(ua, marker)
	require.NotEqual(t, -1, idx, "missing 1.0.0 official block: %q", ua)
	assert.Equal(t, idx, strings.LastIndex(ua, marker), "expected exactly one official block: %q", ua)
	legacy = strings.TrimSpace(ua[:idx])
	rest := ua[idx+len(marker):]
	end := strings.Index(rest, ")")
	require.NotEqual(t, -1, end, "unterminated official block: %q", ua)
	fields = map[string]string{}
	for _, part := range strings.Split(rest[:end], ";") {
		kv := strings.SplitN(part, "=", 2)
		require.Len(t, kv, 2, "invalid field %q in %q", part, ua)
		fields[kv[0]] = kv[1]
	}
	customer = strings.TrimSpace(rest[end+1:])
	return legacy, fields, customer
}

func TestDoHelloSendsUnifiedUserAgentAtHTTPSBoundary(t *testing.T) {
	isolateHelloUA(t)
	boundary := installHelloBoundary(t, http.StatusOK, `{"RequestId":"req-1","AccountId":"123","IdentityType":"RAMUser"}`)
	ctx, out := newHelloTestContext()
	profile := NewProfile("default")
	profile.Mode = AK
	profile.AccessKeyId = "id"
	profile.AccessKeySecret = "secret"
	profile.RegionId = "cn-hangzhou"
	profile.StsEndpoint = strings.TrimPrefix(boundary.server.URL, "https://")

	DoHello(ctx, &profile)

	assert.NotContains(t, out.String(), "Configure Failed")
	req := boundary.last(t)
	assert.Equal(t, http.MethodPost, req.method)
	assert.Equal(t, "/", req.path)
	assert.Equal(t, "GetCallerIdentity", req.headers.Get("x-acs-action"))
	assert.Equal(t, "2015-04-01", req.headers.Get("x-acs-version"))
	assert.NotEmpty(t, req.headers.Get("Authorization"))

	legacy, fields, customer := parseHelloUserAgent(t, req.userAgent)
	assert.Contains(t, legacy, "Aliyun-CLI/")
	assert.NotContains(t, legacy, "acua/")
	assert.Empty(t, customer, "no custom UA means no customer block")
	assert.Equal(t, "i", fields["r"])
	assert.Equal(t, "p", fields["ep"])
	assert.Equal(t, "c,a", fields["cp"])
	assert.Equal(t, "u", fields["a"])
	assert.Equal(t, "n", fields["as"])
	assert.Equal(t, "n", fields["ac"])
	assert.Equal(t, "n", fields["pv"])
	assert.Contains(t, []string{"2", "u"}, fields["sg"])
	assert.True(t, strings.HasPrefix(fields["l"], "Go/"), fields["l"])
	if fields["sg"] == "2" {
		assert.True(t, strings.HasPrefix(fields["d"], "openapi-core@"), fields["d"])
	} else {
		assert.NotContains(t, fields, "d")
	}
	assert.NotContains(t, fields, "f")
	assert.NotContains(t, fields, "ms")
	assert.NotContains(t, fields, "g")
	assert.NotContains(t, fields, "gv")
	assert.NotContains(t, fields, "rv")
	assert.NotContains(t, fields, "amcp")
}

func TestDoHelloReportsEndpointAndCredentialSources(t *testing.T) {
	t.Run("local endpoint with environment credentials", func(t *testing.T) {
		isolateHelloUA(t)
		boundary := installHelloBoundary(t, http.StatusOK, `{"RequestId":"req-1"}`)
		t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_ID", "env-id")
		t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_SECRET", "env-secret")
		ctx, out := newHelloTestContext()
		profile := NewProfile("default")
		profile.Mode = AK
		profile.RegionId = "cn-hangzhou"
		profile.StsRegion = "cn-hangzhou"

		DoHello(ctx, &profile)

		assert.NotContains(t, out.String(), "Configure Failed")
		req := boundary.last(t)
		_, fields, _ := parseHelloUserAgent(t, req.userAgent)
		assert.Equal(t, "l", fields["ep"])
		assert.Equal(t, "e,a", fields["cp"])
	})

	t.Run("environment STS endpoint is user provided", func(t *testing.T) {
		isolateHelloUA(t)
		boundary := installHelloBoundary(t, http.StatusOK, `{"RequestId":"req-1"}`)
		t.Setenv("ALIBABA_CLOUD_STS_ENDPOINT", strings.TrimPrefix(boundary.server.URL, "https://"))
		ctx, out := newHelloTestContext()
		profile := NewProfile("default")
		profile.Mode = AK
		profile.AccessKeyId = "id"
		profile.AccessKeySecret = "secret"
		profile.RegionId = "cn-hangzhou"

		DoHello(ctx, &profile)

		assert.NotContains(t, out.String(), "Configure Failed")
		_, fields, _ := parseHelloUserAgent(t, boundary.last(t).userAgent)
		assert.Equal(t, "p", fields["ep"])
		assert.Equal(t, "c,a", fields["cp"])
	})

	t.Run("flag credentials are reported", func(t *testing.T) {
		isolateHelloUA(t)
		boundary := installHelloBoundary(t, http.StatusOK, `{"RequestId":"req-1"}`)
		ctx, out := newHelloTestContext()
		AccessKeyIdFlag(ctx.Flags()).SetAssigned(true)
		AccessKeyIdFlag(ctx.Flags()).SetValue("flag-id")
		AccessKeySecretFlag(ctx.Flags()).SetAssigned(true)
		AccessKeySecretFlag(ctx.Flags()).SetValue("flag-secret")
		StsEndpointFlag(ctx.Flags()).SetAssigned(true)
		StsEndpointFlag(ctx.Flags()).SetValue(strings.TrimPrefix(boundary.server.URL, "https://"))
		profile := NewProfile("default")
		profile.Mode = AK
		profile.RegionId = "cn-hangzhou"

		DoHello(ctx, &profile)

		assert.NotContains(t, out.String(), "Configure Failed")
		_, fields, _ := parseHelloUserAgent(t, boundary.last(t).userAgent)
		assert.Equal(t, "p", fields["ep"])
		assert.Equal(t, "p,a", fields["cp"])
	})
}

func TestDoHelloSendsCustomAndLegacyUserAgentFields(t *testing.T) {
	isolateHelloUA(t)
	boundary := installHelloBoundary(t, http.StatusOK, `{"RequestId":"req-1"}`)
	t.Setenv("ALIBABA_CLOUD_VENDOR", "cli_test_VendorTest")
	t.Setenv(sysconfig.EnvUserAgent, "team/blue")
	t.Setenv("ALIYUN_USER_AGENT", "legacy/blue")
	t.Setenv("CURSOR_AGENT", "1")
	t.Setenv("ALIBABA_CLOUD_CLI_AI_MODE", "true")

	ctx, out := newHelloTestContext()
	profile := NewProfile("default")
	profile.Mode = AK
	profile.AccessKeyId = "id"
	profile.AccessKeySecret = "secret"
	profile.RegionId = "cn-hangzhou"
	profile.StsEndpoint = strings.TrimPrefix(boundary.server.URL, "https://")

	DoHello(ctx, &profile)

	assert.NotContains(t, out.String(), "Configure Failed")
	legacy, fields, customer := parseHelloUserAgent(t, boundary.last(t).userAgent)
	assert.Contains(t, legacy, "vendor/cli_test_VendorTest")
	assert.Contains(t, legacy, "Agent/cursor")
	assert.Contains(t, legacy, "AlibabaCloud-AIMode/enabled")
	assert.Equal(t, "c", fields["a"])
	assert.Equal(t, "e", fields["as"])
	assert.Equal(t, "p", fields["ep"])
	assert.Equal(t, "acuc/0.1 (team/blue legacy/blue)", customer)

	t.Run("custom text cannot inject an official block", func(t *testing.T) {
		isolateHelloUA(t)
		boundary := installHelloBoundary(t, http.StatusOK, `{"RequestId":"req-1"}`)
		t.Setenv(sysconfig.EnvUserAgent, "evil) acua/1.0.0 (x")
		ctx, out := newHelloTestContext()
		profile := NewProfile("default")
		profile.Mode = AK
		profile.AccessKeyId = "id"
		profile.AccessKeySecret = "secret"
		profile.RegionId = "cn-hangzhou"
		profile.StsEndpoint = strings.TrimPrefix(boundary.server.URL, "https://")

		DoHello(ctx, &profile)

		assert.NotContains(t, out.String(), "Configure Failed")
		_, _, customer := parseHelloUserAgent(t, boundary.last(t).userAgent)
		assert.Equal(t, "acuc/0.1 (evil%29 acua/1.0.0 %28x)", customer)
	})
}

func TestDoHelloReportsAIConfigAndAgentIntegration(t *testing.T) {
	t.Run("ai config enables mode and contributes custom UA", func(t *testing.T) {
		isolateHelloUA(t)
		boundary := installHelloBoundary(t, http.StatusOK, `{"RequestId":"req-1"}`)
		t.Setenv("ALIBABA_CLOUD_CLI_AI_MODE", "")
		t.Setenv(sysconfig.EnvUserAgent, "team/blue")
		ctx, out := newHelloTestContext()
		require.NoError(t, aimode.Save(GetConfigDir(ctx), &aimode.AiConfig{
			Enabled:   true,
			UserAgent: "ai-team/1",
		}))
		profile := NewProfile("default")
		profile.Mode = AK
		profile.AccessKeyId = "id"
		profile.AccessKeySecret = "secret"
		profile.RegionId = "cn-hangzhou"
		profile.StsEndpoint = strings.TrimPrefix(boundary.server.URL, "https://")

		DoHello(ctx, &profile)

		assert.NotContains(t, out.String(), "Configure Failed")
		legacy, fields, customer := parseHelloUserAgent(t, boundary.last(t).userAgent)
		assert.Contains(t, legacy, "AlibabaCloud-AIMode/enabled")
		assert.Equal(t, "c", fields["as"])
		assert.Equal(t, "acuc/0.1 (team/blue ai-team/1)", customer)
	})

	t.Run("agent detection enables ai mode source a", func(t *testing.T) {
		isolateHelloUA(t)
		boundary := installHelloBoundary(t, http.StatusOK, `{"RequestId":"req-1"}`)
		t.Setenv("ALIBABA_CLOUD_CLI_AI_MODE", "")
		t.Setenv("CURSOR_AGENT", "1")
		ctx, out := newHelloTestContext()
		profile := NewProfile("default")
		profile.Mode = AK
		profile.AccessKeyId = "id"
		profile.AccessKeySecret = "secret"
		profile.RegionId = "cn-hangzhou"
		profile.StsEndpoint = strings.TrimPrefix(boundary.server.URL, "https://")

		DoHello(ctx, &profile)

		assert.NotContains(t, out.String(), "Configure Failed")
		legacy, fields, customer := parseHelloUserAgent(t, boundary.last(t).userAgent)
		assert.Contains(t, legacy, "Agent/cursor")
		assert.Contains(t, legacy, "AlibabaCloud-AIMode/enabled")
		assert.Equal(t, "c", fields["a"])
		assert.Equal(t, "a", fields["as"])
		assert.Empty(t, customer)
	})
}

func TestDoHelloReportsMCPSource(t *testing.T) {
	for _, tc := range []struct {
		name, value, want string
	}{
		{"official mcp call", "y", "y"},
		{"uppercase is not confirmed", "Y", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolateHelloUA(t)
			boundary := installHelloBoundary(t, http.StatusOK, `{"RequestId":"req-1"}`)
			t.Setenv("ALIBABA_CLOUD_INNER_MCP_CALL", tc.value)
			ctx, out := newHelloTestContext()
			profile := NewProfile("default")
			profile.Mode = AK
			profile.AccessKeyId = "id"
			profile.AccessKeySecret = "secret"
			profile.RegionId = "cn-hangzhou"
			profile.StsEndpoint = strings.TrimPrefix(boundary.server.URL, "https://")

			DoHello(ctx, &profile)

			assert.NotContains(t, out.String(), "Configure Failed")
			_, fields, _ := parseHelloUserAgent(t, boundary.last(t).userAgent)
			if tc.want == "" {
				assert.NotContains(t, fields, "amcp")
			} else {
				assert.Equal(t, tc.want, fields["amcp"])
			}
		})
	}
}

func TestDoHelloFailureStillReportsConfigureFailedWithUnifiedUA(t *testing.T) {
	isolateHelloUA(t)
	boundary := installHelloBoundary(t, http.StatusForbidden, `{"Code":"InvalidAccessKeyId.NotFound","Message":"bad"}`)
	ctx, out := newHelloTestContext()
	profile := NewProfile("default")
	profile.Mode = AK
	profile.AccessKeyId = "id"
	profile.AccessKeySecret = "secret"
	profile.RegionId = "cn-hangzhou"
	profile.StsEndpoint = strings.TrimPrefix(boundary.server.URL, "https://")

	DoHello(ctx, &profile)

	assert.Contains(t, out.String(), "Configure Failed please configure again")
	req := boundary.last(t)
	_, fields, _ := parseHelloUserAgent(t, req.userAgent)
	assert.Equal(t, "i", fields["r"])
	assert.Equal(t, "p", fields["ep"])
	assert.Equal(t, "c,a", fields["cp"])
}

func TestDoHelloBearerTokenSendsNoRequest(t *testing.T) {
	isolateHelloUA(t)
	boundary := installHelloBoundary(t, http.StatusOK, `{"RequestId":"req-1"}`)
	ctx, out := newHelloTestContext()
	profile := &Profile{
		Mode:             BearerToken,
		BearerTokenValue: "token",
		RegionId:         "cn-hangzhou",
	}

	DoHello(ctx, profile)

	assert.Contains(t, out.String(), "Configure Done!!!")
	assert.NotContains(t, out.String(), "Configure Failed")
	boundary.mu.Lock()
	defer boundary.mu.Unlock()
	assert.Empty(t, boundary.requests)
}
