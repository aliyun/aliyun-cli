package ossutil

import (
	"archive/zip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/alibabacloud-go/tea/tea"
	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/aliyun/aliyun-cli/v3/openapi"
	"github.com/aliyun/aliyun-cli/v3/sysconfig"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/aimode"
	cloudendpoint "github.com/aliyun/aliyun-openapi-runtime/endpoint"
)

type Context struct {
	originCtx                 *cli.Context
	configPath                string // aliyun config path, all bin and cache file store in the same dir
	checkVersionCacheFilePath string // cache file path to store last check version time, unix timestamp
	execFilePath              string // ossutil exec file path
	useExternalBinary         bool
	installed                 bool // whether ossutil is installed
	versionLocal              string
	versionRemote             string
	isLatest                  bool
	osType                    string
	osArch                    string
	osSupport                 bool
	downloadPathSuffix        string
	envMap                    map[string]string
	defaultLanguage           string // profile中设置的默认语言
}

var getConfigurePathFunc = func() string {
	return config.GetConfigPath()
}

// 可替换的函数变量, 便于单元测试 mock
var (
	getLatestOssUtilVersionFunc = GetLatestOssUtilVersion
	downloadAndUnzipFunc        = DownloadAndUnzip
	execCommandFunc             = exec.Command
	execCommandContextFunc      = exec.CommandContext
	httpGetFunc                 = cloudendpoint.HTTPGet
	timeNowFunc                 = time.Now
	// runtime hooks for test
	runtimeGOOSFunc   = func() string { return runtime.GOOS }
	runtimeGOARCHFunc = func() string { return runtime.GOARCH }
)

// 提供可替换的版本文件 URL，测试中可指向本地 httptest.Server
var versionUpdateBaseUrl = "https://gosspublic.alicdn.com/ossutil/v2/"

// var versionUpdateBaseUrl = "https://gosspublic.alicdn.com/ossutil/v2-beta/"

var VersionCheckTTL = 86400 // 1 day, in seconds

func NewContext(originContext *cli.Context) *Context {
	return &Context{
		originCtx: originContext,
	}
}

func (c *Context) info(a ...interface{}) {
	if c == nil || c.originCtx == nil {
		return
	}
	if len(a) == 0 {
		return
	}
	if format, ok := a[0].(string); ok && strings.Contains(format, "%") {
		_, _ = fmt.Fprintf(c.originCtx.Stdout(), format, a[1:]...)
		return
	}
	_, _ = fmt.Fprintln(c.originCtx.Stdout(), a...)
}

func (c *Context) errorf(format string, a ...interface{}) {
	_, err := fmt.Fprintf(c.originCtx.Stderr(), format, a...)
	if err != nil {
		return
	}
}

func (c *Context) Run(args []string) error {
	// `aliyun ossutil` hands args verbatim to the external ossutil binary, so
	// the CLI-side --estimate-cost interception (wired on the `aliyun oss`
	// bridge) can never see them. `ossutil api <operation>` is a raw OpenAPI
	// call though — same semantics the quote pipeline expects — so with
	// --estimate-cost it is parsed here and routed to a quote (never executed).
	// File/bucket management subcommands (cp/ls/mb…) meter data transfer and
	// storage, not API pricing, so for them the flag fails fast with the
	// supported alternatives. Both happen before the ossutil install/credential
	// machinery below: a quote (or a usage error) must not trigger a binary
	// download.
	if hasEstimateCostFlag(args) {
		if len(args) > 0 && args[0] == "api" {
			return c.runApiEstimateCost(args[1:])
		}
		return fmt.Errorf("--estimate-cost only applies to OpenAPI calls; ossutil file commands (cp/ls/mb/...) meter data transfer and storage instead. Use `aliyun ossutil api <operation> --estimate-cost` or `aliyun oss <ApiName> --estimate-cost`")
	}
	// init config path and some basic info
	c.InitBasicInfo()
	c.CheckOsTypeAndArch()
	if c.useExternalBinary {
		if err := c.validateExecPathOverride(); err != nil {
			return err
		}
	} else if !c.osSupport {
		return fmt.Errorf("your os type %s and arch %s is not supported now", c.osType, c.osArch)
	} else if !c.installed {
		latestVersionRemote, err := getLatestOssUtilVersionFunc()
		if err != nil {
			return err
		}
		c.versionRemote = latestVersionRemote
		err = c.Install()
		if err != nil {
			return err
		}
		// 更新版本检查时间
		err = c.UpdateCheckCacheTime()
		if err != nil {
			return err
		}
	}
	// 这里不再需要重新 parse，上游已经解析，直接获取凭证即可
	// Prepare user identity credentials
	err := c.PrepareEnv()
	if err != nil {
		return err
	}
	// remove flags for main cli
	// 移除本身使用的 flag
	newArgs, err := c.RemoveFlagsForMainCli(args)
	if err != nil {
		return err
	}
	// run ossutil with newArgs
	cmd := execCommandFunc(c.execFilePath, cloudendpoint.WithSuffixArgs(newArgs)...)
	// set env
	envs := os.Environ()
	for k, v := range c.envMap {
		envs = append(envs, fmt.Sprintf("%s=%s", k, v))
	}
	cmd.Env = envs
	cmd.Stdout = c.originCtx.Stdout()
	cmd.Stderr = c.originCtx.Stderr()
	// 关键: 透传 stdin, 以便 `aliyun ossutil cp - oss://...` 能从上游管道读取数据
	cmd.Stdin = os.Stdin
	// exec
	err = cmd.Run()
	if err != nil {
		return fmt.Errorf("failed to execute %s %v: %v", c.execFilePath, newArgs, err)
	}
	return nil
}

func (c *Context) CheckOsTypeAndArch() {
	c.osType = runtimeGOOSFunc()
	c.osArch = runtimeGOARCHFunc()
	// support linux/darwin/windows
	if c.osType == "linux" || c.osType == "darwin" || c.osType == "windows" {
		switch c.osType {
		case "linux":
			// support amd64/386/arm64/arm
			if c.osArch == "amd64" || c.osArch == "386" || c.osArch == "arm64" || c.osArch == "arm" {
				c.osSupport = true
				c.downloadPathSuffix = c.osType + "-" + c.osArch + ".zip"
			} else {
				c.osSupport = false
			}
			break
		case "darwin":
			// support amd64/arm64
			if c.osArch == "amd64" || c.osArch == "arm64" {
				c.osSupport = true
				c.downloadPathSuffix = "mac-" + c.osArch + ".zip"
			} else {
				c.osSupport = false
			}
			break
		case "windows":
			// support amd64/386
			if c.osArch == "amd64" || c.osArch == "386" {
				c.osSupport = true
				c.downloadPathSuffix = c.osType + "-" + c.osArch + ".zip"
			} else {
				c.osSupport = false
			}
		}

	} else {
		c.osSupport = false
	}
}

func (c *Context) InitBasicInfo() {
	c.useExternalBinary = false
	if envPath := strings.TrimSpace(os.Getenv("ALIBABA_CLOUD_OSSUTIL_EXEC_PATH")); envPath != "" {
		c.execFilePath = envPath
		c.useExternalBinary = true
		c.installed = fileExists(envPath)
		return
	}
	c.configPath = getConfigurePathFunc()
	c.checkVersionCacheFilePath = filepath.Join(c.configPath, ".ossutil_version_check")
	c.execFilePath = filepath.Join(c.configPath, "ossutil")
	// check file exist
	c.installed = false
	if runtime.GOOS == "windows" {
		c.execFilePath += ".exe"
	}
	if fileExists(c.execFilePath) {
		c.installed = true
	}
}

func (c *Context) validateExecPathOverride() error {
	path, err := filepath.Abs(c.execFilePath)
	if err != nil {
		return fmt.Errorf("ALIBABA_CLOUD_OSSUTIL_EXEC_PATH=%q: %w", c.execFilePath, err)
	}
	info, err := os.Stat(c.execFilePath)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("ALIBABA_CLOUD_OSSUTIL_EXEC_PATH=%q does not point to an existing file", c.execFilePath)
		}
		return fmt.Errorf("ALIBABA_CLOUD_OSSUTIL_EXEC_PATH=%q: %w", c.execFilePath, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("ALIBABA_CLOUD_OSSUTIL_EXEC_PATH=%q is not a regular file", c.execFilePath)
	}
	if c.osType != "windows" && info.Mode()&0o111 == 0 {
		return fmt.Errorf("ALIBABA_CLOUD_OSSUTIL_EXEC_PATH=%q is not executable", c.execFilePath)
	}
	c.execFilePath = path
	return nil
}

func (c *Context) NeedCheckVersion() bool {
	if !c.installed {
		// not installed, no need to check version
		return false
	}
	// check cache file exist
	if !fileExists(c.checkVersionCacheFilePath) {
		// cache file not exist, need to check version
		return true
	}
	// read cache file
	data, err := os.ReadFile(c.checkVersionCacheFilePath)
	if err != nil {
		// read cache file error, need to check version
		return true
	}
	// parse cache file content to int64
	var lastCheckTime int64
	_, err = fmt.Sscanf(string(data), "%d", &lastCheckTime)
	if err != nil {
		// parse cache file content error, need to check version
		return true
	}
	// check if need to check version
	currentTime := time.Now().Unix()
	if currentTime-lastCheckTime > int64(VersionCheckTTL) {
		// need to check version
		return true
	}
	// no need to check version
	return false
}

// Install latest ossutil
func (c *Context) Install() (err error) {
	// like https://gosspublic.alicdn.com/ossutil/v2/2.1.2/ossutil-2.1.2-linux-386.zip
	url := fmt.Sprintf("%s%s/ossutil-%s-%s", versionUpdateBaseUrl, c.versionRemote, c.versionRemote, c.downloadPathSuffix)
	// download then unzip
	tmpDir, err := os.MkdirTemp("", "aliyun-ossutil-*")
	if err != nil {
		return fmt.Errorf("failed to create ossutil temp dir: %w", err)
	}
	defer func() {
		if cleanupErr := os.RemoveAll(tmpDir); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("failed to remove temp dir %s: %w", tmpDir, cleanupErr))
		}
	}()
	tmpFile := filepath.Join(tmpDir, "ossutil.zip")
	// ossutil-2.1.2-mac-arm64
	extractCenterDir := fmt.Sprintf("ossutil-%s-%s", c.versionRemote, strings.TrimSuffix(c.downloadPathSuffix, ".zip"))
	err = downloadAndUnzipFunc(url, tmpFile, c.execFilePath, extractCenterDir)
	if err != nil {
		return fmt.Errorf("failed to download and unzip ossutil from %s: %w", url, err)
	}
	return nil
}

// Upgrade installs the latest ossutil release for the current platform. It
// backs `aliyun extension update --name ossutil`.
func Upgrade(ctx *cli.Context) error {
	c := NewContext(ctx)
	c.InitBasicInfo()
	c.CheckOsTypeAndArch()
	if c.useExternalBinary {
		return fmt.Errorf("ossutil is managed externally via ALIBABA_CLOUD_OSSUTIL_EXEC_PATH; unset it to let `aliyun extension update` manage the binary")
	}
	if !c.osSupport {
		return fmt.Errorf("your os type %s and arch %s is not supported now", c.osType, c.osArch)
	}
	latest, err := getLatestOssUtilVersionFunc()
	if err != nil {
		return err
	}
	c.versionRemote = latest
	if err := c.Install(); err != nil {
		return err
	}
	_ = c.UpdateCheckCacheTime()
	fmt.Fprintf(ctx.Stdout(), "ossutil updated to %s.\n", latest)
	return nil
}

func DownloadAndUnzip(url string, destFile string, exeFilePath string, extractCenterDir string) (err error) {
	var tempPaths []string
	defer func() {
		for _, path := range tempPaths {
			if cleanupErr := os.RemoveAll(path); cleanupErr != nil {
				err = errors.Join(err, fmt.Errorf("failed to remove temp path %s: %w", path, cleanupErr))
			}
		}
	}()
	// download file
	resp, err := httpGetFunc(cloudendpoint.WithSuffix(url))
	if err != nil {
		return fmt.Errorf("failed to download %s: %v", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("failed to download %s: status code %d", url, resp.StatusCode)
	}
	out, err := os.Create(destFile)
	if err != nil {
		return fmt.Errorf("failed to create file %s: %v", destFile, err)
	}
	tempPaths = append(tempPaths, destFile)
	// 不能 defer Close: 后续需要在函数内删除该文件, Windows 下未关闭会导致删除失败
	_, err = io.Copy(out, resp.Body)
	if err != nil {
		_ = out.Close()
		return fmt.Errorf("failed to write to file %s: %v", destFile, err)
	}
	if err = out.Close(); err != nil { // 显式关闭，避免 Windows 下文件句柄占用
		return fmt.Errorf("failed to close file %s: %v", destFile, err)
	}
	// unzip file
	destDirUse, err := os.MkdirTemp(filepath.Dir(destFile), "ossutil-unzip-*")
	if err != nil {
		return fmt.Errorf("failed to create unzip dir: %w", err)
	}
	tempPaths = append(tempPaths, destDirUse)
	err = unzip(destFile, destDirUse)
	if err != nil {
		return fmt.Errorf("failed to unzip file %s: %w", destFile, err)
	}
	// move exe file to exeFilePath
	// check is windows
	originExtractFile := "ossutil"
	if runtime.GOOS == "windows" {
		originExtractFile += ".exe"
	}
	// 这里会多出一个类似ossutil-2.1.2-mac-arm64的层级
	sourceFile := filepath.Join(destDirUse, extractCenterDir, originExtractFile)
	source, err := os.Open(sourceFile)
	if err != nil {
		return fmt.Errorf("failed to open extracted file %s: %w", sourceFile, err)
	}
	staged, err := os.CreateTemp(filepath.Dir(exeFilePath), ".ossutil-*")
	if err != nil {
		_ = source.Close()
		return fmt.Errorf("failed to create staged ossutil: %w", err)
	}
	tempPaths = append(tempPaths, staged.Name())
	_, copyErr := io.Copy(staged, source)
	err = errors.Join(copyErr, source.Close(), staged.Close())
	if err != nil {
		return fmt.Errorf("failed to stage ossutil: %w", err)
	}
	// set exec permission
	if runtime.GOOS != "windows" {
		err = os.Chmod(staged.Name(), 0755)
		if err != nil {
			return fmt.Errorf("failed to set exec permission for file %s: %v", exeFilePath, err)
		}
	}
	// Renaming a complete file avoids exposing a partially copied executable.
	if err := os.Rename(staged.Name(), exeFilePath); err != nil {
		return fmt.Errorf("failed to replace ossutil %s: %w", exeFilePath, err)
	}
	return nil
}

func unzip(src, dest string) (err error) {
	// 打开 zip 文件
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, r.Close()) }()

	// 遍历 zip 中的每个文件/目录
	for _, file := range r.File {
		if !filepath.IsLocal(file.Name) {
			return fmt.Errorf("invalid file path in zip: %s", file.Name)
		}
		// 构造目标路径
		filePath := filepath.Join(dest, file.Name)

		// 检查是否是目录
		if file.FileInfo().IsDir() {
			err := os.MkdirAll(filePath, os.ModePerm)
			if err != nil {
				return err
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(filePath), os.ModePerm); err != nil {
			return err
		}

		// 打开 zip 中的文件
		rc, err := file.Open()
		if err != nil {
			return err
		}

		// 创建目标文件
		outFile, err := os.Create(filePath)
		if err != nil {
			_ = rc.Close()
			return err
		}

		_, copyErr := io.Copy(outFile, rc)
		err = errors.Join(copyErr, rc.Close(), outFile.Close())
		if err != nil {
			return err
		}
	}
	return nil
}

func (c *Context) GetLocalVersion() error {
	return c.GetLocalVersionContext(context.Background())
}

// GetLocalVersionContext runs the version query under ctx so a canceled
// update check kills the probe instead of leaving it running.
func (c *Context) GetLocalVersionContext(ctx context.Context) error {
	if !c.installed {
		c.versionLocal = ""
		return fmt.Errorf("ossutil not installed")
	}
	cmd := execCommandContextFunc(ctx, c.execFilePath, "version")
	output, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("failed to execute %s %s: %v", c.execFilePath, "version", err)
	}
	c.versionLocal = strings.TrimSpace(string(output))
	return nil
}

func (c *Context) UpdateCheckCacheTime() error {
	currentTime := timeNowFunc().Unix()
	data := fmt.Sprintf("%d", currentTime)
	err := os.WriteFile(c.checkVersionCacheFilePath, []byte(data), 0644)
	if err != nil {
		return fmt.Errorf("failed to write cache file %s: %v", c.checkVersionCacheFilePath, err)
	}
	return nil
}

// 将 map 序列化为 JSON 后做 base64 编码
func EncodeMapBase64(m map[string]any) (string, error) {
	b, err := json.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("json marshal failed: %w", err)
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

// PrepareEnv 准备用户身份的环境变量
func (c *Context) PrepareEnv() error {
	if err := cloudendpoint.Validate(); err != nil {
		return err
	}
	// 获取原始的所有的 env
	envs := os.Environ()
	envMap := make(map[string]any)
	// 从 originCtx 获取用户身份信息
	profile, err := config.LoadProfileWithContext(c.originCtx)
	if err != nil {
		return fmt.Errorf("config failed: %s", err.Error())
	}
	mode := profile.Mode
	switch mode {
	case config.AK:
		envMap["mode"] = "AK"
		envMap["access_key_id"] = profile.AccessKeyId
		envMap["access_key_secret"] = profile.AccessKeySecret
		break
	case config.StsToken:
		envMap["mode"] = "StsToken"
		envMap["access_key_id"] = profile.AccessKeyId
		envMap["access_key_secret"] = profile.AccessKeySecret
		envMap["sts_token"] = profile.StsToken
		break
	case config.RamRoleArn:
		envMap["mode"] = "RamRoleArn"
		envMap["access_key_id"] = profile.AccessKeyId
		envMap["access_key_secret"] = profile.AccessKeySecret
		if profile.StsToken != "" {
			envMap["sts_token"] = profile.StsToken
		}
		envMap["ram_role_arn"] = profile.RamRoleArn
		envMap["ram_session_name"] = profile.RoleSessionName
		break
	case config.EcsRamRole:
		envMap["mode"] = "EcsRamRole"
		envMap["ram_role_name"] = profile.RamRoleName
		break
	case config.CredentialsURI:
		envMap["mode"] = "CredentialsURI"
		envMap["credentials_uri"] = profile.CredentialsURI
		break
	case config.OIDC:
		envMap["mode"] = "OIDC"
		envMap["oidc_provider_arn"] = profile.OIDCProviderARN
		envMap["oidc_token_file"] = profile.OIDCTokenFile
		envMap["ram_role_arn"] = profile.RamRoleArn
		envMap["ram_session_name"] = profile.RoleSessionName
		break
	default:
		// need use get credential local, then pass as sts token
		proxyHost, ok := c.originCtx.Flags().GetValue("proxy-host")
		if !ok {
			proxyHost = ""
		}
		credential, err := profile.GetCredential(c.originCtx, tea.String(proxyHost))
		if err != nil {
			return fmt.Errorf("can't get credential %s", err)
		}

		model, err := credential.GetCredential()
		if err != nil {
			return fmt.Errorf("can't get credential %s", err)
		}
		envMap["access_key_id"] = *model.AccessKeyId
		envMap["access_key_secret"] = *model.AccessKeySecret
		if model.SecurityToken != nil {
			envMap["sts_token"] = *model.SecurityToken
		}
		envMap["mode"] = "StsToken"
	}
	// common part
	if profile.Endpoint != "" {
		envMap["endpoint"] = cloudendpoint.WithSuffix(profile.Endpoint)
	}
	if profile.RegionId != "" {
		envMap["region_id"] = profile.RegionId
	}
	// retry_timeout
	if profile.ReadTimeout != 0 {
		envMap["retry_timeout"] = profile.ReadTimeout
	}
	// connect_timeout
	if profile.ConnectTimeout != 0 {
		envMap["connect_timeout"] = profile.ConnectTimeout
	}
	// retry_count
	if profile.RetryCount != 0 {
		envMap["retry_count"] = profile.RetryCount
	}
	// language
	if profile.Language != "" {
		envMap["language"] = profile.Language
	}

	configDir := config.GetConfigDir(c.originCtx)
	forceOn, forceOff := openapi.CliAIOverrides(c.originCtx.Flags())
	aimode.MergeAiModeIntoOssutilPayload(configDir, envMap, forceOn, forceOff)

	// base64 encode the credential info to pass to ossutil
	// start generate OSSUTIL_CONFIG_VALUE env, json format and encode to base64
	// set to OSSUTIL_CONFIG_VALUE
	base64Result, err := EncodeMapBase64(envMap)
	if err != nil {
		return fmt.Errorf("failed to encode env map to base64: %v", err)
	}
	envMapNew := make(map[string]string)
	for _, env := range envs {
		parts := strings.SplitN(env, "=", 2)
		if len(parts) == 2 {
			envMapNew[parts[0]] = parts[1]
		}
	}
	for source, target := range map[string]string{
		sysconfig.EnvSourceIP:        "OSSUTIL_ORIGINAL_SOURCE_IP",
		sysconfig.EnvSecureTransport: "OSSUTIL_ORIGINAL_SECURE_TRANSPORT",
	} {
		if _, exists := os.LookupEnv(target); exists {
			continue
		}
		if value := os.Getenv(source); value != "" {
			envMapNew[target] = value
		}
	}
	// use cap mode call oss
	envMapNew["OSSUTIL_COMPAT_MODE"] = "alicli"
	envMapNew["OSSUTIL_CONFIG_VALUE"] = base64Result

	c.envMap = envMapNew
	return nil
}

// RemoveFlagsForMainCli 移除主程序使用的 flag，避免传递给 ossutil 出错
func (c *Context) RemoveFlagsForMainCli(args []string) ([]string, error) {
	argsNew := make([]string, 0, len(args))
	argsNew = args
	if c.originCtx.Flags() != nil && c.originCtx.Flags().Flags() != nil {
		for _, f := range c.originCtx.Flags().Flags() {
			if f.IsAssigned() && f.Category == "config" {
				// 根据其赋值的类别
				// 检查是否在 argsNew 中
				for i, arg := range argsNew {
					if arg == "--"+f.Name || (f.Shorthand != 0 && arg == "-"+string(f.Shorthand)) {
						// found, remove it and its value if any
						// remove flag
						argsNew = append(argsNew[:i], argsNew[i+1:]...)
						// check if next arg is value
						if i < len(argsNew) {
							// 检测当前 flag 的赋值模式，如果不是AssignedNone，则下一个一定是值，忽略掉
							if f.AssignedMode != cli.AssignedNone {
								// next arg is value, remove it
								argsNew = append(argsNew[:i], argsNew[i+1:]...)
							}
						}
						break
					}
				}
			}
		}
	}
	// AI override flags are applied only via OSSUTIL_CONFIG_VALUE in PrepareEnv; ossutil binary must not see them.
	argsNew = stripArgsEqual(argsNew,
		"--"+openapi.CliAIModeFlagName,
		"--"+openapi.CliNoAIModeFlagName,
	)
	if c.defaultLanguage != "" {
		// check if --language or -L already in argsNew
		languageFlagExists := false
		for _, arg := range argsNew {
			if arg == "--language" {
				languageFlagExists = true
				break
			}
		}
		if !languageFlagExists {
			// append to end
			argsNew = append(argsNew, "--language", c.defaultLanguage)
		}
	}
	return argsNew, nil
}

// stripArgsEqual returns a copy of args with any element equal to one of drops omitted.
func stripArgsEqual(args []string, drops ...string) []string {
	if len(args) == 0 || len(drops) == 0 {
		return args
	}
	drop := make(map[string]struct{}, len(drops))
	for _, d := range drops {
		drop[d] = struct{}{}
	}
	out := make([]string, 0, len(args))
	for _, a := range args {
		if _, ok := drop[a]; ok {
			continue
		}
		out = append(out, a)
	}
	return out
}

func fileExists(path string) bool {
	if _, err := os.Stat(path); err == nil {
		return true
	}
	return false
}

func GetLatestOssUtilVersion() (string, error) {
	url := versionUpdateBaseUrl + "version.txt"
	client := &http.Client{
		Timeout: 30 * time.Second,
	}

	// 创建HTTP请求
	req, err := cloudendpoint.NewRequest("GET", url, nil)
	if err != nil {
		return "", fmt.Errorf("failed to create request for %s: %v", url, err)
	}

	// 设置User-Agent
	req.Header.Set("User-Agent", "aliyun-cli/"+cli.Version)

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to fetch content from %s: %v", url, err)
	}
	defer func() { _ = resp.Body.Close() }()

	// 检查HTTP状态码，如果不是2xx就报错
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP request failed with status code %d from %s", resp.StatusCode, url)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response body from %s: %v", url, err)
	}

	data := string(body)
	// example format[ossutil version: 2.1.2]
	// parse result
	var version string
	_, err = fmt.Sscanf(data, "ossutil version: %s", &version)
	if err != nil {
		return "", fmt.Errorf("failed to parse version from response body: %v", err)
	}
	return version, nil
}

// hasEstimateCostFlag reports whether the raw ossutil args carry
// --estimate-cost / --estimate-cost-context (either flag form).
func hasEstimateCostFlag(args []string) bool {
	for _, arg := range args {
		if arg == "--estimate-cost" || strings.HasPrefix(arg, "--estimate-cost=") ||
			arg == "--estimate-cost-context" || strings.HasPrefix(arg, "--estimate-cost-context=") {
			return true
		}
	}
	return false
}

// runApiEstimateCost quotes `aliyun ossutil api <operation> ... --estimate-cost`.
// Args are raw (KeepArgs), so flags are parsed by hand: the first non-flag
// token is the operation (ossutil kebab-case is normalized to the PascalCase
// name the pricing registry uses), `--region` becomes the RegionId fallback,
// `--estimate-cost-context K=V` pairs feed PricingContext, and every other
// `--flag value` pair is forwarded as an OpenAPI parameter.
func (c *Context) runApiEstimateCost(args []string) error {
	operation := ""
	parameters := make(map[string]interface{})
	pricingContext := make(map[string]interface{})
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "--") {
			if operation == "" {
				operation = kebabToPascal(arg)
			}
			continue
		}
		name := strings.TrimPrefix(arg, "--")
		value := ""
		hasValue := false
		if eq := strings.Index(name, "="); eq >= 0 {
			name, value, hasValue = name[:eq], name[eq+1:], true
		} else if i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
			value, hasValue = args[i+1], true
			i++
		}
		switch name {
		case "estimate-cost":
			// Bool marker; a greedily consumed trailing token is the operation.
			if hasValue && value != "" && value != "true" && value != "false" {
				if operation == "" {
					operation = kebabToPascal(value)
				}
			}
		case "estimate-cost-context":
			if k, v, ok := strings.Cut(value, "="); ok && hasValue {
				pricingContext[k] = v
			} else {
				return fmt.Errorf("invalid --estimate-cost-context `%s`, use Key=Value", value)
			}
		case "region":
			if hasValue && value != "" {
				parameters["RegionId"] = value
			}
		default:
			if !hasValue || value == "" {
				parameters[kebabToPascal(name)] = "true"
			} else {
				parameters[kebabToPascal(name)] = value
			}
		}
	}
	if operation == "" {
		return fmt.Errorf("--estimate-cost on `aliyun ossutil api` requires an operation name, e.g. `aliyun ossutil api put-bucket --estimate-cost`")
	}
	return openapi.EstimateOssCost(c.originCtx, operation, parameters, pricingContext)
}

// kebabToPascal turns ossutil-style names into the PascalCase identifiers the
// pricing registry uses: put-bucket -> PutBucket, storage-class ->
// StorageClass. Already-Pascal input passes through unchanged.
func kebabToPascal(s string) string {
	parts := strings.Split(s, "-")
	var b strings.Builder
	for _, part := range parts {
		if part == "" {
			continue
		}
		b.WriteString(strings.ToUpper(part[:1]))
		b.WriteString(part[1:])
	}
	return b.String()
}
