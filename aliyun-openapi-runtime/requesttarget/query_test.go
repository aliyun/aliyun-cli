package requesttarget

import (
	"maps"
	"testing"
)

func TestMergeQuery(t *testing.T) {
	query := map[string]string{"page": "2"}
	got, err := MergeQuery("status&filter=a%2Bb", query)
	want := map[string]string{"page": "2", "status": "", "filter": "a+b"}
	if err != nil || !maps.Equal(got, want) || len(query) != 1 {
		t.Fatalf("merged %v with error %v, original %v", got, err, query)
	}
	got, err = MergeQuery("status", got)
	if err != nil || !maps.Equal(got, want) {
		t.Fatalf("merging the same route again: %v, %v", got, err)
	}
	for _, suffix := range []string{"bad=%zz", "x=1&x=2", "page=1"} {
		if _, err := MergeQuery(suffix, query); err == nil {
			t.Errorf("expected an error for %q", suffix)
		}
	}
}
