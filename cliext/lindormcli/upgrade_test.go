package lindormcli

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
)

func withLindormUpgradeStubs(t *testing.T, osName, arch, latest string, latestErr, downloadErr error) (*cli.Context, func() int) {
	t.Helper()
	home := setupTestHome(t)
	prepareConfig(t, home, "en")
	origDownload := downloadBinaryFunc
	origGetLatest := getLatestLindormCliVersionFunc
	origGOOS := runtimeGOOSFunc
	origGOARCH := runtimeGOARCHFunc
	t.Cleanup(func() {
		downloadBinaryFunc = origDownload
		getLatestLindormCliVersionFunc = origGetLatest
		runtimeGOOSFunc = origGOOS
		runtimeGOARCHFunc = origGOARCH
	})
	runtimeGOOSFunc = func() string { return osName }
	runtimeGOARCHFunc = func() string { return arch }
	getLatestLindormCliVersionFunc = func() (string, error) { return latest, latestErr }
	downloads := 0
	downloadBinaryFunc = func(url, dest string) error {
		downloads++
		if downloadErr != nil {
			return downloadErr
		}
		return os.WriteFile(dest, []byte("#!/bin/sh\n"), 0o755)
	}
	ctx, _, _ := newOriginCtx()
	return ctx, func() int { return downloads }
}

func TestUpgradeInstallsLatest(t *testing.T) {
	ctx, downloads := withLindormUpgradeStubs(t, "linux", "amd64", "v0.2.0", nil, nil)
	if err := Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	if downloads() != 1 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradeRejectsUnsupportedPlatform(t *testing.T) {
	ctx, downloads := withLindormUpgradeStubs(t, "plan9", "mips", "v0.2.0", nil, nil)
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("err %v", err)
	}
	if downloads() != 0 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradePropagatesLatestError(t *testing.T) {
	ctx, downloads := withLindormUpgradeStubs(t, "linux", "amd64", "", errors.New("version endpoint down"), nil)
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "version endpoint down") {
		t.Fatalf("err %v", err)
	}
	if downloads() != 0 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradePropagatesDownloadError(t *testing.T) {
	ctx, _ := withLindormUpgradeStubs(t, "linux", "amd64", "v0.2.0", nil, errors.New("network unreachable"))
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "network unreachable") {
		t.Fatalf("err %v", err)
	}
}
