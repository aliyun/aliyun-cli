package dgate

import (
	"context"

	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
)

// Spec describes this extension for the shared background update check.
func Spec() extension.Spec {
	return extension.Spec{
		Name:        "dgate",
		Command:     "aliyun extension update --name dgate",
		VersionKind: extension.VersionKindSemver,
		Installed: func(context.Context) (string, bool, bool) {
			c := NewContext(nil)
			if err := c.initialize(); err != nil {
				if c.useExternalBinary {
					return "", false, c.installed
				}
				return "", true, false
			}
			if c.useExternalBinary {
				return "", false, c.installed
			}
			if !c.installed {
				return "", true, false
			}
			_ = c.readLocalVersion()
			return c.versionLocal, true, true
		},
		Latest: func(context.Context) (string, error) {
			c := NewContext(nil)
			return getRemoteVersionFunc(c.baseURL() + "/latest.txt")
		},
		StateKey: func() string {
			c := NewContext(nil)
			// initialize assigns the install paths before reporting an unsupported platform.
			_ = c.initialize()
			return extension.InstallState([]string{c.execFilePath, c.versionFilePath},
				c.useExternalBinary, c.baseURL())
		},
	}
}
