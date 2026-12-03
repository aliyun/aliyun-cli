// Package requesttarget handles the path and query parts of OpenAPI routes.
package requesttarget

import (
	"fmt"
	"maps"
	"net/url"
)

// MergeQuery adds the route's inline parameters to the SDK query. It leaves the
// caller's map untouched so subsequent requests can reuse it.
func MergeQuery(suffix string, query map[string]string) (map[string]string, error) {
	if suffix == "" {
		return query, nil
	}
	inline, err := url.ParseQuery(suffix)
	if err != nil {
		return nil, fmt.Errorf("invalid request query: %w", err)
	}
	merged := make(map[string]string, len(inline)+len(query))
	maps.Copy(merged, query)
	for key, values := range inline {
		if len(values) != 1 {
			return nil, fmt.Errorf("duplicate query parameter %q", key)
		}
		if old, exists := query[key]; exists && old != values[0] {
			return nil, fmt.Errorf("conflicting values for query parameter %q", key)
		}
		merged[key] = values[0]
	}
	return merged, nil
}
