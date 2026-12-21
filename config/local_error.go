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

package config

import (
	"errors"

	"github.com/aliyun/aliyun-cli/v3/sysconfig/telemetry"
)

// Reason codes reused by telemetry; kept as local aliases so failure sites do
// not need to import telemetry just to attach one.
const (
	codeConfigReadFailed      = telemetry.LocalErrorConfigReadFailed
	codeConfigParseFailed     = telemetry.LocalErrorConfigParseFailed
	codeProfileNotFound       = telemetry.LocalErrorProfileNotFound
	codeProfileNotConfigured  = telemetry.LocalErrorProfileNotConfigured
	codeAuthModeInvalid       = telemetry.LocalErrorAuthModeInvalid
	codeAuthFieldMissing      = telemetry.LocalErrorAuthFieldMissing
	codeAuthFieldInvalid      = telemetry.LocalErrorAuthFieldInvalid
	codeCredentialFetchFailed = telemetry.LocalErrorCredentialFetchFailed
)

// codedError attaches a stable telemetry reason code to an error at the point
// where the failure actually happened, so telemetry never infers a reason from
// the message text. It preserves the message and the unwrap chain.
type codedError struct {
	code string
	err  error
}

func (e *codedError) Error() string { return e.err.Error() }

func (e *codedError) Unwrap() error { return e.err }

func (e *codedError) LocalErrorCode() string { return e.code }

func withCode(code string, err error) error {
	if err == nil {
		return nil
	}
	return &codedError{code: code, err: err}
}

// hasLocalErrorCode reports whether err already carries a stable reason code,
// so callers can preserve a local check's code instead of masking it behind a
// provider-failure fallback.
func hasLocalErrorCode(err error) bool {
	var coded localErrorCoder
	return err != nil && errors.As(err, &coded) && coded.LocalErrorCode() != ""
}

type localErrorCoder interface {
	LocalErrorCode() string
}
