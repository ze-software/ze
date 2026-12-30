// Design: docs/architecture/doctor-and-health-checks.md -- the code an unusable export input of a sent route is reported under
// Related: sent_prepolicy.go -- sentPrePolicyInput, which reports an input it cannot record
// Related: forward_prepolicy.go -- newForwardPrePolicy, which reports an input it cannot record
// Related: announce_as_width.go -- twoOctetBaseTruth, which reports a recorded input it cannot widen

package reactor

import (
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

const (
	// codeDoctorBGPExportInputUnusable is the report-bus warning "the export
	// input of a sent route was not recorded, or a recorded one could not be
	// used": a route refresh of that route then cannot apply export policy to
	// the input it first read, so it refuses the route or sends the recorded
	// AS_PATH as it is. It is registered as an event code, so the recent-events
	// doctor check declares it and reports each raise under it.
	codeDoctorBGPExportInputUnusable = "doctor-bgp-export-input-unusable"

	// fixExportInputUnusable resets the session, so the peer is sent every
	// route again with its export input recorded anew. It is the form for a raise
	// that knows no peer, or names it in its subject alone. The report of a sent
	// UPDATE gives the whole command (reportSentInputUnrecorded).
	fixExportInputUnusable = "ze request peer <address> teardown 4"

	// exportInputSubjectReplay is the report subject of a problem met while a
	// replay re-encodes a recorded input, where the destination is not known.
	exportInputSubjectReplay = "route-refresh"
)

func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  codeDoctorBGPExportInputUnusable,
		Title: "BGP route refresh cannot apply export policy to a sent route",
		Description: "Ze records, for each route it sends, the attributes export policy read before it changed them, so that a route refresh (RFC 2918) applies the current policy to that input and not to the sent attributes a second time. " +
			"For the reported route that input was not recorded, because the sent UPDATE or the received UPDATE it forwards could not be read, or a recorded two-octet input could not be widened for a four-octet peer. " +
			"A refresh of that route is then refused, or sends the recorded AS_PATH as it is, until the route is sent again. " +
			"Remedy: reset the peer the warning names, so every route is sent again with its input recorded anew.",
		Examples: []string{
			"ze show doctor",
			"ze show warnings",
			fixExportInputUnusable,
			"ze show diagnostic " + codeDoctorBGPExportInputUnusable,
		},
	}); err != nil {
		panic("BUG: bgp reactor: export input doctor code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorBGPExportInputUnusable}); err != nil {
		panic("BUG: bgp reactor: export input event code registration refused: " + err.Error())
	}
}

// raiseExportInputUnusable raises one export input problem on the report bus,
// under the subject that names where it was met (a peer address, or
// exportInputSubjectReplay). The caller MUST also log it at WARN under
// codeDoctorBGPExportInputUnusable.
func raiseExportInputUnusable(subject, message string) {
	report.RaiseWarningFix(reportSourceBGP, codeDoctorBGPExportInputUnusable, subject,
		report.FitMessage(message), fixExportInputUnusable)
}
