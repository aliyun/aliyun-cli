package bl

import (
	"context"
	"os"

	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
)

// Spec describes this extension for the shared background update check.
func Spec() extension.Spec {
	return extension.Spec{
		Name:        "bl",
		Command:     "aliyun extension update --name bl",
		VersionKind: extension.VersionKindSemver,
		Enabled:     func() bool { return os.Getenv(noUpdateEnv) != "1" },
		Installed: func(ctx context.Context) (string, bool, bool) {
			c := NewContext(nil)
			if err := c.InitBasicInfo(); err != nil {
				return "", true, false
			}
			if c.usingExecPathOverride() {
				return "", false, c.installed
			}
			if !c.installed {
				return "", true, false
			}
			version, err := c.installedVersionContext(ctx)
			if err != nil {
				return "", true, true
			}
			return version, true, true
		},
		// Installed runs `bl --version`, so the failure-reminder path must be
		// able to validate the cached result by stat alone.
		StateKey: func() string {
			c := NewContext(nil)
			_ = c.InitBasicInfo()
			return extension.InstallState([]string{c.execFilePath}, c.usingExecPathOverride())
		},
		Latest: func(context.Context) (string, error) {
			c := NewContext(nil)
			platform, err := c.platform()
			if err != nil {
				return "", err
			}
			asset, err := c.resolveAsset(platform)
			if err != nil {
				return "", err
			}
			return asset.Version, nil
		},
	}
}
