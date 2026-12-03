// Package updatecheck schedules cache-only failure notices and read-only checks.
package updatecheck

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/cli/plugin"
	"github.com/aliyun/aliyun-cli/v3/cli/trust"
	"github.com/aliyun/aliyun-cli/v3/cli/upgrade"
	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
	"github.com/aliyun/aliyun-cli/v3/internal/background"
	"github.com/aliyun/aliyun-cli/v3/internal/localstate"
	sysmock "github.com/aliyun/aliyun-cli/v3/sysconfig/mock"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/updatenotifier"
	cloudendpoint "github.com/aliyun/aliyun-openapi-runtime/endpoint"
)

const (
	WorkerCommand  = "__update-check"
	checkInterval  = 24 * time.Hour
	remindInterval = 72 * time.Hour
	resultLifetime = 7 * 24 * time.Hour
	launchLease    = time.Minute
	checkTimeout   = 30 * time.Second
	// reminderReservationTTL is how long a cross-process reminder reservation
	// suppresses duplicates before it is treated as abandoned.
	reminderReservationTTL = 2 * time.Minute
)

// localVersionTimeout bounds one local install-state query: the ossutil probe
// runs a subprocess, and a hung binary must not hold the check or the notice
// rendering path.
var localVersionTimeout = 5 * time.Second

type Report struct {
	SchemaVersion int                  `json:"schema_version"`
	Status        string               `json:"status"`
	CheckedAt     time.Time            `json:"checked_at"`
	CLI           upgrade.UpdateResult `json:"cli"`
	Plugins       plugin.UpdateReport  `json:"plugins"`
	// Extensions stays internal: reports merge both extension kinds into
	// Plugins.Plugins and never expose a separate top-level list.
	Extensions ExtensionReport `json:"-"`
}

// ExtensionStatus is the cached outcome for one host-managed cliext extension.
type ExtensionStatus struct {
	Name      string `json:"name"`
	Owner     string `json:"owner,omitempty"`
	Status    string `json:"status"`
	Installed string `json:"installed,omitempty"`
	Latest    string `json:"latest,omitempty"`
	// VersionKind declares how Installed and Latest are compared, e.g. a
	// semantic version, a version with a commit suffix, or a build fingerprint.
	VersionKind string `json:"version_kind"`
	Command     string `json:"command,omitempty"`
	Error       string `json:"error,omitempty"`
	// StateKey is the cheap local/source fingerprint captured with the result.
	StateKey string `json:"state_key,omitempty"`
}

// ExtensionReport groups the extension results of one update check.
type ExtensionReport struct {
	Status     string            `json:"status"`
	Extensions []ExtensionStatus `json:"extensions,omitempty"`
}

type cache struct {
	AttemptAt     time.Time             `json:"attempt_at"`
	LaunchAt      time.Time             `json:"launch_at"`
	CLI           *upgrade.UpdateResult `json:"cli,omitempty"`
	CLIValidUntil time.Time             `json:"cli_valid_until"`
	Plugins       *plugin.UpdateReport  `json:"plugins,omitempty"`
	PluginProof   trust.CacheProof      `json:"plugin_proof"`
	// PluginScopeKey identifies the plugin configuration that produced Plugins.
	// CLI and extension results are independent of the plugin configuration.
	PluginScopeKey      string           `json:"plugin_scope_key,omitempty"`
	Extensions          *ExtensionReport `json:"extensions,omitempty"`
	ExtensionValidUntil time.Time        `json:"extension_valid_until"`
}

// reminderReservation records a notice that one process is about to render so
// concurrent processes sharing the cache do not render the same reminder. The
// token identifies the owner: a late callback from an expired reservation must
// not release or commit a reservation that a newer process holds.
type reminderReservation struct {
	Token     string    `json:"token,omitempty"`
	At        time.Time `json:"at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// reservationToken returns a value unique to one reservation attempt.
func reservationToken() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

type Service struct {
	ConfigDir  string
	Scope      plugin.UpdateScope
	Suffix     string
	Now        func() time.Time
	CLI        func(context.Context, string) (upgrade.UpdateResult, error)
	Plugins    func(context.Context, string, plugin.UpdateScope) (plugin.UpdateReport, error)
	Extensions []extension.Spec
	Spawn      func(string, []string, []string) error

	remindMu sync.Mutex
}

func New(dir string) (*Service, error) {
	if err := cloudendpoint.Validate(); err != nil {
		return nil, fmt.Errorf("invalid endpoint suffix setting")
	}
	scope, err := plugin.ResolveUpdateScope(dir)
	if err != nil {
		return nil, err
	}
	return &Service{ConfigDir: dir, Scope: scope, Suffix: strings.TrimSpace(os.Getenv(cloudendpoint.EnvSuffix)), Now: time.Now, CLI: upgrade.CheckUpdate, Plugins: plugin.CheckUpdates, Spawn: background.Start}, nil
}

// key selects the cache file set. Plugin configuration is deliberately not
// part of it: CLI and extension results and the reminder history stay valid
// when the plugin source or directory changes.
func (s *Service) key() string {
	body, _ := json.Marshal([]string{s.Suffix})
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:16])
}

// scopeKey identifies the plugin configuration whose results are cached in
// Plugins. A mismatch only invalidates the plugin section.
func (s *Service) scopeKey() string {
	body, _ := json.Marshal([]string{s.Scope.Root, s.Scope.SourceBase, s.Scope.Site})
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:16])
}
func (s *Service) dir() string            { return filepath.Join(s.ConfigDir, "update-notifier-cache") }
func (s *Service) path(ext string) string { return filepath.Join(s.dir(), s.key()+ext) }

func readJSON(path string, value any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (2<<20)+1))
	if err != nil {
		return err
	}
	if len(data) > 2<<20 {
		return fmt.Errorf("update state too large")
	}
	return json.Unmarshal(data, value)
}
func writeJSON(path string, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return localstate.Write(path, body)
}

// Check is explicit when force=true. Automatic callers must honor the interval.
func (s *Service) Check(ctx context.Context, force bool) (Report, error) {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	r := Report{SchemaVersion: 1, Status: "failed", CheckedAt: s.Now().UTC()}
	if err := os.MkdirAll(s.dir(), 0700); err != nil {
		return r, fmt.Errorf("update cache is not writable")
	}
	// Only the worker/explicit query waits. The invoking business process uses
	// a nonblocking scheduling attempt and never waits for this lock.
	unlock, err := localstate.Lock(ctx, s.path(".check.lock"))
	if err != nil {
		return r, err
	}
	defer unlock()
	var state cache
	if err := readJSON(s.path(".json"), &state); err != nil {
		state = cache{}
	}
	if !force && !due(s.Now(), state.AttemptAt, checkInterval) {
		return r, nil
	}
	state.AttemptAt = s.Now().UTC()
	if err := writeJSON(s.path(".json"), state); err != nil {
		return r, fmt.Errorf("update cache cannot be saved")
	}
	var cliErr, pluginErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); r.CLI, cliErr = s.CLI(ctx, cli.GetVersion()) }()
	go func() { defer wg.Done(); r.Plugins, pluginErr = s.Plugins(ctx, s.ConfigDir, s.Scope) }()
	var extErr error
	wg.Add(1)
	go func() { defer wg.Done(); r.Extensions, extErr = s.checkExtensions(ctx) }()
	wg.Wait()
	if cliErr == nil {
		state.CLI, state.CLIValidUntil = &r.CLI, s.Now().Add(resultLifetime)
	}
	if pluginErr == nil || r.Plugins.Status == "cached" {
		state.Plugins, state.PluginProof = &r.Plugins, r.Plugins.Proof
		state.PluginScopeKey = s.scopeKey()
	}
	if len(s.Extensions) > 0 {
		state.Extensions, state.ExtensionValidUntil = &r.Extensions, s.Now().Add(resultLifetime)
	}
	if err := writeJSON(s.path(".json"), state); err != nil {
		return r, fmt.Errorf("update cache cannot be saved")
	}
	r.Status = "complete"
	if cliErr != nil || pluginErr != nil || extErr != nil {
		r.Status = "partial"
		return r, errors.Join(cliErr, pluginErr, extErr)
	}
	return r, nil
}

// checkExtensions resolves the published version of every installed,
// host-managed, check-enabled extension. It never installs or upgrades
// anything, so it is safe to run from the background worker.
func (s *Service) checkExtensions(ctx context.Context) (ExtensionReport, error) {
	report := ExtensionReport{Status: "skipped"}
	if len(s.Extensions) == 0 {
		return report, nil
	}
	results := make([]ExtensionStatus, 0, len(s.Extensions))
	var eligible []extension.Spec
	eligibleByName := make(map[string]extension.Spec, len(s.Extensions))
	samples := make(map[string]localSnapshot, len(s.Extensions))
	var errs []error
	for _, spec := range s.Extensions {
		entry := ExtensionStatus{Name: spec.Name, Owner: spec.OwnerName(), VersionKind: spec.VersionKindLabel(), Command: spec.Command}
		if spec.Enabled != nil && !spec.Enabled() {
			entry.Status = "disabled"
			results = append(results, entry)
			continue
		}
		sample, localErr := sampleInstalledState(ctx, spec)
		entry.Installed = sample.version
		switch {
		case localErr != nil:
			entry.Status = "check_failed"
			entry.Error = redactErrorText(localErr.Error())
			errs = append(errs, fmt.Errorf("%s: %w", spec.Name, redactError(localErr)))
		case !sample.available:
			entry.Status = "not_installed"
		case !sample.managed:
			entry.Status = "external"
		default:
			entry.Status = "pending"
			eligible = append(eligible, spec)
			eligibleByName[spec.Name] = spec
			samples[spec.Name] = sample
		}
		results = append(results, entry)
	}
	// The published-version callbacks own their HTTP clients, so a stalled
	// endpoint must not hold the caller: collect results only until the check
	// context expires and report the unfinished extensions as failed. Callbacks
	// still running afterwards write into the buffered channel and exit.
	completed := make(chan extensionResult, len(eligible))
	var mu sync.Mutex
	apply := func(res extensionResult) {
		spec := eligibleByName[res.name]
		entry, applyErr := classifyExtension(ctx, spec, samples[res.name], res)
		mu.Lock()
		defer mu.Unlock()
		if applyErr != nil {
			errs = append(errs, applyErr)
		}
		for i := range results {
			if results[i].Name == entry.Name {
				results[i] = entry
				break
			}
		}
	}
	for _, spec := range eligible {
		spec := spec
		go func() {
			latest, err := spec.Latest(ctx)
			completed <- extensionResult{name: spec.Name, latest: latest, err: err}
		}()
	}
	pending := make(map[string]bool, len(eligible))
	for _, spec := range eligible {
		pending[spec.Name] = true
	}
	for len(pending) > 0 {
		select {
		case res := <-completed:
			delete(pending, res.name)
			apply(res)
		case <-ctx.Done():
			for name := range pending {
				apply(extensionResult{name: name, err: fmt.Errorf("update check canceled: %w", ctx.Err())})
			}
			clear(pending)
		}
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].Name < results[j].Name })
	report.Status = "complete"
	report.Extensions = results
	if len(errs) > 0 {
		report.Status = "partial"
	}
	return report, errors.Join(errs...)
}

// extensionResult is one published-version lookup outcome collected from a
// Latest callback.
type extensionResult struct {
	name   string
	latest string
	err    error
}

// localSnapshot is a locally installed version together with the state
// fingerprint captured in the same window.
type localSnapshot struct {
	version   string
	managed   bool
	available bool
	stateKey  string
}

// specStateKey returns the spec's cheap state fingerprint. Specs without one
// are treated as unchanged.
func specStateKey(spec extension.Spec) string {
	if spec.StateKey == nil {
		return ""
	}
	return spec.StateKey()
}

// sampleInstalledState captures the installed version and the state
// fingerprint in one stable window. Sampling them at different moments could
// cache an old version next to a new fingerprint, which keeps recommending an
// update that is already installed.
func sampleInstalledState(ctx context.Context, spec extension.Spec) (localSnapshot, error) {
	for attempt := 0; attempt < 2; attempt++ {
		before := specStateKey(spec)
		version, managed, available, err := installedState(ctx, spec)
		if err != nil {
			return localSnapshot{managed: managed, available: available}, err
		}
		if specStateKey(spec) == before {
			return localSnapshot{version: version, managed: managed, available: available, stateKey: before}, nil
		}
	}
	return localSnapshot{}, fmt.Errorf("local install state kept changing during the check")
}

// classifyExtension turns one published-version outcome into a cache entry.
// Because the published version is fetched after the local sample, the state
// is re-verified here: the pair is only published when the fingerprint still
// matches the sampled one, otherwise the local state is sampled again.
func classifyExtension(ctx context.Context, spec extension.Spec, sample localSnapshot, res extensionResult) (ExtensionStatus, error) {
	entry := ExtensionStatus{Name: res.name, Owner: spec.OwnerName(), VersionKind: spec.VersionKindLabel(), Command: spec.Command, Installed: sample.version, StateKey: sample.stateKey}
	if res.err != nil {
		entry.Status = "check_failed"
		entry.Error = redactErrorText(res.err.Error())
		return entry, fmt.Errorf("%s: %w", res.name, redactError(res.err))
	}
	entry.Latest = strings.TrimSpace(res.latest)
	if entry.Latest == "" {
		entry.Status = "unknown_version"
		return entry, nil
	}
	if specStateKey(spec) != sample.stateKey {
		refreshed, err := sampleInstalledState(ctx, spec)
		switch {
		case err != nil:
			entry.Status = "check_failed"
			entry.Error = redactErrorText(err.Error())
			return entry, fmt.Errorf("%s: %w", res.name, redactError(err))
		case !refreshed.available:
			entry.Status = "not_installed"
			entry.Installed = ""
			entry.Latest = ""
			return entry, nil
		case !refreshed.managed:
			entry.Status = "external"
			entry.Installed = ""
			entry.Latest = ""
			return entry, nil
		}
		entry.Installed = refreshed.version
		entry.StateKey = refreshed.stateKey
	}
	cmp, comparable := spec.CompareVersions(entry.Installed, entry.Latest)
	switch {
	case !comparable:
		// A missing or unparseable local/remote version cannot be ordered, so
		// it must never be reported as up to date.
		entry.Status = "unknown_version"
	case cmp < 0:
		entry.Status = "update_available"
	default:
		entry.Status = "up_to_date"
	}
	return entry, nil
}

func due(now, last time.Time, interval time.Duration) bool {
	return last.IsZero() || last.After(now.Add(5*time.Minute)) || !now.Before(last.Add(interval))
}

func Skip(args []string) bool {
	switch sysmock.FirstCommandToken(args) {
	case "upgrade", "extension", "plugin", "configure", "mock", "auto-completion", "mcp", "mcp-proxy", WorkerCommand, "__telemetry-upload":
		return true
	}
	return os.Getenv("GENERATE_METADATA") == "YES" || os.Getenv("COMP_LINE") != "" || os.Getenv("_ARGCOMPLETE") != ""
}

// Begin binds a cache snapshot without adding any successful-command output.
func Begin(dir string, ctx *cli.Context, args []string, specs []extension.Spec) {
	defer func() { _ = recover() }()
	if Skip(args) || !updatenotifier.Enabled(dir) || ctx.Completion() != nil {
		return
	}
	s, err := New(dir)
	if err != nil {
		return
	}
	s.Extensions = specs
	if owner, ok := extensionOwner(args, specs); ok {
		ctx.SetUpdateOwner("cliext", owner)
	}
	var snapshot cache
	if err := readJSON(s.path(".json"), &snapshot); err != nil {
		snapshot = cache{}
	}
	ctx.SetUpdateNoticeProvider(s.provider(ctx, snapshot))
	// A Go test executable is not a CLI worker; never recursively launch it.
	if testing.Testing() {
		return
	}
	s.schedule()
}

// extensionOwner reports the extension command that owns this invocation so a
// failing command can surface that extension's cached update notice.
func extensionOwner(args []string, specs []extension.Spec) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	first := sysmock.FirstCommandToken(args)
	for _, spec := range specs {
		if spec.OwnerName() == first {
			return first, true
		}
	}
	return "", false
}

func (s *Service) schedule() {
	if err := os.MkdirAll(s.dir(), 0700); err != nil {
		return
	}
	unlock, err := localstate.Lock(nil, s.path(".check.lock"))
	if err != nil {
		return
	}
	defer unlock()
	var state cache
	_ = readJSON(s.path(".json"), &state)
	if !due(s.Now(), state.AttemptAt, checkInterval) || !due(s.Now(), state.LaunchAt, launchLease) {
		return
	}
	state.LaunchAt = s.Now().UTC()
	if writeJSON(s.path(".json"), state) != nil {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	_ = s.Spawn(exe, []string{WorkerCommand, "--config-dir", s.ConfigDir, "--scope", s.key()}, os.Environ())
}

func RunWorker(args []string, specs []extension.Spec) int {
	// Errors are deliberately silent; the invoking business command already ran.
	dir, expected := "", ""
	if len(args) != 4 || args[0] != "--config-dir" || args[2] != "--scope" {
		return 0
	}
	dir, expected = args[1], args[3]
	if !filepath.IsAbs(dir) || !updatenotifier.Enabled(dir) {
		return 0
	}
	s, err := New(dir)
	if err != nil || s.key() != expected {
		return 0
	}
	s.Extensions = specs
	_, _ = s.Check(context.Background(), false)
	return 0
}

func RunCheck(dir string, ctx *cli.Context, specs []extension.Spec) error {
	s, err := New(dir)
	if err != nil {
		return err
	}
	s.Extensions = specs
	return s.runCheck(ctx)
}

func (s *Service) runCheck(ctx *cli.Context) error {
	r, checkErr := s.Check(context.Background(), true)
	if err := writeCheckReport(ctx, r); err != nil {
		return err
	}
	return checkErr
}

// compareVersions orders two version strings. comparable is false when either
// side is missing or not a valid version, because such a pair cannot be
// classified as newer or up to date.
func compareVersions(current, target string) (cmp int, comparable bool) {
	return extension.SemverCompare(current, target)
}

func newer(current, target string) bool {
	cmp, comparable := compareVersions(current, target)
	return comparable && cmp < 0
}

func (s *Service) provider(ctx *cli.Context, snapshot cache) func() ([]cli.UpdateNotice, func(bool)) {
	used := false
	return func() ([]cli.UpdateNotice, func(bool)) {
		noop := func(bool) {}
		if used || !updatenotifier.Enabled(s.ConfigDir) {
			return nil, noop
		}
		used = true
		kind, owner := ctx.UpdateOwner()
		if kind == "passthrough" {
			return nil, noop
		}
		currentScope, err := New(s.ConfigDir)
		if err != nil || currentScope.key() != s.key() {
			return nil, noop
		}
		now := s.Now()
		var candidates []cli.UpdateNotice
		if r := snapshot.CLI; r != nil && r.Status != "development_build" && now.Before(snapshot.CLIValidUntil) && newer(cli.GetVersion(), r.Target) {
			candidates = append(candidates, cli.UpdateNotice{Component: "aliyun", Current: cli.GetVersion(), Latest: r.Target, Severity: "update", Command: "aliyun upgrade", Message: fmt.Sprintf("Alibaba Cloud CLI: %s → %s. Run aliyun upgrade.", cli.GetVersion(), r.Target)})
		}
		if snapshot.Plugins != nil && snapshot.PluginProof.Valid(now) && snapshot.PluginScopeKey == s.scopeKey() && owner != "" {
			local, err := plugin.ReadInstalled(s.Scope.Root)
			if err == nil {
				for _, p := range snapshot.Plugins.Plugins {
					installed, ok := local.Plugins[p.Name]
					if !ok || p.Name != owner || !newer(installed.Version, p.Latest) || (p.Status != "update_available" && p.Status != "up_to_date") {
						continue
					}
					command := plugin.ExtensionUpdateCommand(p.Name)
					message := fmt.Sprintf("Extension %s: %s → %s. Run %s.", p.Name, installed.Version, p.Latest, command)
					if newer(cli.GetVersion(), strings.TrimSpace(p.MinCliVersion)) || newer(cli.GetVersion(), strings.TrimSpace(installed.MinCliVersion)) {
						message += " Upgrade the CLI first (aliyun upgrade)."
					}
					candidates = append(candidates, cli.UpdateNotice{Component: p.Name, Current: installed.Version, Latest: p.Latest, Severity: "update", Command: command, Message: message})
				}
			}
		}
		if kind == "cliext" && owner != "" && snapshot.Extensions != nil && now.Before(snapshot.ExtensionValidUntil) {
			for _, e := range snapshot.Extensions.Extensions {
				if e.Owner != owner && e.Name != owner {
					continue
				}
				if e.Status != "update_available" {
					continue
				}
				current, ok := s.currentExtensionVersion(owner, e)
				if !ok {
					continue
				}
				if cmp, comparable := s.extensionCompare(e.Name, current, e.Latest); !comparable || cmp >= 0 {
					continue
				}
				command := e.Command
				if command == "" {
					command = "aliyun extension update --name " + e.Name
				}
				candidates = append(candidates, cli.UpdateNotice{Component: e.Name, Current: current, Latest: e.Latest, Severity: "update", Command: command, Message: fmt.Sprintf("Extension %s: %s → %s. Run %s.", e.Name, current, e.Latest, command)})
			}
		}
		s.remindMu.Lock()
		unlock, err := localstate.Lock(nil, s.path(".reminders.lock"))
		if err != nil {
			s.remindMu.Unlock()
			return nil, noop
		}
		history := map[string]time.Time{}
		historyErr := readJSON(s.path(".reminders.json"), &history)
		pending := map[string]reminderReservation{}
		pendingErr := readJSON(s.path(".reminders.pending.json"), &pending)
		readable := (historyErr == nil || os.IsNotExist(historyErr)) && (pendingErr == nil || os.IsNotExist(pendingErr))
		var notices []cli.UpdateNotice
		type reminderClaim struct {
			key   string
			token string
		}
		var claims []reminderClaim
		if readable {
			if history == nil {
				history = map[string]time.Time{}
			}
			if pending == nil {
				pending = map[string]reminderReservation{}
			}
			for key, r := range pending {
				if !now.Before(r.ExpiresAt) {
					delete(pending, key)
				}
			}
			for _, n := range candidates {
				key := n.Component + ":" + n.Latest + ":" + n.Severity
				if !due(now, history[key], remindInterval) {
					continue
				}
				if _, taken := pending[key]; taken {
					// Another process is already rendering this reminder.
					continue
				}
				notices = append(notices, n)
				claims = append(claims, reminderClaim{key: key, token: reservationToken()})
			}
			if len(claims) > 0 {
				for _, c := range claims {
					pending[c.key] = reminderReservation{Token: c.token, At: now, ExpiresAt: now.Add(reminderReservationTTL)}
				}
				if err := writeJSON(s.path(".reminders.pending.json"), pending); err != nil {
					// Without a reservation two processes could duplicate the
					// notice, so fail closed instead of rendering.
					unlock()
					s.remindMu.Unlock()
					return nil, noop
				}
			}
		}
		unlock()
		s.remindMu.Unlock()
		if !readable {
			return nil, noop
		}
		var once sync.Once
		return notices, func(rendered bool) {
			once.Do(func() {
				if len(notices) == 0 {
					return
				}
				s.remindMu.Lock()
				defer s.remindMu.Unlock()
				unlock, err := localstate.Lock(nil, s.path(".reminders.lock"))
				if err != nil {
					return
				}
				defer unlock()
				history := map[string]time.Time{}
				if err := readJSON(s.path(".reminders.json"), &history); err != nil && !os.IsNotExist(err) {
					return
				}
				if history == nil {
					history = map[string]time.Time{}
				}
				pending := map[string]reminderReservation{}
				if err := readJSON(s.path(".reminders.pending.json"), &pending); err != nil && !os.IsNotExist(err) {
					return
				}
				if pending == nil {
					pending = map[string]reminderReservation{}
				}
				// Release only the reservations this process still owns: a
				// callback that arrives after its reservation expired and
				// another process took over must not delete the new one.
				// History is committed whenever the notice was rendered, even
				// if the reservation was lost meanwhile, so the same reminder
				// is still throttled.
				released := false
				for _, c := range claims {
					r, ok := pending[c.key]
					if !ok || r.Token != c.token {
						continue
					}
					delete(pending, c.key)
					released = true
				}
				if rendered {
					for _, c := range claims {
						history[c.key] = now
					}
					if err := writeJSON(s.path(".reminders.json"), history); err != nil {
						return
					}
				}
				if released {
					_ = writeJSON(s.path(".reminders.pending.json"), pending)
				}
			})
		}
	}
}

// currentExtensionVersion re-reads the local install state before a cached
// notice is shown. The cache may predate an explicit upgrade, a disabled
// check, or an EXEC_PATH switch, and the failure path must stay offline.
func (s *Service) currentExtensionVersion(owner string, cached ExtensionStatus) (string, bool) {
	for _, spec := range s.Extensions {
		if spec.Name != cached.Name || (spec.OwnerName() != owner && spec.Name != owner) {
			continue
		}
		if spec.Enabled != nil && !spec.Enabled() {
			return "", false
		}
		if spec.StateKey != nil {
			// The cached result is only valid for the state it was captured
			// in: an upgrade, uninstall, EXEC_PATH switch, version pin or
			// registry change must discard it. Comparing the cheap fingerprint
			// keeps this path free of version subprocesses.
			if cached.StateKey == "" || spec.StateKey() != cached.StateKey {
				return "", false
			}
			return cached.Installed, true
		}
		if spec.Installed == nil {
			return cached.Installed, true
		}
		ctx, cancel := context.WithTimeout(context.Background(), localVersionTimeout)
		defer cancel()
		version, managed, available, err := installedState(ctx, spec)
		if err != nil || !available || !managed {
			return "", false
		}
		return version, true
	}
	return cached.Installed, true
}

// installedState runs a spec's local install-state callback under a bound. The
// callback receives ctx, so a probe that runs a binary kills it through
// exec.CommandContext when the check is canceled; the wait is additionally
// bounded here so a non-cooperative callback cannot block the caller.
func installedState(ctx context.Context, spec extension.Spec) (version string, managed, available bool, err error) {
	if spec.Installed == nil {
		return "", true, false, nil
	}
	type localState struct {
		version   string
		managed   bool
		available bool
	}
	done := make(chan localState, 1)
	go func() {
		version, managed, available := spec.Installed(ctx)
		done <- localState{version: version, managed: managed, available: available}
	}()
	timer := time.NewTimer(localVersionTimeout)
	defer timer.Stop()
	select {
	case state := <-done:
		return state.version, state.managed, state.available, nil
	case <-ctx.Done():
		return "", true, false, fmt.Errorf("local version query canceled: %w", ctx.Err())
	case <-timer.C:
		return "", true, false, fmt.Errorf("local version query timed out after %s", localVersionTimeout)
	}
}

// extensionCompare applies the extension's configured comparison strategy.
// Unknown extensions fall back to semantic-version ordering.
func (s *Service) extensionCompare(name, current, latest string) (int, bool) {
	for _, spec := range s.Extensions {
		if spec.Name == name {
			return spec.CompareVersions(current, latest)
		}
	}
	return extension.SemverCompare(current, latest)
}

// InvalidateExtension drops the cached entry of an explicitly updated
// extension so a later failure path cannot recommend the installed version
// again. It is best effort and never performs network I/O.
func InvalidateExtension(dir, name string) {
	s, err := New(dir)
	if err != nil {
		return
	}
	if err := os.MkdirAll(s.dir(), 0700); err != nil {
		return
	}
	unlock, err := localstate.Lock(nil, s.path(".check.lock"))
	if err != nil {
		return
	}
	defer unlock()
	var state cache
	if err := readJSON(s.path(".json"), &state); err != nil || state.Extensions == nil {
		return
	}
	kept := make([]ExtensionStatus, 0, len(state.Extensions.Extensions))
	for _, e := range state.Extensions.Extensions {
		if e.Name == name || e.Owner == name {
			continue
		}
		kept = append(kept, e)
	}
	if len(kept) == len(state.Extensions.Extensions) {
		return
	}
	state.Extensions.Extensions = kept
	_ = writeJSON(s.path(".json"), state)
}
