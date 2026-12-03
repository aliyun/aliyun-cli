// Package extension describes the host-managed cliext extensions that the
// shared background update checker inspects.
package extension

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"strings"

	"golang.org/x/mod/semver"
)

// Spec is one extension entry in the background update check. Callbacks must be
// cheap and must never install anything: the checker only resolves versions and
// reports them, while installation stays behind the explicit
// `aliyun extension update --name <name>` command.
type Spec struct {
	// Name identifies the extension in reports and update notices.
	Name string
	// Owner is the root command name used to attribute a failing command to
	// this extension. It defaults to Name.
	Owner string
	// Command is the explicit update command shown in notices.
	Command string
	// Enabled reports whether the periodic check for this extension is on.
	// nil means enabled.
	Enabled func() bool
	// Installed reports the locally installed version. managed is false when
	// the extension is installed and updated outside the CLI (for example via
	// an EXEC_PATH override); available is false when nothing is installed.
	// The context bounds the probe: implementations that run a binary must
	// pass it to exec.CommandContext so a canceled check stops the child
	// process instead of only abandoning the wait.
	Installed func(context.Context) (version string, managed bool, available bool)
	// Latest returns the published version an explicit update would install.
	Latest func(context.Context) (string, error)
	// Compare orders the installed version against the published one.
	// comparable is false when the pair cannot be ordered, in which case
	// callers must report an unknown state instead of "up to date".
	// nil selects semantic-version ordering.
	Compare func(current, latest string) (cmp int, comparable bool)
	// VersionKind declares how Installed and Latest are compared so reports
	// never present a build fingerprint or a commit suffix as a semantic
	// version. Empty selects VersionKindSemver.
	VersionKind string
	// StateKey returns a cheap, offline fingerprint of the local install state
	// and of the configured download source or version pin. The checker records
	// it next to a result, and the failure-notice path compares it before
	// showing the cached result. A changed key (upgrade, uninstall, EXEC_PATH
	// switch, new pin or registry) discards the stale result without spawning
	// version probes or touching the network. Implementations must not run
	// subprocesses.
	StateKey func() string
}

// Version kinds reported for extensions whose installed and published values
// are not plain semantic versions.
const (
	VersionKindSemver        = "semver"
	VersionKindVersionCommit = "version_commit"
	VersionKindFingerprint   = "fingerprint"
	VersionKindPep440        = "pep440"
	VersionKindUnknown       = "unknown"
)

// VersionKindLabel returns the declared kind, defaulting to semantic versions.
func (s Spec) VersionKindLabel() string {
	if s.VersionKind != "" {
		return s.VersionKind
	}
	return VersionKindSemver
}

// OwnerName returns the command name that owns this extension.
func (s Spec) OwnerName() string {
	if s.Owner != "" {
		return s.Owner
	}
	return s.Name
}

// CompareVersions applies the extension's comparison strategy, defaulting to
// semantic-version ordering.
func (s Spec) CompareVersions(current, latest string) (int, bool) {
	if s.Compare != nil {
		return s.Compare(current, latest)
	}
	return SemverCompare(current, latest)
}

// SemverCompare orders semantic versions. A missing or unparseable version is
// not comparable: the pair must not be reported as up to date.
func SemverCompare(current, latest string) (int, bool) {
	c, ok := semanticVersion(current)
	if !ok {
		return 0, false
	}
	l, ok := semanticVersion(latest)
	if !ok {
		return 0, false
	}
	return semver.Compare(c, l), true
}

// FingerprintCompare compares opaque build fingerprints such as ETag or MD5
// digests. Such values cannot be ordered, so only equality is meaningful: a
// different fingerprint means a newer build is published.
func FingerprintCompare(current, latest string) (int, bool) {
	c := strings.TrimSpace(current)
	l := strings.TrimSpace(latest)
	if c == "" || l == "" {
		return 0, false
	}
	if c == l {
		return 0, true
	}
	return -1, true
}

func semanticVersion(version string) (string, bool) {
	version = strings.TrimSpace(version)
	if version == "" {
		return "", false
	}
	v := "v" + strings.TrimPrefix(version, "v")
	return v, semver.IsValid(v)
}

// InstallState builds a cheap fingerprint for StateKey from install paths
// (size and modification time, or "missing"), whether the binary is managed
// outside the CLI, and any configured source or version-pin values. It only
// stats files: no subprocesses or network access. The fingerprint is returned
// as a SHA-256 digest so configured sources cannot leak credentials into the
// result cache or the update report.
func InstallState(paths []string, external bool, config ...string) string {
	var b strings.Builder
	if external {
		b.WriteString("|external")
	} else {
		b.WriteString("|managed")
	}
	for _, p := range paths {
		if p == "" {
			b.WriteString("|")
			continue
		}
		info, err := os.Stat(p)
		if err != nil {
			fmt.Fprintf(&b, "|%s:missing", p)
			continue
		}
		fmt.Fprintf(&b, "|%s:%d:%d", p, info.Size(), info.ModTime().UnixNano())
	}
	for _, c := range config {
		if c != "" {
			b.WriteString("|")
			b.WriteString(c)
		}
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(b.String())))
}
