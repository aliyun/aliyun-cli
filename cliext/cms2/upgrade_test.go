package cms2

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
)

func withCms2UpgradeStubs(t *testing.T, osName, arch, latest string, latestErr, downloadErr error) (*cli.Context, func() int) {
	t.Helper()
	dir := t.TempDir()
	origConfig := getConfigurePathFunc
	origLatest := getLatestCms2VersionFunc
	origDownload := downloadFileFunc
	origGOOS := runtimeGOOSFunc
	origGOARCH := runtimeGOARCHFunc
	t.Cleanup(func() {
		getConfigurePathFunc = origConfig
		getLatestCms2VersionFunc = origLatest
		downloadFileFunc = origDownload
		runtimeGOOSFunc = origGOOS
		runtimeGOARCHFunc = origGOARCH
	})
	t.Setenv("ALIBABA_CLOUD_CMS2_EXEC_PATH", "")
	getConfigurePathFunc = func() string { return dir }
	runtimeGOOSFunc = func() string { return osName }
	runtimeGOARCHFunc = func() string { return arch }
	getLatestCms2VersionFunc = func() (string, error) { return latest, latestErr }
	downloads := 0
	downloadFileFunc = func(url, dest string) error {
		downloads++
		if downloadErr != nil {
			return downloadErr
		}
		return os.WriteFile(dest, []byte("#!/bin/sh\n"), 0o755)
	}
	ctx := cli.NewCommandContext(io.Discard, io.Discard)
	return ctx, func() int { return downloads }
}

func TestUpgradeInstallsLatest(t *testing.T) {
	ctx, downloads := withCms2UpgradeStubs(t, "linux", "amd64", "2.0.1", nil, nil)
	if err := Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	if downloads() != 1 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradeRejectsExecPathOverride(t *testing.T) {
	ctx, downloads := withCms2UpgradeStubs(t, "linux", "amd64", "2.0.1", nil, nil)
	t.Setenv("ALIBABA_CLOUD_CMS2_EXEC_PATH", t.TempDir()+"/cms2")
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "managed externally") {
		t.Fatalf("err %v", err)
	}
	if downloads() != 0 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradeRejectsUnsupportedPlatform(t *testing.T) {
	ctx, downloads := withCms2UpgradeStubs(t, "plan9", "mips", "2.0.1", nil, nil)
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("err %v", err)
	}
	if downloads() != 0 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradePropagatesLatestError(t *testing.T) {
	ctx, downloads := withCms2UpgradeStubs(t, "linux", "amd64", "", errors.New("latest lookup failed"), nil)
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "latest lookup failed") {
		t.Fatalf("err %v", err)
	}
	if downloads() != 0 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradePropagatesDownloadError(t *testing.T) {
	ctx, _ := withCms2UpgradeStubs(t, "linux", "amd64", "2.0.1", nil, errors.New("connection reset"))
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "connection reset") {
		t.Fatalf("err %v", err)
	}
}
