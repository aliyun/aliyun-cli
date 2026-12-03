package extension

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSemverCompare(t *testing.T) {
	for _, tc := range []struct {
		name       string
		current    string
		latest     string
		wantCmp    int
		comparable bool
	}{
		{"older", "1.0.0", "2.0.0", -1, true},
		{"equal", "2.0.0", "2.0.0", 0, true},
		{"newer", "3.0.0", "2.0.0", 1, true},
		{"v-prefix", "v1.2.0", "1.3.0", -1, true},
		{"trimmed", " 1.0.0 ", "1.0.1", -1, true},
		{"empty-current", "", "1.0.0", 0, false},
		{"empty-latest", "1.0.0", "  ", 0, false},
		{"invalid-current", "latest-build", "1.0.0", 0, false},
		{"invalid-latest", "1.0.0", "nightly", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmp, comparable := SemverCompare(tc.current, tc.latest)
			if comparable != tc.comparable {
				t.Fatalf("comparable: got %v, want %v", comparable, tc.comparable)
			}
			if comparable && cmp != tc.wantCmp {
				t.Fatalf("cmp: got %d, want %d", cmp, tc.wantCmp)
			}
		})
	}
}

func TestFingerprintCompare(t *testing.T) {
	for _, tc := range []struct {
		name       string
		current    string
		latest     string
		comparable bool
		different  bool
	}{
		{"equal", "etag-a", "etag-a", true, false},
		{"equal-trimmed", " etag-a ", "etag-a", true, false},
		{"different", "etag-a", "etag-b", true, true},
		{"empty-current", "", "etag-b", false, false},
		{"empty-latest", "etag-a", " ", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmp, comparable := FingerprintCompare(tc.current, tc.latest)
			if comparable != tc.comparable {
				t.Fatalf("comparable: got %v, want %v", comparable, tc.comparable)
			}
			if tc.comparable && (cmp < 0) != tc.different {
				t.Fatalf("different: got %v (cmp %d), want %v", cmp < 0, cmp, tc.different)
			}
		})
	}
}

func TestSpecCompareVersions(t *testing.T) {
	semantic := Spec{}
	if cmp, comparable := semantic.CompareVersions("1.0.0", "2.0.0"); !comparable || cmp >= 0 {
		t.Fatalf("default comparison must be semantic: %d %v", cmp, comparable)
	}
	fingerprint := Spec{Compare: FingerprintCompare}
	if cmp, comparable := fingerprint.CompareVersions("build-1", "build-2"); !comparable || cmp >= 0 {
		t.Fatalf("fingerprint comparison must override the semantic default: %d %v", cmp, comparable)
	}
	if _, comparable := fingerprint.CompareVersions("build-1", ""); comparable {
		t.Fatal("fingerprint comparison must reject missing values")
	}
}

func TestSpecVersionKindLabel(t *testing.T) {
	if got := (Spec{}).VersionKindLabel(); got != VersionKindSemver {
		t.Fatalf("version kind defaults to semver: %q", got)
	}
	if got := (Spec{VersionKind: VersionKindFingerprint}).VersionKindLabel(); got != VersionKindFingerprint {
		t.Fatalf("declared kind must be reported: %q", got)
	}
}

func TestSpecOwnerName(t *testing.T) {
	if got := (Spec{Name: "ecctl"}).OwnerName(); got != "ecctl" {
		t.Fatalf("owner defaults to name: %q", got)
	}
	if got := (Spec{Name: "acr-skill", Owner: "acrutil"}).OwnerName(); got != "acrutil" {
		t.Fatalf("explicit owner: %q", got)
	}
}

func TestInstallStateFingerprintsPathsAndConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tool")

	missing := InstallState([]string{path}, false)
	if missing == "" {
		t.Fatalf("empty fingerprint for a missing path")
	}
	if err := os.WriteFile(path, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	present := InstallState([]string{path}, false)
	if present == missing {
		t.Fatal("an installed file must change the fingerprint")
	}
	if present == InstallState([]string{path}, true) {
		t.Fatal("an externally managed binary must change the fingerprint")
	}
	if InstallState([]string{path}, false, "pin:1") == InstallState([]string{path}, false, "pin:2") {
		t.Fatal("a version pin or registry change must change the fingerprint")
	}
	if InstallState([]string{path}, false, "pin:1") != InstallState([]string{path}, false, "pin:1") {
		t.Fatal("the fingerprint must be stable for unchanged input")
	}
	if InstallState([]string{""}, false) == "" {
		t.Fatal("empty paths must still produce a fingerprint")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// The fingerprint is persisted in the result cache and printed by
// `aliyun upgrade --check --output json`, so a configured source URL must never
// appear verbatim, even when it embeds credentials.
func TestInstallStateNeverExposesConfiguredSources(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tool")
	secret := "https://deploy:qa-secret-token-9f3a2b@private.pypi.example/simple"

	key := InstallState([]string{path}, false, secret)
	if key == "" {
		t.Fatal("empty fingerprint")
	}
	if len(key) != 64 {
		t.Fatalf("fingerprint should be a SHA-256 hex digest, got %q", key)
	}
	for _, leaked := range []string{"qa-secret-token", "deploy", "private.pypi.example"} {
		if contains(key, leaked) {
			t.Fatalf("fingerprint must not expose configured source %q: %q", leaked, key)
		}
	}
	if again := InstallState([]string{path}, false, secret); again != key {
		t.Fatal("fingerprint must be stable for identical input")
	}
	if other := InstallState([]string{path}, false, "https://mirror.example.com/simple"); other == key {
		t.Fatal("a source change must change the fingerprint")
	}
}
