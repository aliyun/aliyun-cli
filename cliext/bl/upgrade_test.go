package bl

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
)

func withBlUpgradeContext(t *testing.T) (*Context, *cli.Context, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	c, _ := binaryContext(t)
	ctx, stdout, stderr := newTestContext()
	original := upgradeContextFunc
	upgradeContextFunc = func(*cli.Context) *Context { return c }
	t.Cleanup(func() { upgradeContextFunc = original })
	return c, ctx, stdout, stderr
}

func TestUpgradeInstallsLatestRelease(t *testing.T) {
	c, ctx, stdout, _ := withBlUpgradeContext(t)
	a, payload := assetFixture(t, "2.7.1", binaryPlatform(t, c))
	var paths []string
	releaseServer(t, c, a, payload, &paths)
	if err := Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(c.execFilePath)
	if err != nil || string(data) != "standalone-2.7.1" {
		t.Fatalf("installed %q, %v", data, err)
	}
	if !strings.Contains(stdout.String(), "bl updated to 2.7.1.") {
		t.Fatalf("stdout %q", stdout.String())
	}
	if len(paths) != 2 {
		t.Fatalf("expected manifest+asset requests, got %v", paths)
	}
}

func TestUpgradeRejectsExecPathOverride(t *testing.T) {
	c, ctx, _, _ := withBlUpgradeContext(t)
	t.Setenv(execPathEnv, filepath.Join(t.TempDir(), "bl"))
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "managed externally") {
		t.Fatalf("err %v (context %v)", err, c.execFilePath)
	}
}

func TestUpgradeRejectsUnsupportedPlatform(t *testing.T) {
	c, ctx, _, _ := withBlUpgradeContext(t)
	c.goos = func() string { return "plan9" }
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "unsupported bl platform") {
		t.Fatalf("err %v", err)
	}
}

func TestUpgradePropagatesManifestError(t *testing.T) {
	c, ctx, _, _ := withBlUpgradeContext(t)
	a, payload := assetFixture(t, "2.7.1", binaryPlatform(t, c))
	releaseServer(t, c, a, payload, nil)
	c.releaseURL = "http://127.0.0.1:1"
	if err := Upgrade(ctx); err == nil {
		t.Fatalf("expected manifest fetch failure")
	}
}

func TestUpgradePropagatesChecksumError(t *testing.T) {
	c, ctx, _, _ := withBlUpgradeContext(t)
	a, payload := assetFixture(t, "2.7.1", binaryPlatform(t, c))
	a.SHA256 = strings.Repeat("0", 64)
	releaseServer(t, c, a, payload, nil)
	if err := Upgrade(ctx); err == nil || !strings.Contains(err.Error(), "SHA256 mismatch") {
		t.Fatalf("err %v", err)
	}
}
