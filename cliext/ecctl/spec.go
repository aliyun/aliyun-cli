package ecctl

import (
	"context"
	"os"

	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
)

// Spec describes this extension for the shared background update check.
func Spec() extension.Spec {
	return extension.Spec{
		Name:        "ecctl",
		Command:     "aliyun extension update --name ecctl",
		VersionKind: extension.VersionKindSemver,
		Enabled:     func() bool { return os.Getenv("ALIBABA_CLOUD_ECCTL_NO_UPDATE_CHECK") != "1" },
		Installed: func(context.Context) (string, bool, bool) {
			c := NewContext(nil)
			c.InitBasicInfo()
			if c.usingExecPathOverride() {
				return "", false, c.installed
			}
			if !c.installed {
				return "", true, false
			}
			_ = c.GetLocalVersion()
			return c.versionLocal, true, true
		},
		Latest: func(context.Context) (string, error) { return getLatestEcctlVersionFunc() },
		StateKey: func() string {
			c := NewContext(nil)
			c.InitBasicInfo()
			return extension.InstallState([]string{c.execFilePath, c.versionFilePath}, c.usingExecPathOverride(),
				c.effectiveBaseURL())
		},
	}
}
