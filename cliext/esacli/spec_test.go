package esacli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSpecDescribesManagedBinary(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("ALIBABA_CLOUD_ESA_CLI_EXEC_PATH", "")
	t.Setenv("ALIBABA_CLOUD_ESA_CLI_VERSION", "9.9.9")

	spec := Spec()
	if spec.Name != "esa-cli" || spec.OwnerName() != "esa-cli" {
		t.Fatalf("identity: %q %q", spec.Name, spec.OwnerName())
	}
	if !strings.Contains(spec.Command, "--name esa-cli") {
		t.Fatalf("command: %q", spec.Command)
	}
	if spec.Enabled == nil || !spec.Enabled() {
		t.Fatal("expected extension checks enabled")
	}
	t.Setenv("ALIBABA_CLOUD_ESA_CLI_NO_UPDATE_CHECK", "1")
	if spec.Enabled() {
		t.Fatal("expected extension checks disabled")
	}

	if version, managed, available := spec.Installed(context.Background()); version != "" || !managed || available {
		t.Fatalf("not installed: %q %v %v", version, managed, available)
	}

	c := NewContext(nil)
	if err := c.InitBasicInfo(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(c.execFilePath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.execFilePath, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, managed, available := spec.Installed(context.Background()); !managed || !available {
		t.Fatalf("installed: %v %v", managed, available)
	}

	t.Setenv("ALIBABA_CLOUD_ESA_CLI_EXEC_PATH", c.execFilePath)
	if _, managed, available := spec.Installed(context.Background()); managed || !available {
		t.Fatalf("external override: %v %v", managed, available)
	}

	latest, err := spec.Latest(context.Background())
	if err != nil || latest != "9.9.9" {
		t.Fatalf("latest: %q %v", latest, err)
	}
}

// An explicit update downloads from the configured base URL, so switching the
// source must invalidate the cached result instead of reusing the old one.
func TestSpecStateKeyTracksDownloadSource(t *testing.T) {
	isolateNpmConfig(t)
	t.Setenv("ALIBABA_CLOUD_ESA_CLI_EXEC_PATH", "")
	t.Setenv("ALIBABA_CLOUD_ESA_CLI_DOWNLOAD_BASE_URL", "")
	spec := Spec()
	first := spec.StateKey()
	if first == "" {
		t.Fatal("expected a state key")
	}

	t.Setenv("ALIBABA_CLOUD_ESA_CLI_DOWNLOAD_BASE_URL", "https://mirror.example.com/esa/")
	if spec.StateKey() == first {
		t.Fatal("a download source change must invalidate the cached result")
	}
}
