package bl

import (
	"bytes"
	"context"
	"encoding/json"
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
	t.Setenv(execPathEnv, "")

	spec := Spec()
	if spec.Name != "bl" || spec.OwnerName() != "bl" {
		t.Fatalf("identity: %q %q", spec.Name, spec.OwnerName())
	}
	if !strings.Contains(spec.Command, "--name bl") {
		t.Fatalf("command: %q", spec.Command)
	}
	if spec.Enabled == nil || !spec.Enabled() {
		t.Fatal("expected extension checks enabled")
	}
	t.Setenv(noUpdateEnv, "1")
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

	t.Setenv(execPathEnv, c.execFilePath)
	if _, managed, available := spec.Installed(context.Background()); managed || !available {
		t.Fatalf("external override: %v %v", managed, available)
	}
}

// The failure-reminder path validates the cached result with StateKey instead
// of running `bl --version`, so the key must be stable and track the install.
func TestSpecStateKeyTracksInstallState(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv(execPathEnv, "")

	spec := Spec()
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
	installed := spec.StateKey()
	if installed == first {
		t.Fatal("StateKey must change after the binary is installed")
	}

	t.Setenv(execPathEnv, c.execFilePath)
	if external := spec.StateKey(); external == installed {
		t.Fatal("external override must change the StateKey")
	}
}

func TestSpecLatestUsesReleaseManifest(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv(execPathEnv, "")
	t.Setenv(noUpdateEnv, "")
	c := NewContext(nil)
	if err := c.InitBasicInfo(); err != nil {
		t.Fatal(err)
	}
	platform, err := c.platform()
	if err != nil {
		t.Fatal(err)
	}
	asset, _ := assetFixture(t, "1.2.3", platform)

	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = blTransport(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/manifest.json") {
			body, _ := json.Marshal(map[string]any{
				"name": "bailian-cli", "channel": "latest", "version": asset.Version,
				"assets": map[string]releaseAsset{platform: asset},
			})
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body)), Header: make(http.Header)}, nil
		}
		return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})

	latest, err := Spec().Latest(context.Background())
	if err != nil || latest != "1.2.3" {
		t.Fatalf("latest: %q %v", latest, err)
	}

	http.DefaultTransport = blTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})
	if _, err := Spec().Latest(context.Background()); err == nil {
		t.Fatal("expected a failed manifest fetch to surface as an error")
	}
}

type blTransport func(*http.Request) (*http.Response, error)

func (f blTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
