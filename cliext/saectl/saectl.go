package saectl

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/alibabacloud-go/tea/tea"
	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/aliyun/aliyun-cli/v3/openapi"
	"github.com/aliyun/aliyun-cli/v3/util"
	cloudendpoint "github.com/aliyun/aliyun-openapi-runtime/endpoint"
)

type Context struct {
	originCtx                 *cli.Context
	configPath                string // aliyun config path, all bin and cache file store in the same dir
	checkVersionCacheFilePath string // cache file path to store last check version time, unix timestamp
	execFilePath              string // saectl exec file path
	installed                 bool   // whether saectl is installed
	versionLocal              string
	versionRemote             string
	isLatest                  bool
	osType                    string
	osArch                    string
	osSupport                 bool
	downloadPathSuffix        string
	envMap                    map[string]string
}

var getConfigurePathFunc = func() string {
	return config.GetConfigPath()
}

// 可替换的函数变量, 便于单元测试 mock
var (
	getLatestSaeCtlVersionFunc = GetLatestSaeCtlVersion
	downloadAndExtractFunc     = DownloadAndExtract
	execCommandFunc            = exec.Command
	execCommandContextFunc     = exec.CommandContext
	httpGetFunc                = cloudendpoint.HTTPGet
	timeNowFunc                = time.Now
	runtimeGOOSFunc            = func() string { return runtime.GOOS }
	runtimeGOARCHFunc          = func() string { return runtime.GOARCH }
)

var saectlBaseUrl = "https://sae-component-software.oss-cn-hangzhou.aliyuncs.com/saectl/"

var VersionCheckTTL = 86400 // 1 day, in seconds

func NewContext(originContext *cli.Context) *Context {
	return &Context{
		originCtx: originContext,
	}
}

func (c *Context) Run(args []string) error {
	c.InitBasicInfo()
	c.CheckOsTypeAndArch()
	if !c.osSupport {
		return fmt.Errorf("your os type %s and arch %s is not supported now", c.osType, c.osArch)
	}

	if !c.installed {
		latestVersionRemote, err := getLatestSaeCtlVersionFunc()
		if err != nil {
			return err
		}
		c.versionRemote = latestVersionRemote
		err = c.Install()
		if err != nil {
			return err
		}
		err = c.UpdateCheckCacheTime()
		if err != nil {
			return err
		}
	}

	err := c.PrepareEnv()
	if err != nil {
		return err
	}

	newArgs, err := c.RemoveFlagsForMainCli(args)
	if err != nil {
		return err
	}

	cmd := execCommandFunc(c.execFilePath, cloudendpoint.WithSuffixArgs(newArgs)...)
	envs := os.Environ()
	for k, v := range c.envMap {
		envs = append(envs, fmt.Sprintf("%s=%s", k, v))
	}
	cmd.Env = envs
	cmd.Stdout = c.originCtx.Stdout()
	cmd.Stderr = c.originCtx.Stderr()
	cmd.Stdin = os.Stdin

	err = cmd.Run()
	if err != nil {
		return fmt.Errorf("failed to execute %s %v: %v", c.execFilePath, newArgs, err)
	}
	return nil
}

func (c *Context) CheckOsTypeAndArch() {
	c.osType = runtimeGOOSFunc()
	c.osArch = runtimeGOARCHFunc()

	if c.osType == "linux" || c.osType == "darwin" || c.osType == "windows" {
		switch c.osType {
		case "linux":
			if c.osArch == "amd64" || c.osArch == "arm64" {
				c.osSupport = true
				c.downloadPathSuffix = c.osType + "-" + c.osArch + ".tar.gz"
			} else {
				c.osSupport = false
			}
		case "darwin":
			if c.osArch == "amd64" || c.osArch == "arm64" {
				c.osSupport = true
				c.downloadPathSuffix = "darwin-" + c.osArch + ".tar.gz"
			} else {
				c.osSupport = false
			}
		case "windows":
			if c.osArch == "amd64" || c.osArch == "arm64" {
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

// Upgrade installs the latest saectl release. It backs
// `aliyun extension update --name saectl`.
func Upgrade(ctx *cli.Context) error {
	c := NewContext(ctx)
	c.InitBasicInfo()
	c.CheckOsTypeAndArch()
	if !c.osSupport {
		return fmt.Errorf("your os type %s and arch %s is not supported now", c.osType, c.osArch)
	}
	latest, err := getLatestSaeCtlVersionFunc()
	if err != nil {
		return err
	}
	c.versionRemote = latest
	if err := c.Install(); err != nil {
		return err
	}
	_ = c.UpdateCheckCacheTime()
	fmt.Fprintf(ctx.Stdout(), "saectl updated to %s.\n", latest)
	return nil
}

func (c *Context) InitBasicInfo() {
	c.configPath = getConfigurePathFunc()
	c.checkVersionCacheFilePath = filepath.Join(c.configPath, ".saectl_version_check")
	c.execFilePath = filepath.Join(c.configPath, "saectl")

	if runtime.GOOS == "windows" {
		c.execFilePath += ".exe"
	}

	c.installed = fileExists(c.execFilePath)
}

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
	var lastCheckTime int64
	_, err = fmt.Sscanf(string(data), "%d", &lastCheckTime)
	if err != nil {
		return true
	}
	currentTime := timeNowFunc().Unix()
	return currentTime-lastCheckTime > int64(VersionCheckTTL)
}

func (c *Context) Install() error {
	url := fmt.Sprintf("%s%s/saectl-%s-%s", saectlBaseUrl, c.versionRemote, c.versionRemote, c.downloadPathSuffix)

	tmpDir := os.TempDir()

	ext := ".zip"
	if strings.HasSuffix(c.downloadPathSuffix, ".tar.gz") {
		ext = ".tar.gz"
	}
	tmpFile := filepath.Join(tmpDir, "saectl_download"+ext)

	if fileExists(tmpFile) {
		err := os.Remove(tmpFile)
		if err != nil {
			return err
		}
	}

	extractCenterDir := fmt.Sprintf("saectl-%s-%s", c.versionRemote, strings.TrimSuffix(c.downloadPathSuffix, ext))
	err := downloadAndExtractFunc(url, tmpFile, c.execFilePath, extractCenterDir)
	if err != nil {
		return fmt.Errorf("failed to download and extract saectl from %s: %v", url, err)
	}
	return nil
}

func DownloadAndExtract(url string, destFile string, exeFilePath string, extractCenterDir string) error {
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
	_, err = io.Copy(out, resp.Body)
	if err != nil {
		_ = out.Close()
		return fmt.Errorf("failed to write to file %s: %v", destFile, err)
	}
	if err = out.Close(); err != nil {
		return fmt.Errorf("failed to close file %s: %v", destFile, err)
	}

	destDir := filepath.Dir(destFile)
	destDirUse := filepath.Join(destDir, "saectl_extract")
	if fileExists(destDirUse) {
		err := os.RemoveAll(destDirUse)
		if err != nil {
			return fmt.Errorf("failed to remove existing dir %s: %v", destDirUse, err)
		}
	}

	if strings.HasSuffix(destFile, ".zip") {
		err = unzip(destFile, destDirUse)
	} else if strings.HasSuffix(destFile, ".tar.gz") {
		err = extractTarGz(destFile, destDirUse)
	} else {
		return fmt.Errorf("unsupported archive format for %s", destFile)
	}

	if err != nil {
		return fmt.Errorf("failed to extract file %s: %v", destFile, err)
	}

	originExtractFile := "saectl"
	if runtime.GOOS == "windows" {
		originExtractFile += ".exe"
	}

	sourceFile := filepath.Join(destDirUse, extractCenterDir, originExtractFile)
	if !fileExists(sourceFile) {
		// 回退查找根目录
		sourceFile = filepath.Join(destDirUse, originExtractFile)
		if !fileExists(sourceFile) {
			return fmt.Errorf("extracted file %s not exist", sourceFile)
		}
	}

	if fileExists(exeFilePath) {
		err := os.Remove(exeFilePath)
		if err != nil {
			return fmt.Errorf("failed to remove existing file %s: %v", exeFilePath, err)
		}
	}
	err = util.CopyFileAndRemoveSource(sourceFile, exeFilePath)
	if err != nil {
		return err
	}

	if runtime.GOOS != "windows" {
		err = os.Chmod(exeFilePath, 0755)
		if err != nil {
			return fmt.Errorf("failed to set exec permission for file %s: %v", exeFilePath, err)
		}
	}

	err = os.Remove(destFile)
	if err != nil {
		return fmt.Errorf("failed to remove temp file %s: %v", destFile, err)
	}
	err = os.RemoveAll(destDirUse)
	if err != nil {
		return fmt.Errorf("failed to remove temp dir %s: %v", destDirUse, err)
	}
	return nil
}

func extractTarGz(src, dest string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()

	gr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gr.Close()

	tr := tar.NewReader(gr)
	var extractedDest string
	destClean := filepath.Clean(dest)

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}

		cleanName, err := sanitizeArchivePath(hdr.Name)
		if err != nil {
			// Skip non-conformant entries.
			continue
		}
		if cleanName == "" {
			continue
		}

		// SAE specific policy: only extract the saectl binary; skip everything else.
		switch hdr.Typeflag {
		case tar.TypeSymlink, tar.TypeLink:
			// Skip symlink/hardlink entries to avoid path traversal via link target.
			continue
		case tar.TypeDir:
			// Skip directory entries; we create directories only as needed for the binary.
			continue
		case tar.TypeReg, tar.TypeRegA:
			if !isWantedSaectlEntry(cleanName) {
				continue
			}
			if hdr.Size < 0 || hdr.Size > saectlMaxExtractSize {
				// Skip oversized file.
				continue
			}

			filePath, err := safeJoinUnderDir(destClean, cleanName)
			if err != nil {
				// Skip illegal path.
				continue
			}
			if extractedDest != "" && extractedDest != filePath {
				// Keep the first one; skip duplicates.
				continue
			}
			extractedDest = filePath

			if err := os.MkdirAll(filepath.Dir(filePath), 0755); err != nil {
				return err
			}

			outFile, err := os.OpenFile(filePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
			if err != nil {
				return err
			}
			if _, err := io.CopyN(outFile, tr, hdr.Size); err != nil {
				outFile.Close()
				return err
			}
			if err := outFile.Close(); err != nil {
				return err
			}
			// Don't preserve archive mode; final binary permissions are set after moving to exeFilePath.
		default:
			// Skip all other entry types (pax headers, device files, etc).
			continue
		}
	}
	return nil
}

func unzip(src, dest string) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()
	var extractedDest string
	destClean := filepath.Clean(dest)

	for _, file := range r.File {
		cleanName, err := sanitizeArchivePath(file.Name)
		if err != nil {
			// Skip non-conformant entries.
			continue
		}
		if cleanName == "" {
			continue
		}

		if file.FileInfo().IsDir() {
			continue
		}

		// Refuse symlink entry (Zip doesn't have a dedicated typeflag; it's encoded in mode).
		if file.Mode()&os.ModeSymlink != 0 {
			// Skip symlink entries to avoid writing links pointing outside.
			continue
		}

		// SAE specific policy: only extract the saectl binary.
		if !isWantedSaectlEntry(cleanName) {
			continue
		}

		if file.UncompressedSize64 > uint64(saectlMaxExtractSize) {
			// Skip oversized file.
			continue
		}

		filePath, err := safeJoinUnderDir(destClean, cleanName)
		if err != nil {
			// Skip illegal path.
			continue
		}
		if extractedDest != "" && extractedDest != filePath {
			// Keep the first one; skip duplicates.
			continue
		}
		extractedDest = filePath

		if err := os.MkdirAll(filepath.Dir(filePath), 0755); err != nil {
			return err
		}

		rc, err := file.Open()
		if err != nil {
			return err
		}

		outFile, err := os.OpenFile(filePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
		if err != nil {
			_ = rc.Close()
			return err
		}

		limit := int64(saectlMaxExtractSize) + 1
		written, copyErr := io.Copy(outFile, io.LimitReader(rc, limit))

		rcErr := rc.Close()
		outErr := outFile.Close()

		if written > int64(saectlMaxExtractSize) {
			// Oversized in practice: clean up and skip.
			_ = os.Remove(filePath)
			continue
		}
		if copyErr != nil {
			return copyErr
		}
		if rcErr != nil {
			return rcErr
		}
		if outErr != nil {
			return outErr
		}
	}
	return nil
}

const saectlMaxExtractSize int64 = 200 << 20 // 200MiB, defensive upper bound

func isWantedSaectlEntry(cleanName string) bool {
	base := path.Base(cleanName)
	if runtime.GOOS == "windows" {
		return base == "saectl.exe"
	}
	return base == "saectl"
}

// sanitizeArchivePath normalizes an archive entry name into a clean, relative, forward-slash path.
// It rejects absolute paths, parent traversal, and Windows drive/UNC styles.
func sanitizeArchivePath(name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("empty entry name")
	}
	if strings.ContainsRune(name, '\x00') {
		return "", fmt.Errorf("NUL byte in entry name")
	}

	// Normalize to forward slashes before cleaning.
	name = strings.ReplaceAll(name, "\\", "/")
	for strings.HasPrefix(name, "./") {
		name = strings.TrimPrefix(name, "./")
	}
	if strings.HasPrefix(name, "/") || strings.HasPrefix(name, "//") {
		return "", fmt.Errorf("absolute/UNC path is not allowed")
	}
	if len(name) >= 2 && isASCIIAlpha(name[0]) && name[1] == ':' {
		return "", fmt.Errorf("windows drive path is not allowed")
	}

	clean := path.Clean(name)
	if clean == "." {
		return "", nil
	}
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("path traversal is not allowed")
	}
	return clean, nil
}

func safeJoinUnderDir(destDir, cleanRel string) (string, error) {
	destClean := filepath.Clean(destDir)
	joined := filepath.Join(destClean, filepath.FromSlash(cleanRel))
	rel, err := filepath.Rel(destClean, joined)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("path escapes destination directory")
	}
	return joined, nil
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func (c *Context) GetLocalVersion() error {
	return c.GetLocalVersionContext(context.Background())
}

// GetLocalVersionContext runs the version query under ctx so a canceled
// update check kills the probe instead of leaving it running.
func (c *Context) GetLocalVersionContext(ctx context.Context) error {
	if !c.installed {
		c.versionLocal = ""
		return fmt.Errorf("saectl not installed")
	}
	cmd := execCommandContextFunc(ctx, c.execFilePath, "version")
	output, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("failed to execute %s %s: %v", c.execFilePath, "version", err)
	}
	version, err := parseSaeCtlVersion(string(output))
	if err != nil {
		c.versionLocal = ""
		return err
	}
	c.versionLocal = version
	return nil
}

// saeCtlVersionPattern matches a semantic-version token in the tool output.
// `saectl version` prints a prefixed line such as "kubectl-sae version: v0.1.10",
// which the shared SemVer comparison cannot parse as a whole.
var saeCtlVersionPattern = regexp.MustCompile(`[0-9]+\.[0-9]+\.[0-9]+[0-9A-Za-z.+-]*`)

// parseSaeCtlVersion extracts the bare version from `saectl version` output so
// it can be compared as SemVer. It accepts both the prefixed line and a bare
// version; anything unparseable is an error so the caller reports "cannot
// confirm version" instead of falsely claiming the install is up to date.
func parseSaeCtlVersion(output string) (string, error) {
	if v := saeCtlVersionPattern.FindString(output); v != "" {
		if _, ok := extension.SemverCompare(v, v); ok {
			return v, nil
		}
	}
	return "", fmt.Errorf("failed to parse a semantic version from saectl output %q", strings.TrimSpace(output))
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

func (c *Context) PrepareEnv() error {
	profile, err := config.LoadProfileWithContext(c.originCtx)
	if err != nil {
		return fmt.Errorf("config failed: %s", err.Error())
	}

	var accessKeyId, accessKeySecret, stsToken string

	mode := profile.Mode
	switch mode {
	case config.AK:
		accessKeyId = profile.AccessKeyId
		accessKeySecret = profile.AccessKeySecret
	case config.StsToken:
		accessKeyId = profile.AccessKeyId
		accessKeySecret = profile.AccessKeySecret
		stsToken = profile.StsToken
	default:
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
		accessKeyId = *model.AccessKeyId
		accessKeySecret = *model.AccessKeySecret
		if model.SecurityToken != nil {
			stsToken = *model.SecurityToken
		}
	}

	envMapNew := make(map[string]string)
	if accessKeyId != "" {
		envMapNew["ALICLOUD_ACCESS_KEY"] = accessKeyId
	}
	if accessKeySecret != "" {
		envMapNew["ALICLOUD_SECRET_KEY"] = accessKeySecret
	}
	if profile.RegionId != "" {
		envMapNew["ALICLOUD_REGION"] = profile.RegionId
	}
	if stsToken != "" {
		envMapNew["ALICLOUD_STS_TOKEN"] = stsToken
	}
	c.envMap = envMapNew
	return nil
}

func (c *Context) RemoveFlagsForMainCli(args []string) ([]string, error) {
	argsNew := make([]string, 0, len(args))
	argsNew = args
	if c.originCtx.Flags() != nil && c.originCtx.Flags().Flags() != nil {
		for _, f := range c.originCtx.Flags().Flags() {
			if f.IsAssigned() && f.Category == "config" {
				for i, arg := range argsNew {
					if arg == "--"+f.Name || (f.Shorthand != 0 && arg == "-"+string(f.Shorthand)) {
						argsNew = append(argsNew[:i], argsNew[i+1:]...)
						if i < len(argsNew) {
							if f.AssignedMode != cli.AssignedNone {
								argsNew = append(argsNew[:i], argsNew[i+1:]...)
							}
						}
						break
					}
				}
			}
		}
	}

	argsNew = stripArgsEqual(argsNew,
		"--"+openapi.CliAIModeFlagName,
		"--"+openapi.CliNoAIModeFlagName,
	)

	return argsNew, nil
}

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

func GetLatestSaeCtlVersion() (string, error) {
	url := saectlBaseUrl + "version.txt"
	client := &http.Client{
		Timeout: 30 * time.Second,
	}

	req, err := cloudendpoint.NewRequest("GET", url, nil)
	if err != nil {
		return "", fmt.Errorf("failed to create request for %s: %v", url, err)
	}

	req.Header.Set("User-Agent", "aliyun-cli/"+cli.Version)

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to fetch content from %s: %v", url, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP request failed with status code %d from %s", resp.StatusCode, url)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response body from %s: %v", url, err)
	}

	data := string(body)
	version := strings.TrimSpace(data)
	if version == "" {
		return "", fmt.Errorf("failed to parse version from response body: empty string")
	}

	return version, nil
}
