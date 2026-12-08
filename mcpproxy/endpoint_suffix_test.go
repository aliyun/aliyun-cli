package mcpproxy

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-openapi-runtime/endpoint"
	"github.com/stretchr/testify/require"
)

func TestMCPUpstreamEndpointSuffix(t *testing.T) {
	t.Setenv(endpoint.EnvSuffix, "aliyuncs.alibaba")
	proxy := &MCPProxy{RegionType: RegionCN}
	r := httptest.NewRequest("POST", "/mcp/service?next=a%2Bb", nil)
	upstream, err := proxy.buildUpstreamRequest(r, "token")
	require.NoError(t, err)
	require.Equal(t, "openapi-mcp.cn-hangzhou.aliyuncs.alibaba", upstream.URL.Host)
	require.Equal(t, "next=a%2Bb", upstream.URL.RawQuery)
	require.Equal(t, "/mcp/service", upstream.URL.Path)
	t.Setenv(endpoint.EnvSuffix, "a/b")
	_, err = proxy.buildUpstreamRequest(r, "token")
	require.ErrorContains(t, err, endpoint.EnvSuffix)
	_, _, err = (&credentialAuth{}).exchange(time.Now())
	require.ErrorContains(t, err, endpoint.EnvSuffix)
	require.ErrorContains(t, OpenBrowser("https://signin.aliyuncs.com/"), endpoint.EnvSuffix)
}

func TestMCPUpstreamRequestsShareOneBlock(t *testing.T) {
	proxy := &MCPProxy{RegionType: RegionCN}
	r := httptest.NewRequest("POST", "/mcp/service", nil)
	r.Header.Set("User-Agent", "edge/1")

	first, err := proxy.buildUpstreamRequest(r, "token")
	require.NoError(t, err)
	second, err := proxy.buildUpstreamRequest(r, "token")
	require.NoError(t, err)

	firstUA := first.Header.Get("User-Agent")
	secondUA := second.Header.Get("User-Agent")
	require.Equal(t, firstUA, secondUA)
	require.NotContains(t, firstUA, "invid=")
	require.NotContains(t, firstUA, "mcid=")
	require.Equal(t, 1, strings.Count(firstUA, "acua/1.0.0 ("))
	require.Contains(t, firstUA, "acuc/0.1 (edge/1)")
	require.Contains(t, firstUA, "r=d")
	// Native HTTP forwarding does not use the SDK, so the binary's SDK
	// identity must not be reported for this request.
	require.NotContains(t, firstUA, ";d=")
	require.NotContains(t, firstUA, ";sg=")
	require.NotContains(t, firstUA, ";pv=")
}

func TestMCPUpstreamMCPCallMarker(t *testing.T) {
	proxy := &MCPProxy{RegionType: RegionCN}
	r := httptest.NewRequest("POST", "/mcp/service", strings.NewReader(`{"jsonrpc":"2.0","id":"call-1"}`))

	// The inbound JSON-RPC id and the legacy call-id variable are not proof of
	// an official origin, so neither may add or change UA fields.
	t.Setenv("ALIBABA_CLOUD_INNER_MCP_CALL_ID", "legacy-id")
	plain, err := proxy.buildUpstreamRequest(r, "token")
	require.NoError(t, err)
	ua := plain.Header.Get("User-Agent")
	require.NotContains(t, ua, ";amcp=")
	require.NotContains(t, ua, "legacy-id")
	require.NotContains(t, ua, "mcid=")

	t.Setenv("ALIBABA_CLOUD_INNER_MCP_CALL", "y")
	official, err := proxy.buildUpstreamRequest(r, "token")
	require.NoError(t, err)
	require.Contains(t, official.Header.Get("User-Agent"), ";amcp=y")

	t.Setenv("ALIBABA_CLOUD_INNER_MCP_CALL", "Y")
	typo, err := proxy.buildUpstreamRequest(r, "token")
	require.NoError(t, err)
	require.NotContains(t, typo.Header.Get("User-Agent"), ";amcp=")
}

func TestMCPProxyForwardUsesStartupContext(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_CLI_AI_MODE", "false")
	t.Setenv("ALIBABA_CLOUD_INNER_MCP_CALL", "y")
	ctx := cli.NewCommandContext(io.Discard, io.Discard)
	userAgent := &cli.Flag{Name: "user-agent", AssignedMode: cli.AssignedOnce}
	ctx.Flags().Add(userAgent)
	userAgent.SetValue("my-host-flag")
	userAgent.SetAssigned(true)

	proxy := &MCPProxy{RegionType: RegionCN, ctx: ctx}
	r := httptest.NewRequest("POST", "/mcp/service", nil)
	upstream, err := proxy.buildUpstreamRequest(r, "token")
	require.NoError(t, err)
	ua := upstream.Header.Get("User-Agent")
	require.Contains(t, ua, "Aliyun-CLI/", ua)
	require.Contains(t, ua, "acuc/0.1 (my-host-flag)", ua)
	require.Contains(t, ua, ";amcp=y")
	require.NotContains(t, ua, "mcid=")
	require.NotContains(t, ua, "as=a")
	require.Equal(t, 1, strings.Count(ua, "acua/1.0.0 ("))
}
