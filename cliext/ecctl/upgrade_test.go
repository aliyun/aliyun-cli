package ecctl

import (
	"errors"
	"strings"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
)

func withEcctlUpgradeStubs(t *testing.T, osName, arch, latest string, latestErr, downloadErr error) (*cli.Context, func() int) {
	t.Helper()
	home := setupTestHome(t)
	prepareConfig(t, home, "en")
	origLatest := getLatestEcctlVersionFunc
	origDownload := downloadAndExtractFunc
	origGOOS := runtimeGOOSFunc
	origGOARCH := runtimeGOARCHFunc
	t.Cleanup(func() {
		getLatestEcctlVersionFunc = origLatest
		downloadAndExtractFunc = origDownload
		runtimeGOOSFunc = origGOOS
		runtimeGOARCHFunc = origGOARCH
	})
	t.Setenv("ALIBABA_CLOUD_ECCTL_EXEC_PATH", "")
	runtimeGOOSFunc = func() string { return osName }
	runtimeGOARCHFunc = func() string { return arch }
	getLatestEcctlVersionFunc = func() (string, error) { return latest, latestErr }
	downloads := 0
	downloadAndExtractFunc = func(url, destArchive, exe string) error {
		downloads++
		return downloadErr
	}
	ctx, _, _ := newOriginCtx()
	return ctx, func() int { return downloads }
}

func TestUpgradeInstallsLatest(t *testing.T) {
	ctx, downloads := withEcctlUpgradeStubs(t, "linux", "amd64", "0.4.0", nil, nil)
	if err := Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	if downloads() != 1 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradeRejectsExecPathOverride(t *testing.T) {
	ctx, downloads := withEcctlUpgradeStubs(t, "linux", "amd64", "0.4.0", nil, nil)
	t.Setenv("ALIBABA_CLOUD_ECCTL_EXEC_PATH", t.TempDir()+"/ecctl")
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "managed externally") {
		t.Fatalf("err %v", err)
	}
	if downloads() != 0 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradeRejectsUnsupportedPlatform(t *testing.T) {
	ctx, downloads := withEcctlUpgradeStubs(t, "plan9", "mips", "0.4.0", nil, nil)
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("err %v", err)
	}
	if downloads() != 0 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradePropagatesLatestError(t *testing.T) {
	ctx, downloads := withEcctlUpgradeStubs(t, "linux", "amd64", "", errors.New("latest ECCTL offline"), nil)
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "latest ECCTL offline") {
		t.Fatalf("err %v", err)
	}
	if downloads() != 0 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradePropagatesDownloadError(t *testing.T) {
	ctx, _ := withEcctlUpgradeStubs(t, "linux", "amd64", "0.4.0", nil, errors.New("tar broken"))
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "tar broken") {
		t.Fatalf("err %v", err)
	}
}
