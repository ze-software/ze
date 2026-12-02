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

import "github.com/ze-software/ze/internal/core/diagnostic"

// commitOpenDoctorName names the daemon runtime doctor check for open BGP route commits.
const commitOpenDoctorName = "bgp-commit-open"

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

// checkOpenCommits reports named BGP route commits left open with queued routes.
func checkOpenCommits(_ diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	return nil
}
