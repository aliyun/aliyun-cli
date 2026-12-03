package saectl

import (
	"errors"
	"strings"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
)

func withSaeUpgradeStubs(t *testing.T, osName, arch, latest string, latestErr, downloadErr error) (*cli.Context, func() int) {
	t.Helper()
	dir := t.TempDir()
	origConfig := getConfigurePathFunc
	origLatest := getLatestSaeCtlVersionFunc
	origDownload := downloadAndExtractFunc
	origGOOS := runtimeGOOSFunc
	origGOARCH := runtimeGOARCHFunc
	t.Cleanup(func() {
		getConfigurePathFunc = origConfig
		getLatestSaeCtlVersionFunc = origLatest
		downloadAndExtractFunc = origDownload
		runtimeGOOSFunc = origGOOS
		runtimeGOARCHFunc = origGOARCH
	})
	getConfigurePathFunc = func() string { return dir }
	runtimeGOOSFunc = func() string { return osName }
	runtimeGOARCHFunc = func() string { return arch }
	getLatestSaeCtlVersionFunc = func() (string, error) { return latest, latestErr }
	downloads := 0
	downloadAndExtractFunc = func(url, destFile, exeFilePath, extractCenterDir string) error {
		downloads++
		return downloadErr
	}
	ctx, _, _ := newOriginCtx()
	return ctx, func() int { return downloads }
}

func TestUpgradeInstallsLatest(t *testing.T) {
	ctx, downloads := withSaeUpgradeStubs(t, "linux", "amd64", "v0.3.0", nil, nil)
	if err := Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	if downloads() != 1 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradeRejectsUnsupportedPlatform(t *testing.T) {
	ctx, downloads := withSaeUpgradeStubs(t, "plan9", "mips", "v0.3.0", nil, nil)
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("err %v", err)
	}
	if downloads() != 0 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradePropagatesLatestError(t *testing.T) {
	ctx, downloads := withSaeUpgradeStubs(t, "linux", "amd64", "", errors.New("version lookup failed"), nil)
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "version lookup failed") {
		t.Fatalf("err %v", err)
	}
	if downloads() != 0 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradePropagatesDownloadError(t *testing.T) {
	ctx, _ := withSaeUpgradeStubs(t, "linux", "amd64", "v0.3.0", nil, errors.New("extract failed"))
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "extract failed") {
		t.Fatalf("err %v", err)
	}
}
