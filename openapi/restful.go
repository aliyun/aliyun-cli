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
package openapi

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/aliyun/aliyun-cli/v3/canonicalmeta"
	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/internal/legacyapi"
)

type RestfulInvoker struct {
	*BasicInvoker
	method string
	path   string
	force  bool
	api    *canonicalmeta.API
}

func (a *RestfulInvoker) Prepare(ctx *cli.Context) error {
	a.request.Headers["Date"] = time.Now().Format(time.RFC1123Z)
	a.request.PathPattern = a.path
	a.request.Method = a.method
	a.applyMetadataTimeout(a.api)
	if a.api != nil && a.client != nil && a.client.UseSignatureV4 {
		a.request.ApiName = a.api.Name
	}

	if a.request.RegionId != "" {
		a.request.Headers["x-acs-region-id"] = a.request.RegionId
	}

	if v, ok := BodyFlag(ctx.Flags()).GetValue(); ok {
		a.request.SetContent([]byte(v))
	}

	if v, ok := BodyFileFlag(ctx.Flags()).GetValue(); ok && strings.TrimSpace(v) != "" {
		buf, err := os.ReadFile(v)
		if err != nil {
			return &InvalidBodyFileError{Path: v, Err: fmt.Errorf("--body-file: %w", err)}
		}
		a.request.SetContent(buf)
	}

	if _, ok := a.request.Headers["Content-Type"]; !ok {
		content := string(a.request.Content)
		if strings.HasPrefix(content, "{") {
			a.request.SetContentType("application/json")
		} else if strings.HasPrefix(content, "<") {
			a.request.SetContentType("application/xml")
		}
	}
	// assign parameters
	if a.api == nil {
		for _, f := range ctx.UnknownFlags().Flags() {
			a.request.QueryParams[f.Name], _ = f.GetValue()
		}
		// default to https
		a.request.Scheme = "https"
	} else {
		for _, f := range ctx.UnknownFlags().Flags() {
			param := a.api.FindLegacyParameter(f.Name)
			if param == nil {
				return NewInvalidParameterErrorFromCanonical(f.Name, a.api, a.productCode(), ctx.Flags())
			}
			if param.LegacyPosition() == "Query" {
				a.request.QueryParams[f.Name], _ = f.GetValue()
			} else if param.LegacyPosition() == "Body" {
				a.request.FormParams[f.Name], _ = f.GetValue()
			} else if param.LegacyPosition() == "Path" {
				value, _ := f.GetValue()
				if param.IsWildcard() {
					// SDK v1 signs the unescaped ROA resource path.
					// The HTTP layer handles wire escaping
					a.request.PathPattern = value
				} else {
					a.request.PathParams[f.Name] = value
				}
			} else if param.LegacyPosition() == "Domain" || param.LegacyPosition() == "Host" {
				continue
			} else {
				return fmt.Errorf("unknown parameter position; %s is %s", param.LegacyName(), param.LegacyPosition())
			}
		}

		a.request.Scheme = a.api.GetProtocol()
	}

	if _, ok := InsecureFlag(ctx.Flags()).GetValue(); ok {
		a.request.Scheme = "http"
	}

	if _, ok := SecureFlag(ctx.Flags()).GetValue(); ok {
		a.request.Scheme = "https"
	}

	applyCallContextROA(a.productCode(), a.request.Headers)
	if a.usesSignatureV4() {
		var err error
		a.request, err = a.request.SplitPathQuery()
		return err
	}
	return nil
}

func (a *RestfulInvoker) Call() (*legacyapi.Response, error) {
	return a.callWithThrottlingRetry(func() (*legacyapi.Response, error) {
		return a.client.Send(a.request)
	})
}

func checkRestfulMethod(ctx *cli.Context, methodOrPath string, pathPattern string) (ok bool, method string, path string, err error) {
	if pathPattern == "" {
		ok = false
		return
	}
	if method, ok = checkHttpMethod(methodOrPath); ok {
		if strings.HasPrefix(pathPattern, "/") {
			path = pathPattern
			return
		} else {
			err = fmt.Errorf("bad restful path %s", pathPattern)
			return
		}
	} else if method, ok = RoaFlag(ctx.Flags()).GetValue(); ok {
		if strings.HasPrefix(methodOrPath, "/") && pathPattern == "" {
			path = methodOrPath
			return
		} else {
			err = fmt.Errorf("bad restful path %s", methodOrPath)
			return
		}
	} else {
		ok = false
		return
	}
}

func checkHttpMethod(s string) (string, bool) {
	m := strings.ToUpper(s)
	if m == "GET" || m == "POST" || m == "PUT" || m == "DELETE" || m == "PATCH" {
		return m, true
	}
	return "", false
}

// resolveRESTfulAPIMethod returns the single HTTP method to use for the
// two-argument RESTful form. The canonical top-level method can list several
// candidates (for example "GET|POST"); in that case operation.method in the
// same API definition names the concrete operation method. A valid single
// value is returned unchanged, and a multi-value definition without a usable
// operation.method is rejected instead of guessing a candidate.
func resolveRESTfulAPIMethod(api *canonicalmeta.API) (string, error) {
	if api == nil {
		return "", nil
	}
	if method, ok := checkHttpMethod(strings.TrimSpace(api.Method)); ok {
		return method, nil
	}
	candidates := splitRESTfulMethods(api.Method)
	if len(candidates) < 2 {
		// Not a multi-candidate definition: keep the existing behavior and let
		// the caller's validator report the original method.
		return api.Method, nil
	}
	if api.Operation != nil {
		if method, ok := checkHttpMethod(strings.TrimSpace(api.Operation.Method)); ok && containsString(candidates, method) {
			return method, nil
		}
	}
	return "", fmt.Errorf("api %q declares multiple HTTP methods (%s) but has no valid operation.method", api.Name, api.Method)
}

func splitRESTfulMethods(method string) []string {
	parts := strings.Split(method, "|")
	methods := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.ToUpper(strings.TrimSpace(part)); trimmed != "" {
			methods = append(methods, trimmed)
		}
	}
	return methods
}
