// Design: docs/architecture/bgp/protocol-event-capture.md -- incidents that make a capture incomplete.
package capturediag

import (
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// CodeIncomplete identifies loss of a file generation or individual capture records.
const CodeIncomplete = "doctor-bgp-capture-incomplete"

// Fix shows recent file and config recording errors.
const Fix = "ze show errors"

func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{Code: CodeIncomplete, Title: "BGP capture is incomplete",
		Description: "An earlier capture generation, metadata record or config detail could not be preserved. The incident names the missing evidence. Other records may still be available in the capture file.",
		Examples:    []string{Fix}}); err != nil {
		panic("BUG: register BGP capture diagnostic: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeIncomplete}); err != nil {
		panic("BUG: register BGP capture incident: " + err.Error())
	}
}

// Report retains one incident per peer and operation in a minute. Subject is
// a peer address and an internal operation, or an internal config phase.
func Report(subject, detail string) {
	report.RaiseErrorFixOnce("bgp", CodeIncomplete, subject, report.FitMessage(detail), Fix, time.Minute)
}
