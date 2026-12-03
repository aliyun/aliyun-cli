package mseutil

import (
	"context"
	"fmt"
	"os"

	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
)

// Spec describes this extension for the shared background update check.
func Spec() extension.Spec {
	return extension.Spec{
		Name:        "mseutil",
		Command:     "aliyun extension update --name mseutil",
		VersionKind: extension.VersionKindFingerprint,
		Enabled:     func() bool { return os.Getenv("ALIBABA_CLOUD_MSEUTIL_NO_UPDATE_CHECK") != "1" },
		Installed: func(context.Context) (string, bool, bool) {
			c := NewContext(nil)
			c.InitBasicInfo()
			if c.useExternalBinary {
				return "", false, c.installed
			}
			if !c.installed {
				return "", true, false
			}
			_ = c.GetLocalVersion()
			return c.versionLocal, true, true
		},
		Latest: func(ctx context.Context) (string, error) {
			c := NewContext(nil)
			c.InitBasicInfo()
			c.CheckOsTypeAndArch()
			if !c.osSupport {
				return "", fmt.Errorf("mseutil is not supported on %s/%s", c.osType, c.osArch)
			}
			return getRemoteBinaryVersionFunc(ctx, c.downloadURL())
		},
		StateKey: func() string {
			c := NewContext(nil)
			c.InitBasicInfo()
			return extension.InstallState([]string{c.execFilePath, c.versionFilePath}, c.useExternalBinary,
				c.effectiveBaseURL())
		},
		// mseutil publishes no version channel: both sides are ETag/MD5
		// fingerprints, so only equality can be compared.
		Compare: extension.FingerprintCompare,
	}
}
