package mseutil

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
)

func withMseUpgradeStubs(t *testing.T, remote string, remoteErr error) (*cli.Context, func() int, string) {
	t.Helper()
	home := setupTestHome(t)
	prepareConfig(t, home, "en")
	origConfig := getConfigurePathFunc
	origRemote := getRemoteBinaryVersionFunc
	origDownload := downloadBinaryFunc
	origGOOS := runtimeGOOSFunc
	origGOARCH := runtimeGOARCHFunc
	t.Cleanup(func() {
		getConfigurePathFunc = origConfig
		getRemoteBinaryVersionFunc = origRemote
		downloadBinaryFunc = origDownload
		runtimeGOOSFunc = origGOOS
		runtimeGOARCHFunc = origGOARCH
	})
	t.Setenv("ALIBABA_CLOUD_MSEUTIL_EXEC_PATH", "")
	getConfigurePathFunc = func() string { return home }
	runtimeGOOSFunc = func() string { return "linux" }
	runtimeGOARCHFunc = func() string { return "amd64" }
	getRemoteBinaryVersionFunc = func(context.Context, string) (string, error) { return remote, remoteErr }
	downloads := 0
	downloadBinaryFunc = func(url, dest string) error {
		downloads++
		return os.WriteFile(dest, []byte("mseutil-binary"), 0o755)
	}
	ctx, _, _ := newOriginCtx()
	return ctx, func() int { return downloads }, home
}

func TestUpgradeInstallsLatest(t *testing.T) {
	ctx, downloads, home := withMseUpgradeStubs(t, "etag-new", nil)
	if err := Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	if downloads() != 1 {
		t.Fatalf("downloads %d", downloads())
	}
	data, err := os.ReadFile(filepath.Join(home, "mseutil"))
	if err != nil || string(data) != "mseutil-binary" {
		t.Fatalf("installed %q, %v", data, err)
	}
}

func TestUpgradeRejectsExecPathOverride(t *testing.T) {
	ctx, downloads, _ := withMseUpgradeStubs(t, "etag-new", nil)
	t.Setenv("ALIBABA_CLOUD_MSEUTIL_EXEC_PATH", t.TempDir()+"/mseutil")
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "managed externally") {
		t.Fatalf("err %v", err)
	}
	if downloads() != 0 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradePropagatesRemoteError(t *testing.T) {
	ctx, downloads, _ := withMseUpgradeStubs(t, "", errors.New("HEAD failed"))
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "HEAD failed") {
		t.Fatalf("err %v", err)
	}
	if downloads() != 0 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradePropagatesInstallError(t *testing.T) {
	ctx, _, _ := withMseUpgradeStubs(t, "etag-new", nil)
	downloadBinaryFunc = func(url, dest string) error { return errors.New("write denied") }
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "write denied") {
		t.Fatalf("err %v", err)
	}
}
