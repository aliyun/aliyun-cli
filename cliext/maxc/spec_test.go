package maxc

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
	original := getLatestVersionFunc
	getLatestVersionFunc = func(*Context) (string, error) { return "9.9.9", nil }
	t.Cleanup(func() { getLatestVersionFunc = original })

	spec := Spec()
	if spec.Name != "maxc" || spec.OwnerName() != "maxc" {
		t.Fatalf("identity: %q %q", spec.Name, spec.OwnerName())
	}
	if !strings.Contains(spec.Command, "--name maxc") {
		t.Fatalf("command: %q", spec.Command)
	}
	if spec.Enabled == nil || !spec.Enabled() {
		t.Fatal("expected extension checks enabled")
	}
	t.Setenv("ALIBABA_CLOUD_MAXC_NO_UPDATE_CHECK", "1")
	if spec.Enabled() {
		t.Fatal("expected extension checks disabled")
	}

	if version, managed, available := spec.Installed(context.Background()); version != "" || !managed || available {
		t.Fatalf("not installed: %q %v %v", version, managed, available)
	}

	c := NewContext(nil)
	c.InitBasicInfo()
	if err := os.MkdirAll(filepath.Dir(c.execFilePath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.execFilePath, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, managed, available := spec.Installed(context.Background()); !managed || !available {
		t.Fatalf("installed: %v %v", managed, available)
	}

	t.Setenv("ALIBABA_CLOUD_MAXC_EXEC_PATH", c.execFilePath)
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
func TestSpecStateKeyTracksDownloadSourceAndInstallState(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("ALIBABA_CLOUD_MAXC_EXEC_PATH", "")
	t.Setenv("ALIBABA_CLOUD_MAXC_DOWNLOAD_BASE_URL", "")
	spec := Spec()
	if spec.StateKey == nil {
		t.Fatal("must declare a cheap StateKey")
	}
	first := spec.StateKey()
	if first == "" {
		t.Fatal("expected a state key")
	}
	if again := spec.StateKey(); again != first {
		t.Fatalf("StateKey changed without a state change: %q then %q", first, again)
	}

	t.Setenv("ALIBABA_CLOUD_MAXC_DOWNLOAD_BASE_URL", "https://mirror.example.com/maxc/")
	switched := spec.StateKey()
	if switched == first {
		t.Fatal("a download source change must invalidate the cached result")
	}

	c := NewContext(nil)
	c.InitBasicInfo()
	if err := os.MkdirAll(filepath.Dir(c.versionFilePath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.versionFilePath, []byte("2.0.0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if spec.StateKey() == switched {
		t.Fatal("a local version file change must invalidate the cached result")
	}
}
