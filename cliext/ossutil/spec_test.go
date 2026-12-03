package ossutil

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
	original := getLatestOssUtilVersionFunc
	getLatestOssUtilVersionFunc = func() (string, error) { return "9.9.9", nil }
	t.Cleanup(func() { getLatestOssUtilVersionFunc = original })

	spec := Spec()
	if spec.Name != "ossutil" || spec.OwnerName() != "ossutil" {
		t.Fatalf("identity: %q %q", spec.Name, spec.OwnerName())
	}
	if !strings.Contains(spec.Command, "--name ossutil") {
		t.Fatalf("command: %q", spec.Command)
	}
	if spec.Enabled != nil && !spec.Enabled() {
		t.Fatal("expected extension checks enabled")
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

	t.Setenv("ALIBABA_CLOUD_OSSUTIL_EXEC_PATH", c.execFilePath)
	if _, managed, available := spec.Installed(context.Background()); managed || !available {
		t.Fatalf("external override: %v %v", managed, available)
	}

	latest, err := spec.Latest(context.Background())
	if err != nil || latest != "9.9.9" {
		t.Fatalf("latest: %q %v", latest, err)
	}
}
