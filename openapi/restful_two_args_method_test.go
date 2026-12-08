package openapi

import (
	"testing"

	"github.com/aliyun/aliyun-cli/v3/canonicalmeta"
	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/stretchr/testify/require"
)

func TestResolveRESTfulAPIMethod(t *testing.T) {
	cases := []struct {
		name    string
		api     *canonicalmeta.API
		want    string
		wantErr string
	}{
		{name: "nil api", api: nil, want: ""},
		{name: "single GET", api: &canonicalmeta.API{Name: "A", Method: "GET"}, want: "GET"},
		{name: "single POST", api: &canonicalmeta.API{Name: "A", Method: "POST"}, want: "POST"},
		{name: "single PUT", api: &canonicalmeta.API{Name: "A", Method: "PUT"}, want: "PUT"},
		{name: "single PATCH", api: &canonicalmeta.API{Name: "A", Method: "PATCH"}, want: "PATCH"},
		{name: "single DELETE", api: &canonicalmeta.API{Name: "A", Method: "DELETE"}, want: "DELETE"},
		{name: "single lower case is normalized", api: &canonicalmeta.API{Name: "A", Method: " post "}, want: "POST"},
		{
			name: "multi GET|POST uses operation POST",
			api:  &canonicalmeta.API{Name: "A", Method: "GET|POST", Operation: &canonicalmeta.Operation{Method: "POST"}},
			want: "POST",
		},
		{
			name: "multi PATCH|PUT uses operation PUT",
			api:  &canonicalmeta.API{Name: "A", Method: "PATCH|PUT", Operation: &canonicalmeta.Operation{Method: "PUT"}},
			want: "PUT",
		},
		{
			name: "multi with spaced lower candidates",
			api:  &canonicalmeta.API{Name: "A", Method: "get | post", Operation: &canonicalmeta.Operation{Method: "post"}},
			want: "POST",
		},
		{
			name:    "multi without operation errors",
			api:     &canonicalmeta.API{Name: "A", Method: "GET|POST"},
			wantErr: "multiple HTTP methods",
		},
		{
			name:    "multi with empty operation method errors",
			api:     &canonicalmeta.API{Name: "A", Method: "GET|POST", Operation: &canonicalmeta.Operation{}},
			wantErr: "multiple HTTP methods",
		},
		{
			name:    "multi with operation outside candidates errors",
			api:     &canonicalmeta.API{Name: "A", Method: "GET|POST", Operation: &canonicalmeta.Operation{Method: "DELETE"}},
			wantErr: "multiple HTTP methods",
		},
		{
			name: "single invalid method is left to the existing validator",
			api:  &canonicalmeta.API{Name: "A", Method: "CUSTOM"},
			want: "CUSTOM",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveRESTfulAPIMethod(tc.api)
			if tc.wantErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestRestfulTwoArgsMultiMethodUsesOperationMethod(t *testing.T) {
	cases := []struct {
		name       string
		method     string
		opMethod   string
		path       string
		wantMethod string
	}{
		{name: "GET|POST chooses POST", method: "GET|POST", opMethod: "POST", path: "/v1/multi-post", wantMethod: "POST"},
		{name: "PATCH|PUT chooses PUT", method: "PATCH|PUT", opMethod: "PUT", path: "/v1/multi-put", wantMethod: "PUT"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, ctx, stdout, _ := newTwoArgsVersionFixture(t)
			repo := c.library.canonicalRepo.(*fakeCanonicalRepo)
			apiName := "CreateMulti"
			repo.AddAPI("demo", "v1", &canonicalmeta.API{
				Name:        apiName,
				Method:      tc.method,
				PathPattern: tc.path,
				Protocol:    "HTTPS",
				Operation:   &canonicalmeta.Operation{Method: tc.opMethod},
			})

			require.NoError(t, c.main(ctx, []string{"demo", apiName}))
			output := stdout.String()
			require.Contains(t, output, tc.wantMethod)
			require.Contains(t, output, tc.path)
		})
	}
}

func TestRestfulTwoArgsMultiMethodWithoutOperationMethodFails(t *testing.T) {
	c, ctx, _, _ := newTwoArgsVersionFixture(t)
	repo := c.library.canonicalRepo.(*fakeCanonicalRepo)
	repo.AddAPI("demo", "v1", &canonicalmeta.API{
		Name:        "BrokenMulti",
		Method:      "GET|POST",
		PathPattern: "/v1/broken",
		Protocol:    "HTTPS",
	})

	err := c.main(ctx, []string{"demo", "BrokenMulti"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "multiple HTTP methods")
	require.Contains(t, err.Error(), "GET|POST")

	var withTip cli.ErrorWithTip
	require.ErrorAs(t, err, &withTip)
	require.Contains(t, withTip.GetTip("en"), "choose the HTTP method explicitly")
}
