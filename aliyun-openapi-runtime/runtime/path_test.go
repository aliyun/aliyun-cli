// Copyright (c) 2009-present, Alibaba Cloud All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package runtime

import (
	"reflect"
	"testing"

	"github.com/aliyun/aliyun-openapi-runtime/meta"
)

func TestEncodePathGoPluginParity(t *testing.T) {
	tests := []struct {
		name string
		path string
		want string
	}{
		{name: "plain", path: "/things/abc-123", want: "/things/abc-123"},
		{name: "space", path: "/things/a b", want: "/things/a%20b"},
		{name: "plus", path: "/things/a+b", want: "/things/a%2Bb"},
		{name: "percent", path: "/things/a%b", want: "/things/a%25b"},
		{name: "unicode", path: "/things/中文", want: "/things/%E4%B8%AD%E6%96%87"},
		{name: "fragment marker", path: "/things/a#b", want: "/things/a%23b"},
		{name: "colon", path: "/things/a:b", want: "/things/a%3Ab"},
		{name: "asterisk and tilde", path: "/things/a*b~c", want: "/things/a%2Ab~c"},
		{name: "slash remains a separator", path: "/things/a/b", want: "/things/a/b"},
		{name: "question mark in path data", path: "/things/a?b", want: "/things/a%3Fb"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := encodePath(tt.path); got != tt.want {
				t.Fatalf("encodePath(%q) = %q, want %q", tt.path, got, tt.want)
			}
		})
	}
}

func TestAssembleEncodesPathAfterSubstitution(t *testing.T) {
	api := &meta.API{
		Name:    "GetThing",
		Version: "2024-01-01",
		Method:  "GET",
		Style:   meta.StyleROA,
		URL:     "/things/{thingId}:inspect",
		Parameters: []meta.Parameter{
			{Name: "thing_id", RawName: "thingId", Type: meta.TypeString, Position: meta.PosPath, Required: true},
		},
	}
	req, err := Assemble(&ExecContext{API: api, Args: map[string]any{"thingId": "thing-123"}})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if want := "/things/thing-123%3Ainspect"; req.Pathname != want {
		t.Fatalf("pathname = %q, want %q", req.Pathname, want)
	}
	if req.PathPattern != api.URL || req.PathParams["thingId"] != "thing-123" {
		t.Fatalf("dry-run path metadata = pattern %q params %#v", req.PathPattern, req.PathParams)
	}
}

func TestAssembleSeparatesRouteQueryFromPathArguments(t *testing.T) {
	api := &meta.API{
		Name: "GetAgentStatus", Method: "GET", Style: meta.StyleROA,
		URL: "/agent/{agentName}?status",
		Parameters: []meta.Parameter{
			{RawName: "agentName", Name: "agent_name", Type: meta.TypeString, Position: meta.PosPath},
		},
	}
	for _, tc := range []struct{ name, wantPath string }{
		{"test_agent_name", "/agent/test_agent_name"},
		{"a?b#c", "/agent/a%3Fb%23c"},
		{"测试 agent", "/agent/%E6%B5%8B%E8%AF%95%20agent"},
	} {
		ec := &ExecContext{API: api, SignatureVersion: SignatureVersionV4, Args: map[string]any{"agentName": tc.name}, ExtraQuery: map[string]string{"page": "2"}}
		req, err := Assemble(ec)
		if err != nil {
			t.Fatal(err)
		}
		wantQuery := map[string]string{"status": "", "page": "2"}
		if req.Pathname != tc.wantPath || !reflect.DeepEqual(req.Query, wantQuery) {
			t.Errorf("%q: got path %q and query %v", tc.name, req.Pathname, req.Query)
		}
	}
}

func TestAssembleQueryPlaceholder(t *testing.T) {
	api := &meta.API{URL: "/agent/status?filter={name}", Style: meta.StyleROA,
		Parameters: []meta.Parameter{{Name: "name", RawName: "name", Type: meta.TypeString, Position: meta.PosPath}}}
	req, err := Assemble(&ExecContext{API: api, SignatureVersion: SignatureVersionV4, Args: map[string]any{"name": "a&b+1"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Query) != 1 || req.Query["filter"] != "a&b+1" {
		t.Fatalf("query %v", req.Query)
	}
}

func TestAssembleRejectsCompositeRouteArgument(t *testing.T) {
	for _, route := range []string{"/agents/{name}", "/agents?filter={name}"} {
		api := &meta.API{URL: route, Style: meta.StyleROA, Parameters: []meta.Parameter{
			{Name: "name", RawName: "name", Position: meta.PosBody, Type: meta.TypeObject},
		}}
		_, err := Assemble(&ExecContext{API: api, Args: map[string]any{"name": map[string]any{"id": 7}}})
		if err == nil {
			t.Errorf("accepted an object for the scalar placeholder in %q", route)
		}
	}
}

func TestAssembleKeepsSLSGatewayQuerySyntax(t *testing.T) {
	api := &meta.API{ProductCode: "Sls", Style: meta.StyleROA, URL: "/logs?flag&empty=&type=log"}
	req, err := Assemble(&ExecContext{API: api, SignatureVersion: SignatureVersionV4})
	if err != nil {
		t.Fatal(err)
	}
	if req.Pathname != api.URL || len(req.Query) != 0 {
		t.Fatalf("SLS gateway input: path %q, query %v", req.Pathname, req.Query)
	}
}
