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

package telemetry

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type osVersionInfo struct {
	osVersion          string
	osBuild            string
	osProductType      string
	linuxKernelVersion string
}

type windowsVersionRaw struct {
	major       uint32
	minor       uint32
	build       uint32
	productType byte
}

const (
	windowsProductTypeWorkstation      byte = 1
	windowsProductTypeDomainController byte = 2
	windowsProductTypeServer           byte = 3
)

var (
	macOSVersionPattern  = regexp.MustCompile(`^[0-9]{1,4}(\.[0-9]{1,4}){1,2}$`)
	osVersionPartPattern = regexp.MustCompile(`^[0-9]{1,4}$`)
)

func macProductVersion(value string) string {
	value = strings.TrimSpace(strings.TrimRight(value, "\x00"))
	if !macOSVersionPattern.MatchString(value) {
		return ""
	}
	return value
}

func macOSOSVersion(sysctl func(string) (string, error)) string {
	if sysctl == nil {
		return ""
	}
	value, err := sysctl("kern.osproductversion")
	if err != nil {
		return ""
	}
	return macProductVersion(value)
}

func windowsOSVersionInfo(raw windowsVersionRaw) osVersionInfo {
	info := osVersionInfo{}
	if raw.major != 0 || raw.minor != 0 {
		info.osVersion = fmt.Sprintf("%d.%d", raw.major, raw.minor)
	}
	if raw.build != 0 {
		info.osBuild = strconv.FormatUint(uint64(raw.build), 10)
	}
	switch raw.productType {
	case windowsProductTypeWorkstation:
		info.osProductType = "workstation"
	case windowsProductTypeServer:
		info.osProductType = "server"
	case windowsProductTypeDomainController:
		info.osProductType = "domain_controller"
	}
	return info
}

func linuxKernelMajorMinor(release string) string {
	release = strings.TrimSpace(strings.TrimRight(release, "\x00"))
	major, rest, ok := strings.Cut(release, ".")
	if !ok {
		return ""
	}
	end := 0
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	minor := rest[:end]
	if !osVersionPartPattern.MatchString(major) || !osVersionPartPattern.MatchString(minor) {
		return ""
	}
	return major + "." + minor
}

func linuxOSVersionInfo(release func() (string, error)) osVersionInfo {
	if release == nil {
		return osVersionInfo{}
	}
	value, err := release()
	if err != nil {
		return osVersionInfo{}
	}
	return osVersionInfo{linuxKernelVersion: linuxKernelMajorMinor(value)}
}
