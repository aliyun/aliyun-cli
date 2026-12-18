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

//go:build linux

package telemetry

import (
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestLinuxOSVersionInfoFromUname(t *testing.T) {
	fake := func(release string, err error) func(*unix.Utsname) error {
		return func(uts *unix.Utsname) error {
			if err != nil {
				return err
			}
			copy(uts.Release[:], release)
			return nil
		}
	}

	got := linuxOSVersionInfoFromUname(fake("5.15.0-91-generic", nil))
	require.Equal(t, "5.15", got.linuxKernelVersion)
	require.Empty(t, got.osVersion)
	require.Empty(t, got.osBuild)
	require.Empty(t, got.osProductType)

	denied := linuxOSVersionInfoFromUname(fake("", unix.EPERM))
	require.Equal(t, osVersionInfo{}, denied)

	abnormal := linuxOSVersionInfoFromUname(fake("", nil))
	require.Equal(t, osVersionInfo{}, abnormal)
}

func TestDetectOSVersionInfoLinux(t *testing.T) {
	info := detectOSVersionInfo()
	require.Empty(t, info.osVersion)
	require.Empty(t, info.osBuild)
	require.Empty(t, info.osProductType)

	var uts unix.Utsname
	if err := unix.Uname(&uts); err != nil {
		require.Empty(t, info.linuxKernelVersion)
		return
	}
	n := 0
	for n < len(uts.Release) && uts.Release[n] != 0 {
		n++
	}
	require.Equal(t, linuxKernelMajorMinor(string(uts.Release[:n])), info.linuxKernelVersion)
}
