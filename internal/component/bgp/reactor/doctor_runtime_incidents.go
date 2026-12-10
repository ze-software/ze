// Design: docs/architecture/doctor-and-health-checks.md -- reports from one specific session or delivery.
package reactor

import (
	"time"

	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

func reportUncreditedReadiness(peer, detail string) {
	report.RaiseErrorFixOnce(reportSourceBGP, codeDoctorBGPReadinessUncredited, fitSendRefusalSubject(peer),
		report.FitMessage(detail+"; no replay barrier was credited for "+peer+"."), exampleShowBGPPeerList, time.Minute)
}

func reportAcceptFailure(endpoint string, err error) {
	report.RaiseErrorFixOnce(reportSourceBGP, codeDoctorBGPAcceptFailed, fitSendRefusalSubject(endpoint),
		report.FitMessage("BGP accept on "+endpoint+" failed: "+err.Error()+". The listener will retry."), "ss -ltnp", time.Minute)
}

func reportMissingLinkLocal(peer, global, outcome string) {
	report.RaiseErrorFixOnce(reportSourceBGP, codeDoctorBGPLinkLocalOmitted, peer,
		report.FitMessage("BGP sent next hop "+global+" to "+peer+" without its link-local address: "+outcome), "ze show neighbor | limit family ipv6", time.Minute)
}

func reportRecoveryReset(peer string, err error) {
	report.RaiseErrorFixOnce(reportSourceBGP, codeDoctorBGPRecoveryReset, peer,
		report.FitMessage("Reset session to "+peer+" because replacement routes could not be determined: "+err.Error()), peerShowFix(peer), time.Minute)
}

func reportPathsLimitIncident(peer, detail string) {
	report.RaiseErrorFixOnce(reportSourceBGP, codeDoctorBGPPathsLimitIncident, peer,
		report.FitMessage("Peer "+peer+": "+detail), peerShowFix(peer), time.Minute)
}

func reportBFDStartTimeout(peer string, hold time.Duration) {
	report.RaiseErrorFixOnce(reportSourceBGP, codeDoctorBGPBFDStartTimeout, peer,
		"BGP could not establish the session to "+peer+" because BFD did not come up within "+hold.String()+".", fixBFDUnavailable, time.Minute)
}

func reportCacheAckFailure(name string, id uint64, err error) {
	report.RaiseErrorFixOnce(reportSourceBGP, codeDoctorBGPCachePressure, fitSendRefusalSubject(name),
		report.FitMessage("Plugin "+name+" could not acknowledge cached UPDATE "+textbuf.StringUint(id)+": "+err.Error()), fixCachePressure, time.Minute)
}

func reportPublicationTeardownFailed(peer string, err error) {
	report.RaiseErrorFixOnce(reportSourceBGP, diagnostic.CodeDoctorInternalDefect, peer,
		report.FitMessage("After receive publication stopped, BGP could not close the session to "+peer+": "+err.Error()), exampleShowErrors, time.Minute)
}

func reportMissedPeerEvent(peer, detail string) {
	report.RaiseErrorFixOnce(reportSourceBGP, bgpserver.CodeDoctorBGPPluginEventsUndelivered, fitSendRefusalSubject(peer),
		report.FitMessage("Peer "+peer+": "+detail), bgpserver.PluginEventsUndeliveredFix, time.Minute)
}

func reportCacheFallback(peer string, id uint64) {
	report.RaiseErrorFixOnce(reportSourceBGP, codeDoctorBGPCachePressure, peer,
		"UPDATE "+textbuf.StringUint(id)+" from "+peer+" was evicted before fast-path forwarding. Ze fell back to regular forwarding.", fixCachePressure, time.Minute)
}

func reportMissingAckTracking(name string) {
	report.RaiseErrorFixOnce(reportSourceBGP, codeDoctorBGPCacheAckTracking, fitSendRefusalSubject(name),
		report.FitMessage("Unordered consumer "+name+" unregistered while owing UPDATE acknowledgements. Cleanup can only proceed through the cache safety valve."), fixCachePressure, time.Minute)
}
