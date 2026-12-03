package binmgr

import (
	"context"

	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
)

// Spec describes one managed binary for the shared background update check.
// owner is the parent command name shared by every binary of the same command.
func Spec(cfg Config, owner, command string) extension.Spec {
	return extension.Spec{
		Name:        cfg.Name,
		Owner:       owner,
		Command:     command,
		VersionKind: extension.VersionKindVersionCommit,
		Installed: func(context.Context) (string, bool, bool) {
			m := New(cfg, nil)
			m.InitBasicInfo()
			if !m.installed {
				return "", true, false
			}
			_ = m.GetLocalVersion()
			return m.versionLocal, true, true
		},
		Latest: func(ctx context.Context) (string, error) {
			m := New(cfg, nil)
			return m.getLatestVersionFn(ctx, cfg.BaseURL)
		},
		// Installed runs the binary's version query, so the failure-reminder
		// path must be able to validate the cached result by stat alone.
		StateKey: func() string {
			m := New(cfg, nil)
			m.InitBasicInfo()
			return extension.InstallState([]string{m.execFilePath, m.versionFilePath}, false)
		},
		Compare: CompareVersions,
	}
}
