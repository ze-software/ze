// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/cli.

package cli

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeDoctorCLIHistoryRead        = "doctor-cli-history-read"
	codeDoctorConfigDraftUnreadable = "doctor-config-draft-unreadable"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeDoctorCLIHistoryRead,
		Title:       "Command recall could not be read",
		Description: "Saved command recall could not be read, so it was not returned or overwritten. Missing history is not an error. One recent event per minute covers all users and modes without recording commands, usernames or storage error values. Run ze show doctor to diagnose storage readiness, then reconnect after restoring storage access.",
		Examples:    []string{showDoctorFix},
	},
	{
		Code:        codeDoctorConfigDraftUnreadable,
		Title:       "A saved draft cannot be read",
		Description: "The saved draft of a configuration is damaged, or another version of Ze wrote it. It holds what every user saved, so nobody can save, commit, resume or discard until it is cleared. Open the configuration that the finding names with ze config edit, then type discard saved all. It names the users found in the draft and asks before it removes anything. Changes that were not saved stay pending.",
		Examples:    []string{"ze show doctor", "ze config edit", draftDoctorFix},
	},
}

// registerDoctorCodes registers this package's doctor diagnostic codes.
func registerDoctorCodes() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: cli: doctor code registration refused: " + err.Error())
		}
	}
}
