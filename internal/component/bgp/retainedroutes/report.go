// Design: docs/architecture/storage-backends.md -- what fails without refusing the restart or the start
// Related: record.go -- the record of retained routes
// Related: start.go -- the start that reads it

package retainedroutes

import (
	"github.com/ze-software/ze/internal/core/bgp/doctorcode"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// reportSource is the source BGP raises its report-bus issues under.
const reportSource = "bgp"

// StartupFix is the command that shows a failure a start reported.
const StartupFix = "ze show errors"

// The operations a failed restart marker is reported for.
const (
	OperationOpen    = "open"
	OperationPrepare = "prepare"
	operationConsume = "consume"
)

// reportConsumeFailure records that a start could not use the restart marker up.
// ranBefore says that the marker was read, so the start is a restart with no
// grant and not a cold one.
func reportConsumeFailure(err error, ranBefore bool) {
	if !ranBefore {
		ReportMarkerFailure(operationConsume, err, StartupFix)
		return
	}
	var message textbuf.Buffer
	message.Str("BGP could not ").Str(operationConsume).Str(" its graceful restart marker: ").Err(err)
	message.Str(". BGP tells its peers that it restarted, and keeps no route of the last run. Correct the reported filesystem failure. The next graceful restart capability declaration retries the write.")
	raise("GR marker "+operationConsume, message.String(), StartupFix)
}

// ReportMarkerFailure records the rejected storage operation and its cause.
func ReportMarkerFailure(operation string, err error, fix string) {
	var message textbuf.Buffer
	message.Str("BGP could not ").Str(operation).Str(" its graceful restart marker: ").Err(err)
	if operation == OperationPrepare {
		message.Str(". Correct the filesystem failure and restart the capability provider before retrying the original request.")
	} else {
		message.Str(". BGP started cold. Inspect the reported filesystem failure. The next graceful restart capability declaration retries the local reservation.")
	}
	raise("GR marker "+operation, message.String(), fix)
}

// ReportRoutesFailure records a failure of the retained routes alone. The
// restart marker is good, so neither the restart nor the start is refused.
func ReportRoutesFailure(err error) {
	var message textbuf.Buffer
	message.Str("BGP could not use the file of routes it retains across a restart: ").Err(err)
	message.Str(". The graceful restart continues, and a route of another protocol can replace a retained BGP route before BGP selects routes again. Correct the reported failure before the next planned restart.")
	raise("GR retained routes", message.String(), StartupFix)
}

// reportNotKept records why the start keeps no route of the last run, or not one of
// them. The start goes on, and the neighbors send the routes again.
func reportNotKept(problem string, err error) {
	var message textbuf.Buffer
	message.Str(problem).Str(": ").Err(err)
	raise("GR retained routes", message.String(), StartupFix)
}

func raise(subject, problem, fix string) {
	slogutil.Logger("bgp.gr").Warn(problem, "code", doctorcode.GRMarker, "fix", fix)
	report.RaiseErrorFix(reportSource, doctorcode.GRMarker, subject, report.FitMessage(problem), fix)
}
