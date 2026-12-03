package dgate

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
	t.Setenv(execPathEnv, "")
	original := getRemoteVersionFunc
	getRemoteVersionFunc = func(string) (string, error) { return "9.9.9", nil }
	t.Cleanup(func() { getRemoteVersionFunc = original })

	spec := Spec()
	if spec.Name != "dgate" || spec.OwnerName() != "dgate" {
		t.Fatalf("identity: %q %q", spec.Name, spec.OwnerName())
	}
	if !strings.Contains(spec.Command, "--name dgate") {
		t.Fatalf("command: %q", spec.Command)
	}
	if spec.Enabled != nil && !spec.Enabled() {
		t.Fatal("expected extension checks enabled")
	}

	if version, managed, available := spec.Installed(context.Background()); version != "" || !managed || available {
		t.Fatalf("not installed: %q %v %v", version, managed, available)
	}

	c := NewContext(nil)
	if err := c.initialize(); err != nil {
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

	latest, err := spec.Latest(context.Background())
	if err != nil || latest != "9.9.9" {
		t.Fatalf("latest: %q %v", latest, err)
	}
}

func TestSpecInstalledHandlesUnsupportedPlatformAndExternalBinary(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	spec := Spec()
	previousOS := runtimeGOOSFunc
	t.Cleanup(func() { runtimeGOOSFunc = previousOS })

	runtimeGOOSFunc = func() string { return "js" }
	t.Setenv(execPathEnv, "")
	if version, managed, available := spec.Installed(context.Background()); version != "" || !managed || available {
		t.Fatalf("unsupported platform: %q %v %v", version, managed, available)
	}

	execPath := filepath.Join(t.TempDir(), "dgate")
	if err := os.WriteFile(execPath, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(execPathEnv, execPath)
	if version, managed, available := spec.Installed(context.Background()); version != "" || managed || !available {
		t.Fatalf("external binary on unsupported platform: %q %v %v", version, managed, available)
	}

	runtimeGOOSFunc = previousOS
	if version, managed, available := spec.Installed(context.Background()); version != "" || managed || !available {
		t.Fatalf("external binary: %q %v %v", version, managed, available)
	}
}

// An explicit update downloads from the configured base URL, so switching the
// source must invalidate the cached result instead of reusing the old one.
func TestSpecStateKeyTracksDownloadSourceAndInstallState(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv(execPathEnv, "")
	t.Setenv(downloadBaseEnv, "")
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

	t.Setenv(downloadBaseEnv, "https://mirror.example.com/dgate/")
	switched := spec.StateKey()
	if switched == first {
		t.Fatal("a download source change must invalidate the cached result")
	}

	c := NewContext(nil)
	if err := c.initialize(); err != nil {
		t.Fatal(err)
	}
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
