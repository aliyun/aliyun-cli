package acrutil

import (
	"context"
	"os"
	"testing"
)

func TestSpecsCoverEveryManagedBinary(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	specs := Specs()
	if len(specs) != 2 {
		t.Fatalf("expected two managed binaries, got %d", len(specs))
	}
	for _, spec := range specs {
		if spec.Name == "" || spec.OwnerName() != "acrutil" {
			t.Fatalf("identity: %q %q", spec.Name, spec.OwnerName())
		}
		if spec.Command != "aliyun extension update --name acrutil" {
			t.Fatalf("command: %q", spec.Command)
		}
		if spec.Installed == nil || spec.Latest == nil {
			t.Fatalf("%s must declare Installed and Latest", spec.Name)
		}
		if version, managed, available := spec.Installed(context.Background()); version != "" || !managed || available {
			t.Fatalf("%s not installed: %q %v %v", spec.Name, version, managed, available)
		}
	}
}
