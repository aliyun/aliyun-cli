package binmgr

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSpecDescribesManagedBinary(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	cfg := testConfig()
	spec := Spec(cfg, "acrutil", "aliyun extension update --name acrutil")
	if spec.Name != cfg.Name || spec.OwnerName() != "acrutil" {
		t.Fatalf("identity: %q %q", spec.Name, spec.OwnerName())
	}
	if spec.Command != "aliyun extension update --name acrutil" {
		t.Fatalf("command: %q", spec.Command)
	}
	if spec.Enabled != nil && !spec.Enabled() {
		t.Fatal("expected extension checks enabled")
	}

	if version, managed, available := spec.Installed(context.Background()); version != "" || !managed || available {
		t.Fatalf("not installed: %q %v %v", version, managed, available)
	}

	m := New(cfg, nil)
	m.InitBasicInfo()
	if err := os.MkdirAll(filepath.Dir(m.execFilePath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.execFilePath, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, managed, available := spec.Installed(context.Background()); !managed || !available {
		t.Fatalf("installed: %v %v", managed, available)
	}
}

// The failure-reminder path validates the cached result with StateKey instead
// of running the binary's version query, so the key must be stable and track
// the managed files.
func TestSpecStateKeyTracksInstallState(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	cfg := testConfig()
	spec := Spec(cfg, "acrutil", "aliyun extension update --name acrutil")

	if spec.StateKey == nil {
		t.Fatal("expected a cheap StateKey")
	}
	first := spec.StateKey()
	if first == "" {
		t.Fatal("empty StateKey")
	}
	if again := spec.StateKey(); again != first {
		t.Fatalf("StateKey changed without a state change: %q then %q", first, again)
	}

	m := New(cfg, nil)
	m.InitBasicInfo()
	if err := os.MkdirAll(filepath.Dir(m.execFilePath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.execFilePath, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if installed := spec.StateKey(); installed == first {
		t.Fatal("StateKey must change after the binary is installed")
	}
}

func TestSpecCompareVersionsKeepsSameVersionCommits(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	spec := Spec(testConfig(), "acrutil", "aliyun extension update --name acrutil")

	cmp, comparable := spec.CompareVersions("v0.1.0-def5678", "v0.1.0-abc1234")
	if !comparable || cmp >= 0 {
		t.Fatalf("same version, different commit must report an update: cmp=%d comparable=%v", cmp, comparable)
	}
	if cmp, comparable := spec.CompareVersions("v0.1.0-abc1234", "v0.1.0-abc1234"); !comparable || cmp != 0 {
		t.Fatalf("identical build: cmp=%d comparable=%v", cmp, comparable)
	}
}

func TestSpecLatestUsesPinnedReleaseSource(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	cfg := testConfig()
	spec := Spec(cfg, "acrutil", "aliyun extension update --name acrutil")

	oldDo := httpDoFunc
	httpDoFunc = func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != cfg.BaseURL+"latest/version.txt" {
			t.Fatalf("unexpected URL %q", req.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("v9.9.9\n"))}, nil
	}
	t.Cleanup(func() { httpDoFunc = oldDo })

	latest, err := spec.Latest(context.Background())
	if err != nil || latest != "v9.9.9" {
		t.Fatalf("latest: %q %v", latest, err)
	}
}
