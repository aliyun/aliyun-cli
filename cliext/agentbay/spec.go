package agentbay

import (
	"context"

	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
)

// Spec describes this extension for the shared background update check.
func Spec() extension.Spec {
	return extension.Spec{
		Name:        "agentbay",
		Command:     "aliyun extension update --name agentbay",
		VersionKind: extension.VersionKindSemver,
		Installed: func(ctx context.Context) (string, bool, bool) {
			c := NewContext(nil)
			c.InitBasicInfo()
			if !c.installed {
				return "", true, false
			}
			_ = c.GetLocalVersionContext(ctx)
			return c.versionLocal, true, true
		},
		Latest: func(context.Context) (string, error) { return getLatestAgentBayVersionFunc() },
		StateKey: func() string {
			c := NewContext(nil)
			c.InitBasicInfo()
			return extension.InstallState([]string{c.execFilePath}, false)
		},
	}
}
