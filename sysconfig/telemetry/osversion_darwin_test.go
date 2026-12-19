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

//go:build darwin

package telemetry

import (
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestDetectOSVersionInfoDarwin(t *testing.T) {
	info := detectOSVersionInfo()
	require.Empty(t, info.osBuild)
	require.Empty(t, info.osProductType)
	require.Empty(t, info.linuxKernelVersion)

	value, err := unix.Sysctl("kern.osproductversion")
	if err != nil {
		require.Empty(t, info.osVersion)
		return
	}
	require.Equal(t, macProductVersion(value), info.osVersion)
}
