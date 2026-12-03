package agentbay

import (
	"errors"
	"strings"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
)

func withAgentBayUpgradeStubs(t *testing.T, osName, arch, latest string, latestErr, installErr error) (*cli.Context, func() int) {
	t.Helper()
	tmpDir := t.TempDir()
	origConfig := getConfigurePathFunc
	origGetLatest := getLatestAgentBayVersionFunc
	origInstall := downloadAndInstallFunc
	origGOOS := runtimeGOOSFunc
	origGOARCH := runtimeGOARCHFunc
	t.Cleanup(func() {
		getConfigurePathFunc = origConfig
		getLatestAgentBayVersionFunc = origGetLatest
		downloadAndInstallFunc = origInstall
		runtimeGOOSFunc = origGOOS
		runtimeGOARCHFunc = origGOARCH
	})
	getConfigurePathFunc = func() string { return tmpDir }
	runtimeGOOSFunc = func() string { return osName }
	runtimeGOARCHFunc = func() string { return arch }
	getLatestAgentBayVersionFunc = func() (string, error) { return latest, latestErr }
	installs := 0
	downloadAndInstallFunc = func(url, dest, exe string) error {
		installs++
		if !strings.Contains(url, latest) {
			t.Fatalf("download url %q does not pin version %q", url, latest)
		}
		return installErr
	}
	ctx, _, _ := newOriginCtx()
	return ctx, func() int { return installs }
}

func TestUpgradeInstallsLatest(t *testing.T) {
	ctx, installs := withAgentBayUpgradeStubs(t, "darwin", "arm64", "1.2.3", nil, nil)
	if err := Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	if installs() != 1 {
		t.Fatalf("installs %d", installs())
	}
}

func TestUpgradeRejectsUnsupportedPlatform(t *testing.T) {
	ctx, installs := withAgentBayUpgradeStubs(t, "plan9", "mips", "1.2.3", nil, nil)
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("err %v", err)
	}
	if installs() != 0 {
		t.Fatalf("installs %d", installs())
	}
}

func TestUpgradePropagatesLatestError(t *testing.T) {
	ctx, installs := withAgentBayUpgradeStubs(t, "linux", "amd64", "", errors.New("registry down"), nil)
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "registry down") {
		t.Fatalf("err %v", err)
	}
	if installs() != 0 {
		t.Fatalf("installs %d", installs())
	}
}

func TestUpgradePropagatesInstallError(t *testing.T) {
	ctx, _ := withAgentBayUpgradeStubs(t, "linux", "amd64", "1.2.3", nil, errors.New("disk full"))
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("err %v", err)
	}
}
