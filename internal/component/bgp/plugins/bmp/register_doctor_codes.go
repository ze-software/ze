// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/bgp/plugins/bmp.

package bmp

import (
	"github.com/ze-software/ze/internal/core/bgp/doctorcode"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

const (
	// codeDoctorBMPRIBSyncFailed fires when the BMP receiver cannot sync received
	// routes or withdrawals with the BGP RIB.
	codeDoctorBMPRIBSyncFailed = "doctor-bmp-rib-sync-failed"
	// codeDoctorBMPReceiverSessionError fires when an active BMP receiver session
	// fails while reading a message body from a monitored router.
	codeDoctorBMPReceiverSessionError = "doctor-bmp-receiver-session-error"
	// codeDoctorBMPSenderDeliveryFailed fires when the BMP sender cannot queue or
	// write a monitoring message to a configured collector.
	codeDoctorBMPSenderDeliveryFailed = "doctor-bmp-sender-delivery-failed"

	// codeDoctorBMPReceiverNotListening fires when a configured BMP receiver
	// address fails to bind or its accept loop terminates.
	codeDoctorBMPReceiverNotListening = "doctor-bmp-receiver-not-listening"
	// codeDoctorBMPReceiverFull fires when active BMP receiver sessions reach
	// max-sessions and a monitored router is refused.
	codeDoctorBMPReceiverFull = "doctor-bmp-receiver-full"
	// codeDoctorBMPMalformedMessage fires when a monitored router sends a
	// malformed BMP frame or a malformed monitored UPDATE: a truncated one, one
	// whose two-octet AS path cannot be read, or one carrying an AS4 attribute
	// RFC 6793 discards.
	codeDoctorBMPMalformedMessage = "doctor-bmp-malformed-message"
	// codeDoctorBMPCollectorDown fires when a configured BMP collector session
	// is not connected and is backing off for retry.
	codeDoctorBMPCollectorDown = "doctor-bmp-collector-down"
	// codeDoctorBMPCollectorSlow fires when a BMP collector fails to drain its
	// outbound queue and triggers a session reset and full re-dump.
	codeDoctorBMPCollectorSlow = "doctor-bmp-collector-slow"
	// codeDoctorBMPSnapshotAborted fires when an initial Adj-RIB snapshot to a
	// BMP collector is aborted, leaving some BGP peers' routes absent.
	codeDoctorBMPSnapshotAborted = "doctor-bmp-snapshot-aborted"
	// codeDoctorBMPLocRIBNoIdentity fires when loc-rib monitoring is enabled
	// while bgp router-id or bgp session asn local is missing.
	codeDoctorBMPLocRIBNoIdentity = "doctor-bmp-loc-rib-no-identity"
	// codeDoctorBMPLocRIBInert fires when Loc-RIB monitoring cannot start or
	// fails to encode a best-path change.
	codeDoctorBMPLocRIBInert = "doctor-bmp-loc-rib-inert"
	// codeDoctorBMPPeerNotReported fires when Peer Up or Route Monitoring cannot
	// be sent for an Established BGP peer.
	codeDoctorBMPPeerNotReported = "doctor-bmp-peer-not-reported"

	// The shared doctor code bgp-rib owns and registers. Declared here so log
	// lines and issuequeue raises reuse one spelling without registering the
	// code twice.
	codeDoctorBGPRIBEventNotEmitted = doctorcode.RIBEventNotEmitted

	fixShowBMPPeers      = "ze show bmp | peers"
	fixShowBMPSessions   = "ze show bmp | sessions"
	fixShowBMPCollectors = "ze show bmp | collectors"
	fixShowBGPRIBBest    = "ze show rib bgp | best"
	fixSetBMPMaxSessions = "set environment bmp max-sessions <count>"
	fixSetBGPRouterID    = "set bgp router-id <ipv4-address>"
	fixSetBGPLocalASN    = "set bgp session asn local <asn>"

	exampleDoctorJSON     = "ze doctor '|' json"
	exampleShowErrors     = "ze show errors"
	exampleShowDiagPrefix = "ze show diagnostic "
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeBMPUnreachable,
		Title:       "BMP collectors unreachable",
		Description: "None of the configured BMP sender collectors accepted a TCP connection within the probe timeout.",
		Examples:    []string{exampleDoctorJSON, exampleShowDiagPrefix + codeBMPUnreachable},
	},
	{
		Code:  codeDoctorBMPRIBSyncFailed,
		Title: "BMP receiver failed to sync monitored routes with the BGP RIB",
		Description: "The BMP receiver could not inject a received Route Monitoring UPDATE into the BGP RIB or could not withdraw " +
			"routes for a terminating router or downed monitored peer, so the BMP RIB view may lag or retain stale routes. " +
			"ze_bmp_route_inject_errors_total counts route injection failures. Remedy: inspect monitored peers with `ze show bmp | peers` " +
			"and verify the BGP RIB plugin is healthy.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBMPRIBSyncFailed},
	},
	{
		Code:  codeDoctorBMPReceiverSessionError,
		Title: "BMP receiver session read failed",
		Description: "Reading the body of an inbound BMP message from a monitored router failed mid-frame, so the receiver closed " +
			"that BMP session and withdrew its routes. Remedy: inspect receiver sessions with `ze show bmp | sessions` and check TCP " +
			"connectivity from the monitored router.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBMPReceiverSessionError},
	},
	{
		Code:  codeDoctorBMPSenderDeliveryFailed,
		Title: "BMP sender failed to deliver a monitoring message to a collector",
		Description: "Writing or queueing a BMP Peer Up, Peer Down, Route Monitoring, Route Mirroring, Loc-RIB, or Statistics Report " +
			"message to a configured collector failed. ze_bmp_message_drops_total counts every dropped message by collector, message " +
			"kind, and reason; warnings are rate-limited per collector and message kind. A message for a collector that is not " +
			"connected is counted under the reason disconnected and raises nothing: the failed connection is logged on its own, " +
			"and on connect the collector receives every Peer Up with its route snapshot and a fresh Loc-RIB dump. Route " +
			"Mirroring messages produced while it is disconnected are lost and only counted (message route-mirroring, reason " +
			"disconnected). Remedy: check collector connection state " +
			"and error counters with `ze show bmp | collectors`.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBMPSenderDeliveryFailed},
	},
	{
		Code:  codeDoctorBMPReceiverNotListening,
		Title: "BMP receiver address is not listening",
		Description: "A configured BMP receiver listen address could not be bound or its accept loop terminated, so monitored " +
			"routers cannot connect to that listener. A probe outside the daemon that finds the address in use is a warning, " +
			"because a running Ze may hold it. Remedy: free the conflicting port or change the receiver listen address " +
			"in the BMP configuration.",
		Examples: []string{exampleDoctorJSON, fixShowBMPSessions, exampleShowDiagPrefix + codeDoctorBMPReceiverNotListening},
	},
	{
		Code:  codeDoctorBMPReceiverFull,
		Title: "BMP receiver reached max-sessions and refused a router",
		Description: "The BMP receiver reached its configured `max-sessions` limit and refused an inbound connection from a " +
			"monitored router. The report ends when a session is free. " +
			"Remedy: raise `max-sessions` in the BMP receiver configuration or disconnect unused monitored " +
			"routers.",
		Examples: []string{exampleDoctorJSON, fixShowBMPSessions, exampleShowDiagPrefix + codeDoctorBMPReceiverFull},
	},
	{
		Code:  codeDoctorBMPMalformedMessage,
		Title: "Malformed BMP message or monitored UPDATE received",
		Description: "A monitored router sent a malformed BMP frame, or a Route Monitoring UPDATE that was too short to parse " +
			"or whose two-octet AS path could not be read, so the message was dropped. An UPDATE from a two-octet AS peer " +
			"whose AS4_PATH or AS4_AGGREGATOR RFC 6793 discards is kept without that attribute, and is reported under " +
			"this code too. Remedy: inspect receiver sessions with `ze show bmp | sessions` and check the monitored " +
			"router's BMP implementation.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBMPMalformedMessage},
	},
	{
		Code:  codeDoctorBMPCollectorDown,
		Title: "Configured BMP collector session is down",
		Description: "The session with a configured BMP collector failed to connect, failed to send its Initiation message, or " +
			"was lost after it connected, and it is retrying with backoff, so monitoring messages are not being delivered to it. Remedy: inspect collector status with " +
			"`ze show bmp | collectors` and verify network reachability to the collector.",
		Examples: []string{exampleDoctorJSON, fixShowBMPCollectors, exampleShowDiagPrefix + codeDoctorBMPCollectorDown},
	},
	{
		Code:  codeDoctorBMPCollectorSlow,
		Title: "BMP collector is not draining its stream fast enough",
		Description: "A BMP collector fell behind reading its TCP stream and exceeded the outbound buffer limit, forcing Ze to " +
			"reset the collector session and trigger a full re-dump. Remedy: inspect collector load and status with " +
			"`ze show bmp | collectors`.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBMPCollectorSlow},
	},
	{
		Code:  codeDoctorBMPSnapshotAborted,
		Title: "Initial BMP Adj-RIB snapshot was aborted for a collector",
		Description: "The initial Adj-RIB route snapshot to a BMP collector was aborted, so the collector lacks routes for the " +
			"affected BGP peers until those peers restart or re-dump. Remedy: inspect collector status with " +
			"`ze show bmp | collectors` and reset the affected sessions if needed.",
		Examples: []string{exampleDoctorJSON, fixShowBMPCollectors, exampleShowDiagPrefix + codeDoctorBMPSnapshotAborted},
	},
	{
		Code:  codeDoctorBMPLocRIBNoIdentity,
		Title: "BMP Loc-RIB monitoring lacks local BGP identity",
		Description: "BMP `loc-rib true` is configured, but `bgp router-id` or `bgp session asn local` is missing, so no " +
			"Loc-RIB Peer Up, Route Monitoring, or Peer Down message can be sent. Remedy: configure the missing `bgp router-id` " +
			"or `bgp session asn local` leaf.",
		Examples: []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorBMPLocRIBNoIdentity},
	},
	{
		Code:  codeDoctorBMPLocRIBInert,
		Title: "BMP Loc-RIB monitoring is inert or failed to encode a change",
		Description: "BMP Loc-RIB monitoring could not start because the event bus was unavailable or the synthetic Loc-RIB " +
			"OPEN could not be built, or an individual best-path change could not be encoded for collectors. Remedy: inspect " +
			"`ze show bmp | collectors` and `ze show errors`.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBMPLocRIBInert},
	},
	{
		Code:  codeDoctorBMPPeerNotReported,
		Title: "Established BGP peer is not reported to BMP collectors",
		Description: "BMP could not send a Peer Up or Route Monitoring message for an Established BGP peer because its OPEN " +
			"message was missing from the cache or its BMP peer header could not be built. Remedy: inspect BMP peers with " +
			"`ze show bmp | peers` and recent errors with `ze show errors`.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBMPPeerNotReported},
	},
}

// doctorEventCodes declares the transient report-bus event codes this package raises.
var doctorEventCodes = []diagnostic.EventCode{
	{Code: codeDoctorBMPRIBSyncFailed},
	{Code: codeDoctorBMPReceiverSessionError},
	{Code: codeDoctorBMPSenderDeliveryFailed},
	{Code: codeDoctorBMPMalformedMessage},
	{Code: codeDoctorBMPCollectorSlow},
	{Code: codeDoctorBMPLocRIBInert},
	{Code: codeDoctorBMPPeerNotReported},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: bmp: doctor code registration refused: " + err.Error())
		}
	}
	for _, ev := range doctorEventCodes {
		if err := diagnostic.RegisterEventCode(ev); err != nil {
			panic("BUG: bmp: doctor event code registration refused: " + err.Error())
		}
	}
}
