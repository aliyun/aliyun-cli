package mcpproxy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	openapiClient "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	openapiutil "github.com/alibabacloud-go/darabonba-openapi/v2/utils"
	"github.com/alibabacloud-go/tea/dara"
	"github.com/alibabacloud-go/tea/tea"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/aliyun/aliyun-cli/v3/uahost"
	"github.com/aliyun/aliyun-cli/v3/util"
	"github.com/aliyun/aliyun-openapi-runtime/endpoint"
)

type MCPInfoUrls struct {
	SSE string `json:"sse"`
	MCP string `json:"mcp"`
}

type MCPServerInfo struct {
	Id         string      `json:"id"`
	Name       string      `json:"name"`
	SourceType string      `json:"sourceType"`
	Product    string      `json:"product"`
	Urls       MCPInfoUrls `json:"urls"`
}

type ListMCPServersResponse struct {
	ApiMcpServers []MCPServerInfo `json:"apiMcpServers"`
}

func ListMCPServers(ctx *cli.Context, regionType RegionType) ([]MCPServerInfo, error) {
	profile, err := config.LoadProfileWithContext(ctx)
	if err != nil {
		return nil, err
	}
	opts := mcpProxyEndpointOptions(ctx)
	opts.LegacyProduct = "aliyun-cli-mcp-proxy"
	client, err := newOpenAPIClient(ctx, &profile, EndpointMap[regionType].MCP, opts)
	if err != nil {
		return nil, err
	}
	params := &openapiClient.Params{
		Action:      tea.String("ListApiMcpServers"),
		Version:     tea.String("2024-11-30"),
		Protocol:    tea.String("HTTPS"),
		Method:      tea.String("GET"),
		AuthType:    tea.String("AK"),
		Style:       tea.String("ROA"),
		Pathname:    tea.String("/apimcpservers"),
		ReqBodyType: tea.String("json"),
		BodyType:    tea.String("json"),
	}
	runtime := &dara.RuntimeOptions{}
	request := &openapiutil.OpenApiRequest{}
	response, err := client.CallApi(params, request, runtime)
	if err != nil {
		return nil, err
	}
	bodyBytes, err := GetContentFromApiResponse(response)
	if err != nil {
		return nil, fmt.Errorf("failed to get content from api response: %w", err)
	}
	var responseList ListMCPServersResponse
	if err := json.Unmarshal(bodyBytes, &responseList); err != nil {
		return nil, err
	}
	return responseList.ApiMcpServers, nil
}

type RuntimeStats struct {
	StartTime time.Time

	TotalRequests   int64
	SuccessRequests int64
	ErrorRequests   int64
	ActiveRequests  int64

	TokenRefreshes      int64
	TokenRefreshErrors  int64
	LastTokenRefresh    int64
	HealthCheckCounter  int64 // 用于定期输出健康检查日志
	LastHealthCheckTime int64

	// 启动时的内存状态
	InitialMemStats runtime.MemStats
}

type ProxyConfig struct {
	// Ctx carries the startup command options (AI-mode overrides, --user-agent)
	// so per-request upstream User-Agent blocks describe this process.
	Ctx             *cli.Context
	Host            string
	Port            int
	RegionType      RegionType
	Scope           string
	McpProfile      *McpProfile
	CredentialAuth  *credentialAuth
	ExistMcpServers []MCPServerInfo
	CallbackManager *OAuthCallbackManager
	AutoOpenBrowser bool
	UpstreamBaseURL string   // 用户自定义的上游服务器地址，如果为空则使用 EndpointMap 配置
	OAuthAppName    string   // 用户自定义的 OAuth 应用名称，如果为空则使用默认的 OAuth 应用
	AllowedServers  []string // 允许访问的服务器列表（服务器名称、ID 或路径前缀），如果为空则允许所有服务器
	BlockedServers  []string // 禁止访问的服务器列表（服务器名称、ID 或路径前缀），黑名单优先级高于白名单
}

type MCPProxy struct {
	Host            string
	Port            int
	RegionType      RegionType
	Server          *http.Server // 只会在 Start() 中赋值一次，如果程序改变执行流，则需要加锁保护
	ExistMcpServers []MCPServerInfo
	TokenRefresher  *TokenRefresher
	CredentialAuth  *credentialAuth
	stopCh          chan struct{}
	stats           *RuntimeStats
	UpstreamBaseURL string              // 用户自定义的上游服务器地址，如果为空则使用 EndpointMap 配置
	AllowedServers  []string            // 允许访问的服务器列表（服务器名称、ID 或路径前缀），如果为空则允许所有服务器
	BlockedServers  []string            // 禁止访问的服务器列表（服务器名称、ID 或路径前缀），黑名单优先级高于白名单
	serverPaths     map[string][]string // 服务器名称/ID -> 路径列表的映射，启动时构建，避免重复解析
	upstreamClient  *http.Client        // no overall timeout: SSE streams remain open after response headers arrive
	ctx             *cli.Context        // startup command options for per-request User-Agent blocks
}

const (
	MaxSaveFailures               = 3
	CheckInterval                 = 30 * time.Second
	AccessTokenRefreshWindow      = 7 * time.Minute  // Access token 提前刷新窗口
	RefreshTokenRefreshWindow     = 13 * time.Minute // Refresh token 提前重新授权窗口
	WaitForRefreshTimeout         = 5 * time.Second
	WaitForReauthorizationTimeout = 120 * time.Second
	mcpReadHeaderTimeout          = 10 * time.Second
	mcpReadTimeout                = 2 * time.Minute
	mcpIdleTimeout                = 2 * time.Minute
	mcpUpstreamHeaderTimeout      = 2 * time.Minute
	mcpMaxRequestBodyBytes        = 64 << 20
)

type TokenInfo struct {
	Token     string
	ExpiresAt int64
}

type TokenRefresher struct {
	profile         *McpProfile
	host            string // 代理主机
	port            int    // 代理端口
	regionType      RegionType
	scope           string // OAuth scope
	callbackManager *OAuthCallbackManager
	mu              sync.RWMutex // 保护刷新操作的读写锁
	refreshing      bool         // 标记是否正在刷新，防止重复刷新
	reauthorizing   bool         // 标记是否正在重新授权，防止重复重新授权
	autoOpenBrowser bool         // 是否自动打开浏览器（false 表示手动输入 code 模式）
	stopCh          chan struct{}
	tokenCh         chan TokenInfo // 用于传递 token 的 channel
	ticker          *time.Ticker
	fatalErrCh      chan error    // 用于通知致命错误的 channel
	stats           *RuntimeStats // 运行时统计信息（用于更新 token 刷新统计）
}

func NewMCPProxy(config ProxyConfig) *MCPProxy {
	stats := &RuntimeStats{
		StartTime: time.Now(),
	}
	// 记录启动时的内存状态
	runtime.ReadMemStats(&stats.InitialMemStats)

	serverPaths := make(map[string][]string)
	for _, server := range config.ExistMcpServers {
		var paths []string
		if server.Urls.MCP != "" {
			if upstreamURL, err := url.Parse(server.Urls.MCP); err == nil {
				paths = append(paths, upstreamURL.Path)
			}
		}
		if server.Urls.SSE != "" {
			if upstreamURL, err := url.Parse(server.Urls.SSE); err == nil {
				paths = append(paths, upstreamURL.Path)
			}
		}
		if len(paths) > 0 {
			serverPaths[server.Name] = paths
			serverPaths[server.Id] = paths
		}
	}

	proxy := &MCPProxy{
		Host:            config.Host,
		Port:            config.Port,
		RegionType:      config.RegionType,
		ExistMcpServers: config.ExistMcpServers,
		CredentialAuth:  config.CredentialAuth,
		stopCh:          make(chan struct{}),
		stats:           stats,
		UpstreamBaseURL: config.UpstreamBaseURL,
		AllowedServers:  config.AllowedServers,
		BlockedServers:  config.BlockedServers,
		serverPaths:     serverPaths,
		upstreamClient:  newMCPUpstreamHTTPClient(),
		ctx:             config.Ctx,
	}
	if config.CredentialAuth == nil {
		proxy.TokenRefresher = &TokenRefresher{
			profile:         config.McpProfile,
			regionType:      config.RegionType,
			callbackManager: config.CallbackManager,
			host:            config.Host,
			port:            config.Port,
			scope:           config.Scope,
			autoOpenBrowser: config.AutoOpenBrowser,
			stopCh:          make(chan struct{}),
			tokenCh:         make(chan TokenInfo, 1), // 带缓冲的 channel，存储最新的 token
			fatalErrCh:      make(chan error, 1),
			stats:           stats,
		}
	}
	return proxy
}

func newMCPUpstreamHTTPClient() *http.Client {
	defaultTransport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		// Respect a process-wide custom transport. It may provide its own timeout
		// policy and cannot be cloned as an *http.Transport.
		return &http.Client{Transport: http.DefaultTransport}
	}
	transport := defaultTransport.Clone()
	transport.ResponseHeaderTimeout = mcpUpstreamHeaderTimeout
	return &http.Client{Transport: transport}
}

func (p *MCPProxy) newHTTPServer(handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              fmt.Sprintf("%s:%d", p.Host, p.Port),
		Handler:           handler,
		ReadHeaderTimeout: mcpReadHeaderTimeout,
		ReadTimeout:       mcpReadTimeout,
		IdleTimeout:       mcpIdleTimeout,
	}
}

func readMCPRequestBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, error) {
	if r.Body == nil {
		return nil, nil
	}
	if r.ContentLength > limit {
		_ = r.Body.Close()
		return nil, &http.MaxBytesError{Limit: limit}
	}

	body := http.MaxBytesReader(w, r.Body, limit)
	defer body.Close()
	return io.ReadAll(body)
}

func (p *MCPProxy) Start() error {
	mux := http.NewServeMux()
	if p.TokenRefresher != nil {
		mux.HandleFunc("/callback", p.handleOAuthCallback)
	}
	mux.HandleFunc("/health", p.handleHealth)
	mux.HandleFunc("/", p.ServeMCPProxyRequest)

	p.Server = p.newHTTPServer(mux)

	log.Printf("MCP Proxy starting on %s:%d\n", p.Host, p.Port)

	if err := p.Server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return fmt.Errorf("proxy server failed: %w", err)
	}

	return nil
}

func (p *MCPProxy) Stop() error {
	close(p.stopCh)

	if p.Server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := p.Server.Shutdown(ctx); err != nil {
			// 如果优雅关闭超时，强制关闭
			if err == context.DeadlineExceeded {
				log.Println("Graceful shutdown timeout, forcing close...")
				return p.Server.Close()
			}
			return err
		}
	}

	return nil
}

func (p *MCPProxy) handleOAuthCallback(w http.ResponseWriter, r *http.Request) {
	if p.TokenRefresher == nil {
		http.NotFound(w, r)
		return
	}
	showCode := !p.TokenRefresher.autoOpenBrowser
	handleOAuthCallbackRequest(w, r, p.TokenRefresher.callbackManager.HandleCallback, showCode)
}

func (p *MCPProxy) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	// 检查基本健康状态
	now := time.Now()
	health := map[string]any{
		"status":         "healthy",
		"timestamp":      now.Unix(),
		"timestamp_iso":  now.Format(time.RFC3339),
		"uptime":         time.Since(p.stats.StartTime).String(),
		"uptime_seconds": time.Since(p.stats.StartTime).Seconds(),
	}

	if p.CredentialAuth != nil {
		health["auth_type"] = "credentials"
		expiresAt, failed := p.CredentialAuth.Snapshot()
		switch {
		case failed || expiresAt.IsZero():
			health["status"] = "degraded"
			health["token_status"] = "unavailable"
		case !expiresAt.After(now):
			health["status"] = "degraded"
			health["token_status"] = "expired"
		default:
			health["token_status"] = "valid"
			health["token_expires_in"] = int64(expiresAt.Sub(now).Seconds())
		}
	} else {
		health["auth_type"] = "oauth"
		p.TokenRefresher.mu.RLock()
		currentTime := util.GetCurrentUnixTime()
		tokenExpired := p.TokenRefresher.profile.MCPOAuthAccessTokenExpire <= currentTime
		tokenExpiresIn := p.TokenRefresher.profile.MCPOAuthAccessTokenExpire - currentTime
		refreshTokenExpired := p.TokenRefresher.profile.MCPOAuthRefreshTokenExpire <= currentTime
		refreshTokenExpiresIn := p.TokenRefresher.profile.MCPOAuthRefreshTokenExpire - currentTime
		p.TokenRefresher.mu.RUnlock()

		if tokenExpired {
			health["status"] = "degraded"
			health["token_status"] = "expired"
		} else {
			health["token_status"] = "valid"
			health["token_expires_in"] = tokenExpiresIn
			health["token_expires_inh"] = time.Duration(tokenExpiresIn * int64(time.Second)).String()
		}

		if refreshTokenExpired {
			health["status"] = "degraded"
			health["refresh_token_status"] = "expired"
		} else {
			health["refresh_token_status"] = "valid"
			health["refresh_token_expires_in"] = refreshTokenExpiresIn
			health["refresh_token_expires_inh"] = time.Duration(refreshTokenExpiresIn * int64(time.Second)).String()
		}

	}

	// 检查内存
	var m runtime.MemStats
	runtime.ReadMemStats(&m)

	// 计算从启动到现在的内存增量
	initialMem := p.stats.InitialMemStats
	allocDelta := int64(m.Alloc) - int64(initialMem.Alloc)
	sysDelta := int64(m.Sys) - int64(initialMem.Sys)
	heapAllocDelta := int64(m.HeapAlloc) - int64(initialMem.HeapAlloc)
	heapInuseDelta := int64(m.HeapInuse) - int64(initialMem.HeapInuse)

	health["memory"] = map[string]interface{}{
		"alloc_mb":            m.Alloc / 1024 / 1024,
		"sys_mb":              m.Sys / 1024 / 1024,
		"heap_alloc_mb":       m.HeapAlloc / 1024 / 1024,
		"heap_inuse_mb":       m.HeapInuse / 1024 / 1024,
		"num_gc":              m.NumGC,
		"alloc_delta_mb":      allocDelta / 1024 / 1024,
		"sys_delta_mb":        sysDelta / 1024 / 1024,
		"heap_alloc_delta_mb": heapAllocDelta / 1024 / 1024,
		"heap_inuse_delta_mb": heapInuseDelta / 1024 / 1024,
	}

	// 内存使用超过 500MB 警告
	if m.Alloc > 500*1024*1024 {
		health["status"] = "degraded"
		health["memory_warning"] = "high memory usage"
	}

	health["goroutines"] = runtime.NumGoroutine()

	health["requests"] = map[string]interface{}{
		"total":   atomic.LoadInt64(&p.stats.TotalRequests),
		"success": atomic.LoadInt64(&p.stats.SuccessRequests),
		"error":   atomic.LoadInt64(&p.stats.ErrorRequests),
		"active":  atomic.LoadInt64(&p.stats.ActiveRequests),
	}

	tokenRefreshes := map[string]interface{}{
		"total":  atomic.LoadInt64(&p.stats.TokenRefreshes),
		"errors": atomic.LoadInt64(&p.stats.TokenRefreshErrors),
	}
	lastRefresh := atomic.LoadInt64(&p.stats.LastTokenRefresh)
	if lastRefresh > 0 {
		tokenRefreshes["last_refresh"] = lastRefresh
	}
	health["token_refreshes"] = tokenRefreshes

	statusCode := http.StatusOK
	if health["status"] == "degraded" {
		statusCode = http.StatusServiceUnavailable
	}

	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(health)
}

func (p *MCPProxy) ServeMCPProxyRequest(w http.ResponseWriter, r *http.Request) {
	atomic.AddInt64(&p.stats.TotalRequests, 1)
	atomic.AddInt64(&p.stats.ActiveRequests, 1)
	defer atomic.AddInt64(&p.stats.ActiveRequests, -1)

	// 过滤常见的浏览器请求，直接返回 404，不代理到上游
	path := r.URL.Path
	if path == "/favicon.ico" || path == "/robots.txt" || path == "/apple-touch-icon.png" {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	// 检查是否正在关闭
	select {
	case <-p.stopCh:
		atomic.AddInt64(&p.stats.ErrorRequests, 1)
		http.Error(w, "Server is shutting down", http.StatusServiceUnavailable)
		return
	default:
	}

	// 访问控制检查：优先级 黑名单 > 白名单 > 默认允许
	if len(p.BlockedServers) > 0 {
		if p.isPathBlocked(path) {
			log.Printf("MCP Proxy access denied: path %s is in blocked servers list", path)
			atomic.AddInt64(&p.stats.ErrorRequests, 1)
			http.Error(w, "Access denied: This MCP server is blocked", http.StatusForbidden)
			return
		}
	}
	if len(p.AllowedServers) > 0 {
		if !p.isPathAllowed(path) {
			log.Printf("MCP Proxy access denied: path %s is not in allowed servers list", path)
			atomic.AddInt64(&p.stats.ErrorRequests, 1)
			http.Error(w, "Access denied: This MCP server is not allowed", http.StatusForbidden)
			return
		}
	}

	accessToken, err := p.getMCPAccessToken()
	if err != nil {
		atomic.AddInt64(&p.stats.ErrorRequests, 1)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	log.Printf("MCP Proxy received request method=%s url=%s", r.Method, safeURLForLog(r.URL))

	// 读取并保存请求 Body，以便在需要重试时使用
	var bodyBytes []byte
	if r.Body != nil {
		var err error
		bodyBytes, err = readMCPRequestBody(w, r, mcpMaxRequestBodyBytes)
		if err != nil {
			log.Println("MCP Proxy upstream request body read error", err.Error())
			atomic.AddInt64(&p.stats.ErrorRequests, 1)
			var maxBytesError *http.MaxBytesError
			if errors.As(err, &maxBytesError) {
				http.Error(w, "Request body too large", http.StatusRequestEntityTooLarge)
			} else {
				http.Error(w, "Failed to read request body", http.StatusBadRequest)
			}
			return
		}
		log.Printf("MCP Proxy received request body_bytes=%d", len(bodyBytes))
		r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	} else {
		log.Println("MCP Proxy received request body_bytes=0")
	}

	// One official MCP call may fan out into pagination, polling and retries;
	// the process-level ALIBABA_CLOUD_INNER_MCP_CALL marker (read by uahost)
	// tags every forwarded request of this proxy consistently.
	sendRequest := func(token string) (*http.Response, error) {
		upstreamReq, err := p.buildUpstreamRequest(r, token)
		if err != nil {
			return nil, fmt.Errorf("failed to build upstream request: %w", err)
		}

		log.Printf("MCP Proxy built upstream request method=%s url=%s", upstreamReq.Method, safeURLForLog(upstreamReq.URL))

		if len(bodyBytes) > 0 {
			upstreamReq.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		}

		client := p.upstreamClient
		if client == nil {
			// Preserve compatibility for MCPProxy values constructed directly by
			// callers instead of NewMCPProxy.
			client = newMCPUpstreamHTTPClient()
		}
		resp, err := client.Do(upstreamReq)
		if err != nil {
			return nil, fmt.Errorf("failed to send request: %w", err)
		}
		return resp, nil
	}

	// 第一次发送请求
	resp, err := sendRequest(accessToken)
	if err != nil {
		log.Printf("MCP Proxy sends upstream request error: %s", upstreamErrorReport("initial", err, true))
		atomic.AddInt64(&p.stats.ErrorRequests, 1)
		http.Error(w, upstreamErrorReport("initial", err, false), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	log.Println("MCP Proxy gets mcp server response status code", resp.StatusCode)

	// 如果响应状态码为 401，先尝试刷新 token，然后重试请求
	if resp.StatusCode == http.StatusUnauthorized {
		log.Println("MCP Proxy gets mcp server response status code 401, attempting to refresh token")
		var newAccessToken string
		var refreshErr error
		if p.CredentialAuth != nil {
			newAccessToken, refreshErr = p.CredentialAuth.RefreshToken(accessToken)
		} else {
			p.TokenRefresher.mu.RLock()
			MCPOAuthRefreshTokenExpire := p.TokenRefresher.profile.MCPOAuthRefreshTokenExpire
			currentTime := util.GetCurrentUnixTime()
			p.TokenRefresher.mu.RUnlock()
			if MCPOAuthRefreshTokenExpire > currentTime {
				// refresh token 未过期，尝试刷新 access token
				log.Println("Received 401, attempting to refresh access token using refresh token")
				refreshErr = p.TokenRefresher.refreshAccessToken()
			} else {
				// refresh token 已过期，需要重新授权
				log.Println("Received 401, refresh token expired, reauthorizing")
				refreshErr = p.TokenRefresher.reauthorizeWithProxy()
			}
		}

		if refreshErr != nil {
			message := "Authentication failed; check proxy logs for details"
			if p.CredentialAuth == nil {
				log.Printf("Failed to handle 401: %v", refreshErr)
				message = fmt.Sprintf("Authentication failed: %v", refreshErr)
			} else {
				log.Print("MCP credential refresh failed; check CLI credentials and MCP application authorization")
			}
			atomic.AddInt64(&p.stats.ErrorRequests, 1)
			http.Error(w, message, http.StatusUnauthorized)
			return
		}

		log.Println("Token refreshed/reauthorized successfully, retrying request with new token")

		// 关闭第一次请求的响应
		resp.Body.Close()

		if len(bodyBytes) > 0 {
			r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		}

		if p.CredentialAuth == nil {
			newAccessToken, err = p.getMCPAccessToken()
			if err != nil {
				log.Printf("Failed to get new access token after refresh: %v", err)
				atomic.AddInt64(&p.stats.ErrorRequests, 1)
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
				return
			}
		}

		resp, err = sendRequest(newAccessToken)
		if err != nil {
			log.Printf("MCP Proxy retry request after token refresh error: %s", upstreamErrorReport("retry_after_refresh", err, true))
			atomic.AddInt64(&p.stats.ErrorRequests, 1)
			http.Error(w, upstreamErrorReport("retry_after_refresh", err, false), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()

		log.Println("MCP Proxy retry request after token refresh gets mcp server response status code", resp.StatusCode)

		// 如果重试后还是 401，说明 token 刷新失败或服务器持续拒绝，不再重试
		if resp.StatusCode == http.StatusUnauthorized {
			log.Printf("MCP Proxy retry request still returns 401, authentication failed")
			atomic.AddInt64(&p.stats.ErrorRequests, 1)
			http.Error(w, "Authentication failed after token refresh", http.StatusUnauthorized)
			return
		}
	}

	log.Println("MCP Proxy gets mcp server response content type", resp.Header.Get("Content-Type"))
	contentType := resp.Header.Get("Content-Type")
	if strings.Contains(strings.ToLower(contentType), "text/event-stream") {
		p.handleSSE(w, resp)
		if resp.StatusCode < 400 {
			atomic.AddInt64(&p.stats.SuccessRequests, 1)
		} else {
			atomic.AddInt64(&p.stats.ErrorRequests, 1)
		}
		return
	}

	p.handleHTTP(w, resp)
	if resp.StatusCode < 400 {
		atomic.AddInt64(&p.stats.SuccessRequests, 1)
	} else {
		atomic.AddInt64(&p.stats.ErrorRequests, 1)
	}

}

func (p *MCPProxy) isServerBlocked(server MCPServerInfo) bool {
	// 如果黑名单为空，不阻止任何服务器
	if len(p.BlockedServers) == 0 {
		return false
	}

	paths, exists := p.serverPaths[server.Name]
	if !exists {
		paths, exists = p.serverPaths[server.Id]
	}

	for _, blocked := range p.BlockedServers {
		if strings.HasPrefix(blocked, "/") {
			// 检查服务器的 MCP 或 SSE URL 路径是否匹配
			if exists {
				for _, path := range paths {
					if strings.HasPrefix(path, blocked) {
						return true
					}
				}
			}
			continue
		}

		if server.Name == blocked || server.Id == blocked {
			return true
		}
	}

	return false
}

func (p *MCPProxy) isPathBlocked(requestPath string) bool {
	// 如果黑名单为空，不阻止任何路径
	if len(p.BlockedServers) == 0 {
		return false
	}

	for _, blocked := range p.BlockedServers {
		if strings.HasPrefix(blocked, "/") {
			if strings.HasPrefix(requestPath, blocked) {
				return true
			}
			continue
		}

		if paths, exists := p.serverPaths[blocked]; exists {
			for _, path := range paths {
				if strings.HasPrefix(requestPath, path) {
					return true
				}
			}
		}
	}

	return false
}

func (p *MCPProxy) isServerAllowed(server MCPServerInfo) bool {
	// 如果白名单为空，允许所有服务器
	if len(p.AllowedServers) == 0 {
		return true
	}

	paths, exists := p.serverPaths[server.Name]
	if !exists {
		paths, exists = p.serverPaths[server.Id]
	}

	for _, allowed := range p.AllowedServers {
		if strings.HasPrefix(allowed, "/") {
			// 检查服务器的 MCP 或 SSE URL 路径是否匹配
			if exists {
				for _, path := range paths {
					if strings.HasPrefix(path, allowed) {
						return true
					}
				}
			}
			continue
		}

		if server.Name == allowed || server.Id == allowed {
			return true
		}
	}

	return false
}

func (p *MCPProxy) isPathAllowed(requestPath string) bool {
	// 如果白名单为空，允许所有路径
	if len(p.AllowedServers) == 0 {
		return true
	}

	for _, allowed := range p.AllowedServers {
		if strings.HasPrefix(allowed, "/") {
			if strings.HasPrefix(requestPath, allowed) {
				return true
			}
			continue
		}

		if paths, exists := p.serverPaths[allowed]; exists {
			for _, path := range paths {
				if strings.HasPrefix(requestPath, path) {
					return true
				}
			}
		}
	}

	return false
}

func (p *MCPProxy) getMCPAccessToken() (string, error) {
	if p.CredentialAuth != nil {
		return p.CredentialAuth.GetToken()
	}
	var tokenInfo TokenInfo
	select {
	case tokenInfo = <-p.TokenRefresher.tokenCh:
	default:
		// channel 为空，从 profile 读取（加读锁保护）
		p.TokenRefresher.mu.RLock()
		tokenInfo = TokenInfo{
			Token:     p.TokenRefresher.profile.MCPOAuthAccessToken,
			ExpiresAt: p.TokenRefresher.profile.MCPOAuthAccessTokenExpire,
		}
		p.TokenRefresher.mu.RUnlock()
	}

	currentTime := util.GetCurrentUnixTime()
	// 检查 token 是否过期
	if tokenInfo.ExpiresAt > currentTime {
		// Token 有效，将 token 放回 channel（供其他 goroutine 使用）
		select {
		case p.TokenRefresher.tokenCh <- tokenInfo:
		default:
			// channel 已满，忽略（说明已经有最新的 token 在 channel 中）
		}
		return tokenInfo.Token, nil
	}

	if err := p.TokenRefresher.ForceRefresh(); err != nil {
		return "", fmt.Errorf("failed to refresh access token: %w", err)
	}

	select {
	case tokenInfo = <-p.TokenRefresher.tokenCh:
		return tokenInfo.Token, nil
	case <-time.After(5 * time.Second):
		return "", fmt.Errorf("timeout waiting for refreshed token")
	}
}

func (p *MCPProxy) buildUpstreamRequest(r *http.Request, accessToken string) (*http.Request, error) {
	if err := endpoint.Validate(); err != nil {
		return nil, err
	}
	var upstreamBaseURL string
	if p.UpstreamBaseURL != "" {
		// 如果用户传入了自定义的上游地址，使用用户传入的
		upstreamBaseURL = p.UpstreamBaseURL
		// 如果用户传入的地址没有协议前缀，添加 https://
		if !strings.HasPrefix(upstreamBaseURL, "http://") && !strings.HasPrefix(upstreamBaseURL, "https://") {
			upstreamBaseURL = fmt.Sprintf("https://%s", upstreamBaseURL)
		}
	} else {
		// 否则使用 EndpointMap 配置的地址
		upstreamBaseURL = fmt.Sprintf("https://%s", EndpointMap[p.RegionType].MCP)
	}

	upstreamURL, err := url.Parse(endpoint.WithSuffix(upstreamBaseURL))
	if err != nil {
		return nil, err
	}

	newURL := *r.URL
	newURL.Scheme = upstreamURL.Scheme
	newURL.Host = upstreamURL.Host
	if newURL.Path == "" {
		newURL.Path = "/"
	}

	method := r.Method
	var body io.ReadCloser = r.Body

	upstreamReq, err := endpoint.NewRequest(method, newURL.String(), body)
	if err != nil {
		return nil, err
	}

	for k, v := range r.Header {
		if strings.ToLower(k) != "host" && strings.ToLower(k) != "authorization" {
			upstreamReq.Header[k] = v
		}
	}

	upstreamReq.Header.Set("Authorization", fmt.Sprintf("Bearer %s", accessToken))
	endpointSource := "l"
	if p.UpstreamBaseURL != "" {
		endpointSource = "p"
	}
	// The inbound User-Agent is customer text; it must be carried in acuc and
	// never replace the generated official block.
	upstreamReq.Header.Set("User-Agent", uahost.BuildFull(p.ctx, nil, uahost.Options{
		Route:            uahost.RouteDedicated,
		EndpointSource:   endpointSource,
		LegacyProduct:    "aliyun-cli-mcp-proxy",
		ExtraCustomTexts: []string{r.Header.Get("User-Agent")},
		// This exit forwards with endpoint.NewRequest, not darabonba-openapi,
		// so it must not report the binary's SDK identity as if the SDK sent it.
		OmitSDKIdentity: true,
	}))

	return upstreamReq, nil
}

func (p *MCPProxy) handleSSE(w http.ResponseWriter, resp *http.Response) {
	log.Println("MCP Proxy handle SSE response from upstream request url", safeResponseURLForLog(resp))

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "SSE not supported", http.StatusInternalServerError)
		return
	}

	for k, v := range resp.Header {
		if strings.ToLower(k) == "content-length" {
			continue
		}
		w.Header()[k] = v
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "text/event-stream")
	}

	w.WriteHeader(resp.StatusCode)

	reader := bufio.NewReader(resp.Body)
	for {
		// 检查是否正在关闭
		select {
		case <-p.stopCh:
			log.Println("MCP Proxy handle SSE connection closed due to server shutdown")
			return
		default:
		}

		line, err := reader.ReadBytes('\n')
		if err != nil {
			break
		}

		if _, err = w.Write(line); err != nil {
			break
		}
		flusher.Flush()
	}
}

func (p *MCPProxy) handleHTTP(w http.ResponseWriter, resp *http.Response) {
	log.Println("MCP Proxy handle HTTP response from upstream request url", safeResponseURLForLog(resp))
	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		http.Error(w, "Failed to read response body", http.StatusInternalServerError)
		log.Println("MCP Proxy gets mcp server http response error from http request", err.Error())

		return
	}

	// 检查是否正在关闭
	select {
	case <-p.stopCh:
		log.Println("HTTP response cancelled due to server shutdown")
		return
	default:
	}

	for k, v := range resp.Header {
		w.Header()[k] = v
	}

	w.WriteHeader(resp.StatusCode)
	w.Write(bodyBytes)
}

// safeURLForLog keeps the request destination useful for diagnostics without
// exposing credentials or user data carried in URL user-info, query values, or
// fragments. Request and response payloads must be logged by size only.
func safeURLForLog(value *url.URL) string {
	if value == nil {
		return "<unknown>"
	}

	safe := *value
	safe.User = nil
	safe.RawQuery = ""
	safe.ForceQuery = false
	safe.Fragment = ""
	safe.RawFragment = ""
	return safe.String()
}

func safeResponseURLForLog(resp *http.Response) string {
	if resp == nil || resp.Request == nil {
		return "<unknown>"
	}
	return safeURLForLog(resp.Request.URL)
}

// upstreamErrorReport renders a secret-free phase/category summary; includeTarget adds the sanitized origin and path for logs only.
func upstreamErrorReport(phase string, err error, includeTarget bool) string {
	report := fmt.Sprintf("phase=%s category=%s", phase, upstreamErrorCategory(err))
	if includeTarget {
		report += " target=" + upstreamErrorTarget(err)
	}
	return report
}

func upstreamErrorCategory(err error) string {
	if err == nil {
		return "unknown"
	}

	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Op == "parse" {
		return "invalid_target"
	}

	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		return "timeout"
	}

	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return "network"
	}

	return "transport"
}

func upstreamErrorTarget(err error) string {
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.URL != "" {
		if parsed, parseErr := url.Parse(urlErr.URL); parseErr == nil {
			return safeURLForLog(parsed)
		}
	}
	return "<unknown>"
}

func (r *TokenRefresher) Start() {
	r.ticker = time.NewTicker(CheckInterval)
	defer r.ticker.Stop()

	log.Println("MCP Proxy token refresher started")

	r.sendToken()
	for {
		select {
		case <-r.ticker.C:
			r.checkAndRefresh()
		case <-r.stopCh:
			return
		}
	}
}

func (r *TokenRefresher) sendToken() {
	r.mu.RLock()
	token := r.profile.MCPOAuthAccessToken
	expiresAt := r.profile.MCPOAuthAccessTokenExpire
	r.mu.RUnlock()

	select {
	case r.tokenCh <- TokenInfo{Token: token, ExpiresAt: expiresAt}:
		// 成功发送
	default:
		// channel 已满，清空旧值后发送新值
		select {
		case <-r.tokenCh:
		default:
		}
		r.tokenCh <- TokenInfo{Token: token, ExpiresAt: expiresAt}
	}
}

func (r *TokenRefresher) Stop() {
	close(r.stopCh)
}

func (r *TokenRefresher) checkAndRefresh() {
	r.mu.RLock()
	currentTime := util.GetCurrentUnixTime()
	accessTokenRemaining := r.profile.MCPOAuthAccessTokenExpire - currentTime
	refreshTokenRemaining := r.profile.MCPOAuthRefreshTokenExpire - currentTime
	needRefresh := false
	needReauth := false

	// 如果 refresh token 过期，则重新授权
	if r.profile.MCPOAuthRefreshTokenExpire-currentTime < int64(RefreshTokenRefreshWindow.Seconds()) {
		needReauth = true
	}
	// 如果 access token 过期，则刷新 access token
	if r.profile.MCPOAuthAccessTokenExpire-currentTime < int64(AccessTokenRefreshWindow.Seconds()) {
		needRefresh = true
	}
	r.mu.RUnlock()

	// 定期输出健康检查日志（每 120 次检查，即每小时）
	checkCount := atomic.AddInt64(&r.stats.HealthCheckCounter, 1)
	if checkCount%120 == 0 {
		log.Printf("Token health check #%d: access_token_remaining=%dm (%.1fh), refresh_token_remaining=%dh (%.1fd), need_refresh=%v, need_reauth=%v",
			checkCount,
			accessTokenRemaining/60,
			float64(accessTokenRemaining)/3600,
			refreshTokenRemaining/3600,
			float64(refreshTokenRemaining)/86400,
			needRefresh,
			needReauth)
		atomic.StoreInt64(&r.stats.LastHealthCheckTime, currentTime)
	}

	if needReauth {
		log.Printf("Token check: refresh token expiring soon (remaining: %dm), triggering re-authorization", refreshTokenRemaining/60)
		if err := r.reauthorizeWithProxy(); err != nil {
			log.Printf("MCP Proxy token refresher re-authorization failed: %v", err)
			r.reportFatalError(fmt.Errorf("re-authorization failed: %w", err))
			return
		}
	} else if needRefresh {
		log.Printf("Token check: access token expiring soon (remaining: %dm), triggering refresh access token", accessTokenRemaining/60)
		if err := r.refreshAccessToken(); err != nil {
			log.Printf("MCP Proxy token refresher refresh access token failed: %v", err)
			r.reportFatalError(fmt.Errorf("refresh access token failed: %w", err))
			return
		}
	}
}

func (r *TokenRefresher) refreshAccessToken() error {
	r.mu.Lock()

	if r.refreshing {
		currentTime := util.GetCurrentUnixTime()
		currentExpiresAt := r.profile.MCPOAuthAccessTokenExpire
		if currentExpiresAt > currentTime {
			r.mu.Unlock()
			return nil
		}
		// Token 已过期，必须等待刷新完成
		r.mu.Unlock()
		return r.waitForRefresh(currentExpiresAt)
	}

	r.refreshing = true
	endpoint := EndpointMap[r.regionType].OAuth
	clientId := r.profile.MCPOAuthAppId
	refreshToken := r.profile.MCPOAuthRefreshToken
	accessTokenExpire := r.profile.MCPOAuthAccessTokenExpire
	r.mu.Unlock()

	// 执行网络请求（不持有锁，避免阻塞）
	data := url.Values{}
	data.Set("grant_type", "refresh_token")
	data.Set("client_id", clientId)
	data.Set("refresh_token", refreshToken)

	// 重试逻辑：最多重试 3 次，使用指数退避，避免因为临时网络问题导致服务直接关闭
	var newTokens *OAuthTokenResponse
	var err error
	maxRetries := 3
	successAttempt := 0

	for attempt := 1; attempt <= maxRetries; attempt++ {
		if attempt > 1 {
			backoffDuration := time.Duration(1<<uint(attempt-1)) * time.Second
			log.Printf("OAuth refresh retry attempt %d/%d after %v backoff", attempt, maxRetries, backoffDuration)
			time.Sleep(backoffDuration)
		}

		newTokens, err = oauthRefresh(endpoint, data)
		if err == nil {
			successAttempt = attempt
			break
		}

		log.Printf("OAuth refresh attempt %d/%d failed: %v", attempt, maxRetries, err)

		// 检查是否是永久性错误（不可重试）
		if IsPermanentError(err) {
			log.Printf("Detected permanent OAuth error, stopping retry immediately")
			break
		}

		// 如果还没达到最大重试次数，记录日志并继续
		if attempt < maxRetries {
			currentTime := util.GetCurrentUnixTime()
			accessTimeRemaining := accessTokenExpire - currentTime
			log.Printf("Temporary error, will retry (access_token_remaining: %ds)", accessTimeRemaining)
		}
	}

	if err != nil {
		r.mu.Lock()
		r.refreshing = false
		currentAccessTokenExpire := r.profile.MCPOAuthAccessTokenExpire
		currentRefreshTokenExpire := r.profile.MCPOAuthRefreshTokenExpire
		r.mu.Unlock()

		atomic.AddInt64(&r.stats.TokenRefreshErrors, 1)

		currentTime := util.GetCurrentUnixTime()
		accessTimeRemaining := currentAccessTokenExpire - currentTime
		refreshTimeRemaining := currentRefreshTokenExpire - currentTime

		log.Printf("OAuth refresh failed after %d attempts at %s: %v (access_token_remaining: %ds, refresh_token_remaining: %dh)",
			maxRetries, time.Now().Format(time.RFC3339), err,
			accessTimeRemaining, refreshTimeRemaining/3600)

		// 检查是否是永久性错误（如 refresh token 失效、OAuth 应用被删除等）
		if IsPermanentError(err) {
			log.Printf("Detected permanent OAuth error (invalid_grant/invalid_client), refresh token is no longer valid")
			log.Printf("This typically means: 1) OAuth app was deleted, 2) Refresh token was revoked, 3) App credentials changed")
			log.Printf("Reporting fatal error - service requires re-authorization")
			return fmt.Errorf("oauth permanent error, re-authorization required: %w", err)
		}

		// 如果 access token 还有效（提前刷新失败），继续使用当前 token
		if accessTimeRemaining > 0 {
			log.Printf("Temporary refresh failure, access token still valid for %ds, continuing to use current token (will retry on next check in 30s)", accessTimeRemaining)
			return nil
		}

		// Access token 已经失效，报告致命错误
		log.Printf("Access token expired and refresh failed, service is unavailable")
		log.Printf("Reporting fatal error - service requires restart or re-authorization")
		return fmt.Errorf("oauth refresh failed and access token expired: %w", err)
	}

	log.Printf("Access token refresh request successfully after %d attempt(s), access token length=%d, refresh token length=%d, new access token expires in %d seconds",
		successAttempt, len(newTokens.AccessToken), len(newTokens.RefreshToken), newTokens.ExpiresIn)

	r.mu.Lock()
	currentTime := util.GetCurrentUnixTime()
	r.profile.MCPOAuthAccessToken = newTokens.AccessToken
	r.profile.MCPOAuthRefreshToken = newTokens.RefreshToken
	r.profile.MCPOAuthAccessTokenExpire = currentTime + newTokens.ExpiresIn
	r.refreshing = false

	if !retrySaveProfile(
		r.atomicSaveProfile,
		MaxSaveFailures,
		func() {
			r.mu.Unlock()
			r.reportFatalError(fmt.Errorf("critical: failed to save refreshed tokens after %d attempts. "+
				"Please re-login with: aliyun configure and run 'aliyun mcp-proxy' again", MaxSaveFailures))
		},
	) {
		return fmt.Errorf("critical: failed to save refreshed tokens after %d attempts", MaxSaveFailures)
	}
	r.mu.Unlock()

	log.Println("Access token refresh process completed successfully")

	atomic.AddInt64(&r.stats.TokenRefreshes, 1)
	atomic.StoreInt64(&r.stats.LastTokenRefresh, time.Now().Unix())

	r.sendToken()
	return nil
}

func (r *TokenRefresher) waitForRefresh(currentExpiresAt int64) error {
	deadline := time.Now().Add(WaitForRefreshTimeout)
	for time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)

		r.mu.RLock()
		if !r.refreshing && r.profile.MCPOAuthAccessTokenExpire > currentExpiresAt {
			r.mu.RUnlock()
			return nil
		}
		r.mu.RUnlock()
	}

	return fmt.Errorf("timeout waiting for token refresh")
}

func (r *TokenRefresher) waitForReauthorization(currentRefreshTokenExpire int64) error {
	deadline := time.Now().Add(WaitForReauthorizationTimeout)
	for time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)

		r.mu.RLock()
		if !r.reauthorizing && r.profile.MCPOAuthRefreshTokenExpire > currentRefreshTokenExpire {
			r.mu.RUnlock()
			return nil
		}
		r.mu.RUnlock()
	}

	return fmt.Errorf("timeout waiting for reauthorization")
}

func (r *TokenRefresher) ForceRefresh() error {
	return r.refreshAccessToken()
}

func (r *TokenRefresher) atomicSaveProfile() error {
	return saveMcpProfile(r.profile)
}

func deleteMcpConfigFile() {
	configPath := getMCPConfigPath()
	if bytes, err := os.ReadFile(configPath); err == nil {
		if profile, err := NewMcpProfileFromBytes(bytes); err == nil {
			log.Printf("MCP Config with issue:")
			log.Printf("  Profile Name: %s", profile.Name)
			log.Printf("  OAuth App Name: %s", profile.MCPOAuthAppName)
			log.Printf("  OAuth App ID: %s", profile.MCPOAuthAppId)
			log.Printf("  OAuth Site Type: %s", profile.MCPOAuthSiteType)
			log.Printf("  Access Token Validity: %d seconds", profile.MCPOAuthAccessTokenValidity)
			log.Printf("  Access Token Expire: %d", profile.MCPOAuthAccessTokenExpire)
			log.Printf("  Refresh Token Validity: %d seconds", profile.MCPOAuthRefreshTokenValidity)
			log.Printf("  Refresh Token Expire: %d", profile.MCPOAuthRefreshTokenExpire)

			// 打印脱敏后的 token
			maskToken := func(token string) string {
				if len(token) <= 8 {
					return "***"
				}
				return token[:4] + "..." + token[len(token)-4:]
			}
			if len(profile.MCPOAuthAccessToken) > 0 {
				log.Printf("  Access Token: %s", maskToken(profile.MCPOAuthAccessToken))
			}
			if len(profile.MCPOAuthRefreshToken) > 0 {
				log.Printf("  Refresh Token: %s", maskToken(profile.MCPOAuthRefreshToken))
			}

			currentTime := util.GetCurrentUnixTime()
			if profile.MCPOAuthAccessTokenExpire > 0 {
				accessTokenRemaining := profile.MCPOAuthAccessTokenExpire - currentTime
				log.Printf("  Access Token remaining: %d seconds (%.1f minutes)",
					accessTokenRemaining, float64(accessTokenRemaining)/60)
			}
			if profile.MCPOAuthRefreshTokenExpire > 0 {
				refreshTokenRemaining := profile.MCPOAuthRefreshTokenExpire - currentTime
				log.Printf("  Refresh Token remaining: %d seconds (%.1f hours)",
					refreshTokenRemaining, float64(refreshTokenRemaining)/3600)
			}
		} else {
			log.Printf("Failed to parse mcp config before close: %v", err)
		}
	} else if !os.IsNotExist(err) {
		log.Printf("Failed to read mcp config before close: %v", err)
	}

	if err := os.Remove(configPath); err != nil {
		if !os.IsNotExist(err) {
			log.Printf("Failed to delete mcp config file %q: %v", configPath, err)
		}
	} else {
		log.Printf("Deleted mcp config file: %q", configPath)
	}
}

func (r *TokenRefresher) reportFatalError(err error) {
	deleteMcpConfigFile()
	select {
	case r.fatalErrCh <- err:
	default:
		// channel 已满，说明已经有错误在等待处理，忽略新的错误
	}
}

// retrySaveProfile tries to save the profile up to maxAttempts times.
// Returns true if the profile was saved successfully, false if all attempts
// failed and onMaxFailures was called.
func retrySaveProfile(saveFn func() error, maxAttempts int, onMaxFailures func()) bool {
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if err := saveFn(); err == nil {
			return true
		}
		if attempt == maxAttempts {
			onMaxFailures()
			return false
		}
	}
	return true
}

func (r *TokenRefresher) reauthorizeWithProxy() error {
	r.mu.Lock()

	if r.reauthorizing {
		currentTime := util.GetCurrentUnixTime()
		currentRefreshTokenExpire := r.profile.MCPOAuthRefreshTokenExpire
		if currentRefreshTokenExpire > currentTime {
			r.mu.Unlock()
			return nil
		}
		// Refresh token 已过期，必须等待重新授权完成
		r.mu.Unlock()
		return r.waitForReauthorization(currentRefreshTokenExpire)
	}

	r.reauthorizing = true
	clientId := r.profile.MCPOAuthAppId
	refreshTokenValidity := r.profile.MCPOAuthRefreshTokenValidity
	r.mu.Unlock()

	// 执行 OAuth 流程（不持有锁，避免阻塞）
	oauthScope := r.scope
	if oauthScope == "" {
		oauthScope = "/acs/mcp-server"
	}
	stderr := getStderrWriter(nil)
	tokenResult, err := executeOAuthFlow(nil, clientId, r.regionType, r.callbackManager, r.host, r.port, r.autoOpenBrowser, oauthScope, func(authURL string) {
		cli.Printf(stderr, "OAuth Re-authorization Required. Please visit: %s\n", authURL)
	})
	if err != nil {
		r.mu.Lock()
		r.reauthorizing = false
		r.mu.Unlock()
		atomic.AddInt64(&r.stats.TokenRefreshErrors, 1)
		log.Printf("OAuth re-authorization request failed: %v", err)
		return fmt.Errorf("OAuth re-authorization failed: %w", err)
	}
	log.Printf("OAuth re-authorization request successfully: AccessToken length=%d, RefreshToken length=%d, ExpiresIn=%d",
		len(tokenResult.AccessToken), len(tokenResult.RefreshToken), refreshTokenValidity)

	r.mu.Lock()
	currentTime := util.GetCurrentUnixTime()
	r.profile.MCPOAuthAccessToken = tokenResult.AccessToken
	r.profile.MCPOAuthRefreshToken = tokenResult.RefreshToken
	r.profile.MCPOAuthAccessTokenExpire = tokenResult.AccessTokenExpire
	r.profile.MCPOAuthRefreshTokenExpire = currentTime + int64(refreshTokenValidity)
	r.reauthorizing = false

	if !retrySaveProfile(
		r.atomicSaveProfile,
		MaxSaveFailures,
		func() {
			r.mu.Unlock()
			r.reportFatalError(fmt.Errorf("critical: failed to save reauthorized tokens after %d attempts. "+
				"Please re-login with: aliyun configure and run 'aliyun mcp-proxy' again", MaxSaveFailures))
		},
	) {
		return fmt.Errorf("critical: failed to save reauthorized tokens after %d attempts", MaxSaveFailures)
	}
	r.mu.Unlock()
	log.Println("OAuth re-authorization process completed successfully")

	atomic.AddInt64(&r.stats.TokenRefreshes, 1)
	atomic.StoreInt64(&r.stats.LastTokenRefresh, time.Now().Unix())

	r.sendToken()
	return nil
}
