// Design: docs/architecture/doctor-and-health-checks.md -- event codes an owner raises on the report bus
// Related: session_write_budget.go -- reportWriteBudgetExpiry, which raises the code registered here
// Related: session_rfc7607.go -- final admission reports routes carrying AS zero
// Related: pending_refusal_diagnostic.go -- pending-connection rejection failures

package reactor

import (
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/health"
	"github.com/ze-software/ze/internal/core/report"
)

// The reactor raises write failures and final route refusals on the report
// bus, so it declares their codes to the recent-events
// doctor check, which then reports each event under its code in `show doctor`.
func init() {
	registerDoctorCodes()
	registerIngressDenialCodes()
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:        codePendingRefusalUndelivered,
		Title:       "BGP rejection preparation or delivery failed",
		Description: "Ze could not prepare the socket, set the control-write deadline or send a rejection on a pending BGP connection. It still attempts the rejection after a socket-preparation failure, then closes only that connection. Inspect the reported transport error, then check peer states with ze show bgp.",
		Examples:    []string{pendingRefusalFailureFix, "ze show diagnostic " + codePendingRefusalUndelivered},
	}); err != nil {
		panic("BUG: bgp reactor: pending refusal diagnostic registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codePendingRefusalUndelivered}); err != nil {
		panic("BUG: bgp reactor: pending refusal event registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorBGPPeerNotReading}); err != nil {
		panic("BUG: bgp reactor: write budget expiry event code registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorBGPWritePathHeld}); err != nil {
		panic("BUG: bgp reactor: held write path event code registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorBGPASZeroOutbound}); err != nil {
		panic("BUG: bgp reactor: outbound AS zero event code registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorBGPBFDUnavailable}); err != nil {
		panic("BUG: bgp reactor: BFD unavailable event code registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeDoctorBGPDefaultOriginateNotSent}); err != nil {
		panic("BUG: bgp reactor: default-originate unsent event code registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorBGPRouteNotSent}); err != nil {
		panic("BUG: bgp reactor: route not sent event code registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorBGPCachePressure}); err != nil {
		panic("BUG: bgp reactor: cache pressure event code registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorBGPMalformedFromPeer}); err != nil {
		panic("BUG: bgp reactor: malformed UPDATE from peer event code registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeDoctorBGPGRMarker}); err != nil {
		panic("BUG: bgp reactor: GR marker event code registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorBGPDrainIncomplete}); err != nil {
		panic("BUG: bgp reactor: drain incomplete event code registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorBGPDepartedPathsKept}); err != nil {
		panic("BUG: bgp reactor: departed paths event code registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorBGPRetentionUnanswered}); err != nil {
		panic("BUG: bgp reactor: unanswered retention event code registration failed: " + err.Error())
	}
	for _, event := range sessionEventCodes {
		if err := diagnostic.RegisterEventCode(event); err != nil {
			panic("BUG: bgp reactor: session event code registration failed: " + err.Error())
		}
	}

	// The reactor raises the three codes this row reads, so it owns the row and
	// spells the codes once (ai/rules/plugins.md): bgp/plugin, which registered
	// it before, imports no reactor and repeated them as literals.
	health.Register(reportSourceBGP, report.HealthProbeDegraded(
		codeDoctorBGPSessionStuck, codeDoctorBGPSessionFlap, codeDoctorBGPEORTimeout))
}

// sessionEventCodes are the report-bus codes a BGP session raises: its health
// warnings, its prefix-limit warnings, the NOTIFICATIONs it exchanged, its drops
// and its Send Hold Timer expiry. Every site that raises one carries the fix for
// its peer.
var sessionEventCodes = []diagnostic.EventCode{
	{Code: codeDoctorBGPTombstoneIncomplete},
	{Code: codeDoctorBGPLinkLocalOmitted},
	{Code: codeDoctorBGPAcceptFailed},
	{Code: codeDoctorBGPReadinessUncredited},
	{Code: codeDoctorBGPRecoveryReset},
	{Code: codeDoctorBGPPathsLimitIncident},
	{Code: codeDoctorBGPBFDStartTimeout},
	{Code: codeDoctorBGPCacheAckTracking},
	{Code: codeDoctorBGPSessionStuck},
	{Code: codeDoctorBGPSessionFlap},
	{Code: codeDoctorBGPEORTimeout},
	{Code: codeDoctorBGPOpQueueFull},
	{Code: CodeDoctorBGPPrefixThreshold},
	{Code: codeDoctorBGPPrefixHold},
	{Code: CodeDoctorBGPPrefixStale},
	{Code: codeDoctorBGPNotificationSent},
	{Code: codeDoctorBGPNotificationReceived},
	{Code: codeDoctorBGPSessionDropped},
	{Code: codeDoctorBGPRouteCountAnomaly},
	{Code: codeDoctorBGPSendHoldExpired},
	{Code: codeDoctorBGPRouterIDShared},
}
