package mseutil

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
	original := getRemoteBinaryVersionFunc
	var checkedURL string
	getRemoteBinaryVersionFunc = func(_ context.Context, url string) (string, error) {
		checkedURL = url
		return "9.9.9", nil
	}
	t.Cleanup(func() { getRemoteBinaryVersionFunc = original })

	spec := Spec()
	if spec.Name != "mseutil" || spec.OwnerName() != "mseutil" {
		t.Fatalf("identity: %q %q", spec.Name, spec.OwnerName())
	}
	if !strings.Contains(spec.Command, "--name mseutil") {
		t.Fatalf("command: %q", spec.Command)
	}
	if spec.Enabled == nil || !spec.Enabled() {
		t.Fatal("expected extension checks enabled")
	}
	t.Setenv("ALIBABA_CLOUD_MSEUTIL_NO_UPDATE_CHECK", "1")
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

	t.Setenv("ALIBABA_CLOUD_MSEUTIL_EXEC_PATH", c.execFilePath)
	if _, managed, available := spec.Installed(context.Background()); managed || !available {
		t.Fatalf("external override: %v %v", managed, available)
	}

	latest, err := spec.Latest(context.Background())
	if err != nil || latest != "9.9.9" {
		t.Fatalf("latest: %q %v", latest, err)
	}
	platform := NewContext(nil)
	platform.InitBasicInfo()
	platform.CheckOsTypeAndArch()
	if checkedURL != platform.downloadURL() {
		t.Fatalf("latest must query the platform-specific url: got %q, want %q", checkedURL, platform.downloadURL())
	}

	if spec.Compare == nil {
		t.Fatal("mseutil publishes opaque fingerprints and must configure its own comparison")
	}
	if cmp, comparable := spec.CompareVersions("etag-a", "etag-a"); !comparable || cmp != 0 {
		t.Fatalf("equal fingerprints: %d %v", cmp, comparable)
	}
	if cmp, comparable := spec.CompareVersions("etag-a", "etag-b"); !comparable || cmp >= 0 {
		t.Fatalf("different fingerprints: %d %v", cmp, comparable)
	}
	if _, comparable := spec.CompareVersions("", "etag-b"); comparable {
		t.Fatal("missing fingerprint must not be comparable")
	}
}

func TestSpecLatestRejectsUnsupportedPlatform(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	origGOOS := runtimeGOOSFunc
	origGOARCH := runtimeGOARCHFunc
	origRemote := getRemoteBinaryVersionFunc
	t.Cleanup(func() {
		runtimeGOOSFunc = origGOOS
		runtimeGOARCHFunc = origGOARCH
		getRemoteBinaryVersionFunc = origRemote
	})
	runtimeGOOSFunc = func() string { return "plan9" }
	runtimeGOARCHFunc = func() string { return "mips" }
	getRemoteBinaryVersionFunc = func(context.Context, string) (string, error) {
		t.Fatal("an unsupported platform must not query the remote build")
		return "", nil
	}

	_, err := Spec().Latest(context.Background())
	if err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("expected unsupported platform error, got %v", err)
	}
}

// An explicit update downloads from the configured base URL, so switching the
// source must invalidate the cached result instead of reusing the old one.
func TestSpecStateKeyTracksDownloadSource(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("ALIBABA_CLOUD_MSEUTIL_EXEC_PATH", "")
	t.Setenv("ALIBABA_CLOUD_MSEUTIL_DOWNLOAD_BASE_URL", "")
	spec := Spec()
	first := spec.StateKey()
	if first == "" {
		t.Fatal("expected a state key")
	}

	t.Setenv("ALIBABA_CLOUD_MSEUTIL_DOWNLOAD_BASE_URL", "https://mirror.example.com/mseutil")
	if spec.StateKey() == first {
		t.Fatal("a download source change must invalidate the cached result")
	}
}
