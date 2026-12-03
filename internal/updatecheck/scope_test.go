package updatecheck

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/cli/plugin"
	"github.com/aliyun/aliyun-cli/v3/cli/trust"
	"github.com/aliyun/aliyun-cli/v3/cli/upgrade"
	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
	"github.com/stretchr/testify/require"
)

// A plugin source or directory change only invalidates the plugin section: the
// CLI and extension results and the reminder history live in one cache per
// configuration directory.
func TestPluginConfigChangeKeepsCLIAndExtensionState(t *testing.T) {
	s := testService(t)
	require.NoError(t, os.MkdirAll(s.dir(), 0700))
	manifest := plugin.LocalManifest{Plugins: map[string]plugin.LocalPlugin{
		"example": {Name: "example", Version: "1.0.0"},
	}}
	require.NoError(t, writeJSON(filepath.Join(s.Scope.Root, "manifest.json"), manifest))
	statePath := filepath.Join(t.TempDir(), "trust-state.json")
	verified := []byte(`{"root_version":1,"keys_version":1}`)
	require.NoError(t, os.WriteFile(statePath, verified, 0600))
	sum := sha256.Sum256(verified)
	snapshot := cache{
		CLI:           &upgrade.UpdateResult{Target: "99.0.0"},
		CLIValidUntil: s.Now().Add(time.Hour),
		Plugins: &plugin.UpdateReport{Status: "complete", Plugins: []plugin.UpdateResult{{
			Name: "example", Status: "update_available", Latest: "2.0.0", Command: "aliyun plugin update --name example",
		}}},
		PluginProof: trust.CacheProof{SchemaVersion: 2, StatePath: statePath, StateHash: hex.EncodeToString(sum[:]), ValidUntil: s.Now().Add(time.Hour)},
		Extensions: &ExtensionReport{Status: "complete", Extensions: []ExtensionStatus{{
			Name: "ecctl", Owner: "ecctl", Status: "update_available",
			Installed: "1.0.0", Latest: "2.0.0", Command: "aliyun extension update --name ecctl",
		}}},
		ExtensionValidUntil: s.Now().Add(time.Hour),
		PluginScopeKey:      s.scopeKey(),
	}
	require.NoError(t, writeJSON(s.path(".json"), snapshot))

	t.Setenv("ALIBABA_CLOUD_CLI_PLUGIN_SOURCE_BASE", "https://other.example/plugins-v2")
	switched, err := New(s.ConfigDir)
	require.NoError(t, err)
	switched.Now = s.Now
	switched.Extensions = []extension.Spec{extensionSpec("ecctl", "", "1.0.0", "2.0.0")}
	require.NotEqual(t, s.scopeKey(), switched.scopeKey())
	require.Equal(t, s.path(".json"), switched.path(".json"), "plugin configuration must not select another cache file")

	var out bytes.Buffer
	ctx := cli.NewCommandContext(&out, &out)
	ctx.SetUpdateOwner("cliext", "ecctl")
	notices, done := switched.provider(ctx, snapshot)()
	components := map[string]bool{}
	for _, n := range notices {
		components[n.Component] = true
	}
	require.True(t, components["aliyun"], "the CLI result must survive a plugin source change")
	require.True(t, components["ecctl"], "the extension result must survive a plugin source change")
	require.False(t, components["example"], "a plugin result from another source must not be shown")
	done(true)

	pluginCtx := cli.NewCommandContext(&out, &out)
	pluginCtx.SetUpdateOwner("meta", "example")
	pluginNotices, pluginDone := switched.provider(pluginCtx, snapshot)()
	require.Empty(t, pluginNotices, "the plugin result was captured under another plugin source")
	pluginDone(false)

	// Switching back must reuse the reminder history written under the other scope.
	t.Setenv("ALIBABA_CLOUD_CLI_PLUGIN_SOURCE_BASE", "")
	restored, err := New(s.ConfigDir)
	require.NoError(t, err)
	restored.Now = s.Now
	restored.Extensions = switched.Extensions
	restoredCtx := cli.NewCommandContext(&out, &out)
	restoredCtx.SetUpdateOwner("cliext", "ecctl")
	repeated, repeatedDone := restored.provider(restoredCtx, snapshot)()
	require.Empty(t, repeated, "reminders already shown must stay throttled across a plugin configuration change")
	repeatedDone(true)
}

// The check records which plugin configuration produced the plugin section so
// the section can be invalidated later without touching the rest of the cache.
func TestCheckRecordsPluginScopeInSharedCache(t *testing.T) {
	s := testService(t)
	_, err := s.Check(context.Background(), true)
	require.NoError(t, err)
	var state cache
	require.NoError(t, readJSON(s.path(".json"), &state))
	require.Equal(t, s.scopeKey(), state.PluginScopeKey)
	require.NotEmpty(t, state.Plugins)

	t.Setenv("ALIBABA_CLOUD_CLI_PLUGIN_SOURCE_BASE", "https://other.example/plugins-v2")
	other, err := New(s.ConfigDir)
	require.NoError(t, err)
	require.NotEqual(t, s.scopeKey(), other.scopeKey())
	require.Equal(t, s.path(".json"), other.path(".json"))
}
