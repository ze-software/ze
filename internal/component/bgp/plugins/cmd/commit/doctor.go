// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor check for open BGP route commits.
// Related: commit.go -- BGP named route commit command handlers.
// Related: register_doctor_codes.go -- codeDoctorBGPCommitOpen registration.
//
// cmd/commit is an in-daemon RPC handler package rather than an SDK plugin
// process: transaction.CommitManager lives on pluginserver.Server in the daemon
// process (internal/component/bgp/plugin/register.go). Its runtime doctor check
// therefore registers with diagnostic.RegisterDoctorCheck in the runtime phase,
// matching internal/component/bgp/reactor/register_doctor_runtime.go.

package commit

import (
	"time"

	"github.com/ze-software/ze/internal/component/bgp/transaction"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// commitOpenDoctorName names the daemon runtime doctor check for open BGP route commits.
	commitOpenDoctorName = "bgp-commit-open"

	// openCommitAgeThreshold is the minimum age an open named commit with queued
	// routes must reach before doctor warns about it (AC-37).
	openCommitAgeThreshold = time.Minute

	// fixCommitEndPrefix builds the exact end-commit command shown in Fix.
	fixCommitEndPrefix = "ze request commit end "
)

// commitOpenDoctorCheck describes the bgp-commit-open runtime doctor check.
// Registered from init() in register_doctor_codes.go.
var commitOpenDoctorCheck = diagnostic.DoctorCheck{
	Name:         commitOpenDoctorName,
	Phase:        diagnostic.DoctorPhaseRuntime,
	Order:        737,
	Component:    "bgp-commit",
	Dependencies: []string{"bgp-commit"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeDoctorBGPCommitOpen},
	Check:        checkOpenCommits,
}

type commitManagerSource interface {
	CommitManager() any
}

// liveCommitManager returns the daemon's active CommitManager from the plugin
// server registry, or nil when no BGP commit manager is running.
func liveCommitManager() *transaction.CommitManager {
	srv := registry.GetPluginServer()
	// refuse-by-default: guards checkOpenCommits -- no plugin server is active outside a running daemon
	if srv == nil {
		return nil
	}
	src, ok := srv.(commitManagerSource)
	// refuse-by-default: guards checkOpenCommits -- plugin server accessor does not expose a commit manager
	if !ok {
		return nil
	}
	cm, ok := src.CommitManager().(*transaction.CommitManager)
	// refuse-by-default: guards checkOpenCommits -- BGP commit manager is not installed when BGP is not configured
	if !ok {
		return nil
	}
	return cm
}

// checkOpenCommits reports named BGP route commits left open with queued routes
// for at least openCommitAgeThreshold.
func checkOpenCommits(_ diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	return diagnoseOpenCommits(liveCommitManager())
}

// diagnoseOpenCommits evaluates cm and returns one warning finding per open
// named commit that holds queued routes and has reached openCommitAgeThreshold.
func diagnoseOpenCommits(cm *transaction.CommitManager) []diagnostic.Diagnostic {
	if cm == nil {
		return nil
	}
	open := cm.OpenCommits()
	var findings []diagnostic.Diagnostic
	for _, c := range open {
		if c.Queued <= 0 {
			continue
		}
		if c.Age < openCommitAgeThreshold {
			continue
		}
		fix := fixCommitEndPrefix + c.Name
		if c.NetworkInstance != "" {
			fix = "ze " + instanceCommand("request commit end", c.NetworkInstance) + " " + c.Name
		}
		findings = append(findings, diagnostic.Diagnostic{
			Code:     codeDoctorBGPCommitOpen,
			Severity: diagnostic.SeverityWarning,
			Message:  formatOpenCommitMessage(c),
			Fix:      fix,
		})
	}
	return findings
}

func formatOpenCommitMessage(c transaction.OpenCommit) string {
	var tb textbuf.Buffer
	tb.Str("Named BGP route commit ").Quoted(c.Name)
	if c.NetworkInstance != "" {
		tb.Str(" in network-instance ").Str(c.NetworkInstance)
	}
	tb.Str(" has been open for ").Str(c.Age.Truncate(time.Second).String()).
		Str(" with ").Int(int64(c.Queued))
	if c.Queued == 1 {
		tb.Str(" queued route operation")
	} else {
		tb.Str(" queued route operations")
	}
	tb.Str(", delaying delivery until the transaction ends.")
	return tb.String()
}
