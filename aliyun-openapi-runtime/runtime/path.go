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
	"net/url"
	"strings"

	"github.com/aliyun/aliyun-openapi-runtime/requesttarget"
)

// V4 separates the template query before binding path values for signing.
// Other signers consume the original route, including its raw query suffix.
func assemblePath(req *AssembledRequest, ec *ExecContext) error {
	route := ec.API.URL
	wildcard := false
	if ec.API.HasWildcardPath {
		for _, p := range ec.API.Parameters {
			if value, ok := req.PathParams[p.RawName]; p.IsWildcard && ok {
				route, wildcard = value, true
				break
			}
		}
	}
	if route == "" {
		return nil
	}
	signVersion, err := normalizeSignatureVersion(ec.SignatureVersion)
	if err != nil {
		return err
	}
	if signVersion != SignatureVersionV4 || usesLegacySignature(ec.API.ProductCode) {
		if !wildcard {
			route, err = substituteRouteArgs(route, ec.API, ec.Args, nil)
			if err != nil {
				return err
			}
		}
		if i := strings.IndexByte(route, '?'); i >= 0 {
			req.Pathname = encodePath(route[:i]) + route[i:]
		} else {
			req.Pathname = encodePath(route)
		}
		return nil
	}
	path, query, hasQuery := strings.Cut(route, "?")
	if !wildcard {
		path, err = substituteRouteArgs(path, ec.API, ec.Args, nil)
		if err != nil {
			return err
		}
		query, err = substituteRouteArgs(query, ec.API, ec.Args, url.QueryEscape)
		if err != nil {
			return err
		}
	}
	req.Pathname = encodePath(path)
	if !hasQuery {
		return nil
	}
	if strings.EqualFold(ec.productCode(), "sls") {
		// The SLS gateway distinguishes a bare key from one with an empty value.
		req.Pathname += "?" + query
		return nil
	}
	req.Query, err = requesttarget.MergeQuery(query, req.Query)
	return err
}

func encodePath(path string) string {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		encoded := url.QueryEscape(part)
		encoded = strings.ReplaceAll(encoded, "+", "%20")
		encoded = strings.ReplaceAll(encoded, "*", "%2A")
		encoded = strings.ReplaceAll(encoded, "%7E", "~")
		parts[i] = encoded
	}
	return strings.Join(parts, "/")
}
