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

package mcpproxy

import (
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/aliyun/aliyun-cli/v3/i18n"
	"github.com/aliyun/aliyun-cli/v3/uahost"
)

func NewMCPProxyCommand() *cli.Command {
	cmd := &cli.Command{
		Name:  "mcp-proxy",
		Short: i18n.T("Start MCP server proxy", "启动 MCP 服务器代理"),
		Long: i18n.T(
			"Start a local proxy server for Aliyun API MCP Servers. "+
				"The proxy handles OAuth authentication automatically. Use --skip-mcp-oauth to authenticate with CLI credentials, "+
				"allowing MCP clients to connect without managing credentials.",
			"启动阿里云 API MCP Server 的本地代理服务。"+
				"代理默认自动处理 OAuth 认证，也可通过 --skip-mcp-oauth 使用 CLI 凭据认证，"+
				"允许 MCP 客户端无需管理凭证即可连接。",
		),
		Usage:  "mcp-proxy [--port PORT] [--host HOST] [--region-type REGION_TYPE] [--upstream-url URL] [--oauth-app-name NAME] [--skip-mcp-oauth]",
		Sample: "aliyun utils mcp-proxy --region-type CN --port 8088",
		Run: func(ctx *cli.Context, args []string) error {
			return runMCPProxy(ctx)
		},
	}

	cmd.Flags().Add(&cli.Flag{
		Name:         "port",
		DefaultValue: "8088",
		Short: i18n.T(
			"Proxy server port",
			"代理服务器端口",
		),
	})

	cmd.Flags().Add(&cli.Flag{
		Name:         "host",
		DefaultValue: "127.0.0.1",
		Short: i18n.T(
			"Proxy server host (use 0.0.0.0 to listen on all interfaces)",
			"代理服务器地址 (使用 0.0.0.0 监听所有网络接口)",
		),
	})

	cmd.Flags().Add(&cli.Flag{
		Name:         "region-type",
		DefaultValue: "CN",
		Short: i18n.T(
			"Region type: CN or INTL",
			"地域类型: CN 或 INTL",
		),
	})

	cmd.Flags().Add(&cli.Flag{
		Name:         "skip-mcp-oauth",
		DefaultValue: "false",
		Short: i18n.T(
			"Skip MCP OAuth and authenticate with CLI credentials (true or false; default: false)",
			"跳过 MCP OAuth，使用 CLI 凭据认证（true 或 false，默认 false）",
		),
	})

	cmd.Flags().Add(&cli.Flag{
		Name: "no-browser",
		Short: i18n.T(
			"Disable automatic browser opening. Use manual code input mode instead",
			"使用手动输入授权码模式，不自动打开浏览器",
		),
	})

	cmd.Flags().Add(&cli.Flag{
		Name:         "scope",
		DefaultValue: "/acs/mcp-server",
		Short: i18n.T(
			"OAuth predefined scope (default: /acs/mcp-server)",
			"OAuth 预定义权限范围（默认: /acs/mcp-server）",
		),
	})

	cmd.Flags().Add(&cli.Flag{
		Name: "upstream-url",
		Short: i18n.T(
			"Custom upstream MCP server URL (overrides EndpointMap configuration)",
			"自定义上游 MCP 服务器地址（覆盖 EndpointMap 配置）",
		),
	})

	cmd.Flags().Add(&cli.Flag{
		Name: "oauth-app-name",
		Short: i18n.T(
			"Use existing OAuth application by name (for users without create permission)",
			"使用已存在的 OAuth 应用名称（适用于没有创建权限的用户）",
		),
	})

	cmd.Flags().Add(&cli.Flag{
		Name: "allowed-servers",
		Short: i18n.T(
			"Comma-separated list of allowed MCP server names, IDs, or path prefixes (e.g., 'server1,server2' or '/mcp/server1,/mcp/server2'). If not specified, all servers are allowed.",
			"允许访问的 MCP 服务器列表，用逗号分隔（可以是服务器名称、ID 或路径前缀，如 'server1,server2' 或 '/mcp/server1,/mcp/server2'）。如果不指定，则允许访问所有服务器。",
		),
	})

	cmd.Flags().Add(&cli.Flag{
		Name: "blocked-servers",
		Short: i18n.T(
			"Comma-separated list of blocked MCP server names, IDs, or path prefixes (e.g., 'server1,server2' or '/mcp/server1,/mcp/server2'). Blacklist takes precedence over whitelist.",
			"禁止访问的 MCP 服务器列表，用逗号分隔（可以是服务器名称、ID 或路径前缀，如 'server1,server2' 或 '/mcp/server1,/mcp/server2'）。黑名单优先级高于白名单。",
		),
	})

	return cmd
}

// ProxyConfig 封装了启动 MCP Proxy 所需的所有配置参数
type StartProxyConfig struct {
	McpProfile  *McpProfile
	RegionType  RegionType
	Host        string
	Port        int
	NoBrowser   bool
	Scope       string
	UpstreamURL string
}

func runMCPProxy(ctx *cli.Context) error {
	portStr := ctx.Flags().Get("port").GetStringOrDefault("8088")
	host := ctx.Flags().Get("host").GetStringOrDefault("127.0.0.1")
	regionStr := ctx.Flags().Get("region-type").GetStringOrDefault("CN")
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return fmt.Errorf("invalid port: %s", portStr)
	}
	var regionType RegionType
	switch regionStr {
	case "CN":
		regionType = RegionCN
	case "INTL":
		regionType = RegionINTL
	default:
		return fmt.Errorf("invalid region type: %s, must be CN or INTL", regionStr)
	}

	noBrowser := ctx.Flags().Get("no-browser").IsAssigned()
	scope := ctx.Flags().Get("scope").GetStringOrDefault("/acs/mcp-server")
	upstreamURL := ctx.Flags().Get("upstream-url").GetStringOrDefault("")
	oauthAppName := ctx.Flags().Get("oauth-app-name").GetStringOrDefault("")
	allowedServersStr := ctx.Flags().Get("allowed-servers").GetStringOrDefault("")
	blockedServersStr := ctx.Flags().Get("blocked-servers").GetStringOrDefault("")

	var allowedServers []string
	if allowedServersStr != "" {
		parts := strings.Split(allowedServersStr, ",")
		for _, part := range parts {
			trimmed := strings.TrimSpace(part)
			if trimmed != "" {
				allowedServers = append(allowedServers, trimmed)
			}
		}
	}

	var blockedServers []string
	if blockedServersStr != "" {
		parts := strings.Split(blockedServersStr, ",")
		for _, part := range parts {
			trimmed := strings.TrimSpace(part)
			if trimmed != "" {
				blockedServers = append(blockedServers, trimmed)
			}
		}
	}

	proxyConfig := ProxyConfig{
		Ctx:             ctx,
		Host:            host,
		Port:            port,
		RegionType:      regionType,
		Scope:           scope,
		AutoOpenBrowser: !noBrowser,
		UpstreamBaseURL: upstreamURL,
		OAuthAppName:    oauthAppName,
		AllowedServers:  allowedServers,
		BlockedServers:  blockedServers,
	}

	if err := configureMCPAuthentication(ctx, &proxyConfig); err != nil {
		return err
	}
	return startMCPProxy(ctx, proxyConfig)
}

// AuthenticationError carries the message and recovery guidance for MCP credential failures.
type AuthenticationError struct {
	Message string
	Action  string
	Hint    string
}

func (e *AuthenticationError) Error() string { return e.Message }

func newMCPAuthenticationError(message, action, hint string) error {
	return &AuthenticationError{
		Message: message,
		Action:  action,
		Hint:    hint,
	}
}

func configureMCPAuthentication(ctx *cli.Context, proxyConfig *ProxyConfig) error {
	skipMCPOAuth := false
	if value, assigned := ctx.Flags().Get("skip-mcp-oauth").GetValue(); assigned {
		skipMCPOAuth = true
		if value != "" {
			var err error
			skipMCPOAuth, err = strconv.ParseBool(value)
			if err != nil {
				return newMCPAuthenticationError("--skip-mcp-oauth must be true or false", "inspect_command_help",
					"Pass --skip-mcp-oauth without a value, or set it to true or false. Use `aliyun utils mcp-proxy --help` to inspect the command options.")
			}
		}
	}
	if skipMCPOAuth {
		if ctx.Flags().Get("oauth-app-name").IsAssigned() || ctx.Flags().Get("scope").IsAssigned() {
			return newMCPAuthenticationError("--oauth-app-name and --scope apply to MCP OAuth; omit --skip-mcp-oauth to use that flow", "fix_option_combination",
				"Remove --oauth-app-name and --scope when using --skip-mcp-oauth, or omit --skip-mcp-oauth to use MCP OAuth.")
		}
		profile, err := config.LoadProfileWithContext(ctx)
		if err != nil {
			return newMCPAuthenticationError("profile configuration failed", "check_configuration",
				"Check that the selected profile exists and its configuration is valid. Use `aliyun configure list` to inspect profiles, then configure the profile before retrying.")
		}
		if err := validateMCPProfileMode(profile.Mode); err != nil {
			return newMCPAuthenticationError(err.Error(), "check_configuration",
				"Select a profile that provides AK or STS credentials with --profile. BearerToken and Anonymous are not supported with --skip-mcp-oauth. Use `aliyun configure list` to inspect profiles.")
		}
		log.Printf("MCP auth: skip_mcp_oauth=true, profile=%q, profile_mode=%q; using AK/STS credentials", profile.Name, profile.Mode)
		source, credentialPath := newCLICredentialSourceWithPath(ctx)
		proxyConfig.CredentialAuth = newCredentialAuth(source, proxyConfig.RegionType)
		proxyConfig.CredentialAuth.userAgent = func() string {
			return uahost.BuildFull(ctx, &profile, uahost.Options{
				Route:          uahost.RouteDedicated,
				EndpointSource: "l",
				Features:       uahost.Features(ctx),
				// Report the chain the credential source materialized for this
				// call, not the startup profile's config-derived one.
				CredentialPath: credentialPath(),
			})
		}
		if _, err := proxyConfig.CredentialAuth.GetToken(); err != nil {
			return newMCPAuthenticationError(fmt.Sprintf("failed to authenticate MCP with CLI credentials: %s", err), "check_mcp_authentication",
				"Verify the selected profile's AK/STS credentials, the AliyunOpenAPIMCPServerStaticCredentialAccess permission, and the account's MCP static-credential pre-check, then retry.")
		}
		return nil
	}
	log.Print("MCP auth: skip_mcp_oauth=false; using MCP OAuth")
	mcpProfile, err := getOrCreateMCPProfile(ctx, *proxyConfig)
	if err != nil {
		return err
	}
	proxyConfig.McpProfile = mcpProfile
	return nil
}

func startMCPProxy(ctx *cli.Context, config ProxyConfig) error {
	servers, err := ListMCPServers(ctx, config.RegionType)
	if err != nil {
		return fmt.Errorf("failed to list MCP servers: %w", err)
	}

	if len(servers) == 0 {
		return fmt.Errorf("no MCP servers found")
	}

	config.CallbackManager = NewOAuthCallbackManager()
	config.ExistMcpServers = servers

	proxy := NewMCPProxy(config)
	var fatalErrCh <-chan error
	if proxy.TokenRefresher != nil {
		go proxy.TokenRefresher.Start()
		fatalErrCh = proxy.TokenRefresher.fatalErrCh
	}

	printProxyInfo(ctx, proxy)

	// 设置信号处理，捕获 Ctrl+C (SIGINT) 和 SIGTERM
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	// 在 goroutine 中启动服务器
	serverErrChan := make(chan error, 1)
	go func() {
		if err := proxy.Start(); err != nil {
			serverErrChan <- err
		}
	}()

	// 等待信号、服务器错误或致命错误
	select {
	case sig := <-sigChan:
		cli.Printf(ctx.Stdout(), "\nReceived signal: %v, shutting down gracefully...\n", sig)
		if proxy.TokenRefresher != nil {
			proxy.TokenRefresher.Stop()
		}
		if err := proxy.Stop(); err != nil {
			// 如果是超时错误，记录日志但不返回错误，因为服务器已经关闭
			cli.Printf(ctx.Stderr(), "Warning: %v\n", err)
		}
		cli.Println(ctx.Stdout(), "MCP Proxy stopped successfully")
		return nil
	case err := <-serverErrChan:
		return err
	case fatalErr := <-fatalErrCh:
		cli.Printf(ctx.Stderr(), "\nFatal error: %v\n", fatalErr)
		cli.Printf(ctx.Stdout(), "Shutting down gracefully...\n")
		if proxy.TokenRefresher != nil {
			proxy.TokenRefresher.Stop()
		}
		if err := proxy.Stop(); err != nil {
			cli.Printf(ctx.Stderr(), "Warning: %v\n", err)
		}
		return fatalErr
	}
}

func printProxyInfo(ctx *cli.Context, proxy *MCPProxy) {
	cli.Printf(ctx.Stdout(), "\nMCP Proxy Server Started\nListen: %s:%d\nRegion: %s\n",
		proxy.Host, proxy.Port, proxy.RegionType)

	hasAccessControl := len(proxy.BlockedServers) > 0 || len(proxy.AllowedServers) > 0
	if hasAccessControl {
		cli.Println(ctx.Stdout(), "\nAccess Control:")
		if len(proxy.BlockedServers) > 0 {
			cli.Printf(ctx.Stdout(), "  Blacklist (blocked servers):\n")
			for _, blocked := range proxy.BlockedServers {
				cli.Printf(ctx.Stdout(), "    - %s\n", blocked)
			}
		}
		if len(proxy.AllowedServers) > 0 {
			cli.Printf(ctx.Stdout(), "  Whitelist (allowed servers):\n")
			for _, allowed := range proxy.AllowedServers {
				cli.Printf(ctx.Stdout(), "    - %s\n", allowed)
			}
		}
		if len(proxy.BlockedServers) == 0 && len(proxy.AllowedServers) == 0 {
			cli.Println(ctx.Stdout(), "  All servers are allowed")
		}
	} else {
		cli.Println(ctx.Stdout(), "\nAccess Control: All servers are allowed")
	}

	cli.Println(ctx.Stdout(), "\nAvailable Servers:")
	for _, server := range proxy.ExistMcpServers {
		isBlocked := proxy.isServerBlocked(server)

		status := ""
		if isBlocked {
			status = " (blocked)"
		} else if len(proxy.AllowedServers) > 0 {
			// 只有在没有被阻止的情况下才检查白名单
			isAllowed := proxy.isServerAllowed(server)
			if !isAllowed {
				status = " (not in whitelist)"
			}
		}

		cli.Printf(ctx.Stdout(), "  - %s%s\n", server.Name, status)
		if server.Urls.MCP != "" {
			if upstreamURL, err := url.Parse(server.Urls.MCP); err == nil {
				cli.Printf(ctx.Stdout(), "    MCP: http://%s:%d%s\n", proxy.Host, proxy.Port, upstreamURL.Path)
			}
		}
		if server.Urls.SSE != "" {
			if upstreamURL, err := url.Parse(server.Urls.SSE); err == nil {
				cli.Printf(ctx.Stdout(), "    SSE: http://%s:%d%s\n", proxy.Host, proxy.Port, upstreamURL.Path)
			}
		}
	}

	cli.Println(ctx.Stdout(), "\nPress Ctrl+C to stop")
}

func GetContentFromApiResponse(response map[string]any) ([]byte, error) {
	responseBody := response["body"]
	if responseBody == nil {
		return nil, fmt.Errorf("response body is nil")
	}
	switch v := responseBody.(type) {
	case string:
		return []byte(v), nil
	case map[string]any, []any:
		jsonData, _ := json.Marshal(v)
		return jsonData, nil
	case []byte:
		return v, nil
	default:
		return []byte(fmt.Sprintf("%v", v)), nil
	}
}
