package computenestutil

import (
	"context"

	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
)

// Spec describes this extension for the shared background update check.
func Spec() extension.Spec {
	return extension.Spec{
		Name:        "computenest-cli",
		Command:     "aliyun extension update --name computenest-cli",
		VersionKind: extension.VersionKindPep440,
		Compare:     extension.Pep440Compare,
		Installed: func(context.Context) (string, bool, bool) {
			c := NewContext(nil)
			if err := c.InitBasicInfo(); err != nil || !c.installed {
				return "", true, false
			}
			return c.localVersion(), true, true
		},
		Latest: func(ctx context.Context) (string, error) {
			c := NewContext(nil)
			return c.publishedVersion(ctx)
		},
		// The resolved pip index (environment or pip config files) selects the
		// source the explicit update would use, so a change must drop a cached
		// result from the old source.
		StateKey: func() string {
			c := NewContext(nil)
			if err := c.InitBasicInfo(); err != nil {
				return ""
			}
			return extension.InstallState([]string{c.execFilePath}, false, pipIndexURL())
		},
	}
}
