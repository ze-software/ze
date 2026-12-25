// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- the PPP unit refuses to stop IPv4 or IPv6
// Related: register_lcp_diagnostic.go -- the code of an LCP packet Ze could not write
// Related: network_phase.go -- keepaliveLoop, which reports here
// Related: ipcp_independent.go -- networkDown and protocolRejected, whose failures these are

package pppoeclient

import (
	"log/slog"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

const (
	codePPPoEClientTrafficStop = "doctor-pppoe-client-traffic-stop"
	trafficStopFix             = "ze show doctor kernel-capabilities"
)

func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  codePPPoEClientTrafficStop,
		Title: "PPPoE client could not stop IPv4 or IPv6 on the session",
		Description: "The access concentrator closed the session or rejected IPv4 or IPv6, and the PPP interface of this router refused to stop that traffic. " +
			"Ze ends the session, which stops the traffic, and the client reconnects. The fault is on this router and not on the access concentrator: check the PPP support of the running kernel.",
		Examples: []string{trafficStopFix, "ze show errors", "ze show diagnostic " + codePPPoEClientTrafficStop},
	}); err != nil {
		panic("BUG: pppoe-client: traffic stop diagnostic registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codePPPoEClientTrafficStop}); err != nil {
		panic("BUG: pppoe-client: traffic stop event registration failed: " + err.Error())
	}
}

// reportTrafficStopFailure warns that the PPP unit refused to discard IPv4 or
// IPv6, and raises it on the report bus. The caller MUST end the session.
func reportTrafficStopFailure(logger *slog.Logger, subject, problem string, err error) {
	logger.Warn(problem, "code", codePPPoEClientTrafficStop, "error", err)
	report.RaiseErrorFixOnce(clientReportSource, codePPPoEClientTrafficStop, subject,
		report.FitMessage(problem+": "+err.Error()), trafficStopFix, clientReportWindow)
}
