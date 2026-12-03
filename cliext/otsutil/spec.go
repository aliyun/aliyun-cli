package otsutil

import (
	"context"

	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
)

// Spec describes this extension for the shared background update check.
func Spec() extension.Spec {
	return extension.Spec{
		Name:        "otsutil",
		Command:     "aliyun extension update --name otsutil",
		VersionKind: extension.VersionKindFingerprint,
		Installed: func(context.Context) (string, bool, bool) {
			c := NewContext(nil)
			c.InitBasicInfo()
			if !c.installed {
				return "", true, false
			}
			_ = c.GetLocalVersion()
			return c.versionLocal, true, true
		},
		Latest: func(context.Context) (string, error) { return getLatestOtsUtilVersionFunc() },
		StateKey: func() string {
			c := NewContext(nil)
			c.InitBasicInfo()
			return extension.InstallState([]string{c.execFilePath, c.versionFilePath}, false)
		},
		// otsutil publishes opaque date+commit build identifiers such as
		// 2026-08-04-a0a4086 rather than semantic versions, so only equality
		// can be compared: an equal identifier is up to date, a different one
		// is an available update, and a missing one stays unconfirmable.
		Compare: extension.FingerprintCompare,
	}
}
