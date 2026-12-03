package cliext

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/cli/plugin"
	"github.com/aliyun/aliyun-cli/v3/cliext/acrutil"
	"github.com/aliyun/aliyun-cli/v3/cliext/acrutil/diagnosis"
	"github.com/aliyun/aliyun-cli/v3/cliext/acrutil/skill"
	"github.com/aliyun/aliyun-cli/v3/cliext/agentbay"
	"github.com/aliyun/aliyun-cli/v3/cliext/appmanagerutil"
	"github.com/aliyun/aliyun-cli/v3/cliext/bl"
	"github.com/aliyun/aliyun-cli/v3/cliext/cms2"
	"github.com/aliyun/aliyun-cli/v3/cliext/computenestutil"
	"github.com/aliyun/aliyun-cli/v3/cliext/dgate"
	"github.com/aliyun/aliyun-cli/v3/cliext/ecctl"
	"github.com/aliyun/aliyun-cli/v3/cliext/esacli"
	"github.com/aliyun/aliyun-cli/v3/cliext/flowcli"
	"github.com/aliyun/aliyun-cli/v3/cliext/iact3"
	"github.com/aliyun/aliyun-cli/v3/cliext/kmscli"
	"github.com/aliyun/aliyun-cli/v3/cliext/lindormcli"
	"github.com/aliyun/aliyun-cli/v3/cliext/maxc"
	"github.com/aliyun/aliyun-cli/v3/cliext/mseutil"
	"github.com/aliyun/aliyun-cli/v3/cliext/ossutil"
	"github.com/aliyun/aliyun-cli/v3/cliext/otsutil"
	"github.com/aliyun/aliyun-cli/v3/cliext/rostran"
	"github.com/aliyun/aliyun-cli/v3/cliext/saectl"
	"github.com/aliyun/aliyun-cli/v3/cliext/sparksubmit"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/aliyun/aliyun-cli/v3/i18n"
	"github.com/aliyun/aliyun-cli/v3/internal/updatecheck"
)

// updateTargets maps an extension command (the <name> in `aliyun <name>`) to
// its explicit update implementation. codeup-cli is intentionally absent: it
// has no managed download/version-check path (see knownWithoutUpdate).
var updateTargets = map[string]func(*cli.Context) error{
	"acrutil":         acrutil.Upgrade,
	"agentbay":        agentbay.Upgrade,
	"appmanager":      appmanagerutil.Upgrade,
	"bl":              bl.Upgrade,
	"cms2":            cms2.Upgrade,
	"computenest-cli": computenestutil.Upgrade,
	"dgate":           dgate.Upgrade,
	"ecctl":           ecctl.Upgrade,
	"esa-cli":         esacli.Upgrade,
	"flow-cli":        flowcli.Upgrade,
	"iact3":           iact3.Upgrade,
	"kmscli":          kmscli.Upgrade,
	"lindorm":         lindormcli.Upgrade,
	"maxc":            maxc.Upgrade,
	"mseutil":         mseutil.Upgrade,
	"ossutil":         ossutil.Upgrade,
	"otsutil":         otsutil.Upgrade,
	"rostran":         rostran.Upgrade,
	"saectl":          saectl.Upgrade,
	"spark-submit":    sparksubmit.Upgrade,
}

// knownWithoutUpdate lists extensions that ship with the CLI but have no
// managed update path. They must not be reported as unknown; users are pointed
// at the maintainers instead of a silent install of an unrelated name.
var knownWithoutUpdate = map[string]bool{
	"codeup-cli": true,
}

// componentTarget updates a single managed binary of an extension that owns
// more than one component. Their shared owner command installs every
// component, so the batch update plans per component and never installs a
// sibling the user left out.
type componentTarget struct {
	owner  string
	update func(*cli.Context) error
}

var componentUpdateTargets = map[string]componentTarget{
	"acr-skill":     {owner: "acrutil", update: skill.Upgrade},
	"acr-diagnosis": {owner: "acrutil", update: diagnosis.Upgrade},
}

// The batch update resolves installed versions and remote state through these
// hooks; tests replace them so no network, subprocess or real install runs.
var (
	extensionSpecs     = ExtensionSpecs
	checkPluginUpdates = func(ctx context.Context) (plugin.UpdateReport, error) {
		dir := config.GetConfigPath()
		scope, err := plugin.ResolveUpdateScope(dir)
		if err != nil {
			return plugin.UpdateReport{Status: "failed"}, err
		}
		return plugin.CheckUpdates(ctx, dir, scope)
	}
	upgradePlugin = func(ctx *cli.Context, name string) error {
		mgr, err := plugin.NewManager()
		if err != nil {
			return err
		}
		return mgr.Upgrade(ctx, name, false)
	}
	installedPlugin = func(name string) (string, bool) {
		mgr, err := plugin.NewManager()
		if err != nil {
			return "", false
		}
		local, err := mgr.GetLocalManifest()
		if err != nil {
			return "", false
		}
		resolved, _, ok := plugin.FindInstalledPluginInManifest(local, name)
		if !ok {
			return "", false
		}
		return resolved, true
	}
	invalidateExtension = updatecheck.InvalidateExtension
)

// SupportedUpdateTargets returns the extension names accepted by
// `aliyun extension update --name`, sorted for stable messages.
func SupportedUpdateTargets() []string {
	names := make([]string, 0, len(updateTargets))
	for name := range updateTargets {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// extensionTargetName resolves either an extension command name or one of its
// managed binaries (for example acr-skill) to the name the updater accepts.
func extensionTargetName(name string) (string, bool) {
	if _, ok := updateTargets[name]; ok {
		return name, true
	}
	for _, spec := range extensionSpecs() {
		if spec.Name != name {
			continue
		}
		owner := spec.OwnerName()
		_, ok := updateTargets[owner]
		return owner, ok
	}
	return "", false
}

func runUpdate(ctx *cli.Context, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("--name is required; supported extensions: %s",
			strings.Join(SupportedUpdateTargets(), ", "))
	}
	if target, ok := extensionTargetName(name); ok {
		if err := updateTargets[target](ctx); err != nil {
			return redactedUpdateError{err: err}
		}
		// The shared cache still holds the pre-upgrade version; drop that entry
		// so a later failing command does not recommend the version just
		// installed.
		invalidateExtension(config.GetConfigPath(), name)
		if target != name {
			invalidateExtension(config.GetConfigPath(), target)
		}
		return nil
	}
	if knownWithoutUpdate[name] {
		return fmt.Errorf("%s does not support updates through 'aliyun extension update'; contact the aliyun-cli maintainers for the update method", name)
	}
	// Self-managed plugins are looked up with the same full-name, short-name
	// and alias matching `aliyun plugin update --name` uses.
	if pluginName, ok := installedPlugin(name); ok {
		if err := upgradePlugin(ctx, pluginName); err != nil {
			return err
		}
		invalidateExtension(config.GetConfigPath(), name)
		if pluginName != name {
			invalidateExtension(config.GetConfigPath(), pluginName)
		}
		return nil
	}
	return fmt.Errorf("unknown extension %q; supported extensions: %s",
		name, strings.Join(SupportedUpdateTargets(), ", "))
}

// redactedUpdateError keeps the updater error reachable for errors.Is while
// rendering a message whose download URLs carry no userinfo, query or
// fragment. The host prints the returned error verbatim.
type redactedUpdateError struct{ err error }

func (e redactedUpdateError) Error() string { return updatecheck.RedactErrorText(e.err.Error()) }
func (e redactedUpdateError) Unwrap() error { return e.err }

type updateOutcome struct {
	name   string
	from   string
	to     string
	result string // updated, up_to_date, skipped, failed
	reason string
}

// runUpdateAll updates every installed, CLI-managed, updatable extension and
// self-managed plugin. Missing, externally managed and unsupported targets are
// skipped instead of installed, and one failure does not stop the rest.
func runUpdateAll(ctx *cli.Context) error {
	bg := context.Background()
	var outcomes []updateOutcome
	// handled records the names and owner commands already scheduled so the
	// plugin report below does not upgrade the same target twice.
	handled := make(map[string]bool)

	for _, spec := range extensionSpecs() {
		owner := spec.OwnerName()
		if spec.Installed == nil || spec.Latest == nil {
			continue
		}
		update, ok := updateTargets[owner]
		if !ok {
			continue
		}
		// One command may manage several components (acrutil installs acr-skill
		// and acr-diagnosis). Each has its own installed and latest state, so
		// checking only the first would skip a stale or missing sibling, and
		// updating through the owner command would install that missing one.
		// Plan every component and use its own updater.
		if component, ok := componentUpdateTargets[spec.Name]; ok && component.owner == owner {
			update = component.update
		}
		version, managed, available := spec.Installed(bg)
		if !available {
			continue
		}
		handled[spec.Name] = true
		handled[owner] = true
		if !managed {
			outcomes = append(outcomes, updateOutcome{name: spec.Name, result: "skipped", reason: "installed outside the CLI"})
			continue
		}
		latest, err := spec.Latest(bg)
		if err != nil {
			outcomes = append(outcomes, updateOutcome{name: spec.Name, from: version, result: "failed", reason: err.Error()})
			continue
		}
		cmp, comparable := spec.CompareVersions(version, latest)
		if !comparable {
			outcomes = append(outcomes, updateOutcome{name: spec.Name, from: version, to: latest, result: "skipped", reason: "cannot confirm version"})
			continue
		}
		if cmp >= 0 {
			outcomes = append(outcomes, updateOutcome{name: spec.Name, from: version, result: "up_to_date"})
			continue
		}
		if err := update(ctx); err != nil {
			outcomes = append(outcomes, updateOutcome{name: spec.Name, from: version, to: latest, result: "failed", reason: err.Error()})
			continue
		}
		invalidateExtension(config.GetConfigPath(), owner)
		if owner != spec.Name {
			invalidateExtension(config.GetConfigPath(), spec.Name)
		}
		outcomes = append(outcomes, updateOutcome{name: spec.Name, from: version, to: latest, result: "updated"})
	}

	report, err := checkPluginUpdates(bg)
	if err != nil {
		outcomes = append(outcomes, updateOutcome{name: "plugin index", result: "failed", reason: err.Error()})
	} else {
		for _, p := range report.Plugins {
			if handled[p.Name] {
				continue
			}
			handled[p.Name] = true
			switch {
			case p.RequiresCLIUpgrade:
				required := p.MinCliVersion
				if required == "" {
					required = p.InstalledMinCliVersion
				}
				outcomes = append(outcomes, updateOutcome{name: p.Name, result: "skipped", reason: "requires CLI >= " + required + "; run aliyun upgrade first"})
			case p.Status == "update_available":
				if err := upgradePlugin(ctx, p.Name); err != nil {
					outcomes = append(outcomes, updateOutcome{name: p.Name, from: p.Current, to: p.Latest, result: "failed", reason: err.Error()})
					continue
				}
				outcomes = append(outcomes, updateOutcome{name: p.Name, from: p.Current, to: p.Latest, result: "updated"})
			case p.Status == "up_to_date":
				outcomes = append(outcomes, updateOutcome{name: p.Name, from: p.Current, result: "up_to_date"})
			default:
				outcomes = append(outcomes, updateOutcome{name: p.Name, result: "skipped", reason: pluginSkipReason(p.Status)})
			}
		}
	}

	writeUpdateOutcomes(ctx, outcomes)
	if failed := countOutcomes(outcomes, "failed"); failed > 0 {
		return fmt.Errorf("%d extension update(s) failed", failed)
	}
	return nil
}

func pluginSkipReason(status string) string {
	switch status {
	case "not_in_source":
		return "not found in the configured source"
	case "no_stable_release":
		return "no stable release published"
	case "unknown_version":
		return "cannot confirm version"
	case "unsupported_platform":
		return "latest release does not support this platform"
	default:
		return "no managed update available"
	}
}

func writeUpdateOutcomes(ctx *cli.Context, outcomes []updateOutcome) {
	w := ctx.Stdout()
	if len(outcomes) == 0 {
		fmt.Fprintln(w, "No installed extensions to update.")
		return
	}
	sort.SliceStable(outcomes, func(i, j int) bool { return outcomes[i].name < outcomes[j].name })
	fmt.Fprintln(w, "Extensions:")
	for _, o := range outcomes {
		// Versions and failure reasons can carry a download URL with a
		// credential or a signed query string; only the scheme, host and path
		// may reach the terminal.
		from := updatecheck.RedactErrorText(o.from)
		to := updatecheck.RedactErrorText(o.to)
		reason := updatecheck.RedactErrorText(o.reason)
		switch o.result {
		case "updated":
			fmt.Fprintf(w, "  %s: %s → %s (updated)\n", o.name, dashValue(from), to)
		case "up_to_date":
			fmt.Fprintf(w, "  %s: %s (up to date)\n", o.name, dashValue(from))
		case "skipped":
			fmt.Fprintf(w, "  %s: skipped: %s\n", o.name, reason)
		case "failed":
			fmt.Fprintf(w, "  %s: failed: %s\n", o.name, reason)
		}
	}
	fmt.Fprintf(w, "\nSummary: %d updated, %d up to date, %d skipped, %d failed\n",
		countOutcomes(outcomes, "updated"), countOutcomes(outcomes, "up_to_date"),
		countOutcomes(outcomes, "skipped"), countOutcomes(outcomes, "failed"))
}

func countOutcomes(outcomes []updateOutcome, result string) int {
	count := 0
	for _, o := range outcomes {
		if o.result == result {
			count++
		}
	}
	return count
}

func dashValue(value string) string {
	if value == "" {
		return "-"
	}
	return value
}

// NewExtensionCommand builds `aliyun extension update [--name <extension>]`,
// the explicit replacement for the silent auto-upgrade of cliext extensions.
func NewExtensionCommand() *cli.Command {
	updateCmd := &cli.Command{
		Name:  "update",
		Short: i18n.T("Update installed extensions to their latest published versions", "更新已安装扩展至最新发布版本"),
		Usage: "update [--name <extension>]",
		Run: func(ctx *cli.Context, args []string) error {
			if len(args) > 0 {
				return cli.NewErrorWithTip(
					fmt.Errorf("unexpected argument: %v", args),
					"Use 'aliyun extension update --name <extension>' to update one extension.",
				)
			}
			name := ""
			if v, ok := ctx.Flags().GetValue("name"); ok {
				name = strings.TrimSpace(v)
			}
			if name == "" {
				return runUpdateAll(ctx)
			}
			return runUpdate(ctx, name)
		},
	}
	updateCmd.Flags().Add(&cli.Flag{
		Name:         "name",
		Short:        i18n.T("Extension name, e.g. ossutil", "扩展名称，例如 ossutil"),
		AssignedMode: cli.AssignedOnce,
	})

	cmd := &cli.Command{
		Name:  "extension",
		Short: i18n.T("Manage built-in extensions", "管理内置扩展"),
		Usage: "extension update [--name <extension>]",
	}
	cmd.Run = func(ctx *cli.Context, args []string) error {
		if len(args) > 0 {
			return cli.NewErrorWithTip(
				fmt.Errorf("unknown command: %v", args),
				"Use 'aliyun extension update [--name <extension>]'.",
			)
		}
		fmt.Fprintf(ctx.Stdout(), "%s\n\n", cmdShortText(cmd))
		fmt.Fprintf(ctx.Stdout(), "Usage:\n  %s\n\n", cmd.GetUsageWithParent())
		fmt.Fprintf(ctx.Stdout(), "Commands:\n  %-16s %s\n\n", updateCmd.Name, "Update installed extensions to their latest published versions")
		fmt.Fprintf(ctx.Stdout(), "Supported extensions:\n  %s\n", strings.Join(SupportedUpdateTargets(), ", "))
		return nil
	}
	cmd.AddSubCommand(updateCmd)
	return cmd
}

func cmdShortText(cmd *cli.Command) string {
	if cmd.Short != nil {
		return cmd.Short.Text()
	}
	return cmd.Name
}
