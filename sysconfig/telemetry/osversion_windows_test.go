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

//go:build windows

package telemetry

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

func TestDetectOSVersionInfoWindows(t *testing.T) {
	info := detectOSVersionInfo()
	require.Empty(t, info.linuxKernelVersion)

	major, minor, build := windows.RtlGetNtVersionNumbers()
	if major != 0 || minor != 0 {
		require.Equal(t, fmt.Sprintf("%d.%d", major, minor), info.osVersion)
	} else {
		require.Empty(t, info.osVersion)
	}
	if build != 0 {
		require.Equal(t, strconv.FormatUint(uint64(build), 10), info.osBuild)
	} else {
		require.Empty(t, info.osBuild)
	}

	version := windows.RtlGetVersion()
	if version == nil {
		require.Empty(t, info.osProductType)
		return
	}
	switch version.ProductType {
	case windowsProductTypeWorkstation:
		require.Equal(t, "workstation", info.osProductType)
	case windowsProductTypeServer:
		require.Equal(t, "server", info.osProductType)
	case windowsProductTypeDomainController:
		require.Equal(t, "domain_controller", info.osProductType)
	default:
		require.Empty(t, info.osProductType)
	}
}
