package extension

import "testing"

func TestPep440Compare(t *testing.T) {
	for _, tc := range []struct {
		name       string
		current    string
		latest     string
		wantCmp    int
		comparable bool
	}{
		{"older-release", "1.6.4", "1.6.5", -1, true},
		{"newer-release", "2.0.0", "1.9.9", 1, true},
		{"beta-before-final", "1.6.5b2", "1.6.5", -1, true},
		{"alpha-before-final", "1.6.6a0", "1.6.6", -1, true},
		{"rc-before-final", "1.0.0rc1", "1.0.0", -1, true},
		{"beta-numbers", "1.6.5b2", "1.6.5b10", -1, true},
		{"alpha-before-beta", "1.0a5", "1.0b1", -1, true},
		{"beta-before-rc", "1.0b3", "1.0rc1", -1, true},
		{"post-after-final", "1.0", "1.0.post1", -1, true},
		{"post-numbers", "1.0.post2", "1.0.post1", 1, true},
		{"post-before-final", "1.0.post1", "1.0", 1, true},
		{"dev-before-alpha", "1.0.dev1", "1.0a1", -1, true},
		{"dev-before-final", "1.0.dev456", "1.0", -1, true},
		{"final-after-dev", "1.0", "1.0.dev1", 1, true},
		{"dev-numbers", "1.0.dev1", "1.0.dev10", -1, true},
		{"post-dev-before-post", "1.0.post1.dev2", "1.0.post1", -1, true},
		{"post-after-post-dev", "1.0.post1", "1.0.post1.dev2", 1, true},
		{"epoch-wins", "1!1.0", "2.0", 1, true},
		{"epoch-default-zero", "0!1.0", "1.0", 0, true},
		{"local-above-public", "1.0", "1.0+ubuntu1", -1, true},
		{"local-shorter-prefix", "1.0+abc", "1.0+abc.1", -1, true},
		{"local-numeric-above-alpha", "1.0+abc", "1.0+1", -1, true},
		{"local-alpha-below-numeric", "1.0+1", "1.0+abc", 1, true},
		{"local-numeric-parts", "1.0+1", "1.0+2", -1, true},
		{"normalized-release", "1.0", "1.0.0", 0, true},
		{"normalized-rc-alias", "1.0rc1", "1.0c1", 0, true},
		{"normalized-alpha-alias", "1.0alpha1", "1.0a1", 0, true},
		{"normalized-post-alias", "1.0-1", "1.0.post1", 0, true},
		{"normalized-v-prefix", "v1.2.3", "1.2.3", 0, true},
		{"normalized-case", "1.0RC1", "1.0rc1", 0, true},
		{"empty-current", "", "1.0", 0, false},
		{"empty-latest", "1.0", "   ", 0, false},
		{"invalid-current", "latest-build", "1.0", 0, false},
		{"invalid-latest", "1.0", "nightly", 0, false},
		{"invalid-release", "1..0", "1.0", 0, false},
		{"invalid-local", "1.0+abc..1", "1.0", 0, false},
		{"invalid-epoch", "x!1.0", "1.0", 0, false},
		{"overflow-epoch", "99999999999999999999!1.0", "1.0", 0, false},
		{"overflow-release", "1.99999999999999999999", "1.0", 0, false},
		{"overflow-pre", "1.0a99999999999999999999", "1.0", 0, false},
		{"overflow-post", "1.0.post99999999999999999999", "1.0", 0, false},
		{"overflow-dev", "1.0.dev99999999999999999999", "1.0", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmp, comparable := Pep440Compare(tc.current, tc.latest)
			if comparable != tc.comparable {
				t.Fatalf("comparable: got %v, want %v", comparable, tc.comparable)
			}
			if comparable && cmp != tc.wantCmp {
				t.Fatalf("cmp: got %d, want %d", cmp, tc.wantCmp)
			}
		})
	}
}

// TestPep440CompareChain pins the precedence order documented by PEP 440.
func TestPep440CompareChain(t *testing.T) {
	ascending := []string{
		"1.0.dev456",
		"1.0a1",
		"1.0a2.dev456",
		"1.0a12.dev456",
		"1.0a12",
		"1.0b1.dev456",
		"1.0b2",
		"1.0b2.post345.dev456",
		"1.0b2.post345",
		"1.0rc1.dev456",
		"1.0rc1",
		"1.0",
		"1.0.post456.dev34",
		"1.0.post456",
		"1.1.dev1",
	}
	for i := 0; i < len(ascending)-1; i++ {
		cmp, comparable := Pep440Compare(ascending[i], ascending[i+1])
		if !comparable {
			t.Fatalf("%q vs %q: not comparable", ascending[i], ascending[i+1])
		}
		if cmp >= 0 {
			t.Fatalf("%q should sort before %q, got cmp %d", ascending[i], ascending[i+1], cmp)
		}
	}
}
