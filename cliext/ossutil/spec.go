package ossutil

import (
	"context"

	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
)

// Spec describes this extension for the shared background update check.
func Spec() extension.Spec {
	return extension.Spec{
		Name:        "ossutil",
		Command:     "aliyun extension update --name ossutil",
		VersionKind: extension.VersionKindSemver,
		Installed: func(ctx context.Context) (string, bool, bool) {
			c := NewContext(nil)
			c.InitBasicInfo()
			if c.useExternalBinary {
				return "", false, c.installed
			}
			if !c.installed {
				return "", true, false
			}
			_ = c.GetLocalVersionContext(ctx)
			return c.versionLocal, true, true
		},
		Latest: func(context.Context) (string, error) { return getLatestOssUtilVersionFunc() },
		// The reminder path must not run the `ossutil version` subprocess; the
		// executable's size and mtime detect an upgrade or uninstall.
		StateKey: func() string {
			c := NewContext(nil)
			c.InitBasicInfo()
			return extension.InstallState([]string{c.execFilePath}, c.useExternalBinary)
		},
	}
}
