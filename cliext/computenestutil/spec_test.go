package computenestutil

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSpecDescribesManagedPackage(t *testing.T) {
	stubUpgradeEnvironment(t)
	spec := Spec()
	if spec.Name != "computenest-cli" || spec.OwnerName() != "computenest-cli" {
		t.Fatalf("identity: %q %q", spec.Name, spec.OwnerName())
	}
	if !strings.Contains(spec.Command, "--name computenest-cli") {
		t.Fatalf("command: %q", spec.Command)
	}
	if spec.Enabled != nil && !spec.Enabled() {
		t.Fatal("expected extension checks enabled")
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

	stubHTTPVersion(t, 200, "9.9.9", nil)
	latest, err := spec.Latest(context.Background())
	if err != nil || latest != "9.9.9" {
		t.Fatalf("latest: %q %v", latest, err)
	}
}

func TestSpecComparesPep440Versions(t *testing.T) {
	spec := Spec()
	for _, tc := range []struct {
		current, latest string
		wantCmp         int
	}{
		{"1.0.0rc1", "1.0.0", -1},
		{"1.6.5b2", "1.6.5", -1},
		{"1.6.6a0", "1.6.6", -1},
		{"1.6.5", "1.6.5", 0},
	} {
		cmp, comparable := spec.CompareVersions(tc.current, tc.latest)
		if !comparable || cmp != tc.wantCmp {
			t.Fatalf("%s vs %s: cmp=%d comparable=%v, want %d", tc.current, tc.latest, cmp, comparable, tc.wantCmp)
		}
	}
	if _, comparable := spec.CompareVersions("not-a-version", "1.0.0"); comparable {
		t.Fatal("expected an unparseable version to be incomparable")
	}
}
