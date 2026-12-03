package lindormcli

import (
	"context"

	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
)

// Spec describes this extension for the shared background update check.
func Spec() extension.Spec {
	return extension.Spec{
		Name:        "lindorm",
		Command:     "aliyun extension update --name lindorm",
		VersionKind: extension.VersionKindSemver,
		Installed: func(context.Context) (string, bool, bool) {
			c := NewContext(nil)
			c.InitBasicInfo()
			if !c.installed {
				return "", true, false
			}
			_ = c.GetLocalVersion()
			return c.versionLocal, true, true
		},
		Latest: func(context.Context) (string, error) { return getLatestLindormCliVersionFunc() },
		StateKey: func() string {
			c := NewContext(nil)
			c.InitBasicInfo()
			return extension.InstallState([]string{c.execFilePath, c.versionFilePath}, false)
		},
	}
}
