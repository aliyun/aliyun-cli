package cliext

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestExtensionSpecsCoverHostManagedExtensionSet(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	specs := ExtensionSpecs()
	if len(specs) != 21 {
		t.Fatalf("expected 21 extension specs, got %d", len(specs))
	}
	seen := map[string]bool{}
	for _, spec := range specs {
		if spec.Name == "" || spec.Command == "" {
			t.Fatalf("incomplete spec: %+v", spec)
		}
		if seen[spec.Name] {
			t.Fatalf("duplicate extension %q", spec.Name)
		}
		seen[spec.Name] = true
		if !strings.Contains(spec.Command, "aliyun extension update --name") {
			t.Fatalf("%s command: %q", spec.Name, spec.Command)
		}
		if spec.Enabled != nil && !spec.Enabled() {
			t.Fatalf("%s disabled without env", spec.Name)
		}
		if spec.Installed == nil || spec.Latest == nil {
			t.Fatalf("%s must declare Installed and Latest", spec.Name)
		}
		if _, _, available := spec.Installed(context.Background()); available {
			t.Fatalf("%s unexpectedly installed in an empty home", spec.Name)
		}
	}
	for _, name := range []string{"saectl", "acr-skill", "acr-diagnosis", "spark-submit"} {
		if !seen[name] {
			t.Fatalf("missing %s", name)
		}
	}
	if seen["codeup"] {
		t.Fatal("codeup has no managed install and must stay out of the update check")
	}
}

// Specs whose Installed callback runs a version subprocess, and specs whose
// explicit update target depends on a version pin or registry environment, must
// expose a cheap StateKey so the failure-reminder path never spawns a probe and
// never reuses a result from a different source.
func TestExtensionSpecsExposeCheapStateKeyForProbeAndSourceSpecs(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	required := []string{
		"ossutil", "rostran", "ecctl", "iact3", "saectl", "otsutil", "lindorm",
		"kmscli", "cms2", "agentbay", "mseutil", "flow-cli", "esa-cli",
		"appmanager", "computenest-cli", "bl", "acr-skill", "acr-diagnosis",
		"maxc", "dgate", "spark-submit",
	}
	byName := map[string]struct{ key func() string }{}
	for _, spec := range ExtensionSpecs() {
		if spec.StateKey != nil {
			byName[spec.Name] = struct{ key func() string }{key: spec.StateKey}
		}
	}
	for _, name := range required {
		entry, ok := byName[name]
		if !ok {
			t.Fatalf("%s must declare a cheap StateKey", name)
		}
		first := entry.key()
		if first == "" {
			t.Fatalf("%s StateKey is empty", name)
		}
		if second := entry.key(); second != first {
			t.Fatalf("%s StateKey is unstable for unchanged state", name)
		}
	}
}
