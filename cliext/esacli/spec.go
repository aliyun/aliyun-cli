package esacli

import (
	"context"
	"os"
	"strings"

	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
)

// Spec describes this extension for the shared background update check.
func Spec() extension.Spec {
	return extension.Spec{
		Name:        "esa-cli",
		Command:     "aliyun extension update --name esa-cli",
		VersionKind: extension.VersionKindSemver,
		Enabled:     func() bool { return os.Getenv("ALIBABA_CLOUD_ESA_CLI_NO_UPDATE_CHECK") != "1" },
		Installed: func(context.Context) (string, bool, bool) {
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
			return c.localVersion(), true, true
		},
		Latest: func(ctx context.Context) (string, error) {
			c := NewContext(nil)
			if err := c.InitBasicInfo(); err != nil {
				return "", err
			}
			return c.publishedVersion(ctx)
		},
		// A version pin or registry change switches the version an explicit
		// update would install, so the cached result becomes stale. The registry
		// is the resolved one npm install would use (override, environment or
		// user .npmrc).
		StateKey: func() string {
			c := NewContext(nil)
			if err := c.InitBasicInfo(); err != nil {
				return ""
			}
			return extension.InstallState([]string{c.execFilePath}, c.usingExecPathOverride(),
				strings.TrimSpace(os.Getenv("ALIBABA_CLOUD_ESA_CLI_VERSION")),
				c.effectiveBaseURL(),
				c.npmRegistry())
		},
	}
}
