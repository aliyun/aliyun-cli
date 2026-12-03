package saectl

import (
	"context"
	"os/exec"
	"testing"
)

func TestParseSaeCtlVersion(t *testing.T) {
	for _, tc := range []struct {
		name    string
		output  string
		want    string
		wantErr bool
	}{
		{"prefixed tool name", "kubectl-sae version: v0.1.10\n", "0.1.10", false},
		{"bare v-prefixed", "v0.1.10", "0.1.10", false},
		{"bare version", "0.1.10", "0.1.10", false},
		{"prerelease", "kubectl-sae version: v0.1.10-rc.1", "0.1.10-rc.1", false},
		{"empty", "   \n", "", true},
		{"unrecognized", "kubectl-sae version: development", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseSaeCtlVersion(tc.output)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("parseSaeCtlVersion(%q) = %q, want %q", tc.output, got, tc.want)
			}
		})
	}
}

// The upstream binary prints "kubectl-sae version: v0.1.10"; the shared SemVer
// comparison must receive the bare version so an installed older build reports
// an update instead of "cannot confirm version".
func TestGetLocalVersionParsesToolOutput(t *testing.T) {
	oldExec := execCommandContextFunc
	execCommandContextFunc = func(_ context.Context, _ string, _ ...string) *exec.Cmd {
		return exec.Command("echo", "kubectl-sae version: v0.1.10")
	}
	t.Cleanup(func() { execCommandContextFunc = oldExec })

	c := &Context{installed: true, execFilePath: "saectl"}
	if err := c.GetLocalVersion(); err != nil {
		t.Fatalf("GetLocalVersion err: %v", err)
	}
	if c.versionLocal != "0.1.10" {
		t.Fatalf("versionLocal = %q, want 0.1.10", c.versionLocal)
	}

	spec := Spec()
	if cmp, ok := spec.CompareVersions(c.versionLocal, "v0.1.11"); !ok || cmp >= 0 {
		t.Fatalf("older local must be comparable and outdated: cmp=%d comparable=%v", cmp, ok)
	}
	if cmp, ok := spec.CompareVersions("0.1.11", "v0.1.11"); !ok || cmp != 0 {
		t.Fatalf("equal versions must be comparable and equal: cmp=%d comparable=%v", cmp, ok)
	}
	if cmp, ok := spec.CompareVersions("0.1.12", "v0.1.11"); !ok || cmp <= 0 {
		t.Fatalf("newer local must be comparable and ahead: cmp=%d comparable=%v", cmp, ok)
	}
}

func TestGetLocalVersionContextUnparseableClearsVersion(t *testing.T) {
	oldExec := execCommandContextFunc
	execCommandContextFunc = func(_ context.Context, _ string, _ ...string) *exec.Cmd {
		return exec.Command("echo", "kubectl-sae version: development")
	}
	t.Cleanup(func() { execCommandContextFunc = oldExec })

	c := &Context{installed: true, execFilePath: "saectl", versionLocal: "stale"}
	if err := c.GetLocalVersion(); err == nil {
		t.Fatalf("expected error for unparseable output")
	}
	if c.versionLocal != "" {
		t.Fatalf("versionLocal must be cleared, got %q", c.versionLocal)
	}
	if _, ok := Spec().CompareVersions(c.versionLocal, "v0.1.11"); ok {
		t.Fatalf("empty version must stay unconfirmable, not report latest")
	}
}
