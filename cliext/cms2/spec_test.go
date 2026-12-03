package cms2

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
	original := getLatestCms2VersionFunc
	getLatestCms2VersionFunc = func() (string, error) { return "9.9.9", nil }
	t.Cleanup(func() { getLatestCms2VersionFunc = original })

	spec := Spec()
	if spec.Name != "cms2" || spec.OwnerName() != "cms2" {
		t.Fatalf("identity: %q %q", spec.Name, spec.OwnerName())
	}
	if !strings.Contains(spec.Command, "--name cms2") {
		t.Fatalf("command: %q", spec.Command)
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

func TestSpecReportsExternalCms2Install(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	execPath := filepath.Join(t.TempDir(), "cms2")
	if err := os.WriteFile(execPath, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ALIBABA_CLOUD_CMS2_EXEC_PATH", execPath)
	version, managed, available := Spec().Installed(context.Background())
	if version != "" || managed || !available {
		t.Fatalf("external install: %q %v %v", version, managed, available)
	}
}
