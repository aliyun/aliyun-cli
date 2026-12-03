package otsutil

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
)

func TestSpecDescribesManagedBinary(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	original := getLatestOtsUtilVersionFunc
	getLatestOtsUtilVersionFunc = func() (string, error) { return "9.9.9", nil }
	t.Cleanup(func() { getLatestOtsUtilVersionFunc = original })

	spec := Spec()
	if spec.Name != "otsutil" || spec.OwnerName() != "otsutil" {
		t.Fatalf("identity: %q %q", spec.Name, spec.OwnerName())
	}
	if !strings.Contains(spec.Command, "--name otsutil") {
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

// otsutil publishes date+commit build identifiers such as 2026-08-04-a0a4086,
// which are not semantic versions. The comparison must treat an equal
// identifier as up to date, a different identifier as an available update, and
// a missing identifier as unconfirmable rather than up to date.
func TestSpecComparesOtsBuildVersions(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	original := getLatestOtsUtilVersionFunc
	t.Cleanup(func() { getLatestOtsUtilVersionFunc = original })

	spec := Spec()
	if got := spec.VersionKindLabel(); got != extension.VersionKindFingerprint {
		t.Fatalf("version kind: %q, want %q", got, extension.VersionKindFingerprint)
	}
	if spec.Compare == nil {
		t.Fatal("otsutil publishes opaque build identifiers and must configure its own comparison")
	}

	c := NewContext(nil)
	c.InitBasicInfo()
	if err := os.MkdirAll(filepath.Dir(c.execFilePath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.execFilePath, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	writeVersion := func(v string) {
		if err := os.WriteFile(c.versionFilePath, []byte(v), 0644); err != nil {
			t.Fatalf("write version file: %v", err)
		}
	}

	writeVersion("2026-08-04-a0a4086")
	getLatestOtsUtilVersionFunc = func() (string, error) { return "2026-08-04-a0a4086", nil }
	installed, _, available := spec.Installed(context.Background())
	if !available || installed != "2026-08-04-a0a4086" {
		t.Fatalf("installed: %q %v", installed, available)
	}
	latest, err := spec.Latest(context.Background())
	if err != nil {
		t.Fatalf("latest: %v", err)
	}
	if cmp, comparable := spec.CompareVersions(installed, latest); !comparable || cmp != 0 {
		t.Fatalf("same build must compare equal: cmp=%d comparable=%v", cmp, comparable)
	}

	getLatestOtsUtilVersionFunc = func() (string, error) { return "2026-08-04-b11b597", nil }
	latest, err = spec.Latest(context.Background())
	if err != nil {
		t.Fatalf("latest: %v", err)
	}
	if cmp, comparable := spec.CompareVersions(installed, latest); !comparable || cmp >= 0 {
		t.Fatalf("different build must be an available update: cmp=%d comparable=%v", cmp, comparable)
	}

	if err := os.Remove(c.versionFilePath); err != nil {
		t.Fatal(err)
	}
	missing, _, _ := spec.Installed(context.Background())
	if missing != "" {
		t.Fatalf("missing version file: %q", missing)
	}
	if _, comparable := spec.CompareVersions(missing, latest); comparable {
		t.Fatal("a missing local build must not be comparable")
	}
	if _, comparable := spec.CompareVersions(installed, ""); comparable {
		t.Fatal("a missing remote build must not be comparable")
	}
}
