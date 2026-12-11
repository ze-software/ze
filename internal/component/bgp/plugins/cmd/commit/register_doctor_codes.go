// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/bgp/plugins/cmd/commit.

package commit

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	// codeDoctorBGPCommitOpen fires when a named BGP route commit transaction
	// remains open with queued routes past the age threshold.
	codeDoctorBGPCommitOpen = "doctor-bgp-commit-open"

	exampleDoctorJSON     = "ze doctor '|' json"
	exampleShowDiagPrefix = "ze show diagnostic "
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorBGPCommitOpen,
		Title: "Named BGP route commit transaction remains open",
		Description: "A named BGP route commit transaction has remained open with queued route operations for at least one " +
			"minute, delaying delivery of those routes until the transaction ends. Remedy: finish or abort the transaction " +
			"with the end-commit command shown in the finding.",
		Examples: []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorBGPCommitOpen},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: bgp-commit: doctor code registration refused: " + err.Error())
		}
	}
	if err := diagnostic.RegisterDoctorCheck(commitOpenDoctorCheck); err != nil {
		panic("BUG: bgp-commit: doctor check registration failed: " + err.Error())
	}
}
