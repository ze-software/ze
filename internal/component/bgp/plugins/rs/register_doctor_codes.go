// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/bgp/plugins/rs.

package rs

import (
	"github.com/ze-software/ze/internal/core/bgp/doctorcode"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

const (
	// codeDoctorBGPRSReplayStoreAbsent fires when bgp-rs is configured while
	// bgp-adj-rib-in is not registered in the plugin registry.
	codeDoctorBGPRSReplayStoreAbsent = "doctor-bgp-rs-replay-store-absent"
	// codeDoctorBGPRSFlowSpecOutOfOrder fires when a FlowSpec rule is relayed
	// before its UPDATE or dropped because its source went down first.
	codeDoctorBGPRSFlowSpecOutOfOrder = "doctor-bgp-rs-flowspec-out-of-order"
	// codeDoctorBGPRSForwardDiscarded fires when an UPDATE forward is discarded
	// because no destination matched or the source session is down.
	codeDoctorBGPRSForwardDiscarded = "doctor-bgp-rs-forward-discarded"
	// codeDoctorBGPRSSourcePaused fires when a route-server source peer remains
	// paused or in backpressure past the grace threshold.
	codeDoctorBGPRSSourcePaused = "doctor-bgp-rs-source-paused"
	// codeDoctorBGPWithdrawalUntracked fires when a withdrawal inventory cannot
	// be updated, risking stale routes on route-server or reflector clients.
	codeDoctorBGPWithdrawalUntracked = doctorcode.WithdrawalUntracked

	exampleDoctorJSON     = "ze doctor '|' json"
	exampleShowErrors     = "ze show errors"
	exampleShowDiagPrefix = "ze show diagnostic "
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorBGPRSReplayStoreAbsent,
		Title: "Route server has no Adj-RIB-In replay store",
		Description: "`bgp-rs` is configured without `bgp-adj-rib-in` available in the plugin registry, so newly connected " +
			"route-server clients receive no existing unicast routes on peer-up and only receive FlowSpec routes. Remedy: " +
			"enable `bgp-adj-rib-in` in the build or configuration.",
		Examples: []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorBGPRSReplayStoreAbsent},
	},
	{
		Code:  codeDoctorBGPRSFlowSpecOutOfOrder,
		Title: "Route server FlowSpec rule arrived out of order or after source down",
		Description: "A FlowSpec validation rule was relayed before its corresponding UPDATE arrived, or was dropped because " +
			"the source peer went down first. Remedy: inspect recent errors with `ze show errors` and verify route-server " +
			"status with `ze show bgp rs | status`.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPRSFlowSpecOutOfOrder},
	},
	{
		Code:  codeDoctorBGPRSForwardDiscarded,
		Title: "Route server discarded a forwarded BGP UPDATE",
		Description: "The route server discarded an announcement or withdrawal forward because no destination matched or the " +
			"source peer went down. Discarded withdrawals are raised as error events because clients may retain stale routes. " +
			"Each source peer is reported at most once a minute, with the number of UPDATEs held back since the last report; " +
			"the first discarded withdrawal is reported at once. " +
			"Remedy: inspect route-server status with `ze show bgp rs | status` and check recent errors with `ze show errors`.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPRSForwardDiscarded},
	},
	{
		Code:  codeDoctorBGPRSSourcePaused,
		Title: "Route server source peer is paused under backpressure",
		Description: "A route-server source peer has remained paused or in worker backpressure for at least one second, " +
			"delaying forwarding of its updates to other clients. Remedy: inspect route-server queues and slow destination " +
			"peers with `ze show bgp rs | status`.",
		Examples: []string{exampleDoctorJSON, "ze show bgp rs | status", exampleShowDiagPrefix + codeDoctorBGPRSSourcePaused},
	},
	{
		Code:  codeDoctorBGPWithdrawalUntracked,
		Title: "BGP withdrawal inventory could not be updated",
		Description: "A route server or route reflector could not extract withdrawal records, lacked a negotiated encoding " +
			"context, or rejected a VPN path ID or identity while updating its withdrawal inventory, so clients may keep stale " +
			"routes. Remedy: reset the affected source peer session with `ze request peer <peer> teardown 4`.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPWithdrawalUntracked},
	},
}

// doctorEventCodes declares the transient report-bus event codes this package raises.
var doctorEventCodes = []diagnostic.EventCode{
	{Code: codeDoctorBGPRSFlowSpecOutOfOrder},
	{Code: codeDoctorBGPRSForwardDiscarded},
	{Code: codeDoctorBGPWithdrawalUntracked},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: rs: doctor code registration refused: " + err.Error())
		}
	}
	for _, ev := range doctorEventCodes {
		if err := diagnostic.RegisterEventCode(ev); err != nil {
			panic("BUG: rs: doctor event code registration refused: " + err.Error())
		}
	}
}
