package maxc

import (
	"context"
	"os"

	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
)

// Spec describes this extension for the shared background update check.
func Spec() extension.Spec {
	return extension.Spec{
		Name:        "maxc",
		Command:     "aliyun extension update --name maxc",
		VersionKind: extension.VersionKindSemver,
		Enabled:     func() bool { return os.Getenv("ALIBABA_CLOUD_MAXC_NO_UPDATE_CHECK") != "1" },
		Installed: func(context.Context) (string, bool, bool) {
			c := NewContext(nil)
			c.InitBasicInfo()
			if os.Getenv("ALIBABA_CLOUD_MAXC_EXEC_PATH") != "" {
				return "", false, c.installed
			}
			if !c.installed {
				return "", true, false
			}
			return c.readLocalVersion(), true, true
		},
		Latest: func(context.Context) (string, error) {
			c := NewContext(nil)
			c.InitBasicInfo()
			return getLatestVersionFunc(c)
		},
		StateKey: func() string {
			c := NewContext(nil)
			c.InitBasicInfo()
			return extension.InstallState([]string{c.execFilePath, c.versionFilePath},
				os.Getenv("ALIBABA_CLOUD_MAXC_EXEC_PATH") != "", c.effectiveBaseURL())
		},
	}
}
