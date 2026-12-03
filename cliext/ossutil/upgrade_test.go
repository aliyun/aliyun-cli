package ossutil

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
)

func withOssUpgradeStubs(t *testing.T, osName, arch, latest string, latestErr, downloadErr error) (*cli.Context, func() int, string) {
	t.Helper()
	dir := t.TempDir()
	origConfig := getConfigurePathFunc
	origLatest := getLatestOssUtilVersionFunc
	origDownload := downloadAndUnzipFunc
	origGOOS := runtimeGOOSFunc
	origGOARCH := runtimeGOARCHFunc
	t.Cleanup(func() {
		getConfigurePathFunc = origConfig
		getLatestOssUtilVersionFunc = origLatest
		downloadAndUnzipFunc = origDownload
		runtimeGOOSFunc = origGOOS
		runtimeGOARCHFunc = origGOARCH
	})
	t.Setenv("ALIBABA_CLOUD_OSSUTIL_EXEC_PATH", "")
	getConfigurePathFunc = func() string { return dir }
	runtimeGOOSFunc = func() string { return osName }
	runtimeGOARCHFunc = func() string { return arch }
	getLatestOssUtilVersionFunc = func() (string, error) { return latest, latestErr }
	downloads := 0
	downloadAndUnzipFunc = func(url, destFile, exeFilePath, extractCenterDir string) error {
		downloads++
		return downloadErr
	}
	ctx, _, _ := newOriginCtx()
	return ctx, func() int { return downloads }, dir
}

func TestUpgradeInstallsLatest(t *testing.T) {
	ctx, downloads, _ := withOssUpgradeStubs(t, "linux", "amd64", "1.7.0", nil, nil)
	if err := Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	if downloads() != 1 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradeRejectsExecPathOverride(t *testing.T) {
	ctx, downloads, _ := withOssUpgradeStubs(t, "linux", "amd64", "1.7.0", nil, nil)
	external := filepath.Join(t.TempDir(), "ossutil")
	t.Setenv("ALIBABA_CLOUD_OSSUTIL_EXEC_PATH", external)
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "managed externally") {
		t.Fatalf("err %v", err)
	}
	if downloads() != 0 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradeRejectsUnsupportedPlatform(t *testing.T) {
	ctx, downloads, _ := withOssUpgradeStubs(t, "plan9", "mips", "1.7.0", nil, nil)
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("err %v", err)
	}
	if downloads() != 0 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradePropagatesLatestError(t *testing.T) {
	ctx, downloads, _ := withOssUpgradeStubs(t, "linux", "amd64", "", errors.New("latest offline"), nil)
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "latest offline") {
		t.Fatalf("err %v", err)
	}
	if downloads() != 0 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradePropagatesDownloadError(t *testing.T) {
	ctx, _, dir := withOssUpgradeStubs(t, "linux", "amd64", "1.7.0", nil, errors.New("unzip failed"))
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "unzip failed") {
		t.Fatalf("err %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ossutil")); !os.IsNotExist(err) {
		t.Fatalf("failed install must not leave a binary: %v", err)
	}
}
