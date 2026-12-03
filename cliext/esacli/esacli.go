package esacli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/aimode"
	cloudendpoint "github.com/aliyun/aliyun-openapi-runtime/endpoint"
)

// getWithContext builds a suffix-aware GET bound to the caller's context and
// a finite client timeout, so a stalled registry cannot outlive the check.
var versionCheckClient = &http.Client{Timeout: 30 * time.Second}

func getWithContext(ctx context.Context, address string) (*http.Response, error) {
	req, err := cloudendpoint.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	return versionCheckClient.Do(req)
}

type Context struct {
	originCtx                 *cli.Context
	configPath                string
	checkVersionCacheFilePath string
	prefixPath                string
	nodePath                  string
	npmPath                   string
	execFilePath              string
	installed                 bool
	versionLocal              string
	versionRemote             string
	osType                    string
	osArch                    string
}

var (
	getConfigurePathFunc = func() string { return config.GetConfigPath() }
	execCommandFunc      = exec.Command
	httpGetFunc          = getWithContext
	timeNowFunc          = time.Now
	runtimeGOOSFunc      = func() string { return runtime.GOOS }
	runtimeGOARCHFunc    = func() string { return runtime.GOARCH }
	lookPathFunc         = exec.LookPath
)

const (
	npmPackageName   = "esa-cli"
	prefixDirName    = "esa-cli-prefix"
	minNodeMajor     = 20
	versionCacheFile = ".esa_cli_version_check"
	downloadBaseURL  = "https://aliyun-cli-pub.oss-cn-hangzhou.aliyuncs.com/cli-ext/esa-cli/downloads"
)

var VersionCheckTTL = 86400

func NewContext(originContext *cli.Context) *Context {
	return &Context{originCtx: originContext}
}

func (c *Context) Run(args []string) error {
	if err := c.InitBasicInfo(); err != nil {
		return err
	}
	if err := c.EnsureNodeAvailable(); err != nil {
		return err
	}
	// npm is only needed to install/upgrade the managed copy. When the user
	// points ALIBABA_CLOUD_ESA_CLI_EXEC_PATH at an existing binary, honour
	// that escape hatch even on machines without npm.
	if !c.usingExecPathOverride() {
		if err := c.EnsureNpmAvailable(); err != nil {
			return err
		}
	}
	if err := c.EnsurePrefixAndPackage(); err != nil {
		return err
	}

	c.applyMainCliFlagsFromArgs(args)

	newArgs, err := c.RemoveFlagsForMainCli(args)
	if err != nil {
		return err
	}
	return c.ExecuteEsacli(newArgs)
}

func (c *Context) InitBasicInfo() error {
	c.osType = runtimeGOOSFunc()
	c.osArch = runtimeGOARCHFunc()
	c.configPath = getConfigurePathFunc()
	c.checkVersionCacheFilePath = filepath.Join(c.configPath, versionCacheFile)
	c.prefixPath = filepath.Join(c.configPath, prefixDirName)

	// npm prefix install layout:
	//   unix:    <prefix>/bin/esa-cli
	//   windows: <prefix>/esa-cli.cmd
	if c.osType == "windows" {
		c.execFilePath = filepath.Join(c.prefixPath, "esa-cli.cmd")
	} else {
		c.execFilePath = filepath.Join(c.prefixPath, "bin", "esa-cli")
	}

	if envPath := strings.TrimSpace(os.Getenv("ALIBABA_CLOUD_ESA_CLI_EXEC_PATH")); envPath != "" {
		c.execFilePath = envPath
	}
	c.installed = fileExists(c.execFilePath)
	return nil
}

// EnsureNodeAvailable detects system node >= minNodeMajor. esa-cli ships
// as ESM with top-level await, so anything older fails with cryptic
// SyntaxError — we surface an actionable hint instead.
func (c *Context) EnsureNodeAvailable() error {
	if envPath := strings.TrimSpace(os.Getenv("ALIBABA_CLOUD_ESA_CLI_NODE_PATH")); envPath != "" {
		c.nodePath = envPath
		return nil
	}
	path, err := lookPathFunc("node")
	if err != nil {
		return fmt.Errorf("node >= %d is required for `aliyun esa-cli`.\n"+
			"  macOS:   brew install node@%d\n"+
			"  Linux:   https://nodejs.org/en/download (LTS)\n"+
			"  Windows: https://nodejs.org/en/download\n"+
			"Or set ALIBABA_CLOUD_ESA_CLI_NODE_PATH=/path/to/node",
			minNodeMajor, minNodeMajor)
	}
	major, err := getNodeMajorFunc(path)
	if err != nil {
		return fmt.Errorf("failed to detect node version at %s: %v", path, err)
	}
	if major < minNodeMajor {
		return fmt.Errorf("node version too old (got %d.x, need >= %d). Install Node %d LTS from https://nodejs.org/",
			major, minNodeMajor, minNodeMajor)
	}
	c.nodePath = path
	return nil
}

// EnsureNpmAvailable picks an npm matching the chosen node. On some
// distros (debian/ubuntu) nodejs and npm are separate packages, so we
// prefer the npm that ships next to the detected node binary before
// falling back to PATH.
func (c *Context) EnsureNpmAvailable() error {
	if envPath := strings.TrimSpace(os.Getenv("ALIBABA_CLOUD_ESA_CLI_NPM_PATH")); envPath != "" {
		c.npmPath = envPath
		return nil
	}
	// Look for npm next to node first.
	nodeDir := filepath.Dir(c.nodePath)
	candidate := filepath.Join(nodeDir, "npm")
	if c.osType == "windows" {
		candidate = filepath.Join(nodeDir, "npm.cmd")
	}
	if fileExists(candidate) {
		c.npmPath = candidate
		return nil
	}
	path, err := lookPathFunc("npm")
	if err != nil {
		return fmt.Errorf("npm not found in PATH (looked next to %s and via $PATH).\n"+
			"  Debian/Ubuntu: sudo apt install npm\n"+
			"  RHEL/CentOS:   sudo dnf install npm\n"+
			"Or set ALIBABA_CLOUD_ESA_CLI_NPM_PATH=/path/to/npm",
			c.nodePath)
	}
	c.npmPath = path
	return nil
}

func (c *Context) EnsurePrefixAndPackage() error {
	if c.usingExecPathOverride() {
		// The user opted out of the managed install; make sure the override
		// is a usable executable so we fail fast with an actionable message
		// instead of a cryptic exec error later.
		return c.validateExecPathOverride()
	}

	if err := os.MkdirAll(c.prefixPath, 0o755); err != nil {
		return fmt.Errorf("failed to create prefix %s: %v", c.prefixPath, err)
	}

	if !c.installed {
		fmt.Fprintln(c.originCtx.Stderr(), "Installing esa-cli...")
		if err := c.npmInstall(false); err != nil {
			return err
		}
		c.installed = fileExists(c.execFilePath)
		if !c.installed {
			return fmt.Errorf("esa-cli install completed but binary not found at %s", c.execFilePath)
		}
		_ = c.UpdateCheckCacheTime()
		return nil
	}

	return nil
}

// publishedVersion resolves the version an explicit update would install:
// the version pin when set, otherwise the OSS version.txt channel, otherwise
// the npm registry's latest tag. It mirrors npmInstall's source order, so the
// check never reports a version the install would not use.
func (c *Context) publishedVersion(ctx context.Context) (string, error) {
	if v := strings.TrimSpace(os.Getenv("ALIBABA_CLOUD_ESA_CLI_VERSION")); v != "" {
		return v, nil
	}
	if v, err := c.fetchOSSVersion(ctx); err == nil && v != "" {
		return v, nil
	}
	return c.fetchNpmVersion(ctx)
}

// fetchNpmVersion reads the latest published version from the same npm
// registry npmInstall would use.
func (c *Context) fetchNpmVersion(ctx context.Context) (string, error) {
	registry := c.npmRegistry()
	url := strings.TrimRight(cloudendpoint.WithSuffix(registry), "/") + "/" + npmPackageName + "/latest"
	resp, err := httpGetFunc(ctx, url)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("npm registry HTTP %d for %s", resp.StatusCode, npmPackageName)
	}
	var pkg struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&pkg); err != nil {
		return "", err
	}
	v := strings.TrimSpace(pkg.Version)
	if v == "" {
		return "", fmt.Errorf("npm registry returned no version for %s", npmPackageName)
	}
	return v, nil
}

const defaultNpmRegistry = "https://registry.npmjs.org"

// npmRegistry resolves the registry npmInstall would query: the explicit CLI
// override, then npm's own NPM_CONFIG_REGISTRY, the user .npmrc and finally the
// global npmrc that configures the `npm install -g` target. A configured
// registry is never silently replaced by the public one, so a private mirror
// cannot be misreported as up to date. The install runs
// `npm install -g --prefix`, which ignores a project .npmrc, so that file must
// not influence the check either.
func (c *Context) npmRegistry() string {
	if r := strings.TrimSpace(os.Getenv("ALIBABA_CLOUD_ESA_CLI_NPM_REGISTRY")); r != "" {
		return r
	}
	if r := strings.TrimSpace(os.Getenv("NPM_CONFIG_REGISTRY")); r != "" {
		return r
	}
	userConfig := strings.TrimSpace(os.Getenv("NPM_CONFIG_USERCONFIG"))
	if userConfig == "" {
		if home, err := os.UserHomeDir(); err == nil {
			userConfig = filepath.Join(home, ".npmrc")
		}
	}
	if userConfig != "" {
		if r := registryFromNpmrc(userConfig); r != "" {
			return r
		}
	}
	if r := registryFromNpmrc(c.globalNpmrc()); r != "" {
		return r
	}
	return defaultNpmRegistry
}

// globalNpmrc returns the npmrc that applies to `npm install -g --prefix`:
// the NPM_CONFIG_GLOBALCONFIG override, or the npm global config inside the
// managed prefix. The project .npmrc does not apply to a global install.
func (c *Context) globalNpmrc() string {
	if p := strings.TrimSpace(os.Getenv("NPM_CONFIG_GLOBALCONFIG")); p != "" {
		return p
	}
	if c.prefixPath == "" {
		return ""
	}
	return filepath.Join(c.prefixPath, "etc", "npmrc")
}

func registryFromNpmrc(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(key), "registry") {
			continue
		}
		if v := strings.TrimSpace(os.ExpandEnv(value)); v != "" {
			return v
		}
	}
	return ""
}

// localVersion reads the installed npm package version.
func (c *Context) localVersion() string {
	pkgJSON := filepath.Join(c.prefixPath, "lib", "node_modules", npmPackageName, "package.json")
	if c.osType == "windows" {
		pkgJSON = filepath.Join(c.prefixPath, "node_modules", npmPackageName, "package.json")
	}
	data, err := os.ReadFile(pkgJSON)
	if err != nil {
		return ""
	}
	var pkg struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return ""
	}
	return strings.TrimSpace(pkg.Version)
}

// Upgrade installs the latest esa-cli npm package. It backs
// `aliyun extension update --name esa-cli`.
func Upgrade(ctx *cli.Context) error {
	c := NewContext(ctx)
	if err := c.InitBasicInfo(); err != nil {
		return err
	}
	if c.usingExecPathOverride() {
		return fmt.Errorf("esa-cli is managed externally via ALIBABA_CLOUD_ESA_CLI_EXEC_PATH; unset it to let `aliyun extension update` manage the package")
	}
	if err := c.EnsureNodeAvailable(); err != nil {
		return err
	}
	if err := c.EnsureNpmAvailable(); err != nil {
		return err
	}
	if err := os.MkdirAll(c.prefixPath, 0o755); err != nil {
		return fmt.Errorf("failed to create prefix %s: %v", c.prefixPath, err)
	}
	if err := c.npmInstall(false); err != nil {
		return err
	}
	c.installed = fileExists(c.execFilePath)
	_ = c.UpdateCheckCacheTime()
	if v := c.localVersion(); v != "" {
		fmt.Fprintf(ctx.Stdout(), "esa-cli updated to %s.\n", v)
	} else {
		fmt.Fprintln(ctx.Stdout(), "esa-cli updated.")
	}
	return nil
}

// npmInstall resolves a target version (OSS version.txt if available,
// otherwise the npm "latest" tag) and then runs `npm install --prefix=...`.
// We do not depend on OSS being authoritative — version.txt is just a
// pinning channel; absence of it falls back to npm registry's latest.
func (c *Context) npmInstall(upgrade bool) error {
	target := npmPackageName
	if v := strings.TrimSpace(os.Getenv("ALIBABA_CLOUD_ESA_CLI_VERSION")); v != "" {
		target = npmPackageName + "@" + v
	} else if v, err := c.fetchOSSVersion(context.Background()); err == nil && v != "" {
		c.versionRemote = v
		target = npmPackageName + "@" + v
	}

	// -g + --prefix gives global install layout: <prefix>/bin/esa-cli (unix)
	// or <prefix>/esa-cli.cmd (windows). Without -g, npm creates a local
	// install whose bin symlinks land in node_modules/.bin instead.
	args := []string{
		"install", "-g",
		"--prefix", c.prefixPath,
		"--no-fund", "--no-audit",
		"--loglevel=warn",
		target,
	}
	if registry := strings.TrimSpace(os.Getenv("ALIBABA_CLOUD_ESA_CLI_NPM_REGISTRY")); registry != "" {
		args = append(args, "--registry", cloudendpoint.WithSuffix(registry))
	}

	cmd := execCommandFunc(c.npmPath, args...)
	cmd.Stdout = c.originCtx.Stderr()
	cmd.Stderr = c.originCtx.Stderr()
	if err := cmd.Run(); err != nil {
		if upgrade {
			// upgrade is best-effort — never block on it
			return nil
		}
		return fmt.Errorf("failed to install %s into %s via npm: %v\n"+
			"Hints:\n"+
			"  - Use a custom registry: export ALIBABA_CLOUD_ESA_CLI_NPM_REGISTRY=...\n"+
			"  - Pin a version:         export ALIBABA_CLOUD_ESA_CLI_VERSION=x.y.z\n"+
			"  - Use a local binary:    export ALIBABA_CLOUD_ESA_CLI_EXEC_PATH=$(which esa-cli)",
			target, c.prefixPath, err)
	}
	return nil
}

func (c *Context) fetchOSSVersion(ctx context.Context) (string, error) {
	base := strings.TrimRight(c.effectiveBaseURL(), "/")
	resp, err := httpGetFunc(ctx, cloudendpoint.WithSuffix(base+"/version.txt"))
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("version.txt HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(body)), nil
}

func (c *Context) effectiveBaseURL() string {
	if u := strings.TrimSpace(os.Getenv("ALIBABA_CLOUD_ESA_CLI_DOWNLOAD_BASE_URL")); u != "" {
		return u
	}
	return downloadBaseURL
}

// applyMainCliFlagsFromArgs mirrors computenestutil: KeepArgs skips flag
// parsing, so we manually fold aliyun config flags from raw args into
// ctx.Flags() to make LoadProfileWithContext see command-line overrides.
func (c *Context) applyMainCliFlagsFromArgs(args []string) {
	if c.originCtx == nil || c.originCtx.Flags() == nil {
		return
	}
	flags := c.originCtx.Flags()
	for i := 0; i < len(args); i++ {
		a := args[i]

		var f *cli.Flag
		var value string
		var hasValue bool

		switch {
		case strings.HasPrefix(a, "--"):
			name := a[2:]
			if idx := strings.Index(a, "="); idx > 0 {
				name = a[2:idx]
				value = a[idx+1:]
				hasValue = true
			}
			f = flags.Get(name)
		case strings.HasPrefix(a, "-") && len(a) > 1:
			// shorthand form: -p / -p=value / -pvalue (e.g. profile, endpoint)
			f = flags.GetByShorthand(rune(a[1]))
			if rest := a[2:]; rest != "" {
				value = strings.TrimPrefix(rest, "=")
				hasValue = true
			}
		default:
			continue
		}

		if f == nil || f.Category != "config" {
			continue
		}
		needsValue := f.AssignedMode != cli.AssignedNone
		if needsValue {
			if !hasValue {
				if i+1 >= len(args) {
					continue
				}
				value = args[i+1]
				i++
			}
			f.SetAssigned(true)
			f.SetValue(value)
		} else {
			f.SetAssigned(true)
		}
	}
}

func (c *Context) RemoveFlagsForMainCli(args []string) ([]string, error) {
	longNeedsValue := make(map[string]bool)
	shortNeedsValue := make(map[string]bool)

	mainCliFs := cli.NewFlagSet()
	config.AddFlags(mainCliFs)
	for _, f := range mainCliFs.Flags() {
		if f.Category != "config" {
			continue
		}
		needsValue := f.AssignedMode != cli.AssignedNone
		if f.Name != "" {
			longNeedsValue["--"+f.Name] = needsValue
		}
		if f.Shorthand != 0 {
			shortNeedsValue["-"+string(f.Shorthand)] = needsValue
		}
	}

	if c.originCtx != nil && c.originCtx.Flags() != nil && c.originCtx.Flags().Flags() != nil {
		for _, f := range c.originCtx.Flags().Flags() {
			if !f.IsAssigned() || f.Category != "config" {
				continue
			}
			needsValue := f.AssignedMode != cli.AssignedNone
			if f.Name != "" {
				longNeedsValue["--"+f.Name] = needsValue
			}
			if f.Shorthand != 0 {
				shortNeedsValue["-"+string(f.Shorthand)] = needsValue
			}
		}
	}

	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "--") {
			if idx := strings.Index(a, "="); idx > 0 {
				if _, ok := longNeedsValue[a[:idx]]; ok {
					continue
				}
			}
		}
		if needs, ok := longNeedsValue[a]; ok {
			if needs && i+1 < len(args) {
				i++
			}
			continue
		}
		if needs, ok := shortNeedsValue[a]; ok {
			if needs && i+1 < len(args) {
				i++
			}
			continue
		}
		out = append(out, a)
	}
	return out, nil
}

// PrepareEnv builds the env for the esa-cli subprocess. Mirrors the
// computenestutil approach: profile-derived ALIBABA_CLOUD_* creds (incl.
// RamRoleArn → STS exchange), region, ai-mode UA injection, and a
// COMPAT_MODE marker so esa-cli can adapt help/telemetry.
func (c *Context) PrepareEnv() ([]string, error) {
	profile, err := config.LoadProfileWithContext(c.originCtx)
	if err != nil {
		return nil, fmt.Errorf("config failed: %s", err.Error())
	}
	if c.originCtx != nil && c.originCtx.Flags() != nil {
		profile.OverwriteWithFlags(c.originCtx)
	}

	var accessKeyId, accessKeySecret, stsToken string

	switch profile.Mode {
	case config.AK:
		accessKeyId = profile.AccessKeyId
		accessKeySecret = profile.AccessKeySecret
	case config.StsToken:
		accessKeyId = profile.AccessKeyId
		accessKeySecret = profile.AccessKeySecret
		stsToken = profile.StsToken
	default:
		credential, err := profile.GetCredential(c.originCtx, nil)
		if err != nil {
			return nil, fmt.Errorf("can't get credential: %s", err)
		}
		model, err := credential.GetCredential()
		if err != nil {
			return nil, fmt.Errorf("can't get credential: %s", err)
		}
		accessKeyId = *model.AccessKeyId
		accessKeySecret = *model.AccessKeySecret
		if model.SecurityToken != nil {
			stsToken = *model.SecurityToken
		}
	}

	envs := os.Environ()
	if accessKeyId != "" {
		envs = append(envs, "ALIBABA_CLOUD_ACCESS_KEY_ID="+accessKeyId)
	}
	if accessKeySecret != "" {
		envs = append(envs, "ALIBABA_CLOUD_ACCESS_KEY_SECRET="+accessKeySecret)
	}
	if stsToken != "" {
		envs = append(envs, "ALIBABA_CLOUD_SECURITY_TOKEN="+stsToken)
	}
	if profile.RegionId != "" {
		envs = append(envs, "ALIBABA_CLOUD_REGION_ID="+profile.RegionId)
	}

	envs = append(envs, "ALIBABA_CLOUD_ESA_CLI_COMPAT_MODE=aliyun esa-cli")

	if _, ok := os.LookupEnv("ALIBABA_CLOUD_USER_AGENT"); !ok {
		configDir := config.GetConfigDir(c.originCtx)
		if cfg, err := aimode.Load(configDir); err == nil && cfg != nil {
			if ua := strings.TrimSpace(cfg.UserAgent); ua != "" {
				envs = append(envs, "ALIBABA_CLOUD_USER_AGENT="+ua)
			}
		}
	}
	return envs, nil
}

// ExecuteEsacli invokes the resolved esa-cli binary. For v1 we use the
// same stdio wiring as computenestutil; TTY/raw-mode handling for the
// `dev` command will land in a follow-up commit (ink/React requires the
// child to see real TTY fds, not io.Writer adapters).
func (c *Context) ExecuteEsacli(args []string) error {
	cmd := execCommandFunc(c.execFilePath, cloudendpoint.WithSuffixArgs(args)...)
	envs, err := c.PrepareEnv()
	if err != nil {
		return err
	}
	cmd.Env = envs
	cmd.Stdout = c.originCtx.Stdout()
	cmd.Stderr = c.originCtx.Stderr()
	cmd.Stdin = os.Stdin
	wd, _ := os.Getwd()
	cmd.Dir = wd

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to execute %s %v: %v", c.execFilePath, args, err)
	}
	return nil
}

// --- version cache (24h TTL) ----------------------------------------------

func (c *Context) NeedCheckVersion() bool {
	if !c.installed {
		return false
	}
	if !fileExists(c.checkVersionCacheFilePath) {
		return true
	}
	data, err := os.ReadFile(c.checkVersionCacheFilePath)
	if err != nil {
		return true
	}
	var lastCheck int64
	if _, err := fmt.Sscanf(string(data), "%d", &lastCheck); err != nil {
		return true
	}
	return timeNowFunc().Unix()-lastCheck > int64(VersionCheckTTL)
}

func (c *Context) UpdateCheckCacheTime() error {
	now := timeNowFunc().Unix()
	return os.WriteFile(c.checkVersionCacheFilePath, []byte(fmt.Sprintf("%d", now)), 0o644)
}

// --- helpers --------------------------------------------------------------

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// usingExecPathOverride reports whether the user pinned an existing esa-cli
// binary via ALIBABA_CLOUD_ESA_CLI_EXEC_PATH, in which case the managed
// npm install/upgrade path (and the npm requirement) is bypassed.
func (c *Context) usingExecPathOverride() bool {
	return strings.TrimSpace(os.Getenv("ALIBABA_CLOUD_ESA_CLI_EXEC_PATH")) != ""
}

// validateExecPathOverride ensures ALIBABA_CLOUD_ESA_CLI_EXEC_PATH points at a
// regular, executable file (existence alone is not enough — a directory or a
// non-executable file would otherwise surface as a cryptic exec failure).
func (c *Context) validateExecPathOverride() error {
	info, err := os.Stat(c.execFilePath)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("ALIBABA_CLOUD_ESA_CLI_EXEC_PATH=%q does not point to an existing file", c.execFilePath)
		}
		return fmt.Errorf("ALIBABA_CLOUD_ESA_CLI_EXEC_PATH=%q: %v", c.execFilePath, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("ALIBABA_CLOUD_ESA_CLI_EXEC_PATH=%q is not a regular file", c.execFilePath)
	}
	// Windows does not use Unix permission bits for executability.
	if c.osType != "windows" && info.Mode()&0o111 == 0 {
		return fmt.Errorf("ALIBABA_CLOUD_ESA_CLI_EXEC_PATH=%q is not executable", c.execFilePath)
	}
	return nil
}

var getNodeMajorFunc = getNodeMajor

func getNodeMajor(nodeBin string) (int, error) {
	cmd := execCommandFunc(nodeBin, "--version")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return 0, err
	}
	// "v20.18.0\n" → "20"
	s := strings.TrimSpace(out.String())
	s = strings.TrimPrefix(s, "v")
	dot := strings.Index(s, ".")
	if dot < 0 {
		return 0, fmt.Errorf("unexpected node --version output: %q", out.String())
	}
	return strconv.Atoi(s[:dot])
}
