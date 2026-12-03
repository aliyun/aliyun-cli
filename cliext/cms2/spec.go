package cms2

import (
	"context"
	"os"

	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
)

// Spec describes this extension for the shared background update check.
func Spec() extension.Spec {
	return extension.Spec{
		Name:        "cms2",
		Command:     "aliyun extension update --name cms2",
		VersionKind: extension.VersionKindSemver,
		Installed: func(context.Context) (string, bool, bool) {
			c := NewContext(nil)
			c.InitBasicInfo()
			if !c.installed {
				return "", true, false
			}
			if os.Getenv("ALIBABA_CLOUD_CMS2_EXEC_PATH") != "" {
				return "", false, true
			}
			_ = c.GetLocalVersion()
			return c.versionLocal, true, true
		},
		Latest: func(context.Context) (string, error) { return getLatestCms2VersionFunc() },
		StateKey: func() string {
			c := NewContext(nil)
			c.InitBasicInfo()
			return extension.InstallState([]string{c.execFilePath, c.versionFilePath}, os.Getenv("ALIBABA_CLOUD_CMS2_EXEC_PATH") != "")
		},
	}
}
