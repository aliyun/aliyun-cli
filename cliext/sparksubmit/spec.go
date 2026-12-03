package sparksubmit

import (
	"context"
	"os"
	"strings"

	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
)

// Spec describes this extension for the shared background update check.
func Spec() extension.Spec {
	return extension.Spec{
		Name:        "spark-submit",
		Command:     "aliyun extension update --name spark-submit",
		VersionKind: extension.VersionKindSemver,
		Enabled:     func() bool { return os.Getenv(EnvNoUpdateCheck) != "1" },
		Installed: func(context.Context) (string, bool, bool) {
			c := NewContext(nil)
			c.initBasicInfo()
			if strings.TrimSpace(os.Getenv(EnvExecPath)) != "" {
				return "", false, c.installed
			}
			if !c.installed {
				return "", true, false
			}
			return c.readLocalVersion(), true, true
		},
		Latest: func(context.Context) (string, error) {
			c := NewContext(nil)
			return getLatestVersionFunc(c.effectiveBaseURL())
		},
		StateKey: func() string {
			c := NewContext(nil)
			c.initBasicInfo()
			return extension.InstallState([]string{c.execFilePath, c.versionFilePath},
				strings.TrimSpace(os.Getenv(EnvExecPath)) != "", c.effectiveBaseURL())
		},
	}
}
