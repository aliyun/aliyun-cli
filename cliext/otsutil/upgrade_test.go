package otsutil

import (
	"errors"
	"strings"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
)

func withOtsUpgradeStubs(t *testing.T, osName, arch, latest string, latestErr, downloadErr error) (*cli.Context, func() int) {
	t.Helper()
	dir := t.TempDir()
	origConfig := getConfigurePathFunc
	origLatest := getLatestOtsUtilVersionFunc
	origDownload := downloadAndUnzipFunc
	origGOOS := runtimeGOOSFunc
	origGOARCH := runtimeGOARCHFunc
	t.Cleanup(func() {
		getConfigurePathFunc = origConfig
		getLatestOtsUtilVersionFunc = origLatest
		downloadAndUnzipFunc = origDownload
		runtimeGOOSFunc = origGOOS
		runtimeGOARCHFunc = origGOARCH
	})
	getConfigurePathFunc = func() string { return dir }
	runtimeGOOSFunc = func() string { return osName }
	runtimeGOARCHFunc = func() string { return arch }
	getLatestOtsUtilVersionFunc = func() (string, error) { return latest, latestErr }
	downloads := 0
	downloadAndUnzipFunc = func(url, destFile, exeFilePath, extractCenterDir string) error {
		downloads++
		return downloadErr
	}
	ctx, _, _ := newOriginCtx()
	return ctx, func() int { return downloads }
}

func TestUpgradeInstallsLatest(t *testing.T) {
	ctx, downloads := withOtsUpgradeStubs(t, "linux", "amd64", "1.0.3", nil, nil)
	if err := Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	if downloads() != 1 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradeRejectsUnsupportedPlatform(t *testing.T) {
	ctx, downloads := withOtsUpgradeStubs(t, "plan9", "mips", "1.0.3", nil, nil)
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("err %v", err)
	}
	if downloads() != 0 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradePropagatesLatestError(t *testing.T) {
	ctx, downloads := withOtsUpgradeStubs(t, "linux", "amd64", "", errors.New("version.txt 500"), nil)
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "version.txt 500") {
		t.Fatalf("err %v", err)
	}
	if downloads() != 0 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradePropagatesDownloadError(t *testing.T) {
	ctx, _ := withOtsUpgradeStubs(t, "linux", "amd64", "1.0.3", nil, errors.New("zip corrupt"))
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "zip corrupt") {
		t.Fatalf("err %v", err)
	}
}
