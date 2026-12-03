package rostran

import (
	"context"
	"os/exec"
	"testing"
)

func TestParseLocalVersion(t *testing.T) {
	for _, tc := range []struct{ name, output, want string }{
		{"prefixed-tool-name", "rostran 0.28.1\n", "0.28.1"},
		{"bare-version", "0.28.1", "0.28.1"},
		{"prerelease", "rostran 1.2.3-rc.1", "1.2.3-rc.1"},
		{"unparseable", "development build", "development build"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseLocalVersion(tc.output); got != tc.want {
				t.Fatalf("parseLocalVersion(%q) = %q, want %q", tc.output, got, tc.want)
			}
		})
	}
}

// The upstream tool prints "rostran <version>"; the shared SemVer comparison
// must receive the bare version so an installed older release reports an
// update instead of unknown_version.
func TestGetLocalVersionParsesToolOutput(t *testing.T) {
	oldExec, oldExecContext := execCommandFunc, execCommandContextFunc
	execCommandContextFunc = func(_ context.Context, name string, args ...string) *exec.Cmd {
		return exec.Command("echo", "rostran 0.28.1")
	}
	t.Cleanup(func() { execCommandFunc, execCommandContextFunc = oldExec, oldExecContext })

	c := &Context{installed: true, execFilePath: "rostran"}
	if err := c.GetLocalVersion(); err != nil {
		t.Fatalf("GetLocalVersion err: %v", err)
	}
	if c.versionLocal != "0.28.1" {
		t.Fatalf("versionLocal = %q, want 0.28.1", c.versionLocal)
	}
	cmp, comparable := Spec().CompareVersions(c.versionLocal, "0.29.0")
	if !comparable || cmp >= 0 {
		t.Fatalf("parsed version must compare as outdated: cmp=%d comparable=%v", cmp, comparable)
	}
}
