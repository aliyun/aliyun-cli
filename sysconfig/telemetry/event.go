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
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/alibabacloud-go/tea/tea"
	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/internal/legacyapi"
	"github.com/aliyun/aliyun-cli/v3/util"
	oss "github.com/aliyun/aliyun-oss-go-sdk/oss"
)

const (
	schemaVersion                      = "1"
	EventTypeCommandCompleted          = "cli.command.completed"
	EventTypeConfigurationCompleted    = "cli.configuration.completed"
	EventTypePluginManagementCompleted = "cli.plugin.management.completed"
)

const (
	LocalErrorInvalidCommand           = "INVALID_COMMAND"
	LocalErrorInvalidFlag              = "INVALID_FLAG"
	LocalErrorMissingRequiredParameter = "MISSING_REQUIRED_PARAMETER"
	LocalErrorInvalidArgument          = "INVALID_ARGUMENT"
	LocalErrorInvalidOptionCombination = "INVALID_OPTION_COMBINATION"
	LocalErrorHelpOption               = "HELP_OPTION_ERROR"
	LocalErrorInvalidHeader            = "INVALID_HEADER"
	LocalErrorInvalidBodyFile          = "INVALID_BODY_FILE"
	LocalErrorQueryFilter              = "QUERY_FILTER_ERROR"
	LocalErrorEndpointNotResolved      = "ENDPOINT_NOT_RESOLVED"
	LocalErrorOther                    = "OTHER_LOCAL_ERROR"

	// Profile loading, auth configuration validation and credential fetching.
	// The codes are split into two groups by classifyResult: a confirmed local
	// (user) fault versus a credential-provider failure that is not the user's
	// fault.
	LocalErrorConfigReadFailed      = "CONFIG_READ_FAILED"
	LocalErrorConfigParseFailed     = "CONFIG_PARSE_FAILED"
	LocalErrorProfileNotFound       = "PROFILE_NOT_FOUND"
	LocalErrorProfileNotConfigured  = "PROFILE_NOT_CONFIGURED"
	LocalErrorAuthModeInvalid       = "AUTH_MODE_INVALID"
	LocalErrorAuthFieldMissing      = "AUTH_FIELD_MISSING"
	LocalErrorAuthFieldInvalid      = "AUTH_FIELD_INVALID"
	LocalErrorCredentialFetchFailed = "CREDENTIAL_FETCH_FAILED"
)

var safeAPIErrorCodePattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

type Event struct {
	Schema                string                 `json:"schema"`
	EventID               string                 `json:"event_id"`
	EventType             string                 `json:"event_type"`
	Timestamp             string                 `json:"timestamp"`
	Pipeline              string                 `json:"pipeline"`
	CommandType           string                 `json:"command_type,omitempty"`
	Command               string                 `json:"command"`
	Params                []string               `json:"params,omitempty"`
	Result                string                 `json:"result"`
	LocalErrorCode        string                 `json:"local_error_code,omitempty"`
	APIErrorCode          string                 `json:"api_error_code,omitempty"`
	HTTPStatusCode        int                    `json:"http_status_code,omitempty"`
	DurationMs            int64                  `json:"duration_ms"`
	Plugin                string                 `json:"plugin,omitempty"`
	CLIVersion            string                 `json:"cli_version"`
	OpenAPIRuntimeVersion string                 `json:"openapi_runtime_version,omitempty"`
	OS                    string                 `json:"os"`
	Arch                  string                 `json:"arch"`
	GoVersion             string                 `json:"go_version"`
	OSVersion             string                 `json:"os_version,omitempty"`
	OSBuild               string                 `json:"os_build,omitempty"`
	OSProductType         string                 `json:"os_product_type,omitempty"`
	LinuxKernelVersion    string                 `json:"linux_kernel_version,omitempty"`
	LinuxDistroName       string                 `json:"linux_distro_name,omitempty"`
	LinuxDistroID         string                 `json:"linux_distro_id,omitempty"`
	LinuxDistroVersion    string                 `json:"linux_distro_version,omitempty"`
	EnvironmentNames      []string               `json:"environment_names,omitempty"`
	ShellType             string                 `json:"shell_type,omitempty"`
	StdinIsTTY            bool                   `json:"stdin_is_tty"`
	Locale                string                 `json:"locale,omitempty"`
	AIModeEnabled         bool                   `json:"ai_mode_enabled"`
	AuthMode              string                 `json:"auth_mode,omitempty"`
	AuthModeSource        string                 `json:"auth_mode_source,omitempty"`
	AgentName             string                 `json:"agent_name,omitempty"`
	InstanceID            string                 `json:"instance_id"`
	PluginAction          *PluginManagementEvent `json:"plugin_action,omitempty"`
}

type BuildInput struct {
	Scope    Scope
	RootArgs []string
	// CommandPath contains only registered names selected by the host parser.
	CommandPath []string
	// ParameterNames contains only names confirmed by the executing parser.
	ParameterNames        []string
	InstanceID            string
	DurationMs            int64
	Err                   error
	ExitCode              *int
	AIMode                bool
	AuthMode              string
	AuthModeSource        string
	PluginAction          *PluginManagementEvent
	OpenAPIRuntimeVersion string
}

type localErrorCoder interface {
	LocalErrorCode() string
}

func normalizedLocalErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var coded localErrorCoder
	if errors.As(err, &coded) {
		switch code := coded.LocalErrorCode(); code {
		case LocalErrorInvalidCommand,
			LocalErrorInvalidFlag,
			LocalErrorMissingRequiredParameter,
			LocalErrorInvalidArgument,
			LocalErrorInvalidOptionCombination,
			LocalErrorHelpOption,
			LocalErrorInvalidHeader,
			LocalErrorInvalidBodyFile,
			LocalErrorQueryFilter,
			LocalErrorEndpointNotResolved,
			LocalErrorConfigReadFailed,
			LocalErrorConfigParseFailed,
			LocalErrorProfileNotFound,
			LocalErrorProfileNotConfigured,
			LocalErrorAuthModeInvalid,
			LocalErrorAuthFieldMissing,
			LocalErrorAuthFieldInvalid,
			LocalErrorCredentialFetchFailed:
			return code
		}
	}
	if cli.IsAIRecoveryEligible(err) {
		return LocalErrorOther
	}
	return ""
}

// userFaultLocalErrorCodes are the reason codes that classify as UserFault.
// A credential-provider fetch failure (network, remote service, or otherwise
// unattributable) is intentionally absent: it stays Failure.
var userFaultLocalErrorCodes = map[string]struct{}{
	LocalErrorInvalidCommand:           {},
	LocalErrorInvalidFlag:              {},
	LocalErrorMissingRequiredParameter: {},
	LocalErrorInvalidArgument:          {},
	LocalErrorInvalidOptionCombination: {},
	LocalErrorHelpOption:               {},
	LocalErrorInvalidHeader:            {},
	LocalErrorInvalidBodyFile:          {},
	LocalErrorQueryFilter:              {},
	LocalErrorEndpointNotResolved:      {},
	LocalErrorOther:                    {},
	LocalErrorConfigReadFailed:         {},
	LocalErrorConfigParseFailed:        {},
	LocalErrorProfileNotFound:          {},
	LocalErrorProfileNotConfigured:     {},
	LocalErrorAuthModeInvalid:          {},
	LocalErrorAuthFieldMissing:         {},
	LocalErrorAuthFieldInvalid:         {},
}

func isUserFaultLocalErrorCode(code string) bool {
	_, ok := userFaultLocalErrorCodes[code]
	return ok
}

func apiErrorDetails(err error) (string, int) {
	if err == nil {
		return "", 0
	}
	var teaErr *tea.SDKError
	if errors.As(err, &teaErr) {
		return safeAPIErrorCode(tea.StringValue(teaErr.Code)), safeHTTPStatus(tea.IntValue(teaErr.StatusCode))
	}
	var serverErr *legacyapi.ServerError
	if errors.As(err, &serverErr) {
		return safeAPIErrorCode(serverErr.ErrorCode()), safeHTTPStatus(serverErr.HttpStatus())
	}
	// OSS returns ServiceError as a value, and wrappers may hold a pointer. A
	// HEAD failure can carry only the status code, so an empty code stays empty.
	var ossServiceErr oss.ServiceError
	if errors.As(err, &ossServiceErr) {
		return safeAPIErrorCode(ossServiceErr.Code), safeHTTPStatus(ossServiceErr.StatusCode)
	}
	var ossServiceErrPtr *oss.ServiceError
	if errors.As(err, &ossServiceErrPtr) && ossServiceErrPtr != nil {
		return safeAPIErrorCode(ossServiceErrPtr.Code), safeHTTPStatus(ossServiceErrPtr.StatusCode)
	}
	// UnexpectedStatusCodeError reports a mismatch without an API error code.
	var ossStatusErr oss.UnexpectedStatusCodeError
	if errors.As(err, &ossStatusErr) {
		return "", safeHTTPStatus(ossStatusErr.Got())
	}
	var ossStatusErrPtr *oss.UnexpectedStatusCodeError
	if errors.As(err, &ossStatusErrPtr) && ossStatusErrPtr != nil {
		return "", safeHTTPStatus(ossStatusErrPtr.Got())
	}
	return "", 0
}

func safeAPIErrorCode(code string) string {
	code = strings.TrimSpace(code)
	if !safeAPIErrorCodePattern.MatchString(code) {
		return ""
	}
	return code
}

func safeHTTPStatus(status int) int {
	if status < 100 || status > 599 {
		return 0
	}
	return status
}

func classifyResult(err error, exitCode *int) string {
	if err == nil && (exitCode == nil || *exitCode == 0) {
		return "Success"
	}
	if exitCode != nil && *exitCode != 0 {
		return "Failure"
	}
	if code := normalizedLocalErrorCode(err); isUserFaultLocalErrorCode(code) {
		return "UserFault"
	}
	return "Failure"
}

func BuildEvent(in BuildInput) (Event, error) {
	eventID, err := newUUID()
	if err != nil {
		return Event{}, err
	}

	pos := commandParts(in.RootArgs, in.Scope, in.CommandPath)
	command := normalizeCommand(pos)

	pluginField := ""
	if in.Scope.PluginName != "" {
		ver := in.Scope.PluginVer
		if ver == "" {
			ver = "unknown"
		}
		pluginField = in.Scope.PluginName + "@" + ver
	}
	eventType := EventTypeCommandCompleted
	if len(in.RootArgs) > 0 && strings.EqualFold(strings.TrimSpace(in.RootArgs[0]), "configure") {
		eventType = EventTypeConfigurationCompleted
	}
	if in.PluginAction != nil {
		eventType = EventTypePluginManagementCompleted
	}
	localErrorCode := normalizedLocalErrorCode(in.Err)
	// A credential-provider failure is not an API failure: never let a nested
	// provider response leak into api_error_code / http_status_code.
	apiErrorCode, httpStatusCode := "", 0
	if localErrorCode != LocalErrorCredentialFetchFailed {
		apiErrorCode, httpStatusCode = apiErrorDetails(in.Err)
	}
	osInfo := detectOSVersionInfo()
	linuxDistroName, linuxDistroID, linuxDistroVersion := detectLinuxDistro()

	return Event{
		Schema:                schemaVersion,
		EventID:               eventID,
		EventType:             eventType,
		Timestamp:             time.Now().UTC().Format(time.RFC3339),
		Pipeline:              in.Scope.Pipeline,
		CommandType:           detectCommandTypeForScope(in.RootArgs, in.Scope),
		Command:               command,
		Params:                append([]string(nil), in.ParameterNames...),
		Result:                classifyResult(in.Err, in.ExitCode),
		LocalErrorCode:        localErrorCode,
		APIErrorCode:          apiErrorCode,
		HTTPStatusCode:        httpStatusCode,
		DurationMs:            in.DurationMs,
		Plugin:                pluginField,
		CLIVersion:            cli.GetVersion(),
		OpenAPIRuntimeVersion: in.OpenAPIRuntimeVersion,
		OS:                    runtime.GOOS,
		Arch:                  runtime.GOARCH,
		GoVersion:             runtime.Version(),
		OSVersion:             osInfo.osVersion,
		OSBuild:               osInfo.osBuild,
		OSProductType:         osInfo.osProductType,
		LinuxKernelVersion:    osInfo.linuxKernelVersion,
		LinuxDistroName:       linuxDistroName,
		LinuxDistroID:         linuxDistroID,
		LinuxDistroVersion:    linuxDistroVersion,
		EnvironmentNames:      alibabaCloudEnvironmentNames(),
		ShellType:             detectShellType(),
		StdinIsTTY:            detectStdinTTY(),
		Locale:                detectLocale(),
		AIModeEnabled:         in.AIMode,
		AuthMode:              in.AuthMode,
		AuthModeSource:        in.AuthModeSource,
		AgentName:             util.DetectAgentName(),
		InstanceID:            in.InstanceID,
		PluginAction:          in.PluginAction,
	}, nil
}

func newUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
