package flowcli

import (
	"context"
	"os"
	"strings"

	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
)

// Spec describes this extension for the shared background update check.
func Spec() extension.Spec {
	return extension.Spec{
		Name:        "flow-cli",
		Command:     "aliyun extension update --name flow-cli",
		VersionKind: extension.VersionKindSemver,
		Enabled:     func() bool { return os.Getenv("ALIBABA_CLOUD_FLOW_CLI_NO_UPDATE_CHECK") != "1" },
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
		// A version pin, registry, download base or prefix change switches the
		// version an explicit update would install; the cached result then
		// must not be shown.
		StateKey: func() string {
			c := NewContext(nil)
			if err := c.InitBasicInfo(); err != nil {
				return ""
			}
			return extension.InstallState([]string{c.execFilePath, c.prefixPath}, c.usingExecPathOverride(),
				strings.TrimSpace(os.Getenv("ALIBABA_CLOUD_FLOW_CLI_VERSION")),
				c.effectiveRegistry(),
				c.effectiveBaseURL())
		},
	}
}
