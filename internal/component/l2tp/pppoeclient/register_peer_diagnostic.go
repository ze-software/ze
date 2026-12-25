// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- what the access concentrator's PPP refuses, reported to the operator
// Related: register_lcp_diagnostic.go -- the code of an LCP packet Ze could not write
// Related: lcp_opened.go -- replyWithheld and stopRejectedCode, which report here
// Related: network_phase.go -- keepaliveLoop, which reports the end of a session here

package pppoeclient

import (
	"log/slog"
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

const (
	codePPPoEClientPeerPPP = "doctor-pppoe-client-peer-ppp"
	peerPPPFix             = "ze show errors"
	// clientReportSource is the source of every event this package raises.
	clientReportSource = "pppoe-client"
	// clientReportWindow bounds the events one peer can put on the report bus,
	// under each code of this package: a peer that repeats a request, or a
	// client that reconnects to the same fault, leaves one event in each window.
	clientReportWindow = time.Minute
)

func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  codePPPoEClientPeerPPP,
		Title: "PPPoE access concentrator limits or ends the PPP session",
		Description: "The access concentrator rejected a PPP packet that Ze needs, stopped answering, answered one request more than once, refused every value Ze requested, asked for a reply longer than it can receive, or sent an LCP Echo packet with a Magic-Number that is not its own. A looped link returns Ze's own number the same way. " +
			"The event names which. Check the PPP configuration of the access concentrator, or remove the loop the event names.",
		Examples: []string{peerPPPFix, "ze show diagnostic " + codePPPoEClientPeerPPP},
	}); err != nil {
		panic("BUG: pppoe-client: peer PPP diagnostic registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codePPPoEClientPeerPPP}); err != nil {
		panic("BUG: pppoe-client: peer PPP event registration failed: " + err.Error())
	}
}

// reportPeerPPP warns about something the access concentrator's PPP did, and
// raises it on the report bus. problem says what happened, what follows from
// it, and what to change. subject groups the repeats of one problem.
func reportPeerPPP(logger *slog.Logger, subject, problem string) {
	logger.Warn(problem, "code", codePPPoEClientPeerPPP)
	report.RaiseErrorFixOnce(clientReportSource, codePPPoEClientPeerPPP, subject,
		report.FitMessage(problem), peerPPPFix, clientReportWindow)
}
