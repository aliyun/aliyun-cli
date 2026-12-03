package ecctl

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
	original := getLatestEcctlVersionFunc
	getLatestEcctlVersionFunc = func() (string, error) { return "9.9.9", nil }
	t.Cleanup(func() { getLatestEcctlVersionFunc = original })

	spec := Spec()
	if spec.Name != "ecctl" || spec.OwnerName() != "ecctl" {
		t.Fatalf("identity: %q %q", spec.Name, spec.OwnerName())
	}
	if !strings.Contains(spec.Command, "--name ecctl") {
		t.Fatalf("command: %q", spec.Command)
	}
	if spec.Enabled == nil || !spec.Enabled() {
		t.Fatal("expected extension checks enabled")
	}
	t.Setenv("ALIBABA_CLOUD_ECCTL_NO_UPDATE_CHECK", "1")
	if spec.Enabled() {
		t.Fatal("expected extension checks disabled")
	}

	version, managed, available := spec.Installed(context.Background())
	if version != "" || !managed || available {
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
	version, managed, available = spec.Installed(context.Background())
	if !managed || !available {
		t.Fatalf("installed: %q %v %v", version, managed, available)
	}

	latest, err := spec.Latest(context.Background())
	if err != nil || latest != "9.9.9" {
		t.Fatalf("latest: %q %v", latest, err)
	}
}

func TestSpecReportsExternalEcctlInstall(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	execPath := filepath.Join(t.TempDir(), "ecctl")
	if err := os.WriteFile(execPath, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ALIBABA_CLOUD_ECCTL_EXEC_PATH", execPath)
	version, managed, available := Spec().Installed(context.Background())
	if version != "" || managed || !available {
		t.Fatalf("external install: %q %v %v", version, managed, available)
	}
}

// An explicit update downloads from the configured base URL, so switching the
// source must invalidate the cached result instead of reusing the old one.
func TestSpecStateKeyTracksDownloadSource(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("ALIBABA_CLOUD_ECCTL_EXEC_PATH", "")
	t.Setenv("ALIBABA_CLOUD_ECCTL_DOWNLOAD_BASE_URL", "")
	spec := Spec()
	first := spec.StateKey()
	if first == "" {
		t.Fatal("expected a state key")
	}

	t.Setenv("ALIBABA_CLOUD_ECCTL_DOWNLOAD_BASE_URL", "https://mirror.example.com/ecctl/")
	if spec.StateKey() == first {
		t.Fatal("a download source change must invalidate the cached result")
	}
}
