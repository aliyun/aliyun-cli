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
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMacOSOSVersion(t *testing.T) {
	tests := []struct {
		name     string
		value    string
		err      error
		expected string
	}{
		{name: "three part version", value: "12.7.6", expected: "12.7.6"},
		{name: "two part version", value: "15.2", expected: "15.2"},
		{name: "trimmed", value: " 14.5.1 \x00", expected: "14.5.1"},
		{name: "permission denied", err: errors.New("operation not permitted"), expected: ""},
		{name: "empty", value: "", expected: ""},
		{name: "kernel version rejected", value: "Darwin 23.6.0", expected: ""},
		{name: "one part rejected", value: "12", expected: ""},
		{name: "four parts rejected", value: "12.7.6.1", expected: ""},
		{name: "non numeric rejected", value: "12.x", expected: ""},
		{name: "suffix rejected", value: "12.7.6 beta", expected: ""},
		{name: "missing part rejected", value: "12..7", expected: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			requested := ""
			got := macOSOSVersion(func(name string) (string, error) {
				requested = name
				return test.value, test.err
			})
			require.Equal(t, "kern.osproductversion", requested)
			require.Equal(t, test.expected, got)
		})
	}
	require.Equal(t, "", macOSOSVersion(nil))
}

func TestWindowsOSVersionInfo(t *testing.T) {
	tests := []struct {
		name        string
		raw         windowsVersionRaw
		osVersion   string
		osBuild     string
		productType string
	}{
		{
			name:        "windows 11 workstation",
			raw:         windowsVersionRaw{major: 10, minor: 0, build: 26100, productType: windowsProductTypeWorkstation},
			osVersion:   "10.0",
			osBuild:     "26100",
			productType: "workstation",
		},
		{
			name:        "windows 10 workstation",
			raw:         windowsVersionRaw{major: 10, minor: 0, build: 19045, productType: windowsProductTypeWorkstation},
			osVersion:   "10.0",
			osBuild:     "19045",
			productType: "workstation",
		},
		{
			name:        "windows server shared build",
			raw:         windowsVersionRaw{major: 10, minor: 0, build: 20348, productType: windowsProductTypeServer},
			osVersion:   "10.0",
			osBuild:     "20348",
			productType: "server",
		},
		{
			name:        "domain controller",
			raw:         windowsVersionRaw{major: 10, minor: 0, build: 20348, productType: windowsProductTypeDomainController},
			osVersion:   "10.0",
			osBuild:     "20348",
			productType: "domain_controller",
		},
		{
			name:        "unknown product type omitted",
			raw:         windowsVersionRaw{major: 10, minor: 0, build: 26100, productType: 9},
			osVersion:   "10.0",
			osBuild:     "26100",
			productType: "",
		},
		{
			name:        "missing build omitted",
			raw:         windowsVersionRaw{major: 10, minor: 0, productType: windowsProductTypeWorkstation},
			osVersion:   "10.0",
			osBuild:     "",
			productType: "workstation",
		},
		{
			name:        "missing version omitted",
			raw:         windowsVersionRaw{build: 26100, productType: windowsProductTypeWorkstation},
			osVersion:   "",
			osBuild:     "26100",
			productType: "workstation",
		},
		{
			name:        "empty info",
			raw:         windowsVersionRaw{},
			osVersion:   "",
			osBuild:     "",
			productType: "",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := windowsOSVersionInfo(test.raw)
			require.Equal(t, test.osVersion, got.osVersion)
			require.Equal(t, test.osBuild, got.osBuild)
			require.Equal(t, test.productType, got.osProductType)
			require.Empty(t, got.linuxKernelVersion)
		})
	}
}

func TestLinuxKernelMajorMinor(t *testing.T) {
	tests := []struct {
		name     string
		release  string
		expected string
	}{
		{name: "distro suffix", release: "5.15.0-91-generic", expected: "5.15"},
		{name: "alibaba suffix", release: "5.10.134-19.3.1.al8.x86_64", expected: "5.10"},
		{name: "two part", release: "6.8", expected: "6.8"},
		{name: "trailing nul and spaces", release: " 5.15.0 \x00", expected: "5.15"},
		{name: "missing minor", release: "5", expected: ""},
		{name: "non numeric minor", release: "5.x", expected: ""},
		{name: "empty", release: "", expected: ""},
		{name: "non numeric", release: "linux", expected: ""},
		{name: "leading dot", release: ".15", expected: ""},
		{name: "oversized", release: "12345.6", expected: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			require.Equal(t, test.expected, linuxKernelMajorMinor(test.release))
		})
	}
}

func TestLinuxOSVersionInfo(t *testing.T) {
	got := linuxOSVersionInfo(func() (string, error) {
		return "5.15.0-91-generic", nil
	})
	require.Equal(t, "5.15", got.linuxKernelVersion)
	require.Empty(t, got.osVersion)
	require.Empty(t, got.osBuild)
	require.Empty(t, got.osProductType)

	denied := linuxOSVersionInfo(func() (string, error) {
		return "", errors.New("operation not permitted")
	})
	require.Equal(t, osVersionInfo{}, denied)

	require.Equal(t, osVersionInfo{}, linuxOSVersionInfo(nil))
}

func TestNewUploadEventOSVersionAttributes(t *testing.T) {
	event := Event{
		Schema:             schemaVersion,
		EventID:            "event-1",
		Command:            "ecs DescribeInstances",
		OS:                 "darwin",
		Arch:               "arm64",
		GoVersion:          "go1.26.11",
		InstanceID:         "instance-1",
		OSVersion:          "12.7.6",
		OSBuild:            "26100",
		OSProductType:      "workstation",
		LinuxKernelVersion: "5.15",
	}

	full := newUploadEvent(event)
	require.Equal(t, "12.7.6", full.Attributes["osVersion"])
	require.Equal(t, "26100", full.Attributes["osBuild"])
	require.Equal(t, "workstation", full.Attributes["osProductType"])
	require.Equal(t, "5.15", full.Attributes["linuxKernelVersion"])
	require.Equal(t, "darwin", full.Attributes["os"])
	require.Equal(t, "ecs DescribeInstances", full.Attributes["command"])

	partialEvent := event
	partialEvent.OSVersion = ""
	partialEvent.OSBuild = ""
	partialEvent.OSProductType = ""
	partial := newUploadEvent(partialEvent)
	require.Equal(t, "5.15", partial.Attributes["linuxKernelVersion"])
	require.NotContains(t, partial.Attributes, "osVersion")
	require.NotContains(t, partial.Attributes, "osBuild")
	require.NotContains(t, partial.Attributes, "osProductType")

	emptyEvent := partialEvent
	emptyEvent.LinuxKernelVersion = ""
	empty := newUploadEvent(emptyEvent)
	for _, key := range []string{"osVersion", "osBuild", "osProductType", "linuxKernelVersion"} {
		require.NotContains(t, empty.Attributes, key)
	}
	require.Equal(t, "arm64", empty.Attributes["arch"])
	require.Equal(t, "go1.26.11", empty.Attributes["goVersion"])
	require.Contains(t, empty.Attributes, "stdinIsTTY")
	require.Contains(t, empty.Attributes, "aiModeEnabled")
}

func TestBuildEventIncludesOSVersionInfo(t *testing.T) {
	event, err := BuildEvent(BuildInput{
		Scope:      Scope{Active: true, Pipeline: PipelinePublic},
		RootArgs:   []string{"version"},
		InstanceID: "instance-1",
	})
	require.NoError(t, err)
	info := detectOSVersionInfo()
	require.Equal(t, info.osVersion, event.OSVersion)
	require.Equal(t, info.osBuild, event.OSBuild)
	require.Equal(t, info.osProductType, event.OSProductType)
	require.Equal(t, info.linuxKernelVersion, event.LinuxKernelVersion)

	got := newUploadEvent(event)
	for key, expected := range map[string]string{
		"osVersion":          event.OSVersion,
		"osBuild":            event.OSBuild,
		"osProductType":      event.OSProductType,
		"linuxKernelVersion": event.LinuxKernelVersion,
	} {
		if expected == "" {
			require.NotContains(t, got.Attributes, key)
		} else {
			require.Equal(t, expected, got.Attributes[key])
		}
	}
}

func TestEventJSONCarriesOSVersionFields(t *testing.T) {
	event := Event{
		Schema:             schemaVersion,
		EventID:            "event-2",
		Command:            "configure",
		OS:                 "linux",
		Arch:               "amd64",
		GoVersion:          "go1.26.11",
		OSVersion:          "10.0",
		OSBuild:            "26100",
		OSProductType:      "workstation",
		LinuxKernelVersion: "5.15",
	}
	data, err := json.Marshal(event)
	require.NoError(t, err)
	var decoded Event
	require.NoError(t, json.Unmarshal(data, &decoded))
	require.Equal(t, event.OSVersion, decoded.OSVersion)
	require.Equal(t, event.OSBuild, decoded.OSBuild)
	require.Equal(t, event.OSProductType, decoded.OSProductType)
	require.Equal(t, event.LinuxKernelVersion, decoded.LinuxKernelVersion)

	emptyData, err := json.Marshal(Event{Schema: schemaVersion, EventID: "event-3", Command: "configure", OS: "linux", Arch: "amd64", GoVersion: "go1.26.11"})
	require.NoError(t, err)
	for _, key := range []string{"os_version", "os_build", "os_product_type", "linux_kernel_version"} {
		require.NotContains(t, string(emptyData), key)
	}
}

func TestPostTelemetryBatchIncludesOSVersionAttributes(t *testing.T) {
	var captured map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&captured); err != nil {
			t.Errorf("decode request body: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"requestId":"req-1","telemetryRequestId":"tel-1"}`))
	}))
	defer server.Close()
	t.Setenv("ALIBABA_CLOUD_CLI_TELEMETRY_ENDPOINT", server.URL)

	event := Event{Schema: schemaVersion, EventID: "event-3", Command: "configure", OS: "linux", Arch: "amd64", GoVersion: "go1.26.11", LinuxKernelVersion: "5.15"}
	result := postTelemetryBatchResult([]uploadEvent{newUploadEvent(event)}, server.Client())
	require.True(t, result.success)
	require.NotNil(t, captured)

	events, ok := captured["events"].([]any)
	require.True(t, ok)
	require.Len(t, events, 1)
	uploadedEvent, ok := events[0].(map[string]any)
	require.True(t, ok)
	attributes, ok := uploadedEvent["attributes"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "5.15", attributes["linuxKernelVersion"])
	require.NotContains(t, attributes, "osVersion")
	require.NotContains(t, attributes, "osBuild")
	require.NotContains(t, attributes, "osProductType")
	require.Equal(t, "linux", attributes["os"])
	require.Equal(t, "amd64", attributes["arch"])
	require.Equal(t, "configure", attributes["command"])
}
