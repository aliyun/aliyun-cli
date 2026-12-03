package mseutil

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/config"
)

func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	os.Exit(0)
}

func setupTestHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	origHome := os.Getenv("HOME")
	origUserProfile := os.Getenv("USERPROFILE")
	origHomeDrive := os.Getenv("HOMEDRIVE")
	origHomePath := os.Getenv("HOMEPATH")
	t.Cleanup(func() {
		os.Setenv("HOME", origHome)
		os.Setenv("USERPROFILE", origUserProfile)
		os.Setenv("HOMEDRIVE", origHomeDrive)
		os.Setenv("HOMEPATH", origHomePath)
	})
	os.Setenv("HOME", home)
	os.Setenv("USERPROFILE", home)
	os.Setenv("HOMEDRIVE", "")
	os.Setenv("HOMEPATH", "")
	return home
}

func prepareConfig(t *testing.T, home string, language string) {
	cfgDir := filepath.Join(home, ".aliyun")
	if err := os.MkdirAll(cfgDir, 0755); err != nil {
		t.Fatalf("mkdir cfg: %v", err)
	}
	configJSON := fmt.Sprintf(`{"current":"default","profiles":[{"name":"default","mode":"AK","access_key_id":"ak","access_key_secret":"sk","region_id":"cn-hangzhou","language":"%s"}]}`, language)
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte(configJSON), 0644); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

func prepareConfigWithMode(t *testing.T, home string, mode string, extraFields map[string]string) {
	cfgDir := filepath.Join(home, ".aliyun")
	if err := os.MkdirAll(cfgDir, 0755); err != nil {
		t.Fatalf("mkdir cfg: %v", err)
	}
	profile := map[string]interface{}{
		"name":              "default",
		"mode":              mode,
		"access_key_id":     "ak",
		"access_key_secret": "sk",
		"region_id":         "cn-hangzhou",
		"language":          "en",
	}
	for k, v := range extraFields {
		switch k {
		case "retry_timeout", "connect_timeout", "retry_count":
			if intVal, err := strconv.Atoi(v); err == nil {
				profile[k] = intVal
			} else {
				profile[k] = v
			}
		default:
			profile[k] = v
		}
	}
	configMap := map[string]interface{}{
		"current":  "default",
		"profiles": []interface{}{profile},
	}
	configJSON, err := json.Marshal(configMap)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), configJSON, 0644); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

func newOriginCtx() (*cli.Context, *bytes.Buffer, *bytes.Buffer) {
	out := &bytes.Buffer{}
	errOut := &bytes.Buffer{}
	ctx := cli.NewCommandContext(out, errOut)
	return ctx, out, errOut
}

func addConfigFlag(ctx *cli.Context, name string, value string) {
	f := &cli.Flag{Name: name, AssignedMode: cli.AssignedOnce, Category: "config"}
	f.SetAssigned(true)
	f.SetValue(value)
	ctx.Flags().Add(f)
}

func writeExecutable(t *testing.T, path string, content string) {
	if err := os.WriteFile(path, []byte(content), 0755); err != nil {
		t.Fatalf("write exec failed: %v", err)
	}
}

func mockExecCommand() *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=TestHelperProcess", "--")
	cmd.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1")
	return cmd
}

func TestRun_NotInstalled_FreshInstallAndExecute(t *testing.T) {
	home := setupTestHome(t)
	prepareConfig(t, home, "zh")

	origDownload := downloadBinaryFunc
	origExec := execCommandFunc
	origTimeNow := timeNowFunc
	origGetVersion := getRemoteBinaryVersionFunc
	downloadCount := 0
	downloadBinaryFunc = func(url, dest string) error {
		downloadCount++
		writeExecutable(t, dest, "dummy")
		return nil
	}
	execCommandFunc = func(name string, args ...string) *exec.Cmd {
		return mockExecCommand()
	}
	getRemoteBinaryVersionFunc = func(_ context.Context, url string) (string, error) { return "etag-fresh", nil }
	fixedNow := time.Unix(1700000000, 0)
	timeNowFunc = func() time.Time { return fixedNow }
	t.Cleanup(func() {
		downloadBinaryFunc = origDownload
		execCommandFunc = origExec
		timeNowFunc = origTimeNow
		getRemoteBinaryVersionFunc = origGetVersion
	})

	ctx, _, _ := newOriginCtx()
	c := NewContext(ctx)

	if err := c.Run([]string{"zookeeper", "--serverAddr", "mse-x.aliyuncs.com", "inspect"}); err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if downloadCount != 1 {
		t.Fatalf("expected download once, got %d", downloadCount)
	}
	data, err := os.ReadFile(filepath.Join(config.GetConfigPath(), ".mseutil_version_check"))
	if err != nil {
		t.Fatalf("read cache: %v", err)
	}
	if strings.TrimSpace(string(data)) != fmt.Sprintf("%d", fixedNow.Unix()) {
		t.Fatalf("cache timestamp mismatch: %s", string(data))
	}
}

func TestRun_Installed_NoVersionCheckWithinTTL(t *testing.T) {
	home := setupTestHome(t)
	prepareConfig(t, home, "en")

	execPath := filepath.Join(config.GetConfigPath(), "mseutil")
	if runtime.GOOS == "windows" {
		execPath += ".exe"
	}
	writeExecutable(t, execPath, "dummy")
	_ = os.WriteFile(filepath.Join(config.GetConfigPath(), ".mseutil_version_check"), []byte(fmt.Sprintf("%d", time.Now().Unix())), 0644)

	origDownload := downloadBinaryFunc
	origExec := execCommandFunc
	downloadCount := 0
	downloadBinaryFunc = func(url, dest string) error { downloadCount++; return nil }
	execCommandFunc = func(name string, args ...string) *exec.Cmd { return mockExecCommand() }
	t.Cleanup(func() {
		downloadBinaryFunc = origDownload
		execCommandFunc = origExec
	})

	ctx, _, _ := newOriginCtx()
	c := NewContext(ctx)
	if err := c.Run([]string{"nacos", "inspect"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if downloadCount != 0 {
		t.Fatalf("expected no download, got %d", downloadCount)
	}
}

func TestRun_InstalledPathSkipsUpdateCheck(t *testing.T) {
	home := setupTestHome(t)
	prepareConfig(t, home, "en")

	execPath := filepath.Join(config.GetConfigPath(), "mseutil")
	if runtime.GOOS == "windows" {
		execPath += ".exe"
	}
	writeExecutable(t, execPath, "dummy")

	old := time.Now().Unix() - int64(VersionCheckTTL) - 10
	_ = os.WriteFile(filepath.Join(config.GetConfigPath(), ".mseutil_version_check"), []byte(fmt.Sprintf("%d", old)), 0644)
	_ = os.WriteFile(filepath.Join(config.GetConfigPath(), ".mseutil_version"), []byte("etag-old"), 0644)

	origDownload := downloadBinaryFunc
	origExec := execCommandFunc
	origGetVersion := getRemoteBinaryVersionFunc
	downloadCount := 0
	downloadBinaryFunc = func(url, dest string) error {
		downloadCount++
		writeExecutable(t, dest, "dummy")
		return nil
	}
	execCommandFunc = func(name string, args ...string) *exec.Cmd { return mockExecCommand() }
	latestCalls := 0
	getRemoteBinaryVersionFunc = func(_ context.Context, url string) (string, error) { latestCalls++; return "etag-new", nil }
	t.Cleanup(func() {
		downloadBinaryFunc = origDownload
		execCommandFunc = origExec
		getRemoteBinaryVersionFunc = origGetVersion
	})

	ctx, _, errOut := newOriginCtx()
	c := NewContext(ctx)
	if err := c.Run([]string{"net", "help"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if downloadCount != 0 {
		t.Fatalf("version check must not install without an explicit update, got %d downloads", downloadCount)
	}
	if latestCalls != 0 {
		t.Fatalf("installed path must not resolve remote versions, got %d calls", latestCalls)
	}
	if errOut.String() != "" {
		t.Fatalf("installed path must stay silent, got %q", errOut.String())
	}
}

func TestRun_ExternalExecPath(t *testing.T) {
	home := setupTestHome(t)
	prepareConfig(t, home, "en")

	external := filepath.Join(t.TempDir(), "custom-mseutil")
	writeExecutable(t, external, "dummy")
	t.Setenv("ALIBABA_CLOUD_MSEUTIL_EXEC_PATH", external)

	origDownload := downloadBinaryFunc
	origExec := execCommandFunc
	downloadCount := 0
	downloadBinaryFunc = func(url, dest string) error { downloadCount++; return nil }
	var gotName string
	execCommandFunc = func(name string, args ...string) *exec.Cmd {
		gotName = name
		return mockExecCommand()
	}
	t.Cleanup(func() {
		downloadBinaryFunc = origDownload
		execCommandFunc = origExec
	})

	ctx, _, _ := newOriginCtx()
	c := NewContext(ctx)
	if err := c.Run([]string{"-h"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if downloadCount != 0 {
		t.Fatalf("external path should skip download")
	}
	if gotName != external {
		t.Fatalf("expected exec %s, got %s", external, gotName)
	}
}

func TestNeedCheckVersionVariants(t *testing.T) {
	home := setupTestHome(t)
	prepareConfig(t, home, "zh")
	ctx, _, _ := newOriginCtx()
	c := NewContext(ctx)
	c.InitBasicInfo()
	if c.NeedCheckVersion() {
		t.Fatalf("not installed should return false")
	}

	execPath := filepath.Join(config.GetConfigPath(), "mseutil")
	if runtime.GOOS == "windows" {
		execPath += ".exe"
	}
	writeExecutable(t, execPath, "dummy")
	c.InitBasicInfo()
	if !c.NeedCheckVersion() {
		t.Fatalf("installed no cache => true")
	}

	_ = os.WriteFile(filepath.Join(config.GetConfigPath(), ".mseutil_version_check"), []byte("abc"), 0644)
	c.InitBasicInfo()
	if !c.NeedCheckVersion() {
		t.Fatalf("invalid content => true")
	}

	_ = os.WriteFile(filepath.Join(config.GetConfigPath(), ".mseutil_version_check"), []byte(fmt.Sprintf("%d", time.Now().Unix())), 0644)
	c.InitBasicInfo()
	if c.NeedCheckVersion() {
		t.Fatalf("fresh cache => false")
	}

	_ = os.WriteFile(filepath.Join(config.GetConfigPath(), ".mseutil_version_check"), []byte(fmt.Sprintf("%d", time.Now().Unix()-int64(VersionCheckTTL)-5)), 0644)
	c.InitBasicInfo()
	if !c.NeedCheckVersion() {
		t.Fatalf("expired => true")
	}
}

func TestRemoveFlagsForMainCli(t *testing.T) {
	ctx, _, _ := newOriginCtx()
	addConfigFlag(ctx, "region", "cn-hangzhou")
	c := NewContext(ctx)
	args, err := c.RemoveFlagsForMainCli([]string{"zookeeper", "inspect", "--region", "cn-hangzhou"})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "--region") {
		t.Fatalf("region flag should be removed: %s", joined)
	}
	if !strings.Contains(joined, "inspect") {
		t.Fatalf("inspect should remain: %s", joined)
	}
}

func TestRemoveFlagsForMainCli_NilFlags(t *testing.T) {
	ctx, _, _ := newOriginCtx()
	c := NewContext(ctx)
	args, err := c.RemoveFlagsForMainCli([]string{"nacos", "ls"})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(args) != 2 || args[0] != "nacos" || args[1] != "ls" {
		t.Fatalf("unexpected args: %v", args)
	}
}

func TestGetLocalVersion_NotInstalled(t *testing.T) {
	setupTestHome(t)
	ctx, _, _ := newOriginCtx()
	c := NewContext(ctx)
	c.InitBasicInfo()
	c.installed = false
	err := c.GetLocalVersion()
	if err == nil {
		t.Fatalf("expected error when not installed")
	}
	if c.versionLocal != "" {
		t.Fatalf("versionLocal should be empty")
	}
}

func TestGetLocalVersion_Success(t *testing.T) {
	setupTestHome(t)
	ctx, _, _ := newOriginCtx()
	c := NewContext(ctx)
	c.InitBasicInfo()
	c.installed = true
	_ = os.WriteFile(c.versionFilePath, []byte("etag-abc\n"), 0644)
	if err := c.GetLocalVersion(); err != nil {
		t.Fatalf("err: %v", err)
	}
	if c.versionLocal != "etag-abc" {
		t.Fatalf("versionLocal mismatch %s", c.versionLocal)
	}
}

func TestInstallUrlAndInvocation(t *testing.T) {
	setupTestHome(t)
	ctx, _, _ := newOriginCtx()
	c := NewContext(ctx)
	c.InitBasicInfo()
	c.CheckOsTypeAndArch()
	c.versionRemote = "etag-install"

	called := false
	origDownload := downloadBinaryFunc
	downloadBinaryFunc = func(url, dest string) error {
		called = true
		expectedURL := c.downloadURL()
		if url != expectedURL {
			t.Fatalf("url mismatch: %s vs %s", url, expectedURL)
		}
		writeExecutable(t, dest, "dummy")
		return nil
	}
	defer func() { downloadBinaryFunc = origDownload }()

	if err := c.Install(); err != nil {
		t.Fatalf("Install err: %v", err)
	}
	if !called {
		t.Fatalf("download not called")
	}
	if c.versionLocal != "etag-install" {
		t.Fatalf("versionLocal should be etag-install, got %s", c.versionLocal)
	}
	if !c.installed {
		t.Fatalf("installed should be true")
	}
}

func TestUpdateCheckCacheTime(t *testing.T) {
	setupTestHome(t)
	ctx, _, _ := newOriginCtx()
	c := NewContext(ctx)
	c.InitBasicInfo()
	origNow := timeNowFunc
	fixed := time.Unix(1800000000, 0)
	timeNowFunc = func() time.Time { return fixed }
	defer func() { timeNowFunc = origNow }()

	if err := c.UpdateCheckCacheTime(); err != nil {
		t.Fatalf("err: %v", err)
	}
	b, _ := os.ReadFile(c.checkVersionCacheFilePath)
	if strings.TrimSpace(string(b)) != fmt.Sprintf("%d", fixed.Unix()) {
		t.Fatalf("cache mismatch %s", string(b))
	}
}

func TestFileExists(t *testing.T) {
	f := filepath.Join(t.TempDir(), "x.txt")
	if fileExists(f) {
		t.Fatalf("should false before create")
	}
	_ = os.WriteFile(f, []byte("1"), 0644)
	if !fileExists(f) {
		t.Fatalf("should true after create")
	}
}

func TestPrepareEnv(t *testing.T) {
	home := setupTestHome(t)
	prepareConfig(t, home, "en")
	ctx, _, _ := newOriginCtx()
	c := NewContext(ctx)
	c.InitBasicInfo()
	if err := c.PrepareEnv(); err != nil {
		t.Fatalf("PrepareEnv err: %v", err)
	}
	if c.envMap["ALIBABA_CLOUD_MSEUTIL_COMPAT_MODE"] != "aliyun mseutil" {
		t.Fatalf("COMPAT_MODE missing")
	}
	if c.envMap["REGION_ID"] != "cn-hangzhou" {
		t.Fatalf("REGION_ID mismatch: %v", c.envMap["REGION_ID"])
	}
	if c.envMap["ALIBABA_CLOUD_ACCESS_KEY_ID"] != "ak" {
		t.Fatalf("ak mismatch: %v", c.envMap["ALIBABA_CLOUD_ACCESS_KEY_ID"])
	}
	if c.envMap["ALIBABA_CLOUD_ACCESS_KEY_SECRET"] != "sk" {
		t.Fatalf("sk mismatch: %v", c.envMap["ALIBABA_CLOUD_ACCESS_KEY_SECRET"])
	}
}

func TestPrepareEnv_StsToken(t *testing.T) {
	home := setupTestHome(t)
	prepareConfigWithMode(t, home, "StsToken", map[string]string{
		"sts_token": "sts123",
	})
	ctx, _, _ := newOriginCtx()
	c := NewContext(ctx)
	c.InitBasicInfo()
	if err := c.PrepareEnv(); err != nil {
		t.Fatalf("PrepareEnv err: %v", err)
	}
	if c.envMap["ALIBABA_CLOUD_SECURITY_TOKEN"] != "sts123" {
		t.Fatalf("security token mismatch: %v", c.envMap["ALIBABA_CLOUD_SECURITY_TOKEN"])
	}
}

func TestPrepareEnv_ConfigLoadError(t *testing.T) {
	setupTestHome(t)
	ctx, _, _ := newOriginCtx()
	c := NewContext(ctx)
	c.InitBasicInfo()
	err := c.PrepareEnv()
	if err == nil {
		t.Fatalf("expected config load error")
	}
	if !strings.Contains(err.Error(), "config failed") {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestCheckOsTypeAndArchVariants(t *testing.T) {
	origGOOS := runtimeGOOSFunc
	origGOARCH := runtimeGOARCHFunc
	defer func() { runtimeGOOSFunc = origGOOS; runtimeGOARCHFunc = origGOARCH }()

	tests := []struct {
		os, arch string
		support  bool
		platOS   string
		platArch string
	}{
		{"linux", "amd64", true, "linux", "x86_64"},
		{"linux", "arm64", true, "linux", "arm64"},
		{"darwin", "amd64", true, "darwin", "x86_64"},
		{"darwin", "arm64", true, "darwin", "arm64"},
		{"windows", "amd64", true, "windows", "x86_64"},
		{"windows", "arm64", true, "windows", "arm64"},
		{"linux", "s390x", false, "", ""},
		{"unknown", "amd64", false, "", ""},
	}
	for _, tc := range tests {
		runtimeGOOSFunc = func(val string) func() string { return func() string { return val } }(tc.os)
		runtimeGOARCHFunc = func(val string) func() string { return func() string { return val } }(tc.arch)
		ctx, _, _ := newOriginCtx()
		c := NewContext(ctx)
		c.CheckOsTypeAndArch()
		if c.osSupport != tc.support {
			t.Fatalf("expect support=%v for %s/%s got %v", tc.support, tc.os, tc.arch, c.osSupport)
		}
		if c.platformOS != tc.platOS || c.platformArch != tc.platArch {
			t.Fatalf("platform mismatch for %s/%s: got %s/%s want %s/%s",
				tc.os, tc.arch, c.platformOS, c.platformArch, tc.platOS, tc.platArch)
		}
	}
}

func TestDownloadURLUsesOfficialLayout(t *testing.T) {
	origGOOS := runtimeGOOSFunc
	origGOARCH := runtimeGOARCHFunc
	defer func() { runtimeGOOSFunc = origGOOS; runtimeGOARCHFunc = origGOARCH }()

	runtimeGOOSFunc = func() string { return "darwin" }
	runtimeGOARCHFunc = func() string { return "arm64" }
	ctx, _, _ := newOriginCtx()
	c := NewContext(ctx)
	c.CheckOsTypeAndArch()
	want := defaultDownloadBase + "/darwin/arm64/mseutil"
	if got := c.downloadURL(); got != want {
		t.Fatalf("downloadURL=%s want %s", got, want)
	}
}

func TestDownloadBinary_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("binary content"))
	}))
	defer srv.Close()

	origHTTPDo := httpDoFunc
	defer func() { httpDoFunc = origHTTPDo }()
	httpDoFunc = func(req *http.Request) (*http.Response, error) {
		return http.DefaultClient.Do(req)
	}

	tmpFile := filepath.Join(t.TempDir(), "test.bin")
	err := downloadBinary(srv.URL+"/binary", tmpFile)
	if err != nil {
		t.Fatalf("downloadBinary err: %v", err)
	}
	data, err := os.ReadFile(tmpFile)
	if err != nil {
		t.Fatalf("read file err: %v", err)
	}
	if string(data) != "binary content" {
		t.Fatalf("content mismatch: %s", string(data))
	}
}

func TestDownloadBinary_ErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	origHTTPDo := httpDoFunc
	defer func() { httpDoFunc = origHTTPDo }()
	httpDoFunc = func(req *http.Request) (*http.Response, error) {
		return http.DefaultClient.Do(req)
	}

	tmpFile := filepath.Join(t.TempDir(), "test.bin")
	err := downloadBinary(srv.URL+"/binary", tmpFile)
	if err == nil || !strings.Contains(err.Error(), "status code") {
		t.Fatalf("expected status code error, got %v", err)
	}
}

func TestGetRemoteBinaryVersion_Success(t *testing.T) {
	origHTTPDo := httpDoFunc
	defer func() { httpDoFunc = origHTTPDo }()
	httpDoFunc = func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodHead {
			t.Fatalf("expected HEAD, got %s", req.Method)
		}
		if req.Header.Get("User-Agent") == "" {
			t.Fatalf("User-Agent should be set")
		}
		header := make(http.Header)
		header.Set("ETag", `"D3C873DEE520C93C652500F24494DAE8"`)
		return &http.Response{
			StatusCode: 200,
			Header:     header,
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	}

	ver, err := GetRemoteBinaryVersion(context.Background(), "https://example.com/mseutil")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if ver != "D3C873DEE520C93C652500F24494DAE8" {
		t.Errorf("version mismatch: got %s", ver)
	}
}

func TestGetRemoteBinaryVersion_NetworkError(t *testing.T) {
	origHTTPDo := httpDoFunc
	defer func() { httpDoFunc = origHTTPDo }()
	httpDoFunc = func(req *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("network down")
	}

	_, err := GetRemoteBinaryVersion(context.Background(), "https://example.com/mseutil")
	if err == nil || !strings.Contains(err.Error(), "network down") {
		t.Fatalf("expected network error, got %v", err)
	}
}

func TestGetRemoteBinaryVersion_Non200(t *testing.T) {
	origHTTPDo := httpDoFunc
	defer func() { httpDoFunc = origHTTPDo }()
	httpDoFunc = func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(""))}, nil
	}

	_, err := GetRemoteBinaryVersion(context.Background(), "https://example.com/mseutil")
	if err == nil || !strings.Contains(err.Error(), "status code 404") {
		t.Fatalf("expected 404 error, got %v", err)
	}
}

func TestGetRemoteBinaryVersionHonorsContext(t *testing.T) {
	origHTTPDo := httpDoFunc
	defer func() { httpDoFunc = origHTTPDo }()
	type ctxKey struct{}
	ctx := context.WithValue(context.Background(), ctxKey{}, "check")
	httpDoFunc = func(req *http.Request) (*http.Response, error) {
		if req.Context().Value(ctxKey{}) != "check" {
			t.Fatal("the HEAD request must inherit the background check context")
		}
		header := make(http.Header)
		header.Set("ETag", `"etag-ctx"`)
		return &http.Response{StatusCode: 200, Header: header, Body: io.NopCloser(strings.NewReader(""))}, nil
	}

	ver, err := GetRemoteBinaryVersion(ctx, "https://example.com/mseutil")
	if err != nil || ver != "etag-ctx" {
		t.Fatalf("version: %q %v", ver, err)
	}
}

func TestUnsupportedPlatform(t *testing.T) {
	origGOOS := runtimeGOOSFunc
	origGOARCH := runtimeGOARCHFunc
	defer func() { runtimeGOOSFunc = origGOOS; runtimeGOARCHFunc = origGOARCH }()
	runtimeGOOSFunc = func() string { return "plan9" }
	runtimeGOARCHFunc = func() string { return "amd64" }

	ctx, _, _ := newOriginCtx()
	c := NewContext(ctx)
	err := c.InitializeAndValidatePlatform()
	if err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("expected unsupported platform error, got %v", err)
	}
}

// --- ExitError ---

func TestExitError(t *testing.T) {
	e := &ExitError{Code: 42}
	if e.Error() != "subprocess exited with code 42" {
		t.Errorf("Error() mismatch: %s", e.Error())
	}
	if e.ExitCode() != 42 {
		t.Errorf("ExitCode() mismatch: %d", e.ExitCode())
	}
}

func TestExecuteMseutil_ExitCode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bash exit helper not used on windows")
	}
	origExec := execCommandFunc
	defer func() { execCommandFunc = origExec }()
	execCommandFunc = func(name string, args ...string) *exec.Cmd {
		return exec.Command("bash", "-c", "exit 42")
	}

	ctx, _, _ := newOriginCtx()
	c := NewContext(ctx)
	c.execFilePath = "/any/path"
	c.envMap = map[string]string{}

	err := c.ExecuteMseutil([]string{"version"})
	if err == nil {
		t.Fatalf("expected error for non-zero exit")
	}
	exitErr, ok := err.(*ExitError)
	if !ok {
		t.Fatalf("expected ExitError, got %T: %v", err, err)
	}
	if exitErr.Code != 42 {
		t.Errorf("exit code: got %d, want 42", exitErr.Code)
	}
}

func TestExecuteMseutil_Success(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bash exit helper not used on windows")
	}
	origExec := execCommandFunc
	defer func() { execCommandFunc = origExec }()
	execCommandFunc = func(name string, args ...string) *exec.Cmd {
		return exec.Command("bash", "-c", "exit 0")
	}

	ctx, _, _ := newOriginCtx()
	c := NewContext(ctx)
	c.execFilePath = "/any/path"
	c.envMap = map[string]string{"ALIBABA_CLOUD_MSEUTIL_COMPAT_MODE": "aliyun mseutil"}

	if err := c.ExecuteMseutil([]string{"version"}); err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}

// TestInstallRedactsDownloadURLCredentials drives the real install path with a
// download base URL that carries a user name and password. The stderr progress
// line, the returned error and stdout must never contain them.
func TestInstallRedactsDownloadURLCredentials(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		headStatus int
		wantErr    bool
	}{
		{name: "success", status: http.StatusOK},
		{name: "download http 503", status: http.StatusServiceUnavailable, wantErr: true},
		{name: "version probe http 503", headStatus: http.StatusServiceUnavailable, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("/mseutil/linux/x86_64/mseutil", func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodHead {
					if tc.headStatus != 0 {
						w.WriteHeader(tc.headStatus)
						return
					}
					w.Header().Set("ETag", `"build-1"`)
					return
				}
				if tc.status != http.StatusOK {
					w.WriteHeader(tc.status)
					return
				}
				_, _ = w.Write([]byte("mse-binary"))
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()

			dir := t.TempDir()
			t.Setenv("ALIBABA_CLOUD_MSEUTIL_EXEC_PATH", "")
			t.Setenv("ALIBABA_CLOUD_MSEUTIL_DOWNLOAD_BASE_URL",
				strings.Replace(srv.URL, "http://", "http://qa-user:qa-secret@", 1)+"/mseutil")
			prevPath := getConfigurePathFunc
			getConfigurePathFunc = func() string { return dir }
			defer func() { getConfigurePathFunc = prevPath }()
			prevOS, prevArch := runtimeGOOSFunc, runtimeGOARCHFunc
			runtimeGOOSFunc = func() string { return "linux" }
			runtimeGOARCHFunc = func() string { return "amd64" }
			defer func() {
				runtimeGOOSFunc = prevOS
				runtimeGOARCHFunc = prevArch
			}()

			ctx, stdout, stderr := newOriginCtx()
			c := NewContext(ctx)
			if err := c.InitializeAndValidatePlatform(); err != nil {
				t.Fatal(err)
			}
			err := c.EnsureInstalledAndUpdated()
			if tc.wantErr != (err != nil) {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if err != nil && (strings.Contains(err.Error(), "qa-user") || strings.Contains(err.Error(), "qa-secret")) {
				t.Fatalf("error leaked credentials: %v", err)
			}
			for name, text := range map[string]string{"stdout": stdout.String(), "stderr": stderr.String()} {
				if strings.Contains(text, "qa-user") || strings.Contains(text, "qa-secret") {
					t.Fatalf("%s leaked credentials: %s", name, text)
				}
			}
			if tc.headStatus == 0 {
				want := "Installing mseutil from " + srv.URL + "/mseutil/linux/x86_64/mseutil ..."
				if !strings.Contains(stderr.String(), want) {
					t.Fatalf("stderr missing redacted progress line %q: %s", want, stderr.String())
				}
			}
		})
	}
}
