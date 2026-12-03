package dgate

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
)

func withDgateUpgradeStubs(t *testing.T, remoteVersion string, remoteErr error) (*cli.Context, func() int, string) {
	t.Helper()
	dir := t.TempDir()
	origConfig := getConfigurePathFunc
	origRemote := getRemoteVersionFunc
	origDownload := downloadBinaryFunc
	origHTTP := httpDoFunc
	origGOOS := runtimeGOOSFunc
	origGOARCH := runtimeGOARCHFunc
	t.Cleanup(func() {
		getConfigurePathFunc = origConfig
		getRemoteVersionFunc = origRemote
		downloadBinaryFunc = origDownload
		httpDoFunc = origHTTP
		runtimeGOOSFunc = origGOOS
		runtimeGOARCHFunc = origGOARCH
	})
	t.Setenv(execPathEnv, "")
	t.Setenv(downloadBaseEnv, "")
	getConfigurePathFunc = func() string { return dir }
	runtimeGOOSFunc = func() string { return "linux" }
	runtimeGOARCHFunc = func() string { return "amd64" }
	getRemoteVersionFunc = func(string) (string, error) { return remoteVersion, remoteErr }
	payload := []byte("dgate-binary-payload")
	sum := sha256.Sum256(payload)
	downloads := 0
	downloadBinaryFunc = func(url, dest string) error {
		downloads++
		return os.WriteFile(dest, payload, 0o644)
	}
	httpDoFunc = func(req *http.Request) (*http.Response, error) {
		body := hex.EncodeToString(sum[:]) + "  dgate_linux_amd64\n"
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
	ctx := cli.NewCommandContext(io.Discard, io.Discard)
	return ctx, func() int { return downloads }, dir
}

func TestUpgradeInstallsLatest(t *testing.T) {
	ctx, downloads, dir := withDgateUpgradeStubs(t, "0.7.0", nil)
	if err := Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	if downloads() != 1 {
		t.Fatalf("downloads %d", downloads())
	}
	data, err := os.ReadFile(filepath.Join(dir, "dgate"))
	if err != nil || string(data) != "dgate-binary-payload" {
		t.Fatalf("installed %q, %v", data, err)
	}
}

func TestUpgradeRejectsExecPathOverride(t *testing.T) {
	ctx, downloads, _ := withDgateUpgradeStubs(t, "0.7.0", nil)
	t.Setenv(execPathEnv, t.TempDir()+"/dgate")
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "managed externally") {
		t.Fatalf("err %v", err)
	}
	if downloads() != 0 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradePropagatesRemoteVersionError(t *testing.T) {
	ctx, downloads, _ := withDgateUpgradeStubs(t, "", errors.New("latest.txt offline"))
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "latest.txt offline") {
		t.Fatalf("err %v", err)
	}
	if downloads() != 0 {
		t.Fatalf("downloads %d", downloads())
	}
}

func TestUpgradeRejectsInvalidVersion(t *testing.T) {
	ctx, downloads, _ := withDgateUpgradeStubs(t, "../bad", nil)
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "invalid version") {
		t.Fatalf("err %v", err)
	}
	if downloads() != 0 {
		t.Fatalf("downloads %d", downloads())
	}
}
