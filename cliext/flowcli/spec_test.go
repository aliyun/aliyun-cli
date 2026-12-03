package flowcli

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
	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_EXEC_PATH", "")
	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_VERSION", "9.9.9")

	spec := Spec()
	if spec.Name != "flow-cli" || spec.OwnerName() != "flow-cli" {
		t.Fatalf("identity: %q %q", spec.Name, spec.OwnerName())
	}
	if !strings.Contains(spec.Command, "--name flow-cli") {
		t.Fatalf("command: %q", spec.Command)
	}
	if spec.Enabled == nil || !spec.Enabled() {
		t.Fatal("expected extension checks enabled")
	}
	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_NO_UPDATE_CHECK", "1")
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

	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_EXEC_PATH", c.execFilePath)
	if _, managed, available := spec.Installed(context.Background()); managed || !available {
		t.Fatalf("external override: %v %v", managed, available)
	}

	latest, err := spec.Latest(context.Background())
	if err != nil || latest != "9.9.9" {
		t.Fatalf("latest: %q %v", latest, err)
	}
}

// A binary reached through EXEC_PATH is updated outside the CLI, so the same
// path must still produce a different fingerprint once the override is active.
func TestSpecStateKeyTracksExecPathOverride(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_EXEC_PATH", "")
	spec := Spec()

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
	managed := spec.StateKey()

	t.Setenv("ALIBABA_CLOUD_FLOW_CLI_EXEC_PATH", c.execFilePath)
	if spec.StateKey() == managed {
		t.Fatal("an EXEC_PATH override must invalidate the cached result")
	}
}
