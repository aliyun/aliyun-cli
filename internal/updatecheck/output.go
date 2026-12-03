package updatecheck

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/cli/plugin"
	"github.com/aliyun/aliyun-cli/v3/cli/upgrade"
	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
	"github.com/aliyun/aliyun-cli/v3/i18n"
)

func outputText(en, zh string) string { return i18n.T(en, zh).Text() }

func writeCheckReport(ctx *cli.Context, r Report) error {
	format, err := upgrade.CheckOutputFormat(ctx)
	if err != nil {
		return err
	}
	merged := mergeExtensionReport(r.Plugins, r.Extensions, r.CheckedAt)
	if format == cli.HelpOutputJSON {
		r.Plugins = merged
		encoder := json.NewEncoder(ctx.Stdout())
		encoder.SetIndent("", "  ")
		return encoder.Encode(r)
	}
	var out strings.Builder
	status := outputText("Failed", "失败")
	switch r.Status {
	case "complete":
		status = outputText("Complete", "完成")
	case "partial":
		status = outputText("Incomplete; some checks failed", "未完成，部分检查失败")
	}
	fmt.Fprintf(&out, outputText("Update check: %s\n\n", "更新检查：%s\n\n"), status)
	if err := upgrade.WriteCheckSummary(&out, r.CLI); err != nil {
		return err
	}
	fmt.Fprintln(&out, outputText("\nExtensions", "\n扩展"))
	switch merged.Status {
	case "complete":
		if len(merged.Plugins) == 0 {
			fmt.Fprintln(&out, outputText("  No extensions installed.", "  未安装扩展。"))
		}
	case "cached":
		fmt.Fprintln(&out, outputText("  Using verified cache; remote refresh failed.", "  远端刷新失败，使用已验证的缓存结果。"))
	case "partial":
		fmt.Fprintln(&out, outputText("  Incomplete; some extension checks failed.", "  未完成，部分扩展检查失败。"))
	default:
		fmt.Fprintln(&out, outputText("  Extension update check failed.", "  扩展更新检查失败。"))
	}
	for _, p := range merged.Plugins {
		name := p.Name
		if name == "" {
			name = "-"
		}
		if label := versionKindLabel(p.VersionKind); label != "" {
			name += " [" + label + "]"
		}
		fmt.Fprintf(&out, "  %s\n", name)
		fmt.Fprintf(&out, outputText("    Current version: %s; latest version: %s\n", "    当前版本：%s；最新版本：%s\n"), dash(p.Current), dash(p.Latest))
		fmt.Fprintf(&out, outputText("    Status: %s\n", "    状态：%s\n"), statusText(p))
		if p.InstalledMinCliVersion != "" {
			fmt.Fprintf(&out, outputText("    Installed extension requires CLI >= %s\n", "    已安装扩展要求 CLI >= %s\n"), p.InstalledMinCliVersion)
		}
		if p.MinCliVersion != "" {
			fmt.Fprintf(&out, outputText("    Latest extension requires CLI >= %s\n", "    最新扩展要求 CLI >= %s\n"), p.MinCliVersion)
		}
		if p.RequiresCLIUpgrade {
			fmt.Fprintln(&out, outputText("    Upgrade the CLI first: aliyun upgrade", "    请先升级 CLI：aliyun upgrade"))
		}
		if p.UpdateAvailable && p.Command != "" {
			fmt.Fprintf(&out, outputText("    Upgrade command: %s\n", "    升级命令：%s\n"), p.Command)
		}
	}
	_, err = io.WriteString(ctx.Stdout(), out.String())
	return err
}

// mergeExtensionReport folds both extension kinds into one plugin report so
// text and JSON output never expose two parallel result sets. Not-installed
// extensions are omitted; everything that exists locally, including entries
// whose check could not run, stays visible.
func mergeExtensionReport(plugins plugin.UpdateReport, ext ExtensionReport, checkedAt time.Time) plugin.UpdateReport {
	merged := plugins
	merged.Plugins = append([]plugin.UpdateResult(nil), plugins.Plugins...)
	for i := range merged.Plugins {
		if merged.Plugins[i].VersionKind == "" {
			merged.Plugins[i].VersionKind = extension.VersionKindSemver
		}
		if merged.Plugins[i].Command != "" {
			// Rebuild the guidance from the entry name so a cache written before
			// the unified command existed cannot show `aliyun plugin update`.
			merged.Plugins[i].Command = plugin.ExtensionUpdateCommand(merged.Plugins[i].Name)
		}
	}
	for _, e := range ext.Extensions {
		if e.Status == "not_installed" {
			continue
		}
		merged.Plugins = append(merged.Plugins, plugin.UpdateResult{
			Name:            e.Name,
			Type:            plugin.PluginTypeExternal,
			Current:         e.Installed,
			Latest:          e.Latest,
			Status:          e.Status,
			Command:         e.Command,
			VersionKind:     e.VersionKind,
			Owner:           e.Owner,
			Error:           e.Error,
			UpdateAvailable: e.Status == "update_available",
		})
	}
	sort.SliceStable(merged.Plugins, func(i, j int) bool { return merged.Plugins[i].Name < merged.Plugins[j].Name })
	if merged.Plugins == nil {
		merged.Plugins = []plugin.UpdateResult{}
	}
	if !checkedAt.IsZero() {
		merged.CheckedAt = checkedAt
	}
	merged.Status = mergeReportStatus(plugins.Status, ext.Status)
	return merged
}

// mergeReportStatus keeps the meaning of the plugin report status while
// folding in the extension outcomes.
func mergeReportStatus(pluginsStatus, extensionsStatus string) string {
	switch {
	case pluginsStatus == "cached":
		return "cached"
	case pluginsStatus == "partial" || extensionsStatus == "partial":
		return "partial"
	case pluginsStatus == "failed":
		return "failed"
	default:
		return "complete"
	}
}

// versionKindLabel describes non-semantic versions; a semantic version needs
// no label.
func versionKindLabel(kind string) string {
	kind = strings.TrimSpace(kind)
	if kind == "" || kind == extension.VersionKindSemver {
		return ""
	}
	return kind
}

func statusText(p plugin.UpdateResult) string {
	switch p.Status {
	case "update_available":
		return outputText("Update available", "有可用更新")
	case "up_to_date":
		return outputText("Up to date", "已是最新版本")
	case "not_in_source":
		return outputText("Not found in the configured source", "当前插件源未收录")
	case "no_stable_release":
		return outputText("No stable release", "暂无稳定版本")
	case "unknown_version":
		return outputText("Cannot confirm version", "无法确认版本")
	case "unsupported_platform":
		return outputText("Latest release does not support this platform", "最新版本不支持当前平台")
	case "check_failed":
		if p.Error == "" {
			return outputText("Check failed", "检查失败")
		}
		return outputText("Check failed: ", "检查失败：") + p.Error
	case "external":
		return outputText("Installed outside the CLI; skipped", "由外部管理，已跳过")
	case "disabled":
		return outputText("Check disabled", "检查已关闭")
	case "pending":
		return outputText("Check did not finish", "检查未完成")
	default:
		return outputText("Unknown", "未知")
	}
}

func dash(value string) string {
	if value == "" {
		return "-"
	}
	return value
}
