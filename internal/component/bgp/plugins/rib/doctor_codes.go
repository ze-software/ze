// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/bgp/plugins/rib.

package rib

import (
	"github.com/ze-software/ze/internal/core/bgp/doctorcode"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

const (
	codeDoctorBGPSelectedOutput      = "doctor-bgp-selected-output"
	codeDoctorBGPNextHopUnresolvable = "doctor-bgp-next-hop-unresolvable"
	codeDoctorBGPSRv6SIDUnresolvable = "doctor-bgp-srv6-sid-unresolvable"
	// codeDoctorBGPNextHopMetrics aliases the doctor-bgp-next-hop-metrics code
	// already registered alongside its event code in register.go so it is never
	// registered twice at init.
	codeDoctorBGPNextHopMetrics = codeRemoteMetricFailure

	// codeDoctorBGPFamilyUnstorable fires when a peer configures or negotiates
	// an address family that has no registered NLRI splitter.
	codeDoctorBGPFamilyUnstorable = "doctor-bgp-family-unstorable"
	// codeDoctorBGPNLRIUnsplittable fires when a route store cannot split a
	// received NLRI section for a peer and family.
	codeDoctorBGPNLRIUnsplittable = doctorcode.NLRIUnsplittable
	// codeDoctorBGPRIBGateUnannounced fires when a FlowSpec or validation gate
	// was not announced or a gate query was not sent.
	codeDoctorBGPRIBGateUnannounced = doctorcode.RIBGateUnannounced
	// codeDoctorBGPBestChangeUntracked fires when the best-change previous-state
	// interner table reaches capacity and latches overflow.
	codeDoctorBGPBestChangeUntracked = "doctor-bgp-best-change-untracked"
	// codeDoctorBGPRIBEventNotEmitted fires when a best-change, FlowSpec,
	// validation, or replay-request event could not be emitted.
	codeDoctorBGPRIBEventNotEmitted = doctorcode.RIBEventNotEmitted
	// codeDoctorBGPNextHopSelfExcluded fires when an Adj-RIB-In candidate carries
	// this speaker's own address as NEXT_HOP and is excluded per RFC 4271 Section 6.3.
	codeDoctorBGPNextHopSelfExcluded = "doctor-bgp-next-hop-self-excluded"
	// codeDoctorBGPInjectNoSession fires when a route is injected for a peer that
	// has no active session or negotiated encoding context.
	codeDoctorBGPInjectNoSession = "doctor-bgp-inject-no-session"
	// codeDoctorBGPInjectedUpdateMalformed fires when a monitored peer's UPDATE,
	// injected under a protocol such as bmp, is malformed and RFC 7606 discards an
	// attribute, treats it as withdraw, or refuses it.
	codeDoctorBGPInjectedUpdateMalformed = "doctor-bgp-injected-update-malformed"
	// codeDoctorBGPSessionReadyFailed fires when a plugin cannot deliver its
	// session-ready report or peer-up receipt, leaving live forwards fenced.
	codeDoctorBGPSessionReadyFailed = doctorcode.SessionReadyFailed
	// codeDoctorBGPForwardRefused fires when the BGP engine refuses an
	// update-route or dispatch peer-action request.
	codeDoctorBGPForwardRefused = doctorcode.ForwardRefused
	// codeDoctorBGPRecoveryDestinationUntracked fires when ADD-PATH source-DOWN
	// recovery queries a destination that has no sent-route inventory in bgp-rib.
	codeDoctorBGPRecoveryDestinationUntracked = "doctor-bgp-recovery-destination-untracked"
	// codeDoctorBGPAggregateSuppressed is active while a configured
	// `bgp aggregate` has contributing routes and cannot be formed from them.
	codeDoctorBGPAggregateSuppressed = "doctor-bgp-aggregate-suppressed"
	// codeDoctorBGPRIBTableFull fires when an attribute table has no room for a
	// route that was received, sent, or made from another one.
	codeDoctorBGPRIBTableFull = "doctor-bgp-rib-table-full"
	// codeDoctorBGPRIBLongRead is active while one read keeps released attributes
	// from being freed.
	codeDoctorBGPRIBLongRead = "doctor-bgp-rib-long-read"

	exampleShowDoctor     = "ze show doctor"
	exampleDoctorJSON     = "ze doctor '|' json"
	exampleShowErrors     = "ze show errors"
	exampleShowDiagPrefix = "ze show diagnostic "
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorBGPSelectedOutput,
		Title: "BGP selected routes are unavailable",
		Description: "The deciding RIB could not record or send its selected routes. It refuses an incomplete snapshot rather than replaying old route data. " +
			"The runtime doctor finding names the original failure and the configured plugin instance. " +
			"Run the restart command in that finding to rebuild the selected state; use ze show errors to inspect the retained cause.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPSelectedOutput},
	},
	{
		Code:  codeDoctorBGPNextHopUnresolvable,
		Title: "BGP routes excluded by unresolvable next hop",
		Description: "One or more BGP routes in Adj-RIB-In carry a NEXT_HOP that cannot be resolved in the Loc-RIB " +
			"(or would become unresolvable if installed). Per RFC 4271 Section 9.1.2, these routes are excluded from " +
			"Phase 2 best-path selection while remaining retained in Adj-RIB-In so they enter selection automatically " +
			"once a covering route resolves the next hop. When the routes that lead to the next hop point back to it, the finding " +
			"says that the next hop resolves through itself (RFC 4271 Section 9.1.2.1): correct one of those routes. Inspect excluded routes with " +
			"ze show rib bgp | match next-hop-unresolvable and check interior reachability with ze show rib.",
		Examples: []string{
			unresolvedNextHopDoctorFix,
			"ze show rib",
			exampleShowDiagPrefix + codeDoctorBGPNextHopUnresolvable,
		},
		RelatedCodes: []string{codeDoctorBGPNextHopMetrics},
	},
	{
		Code:  codeDoctorBGPSRv6SIDUnresolvable,
		Title: "BGP routes excluded by unresolvable SRv6 Service SID",
		Description: "One or more BGP routes in Adj-RIB-In carry an SRv6 Service SID that cannot be resolved in the Loc-RIB " +
			"(or would become unresolvable if installed). Per RFC 9252 Sections 5 and 6, these routes are excluded from " +
			"Phase 2 best-path selection while remaining retained in Adj-RIB-In so they enter selection automatically " +
			"once a covering IPv6 locator route resolves the Service SID. Inspect excluded routes with " +
			"ze show rib bgp | match srv6-sid-unresolvable and check IPv6 locator reachability with ze show rib.",
		Examples: []string{
			unresolvedSRv6SIDDoctorFix,
			"ze show rib",
			exampleShowDiagPrefix + codeDoctorBGPSRv6SIDUnresolvable,
		},
		RelatedCodes: []string{codeDoctorBGPNextHopUnresolvable, codeDoctorBGPNextHopMetrics},
	},
	{
		Code:  codeDoctorBGPReceivedUpdateDropped,
		Title: "Received BGP UPDATEs dropped before the RIB",
		Description: "The BGP RIB received UPDATE messages from a peer that it could not store: the event carried no parsed " +
			"UPDATE or no negotiated peer AS, or its path attributes could not be read after the session layer accepted them. The routes those " +
			"UPDATEs carried are missing from best-path selection. This is a Ze defect: report the log line, which names " +
			"the peer and the reason, and check which routes are missing with ze show rib bgp.",
		Examples: []string{receivedDropFix, exampleShowDoctor, exampleShowDiagPrefix + codeDoctorBGPReceivedUpdateDropped},
	},
	{
		Code:  codeDoctorBGPFamilyUnstorable,
		Title: "BGP address family has no registered NLRI splitter",
		Description: "A peer configures or negotiated an address family that has no registered NLRI splitter, so routes of " +
			"that family are not stored in the RIB, not selected, not shown, and not re-sent. Remedy: load the plugin that " +
			"provides the family's NLRI codec or remove the family from the peer configuration.",
		Examples: []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorBGPFamilyUnstorable},
	},
	{
		Code:  codeDoctorBGPNLRIUnsplittable,
		Title: "Received BGP NLRI section could not be split for storage",
		Description: "A BGP route store could not split a received NLRI section into individual routes for a peer and address " +
			"family, so those routes were not stored or replayed. Remedy: inspect the peer session and stored routes with " +
			"`ze show bgp peer | limit ip <address>` and reset the peer if routes are missing.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPNLRIUnsplittable},
	},
	{
		Code:  codeDoctorBGPRIBGateUnannounced,
		Title: "BGP RIB FlowSpec or validation gate was not announced",
		Description: "A FlowSpec or validation gate could not be announced on the event bus, or a gate query could not be " +
			"sent, so downstream readers may not know whether route admission is gated. Remedy: inspect plugin health with " +
			"`ze show doctor` and restart the affected BGP plugin if the gate remains unannounced.",
		Examples: []string{exampleShowDoctor, exampleShowDiagPrefix + codeDoctorBGPRIBGateUnannounced},
	},
	{
		Code:  codeDoctorBGPBestChangeUntracked,
		Title: "BGP best-change tracker table overflowed",
		Description: "The BGP RIB's best-change previous-state interner reached its capacity for peers, next hops, or metrics, " +
			"so subsequent best-path changes cannot accurately track prior state for consumers. Remedy: inspect RIB scale with " +
			"`ze show rib bgp` and restart `bgp-rib` to clear the latched overflow.",
		Examples: []string{exampleShowDoctor, exampleShowDiagPrefix + codeDoctorBGPBestChangeUntracked},
	},
	{
		Code:  codeDoctorBGPRIBEventNotEmitted,
		Title: "BGP RIB event was not emitted to consumers",
		Description: "A best-change, FlowSpec, validation, or replay-request event could not be emitted, or a best-change " +
			"event lacked its path attributes, so downstream consumers such as BMP, FIB, or route servers may diverge from the " +
			"RIB. Remedy: inspect recent errors with `ze show errors` and check consumer state with `ze show doctor`.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPRIBEventNotEmitted},
	},
	{
		Code:  codeDoctorBGPNextHopSelfExcluded,
		Title: "BGP routes excluded because NEXT_HOP is this router's own address",
		Description: "One or more Adj-RIB-In candidate routes carry this speaker's own local address as NEXT_HOP and were " +
			"excluded from best-path selection per RFC 4271 Section 6.3. This exclusion is expected protocol behavior, and " +
			"explains why the affected routes are not selected. Remedy: inspect received routes with `ze show rib bgp` if the " +
			"peer is advertising this router's own address unexpectedly.",
		Examples: []string{exampleShowDoctor, exampleShowDiagPrefix + codeDoctorBGPNextHopSelfExcluded},
	},
	{
		Code:  codeDoctorBGPInjectNoSession,
		Title: "BGP route injected for a peer with no active session or encoding context",
		Description: "A route was injected for a peer that currently has no active session or negotiated encoding context, so " +
			"the extended-next-hop check was skipped. Remedy: inspect the peer state with `ze show bgp peer | limit ip <address>`.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPInjectNoSession},
	},
	{
		Code:  codeDoctorBGPInjectedUpdateMalformed,
		Title: "A monitored peer sent a malformed UPDATE, handled under RFC 7606",
		Description: "A router monitored over BMP sent an UPDATE from one of its peers with a malformed path attribute. " +
			"This is a fault of the monitored router or its peer, not of Ze. Ze handled the UPDATE as RFC 7606 requires: " +
			"it stored the routes without a malformed optional attribute (attribute-discard), withdrew the routes the " +
			"UPDATE named (treat-as-withdraw), or did not store the UPDATE (session-reset). The event names the monitored " +
			"peer key, the protocol, the verdict and the fault, and is raised at most once a minute for each peer and " +
			"verdict, with a count of the UPDATEs not reported in between. Inspect what was stored for that peer with " +
			"ze show rib bmp | limit peer <peer-key>, and report the fault to the operator of the " +
			"monitored router.",
		Examples: []string{exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPInjectedUpdateMalformed},
	},
	{
		Code:  codeDoctorBGPSessionReadyFailed,
		Title: "BGP session-ready report or peer-up receipt was not delivered",
		Description: "A BGP plugin could not deliver its session-ready report or did not receive a peer-up receipt, so the " +
			"End-of-RIB and the live forwards for that peer wait behind the replay fence. The fence falls 150 seconds after the " +
			"last progress, and both leave then. Remedy: inspect peer and plugin state with `ze show bgp peer | limit ip <address>` and reset the peer if " +
			"live forwards stay delayed.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPSessionReadyFailed},
	},
	{
		Code:  codeDoctorBGPForwardRefused,
		Title: "BGP engine refused an update-route or peer-action forward",
		Description: "The BGP engine refused an `update-route` or `dispatch peer-action` request from a BGP plugin, so the " +
			"destination peer did not receive the forwarded update or action. Remedy: inspect recent errors with `ze show errors` " +
			"and verify the destination peer session and bus permissions.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPForwardRefused},
	},
	{
		Code:  codeDoctorBGPRecoveryDestinationUntracked,
		Title: "BGP ADD-PATH recovery destination has no sent-route inventory in bgp-rib",
		Description: "Source-DOWN ADD-PATH recovery asked bgp-rib for the path identifiers advertised to a destination " +
			"peer that has never delivered sent-route events to bgp-rib, so no ADD-PATH withdrawal identifiers could be " +
			"named and the destination may retain stale routes from the departed source. Attach the destination peer " +
			"to bgp-rib for sent updates or reset the destination session to clear stale routes.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPRecoveryDestinationUntracked},
	},
	{
		Code:  codeDoctorBGPAggregateSuppressed,
		Title: "Configured BGP aggregate is not created",
		Description: "A prefix configured under `bgp aggregate` has contributing routes, and Ze cannot form the aggregate from them, " +
			"for example because their MULTI_EXIT_DISC values differ (RFC 4271 Section 9.2.2.2) or no usable next hop is local. " +
			"Ze announces no route for the prefix and installs no discard route for it. " +
			"The finding names the prefix and the reason, and it clears when the aggregate is created or its rule is removed.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPAggregateSuppressed},
	},
	{
		Code:  codeDoctorBGPRIBTableFull,
		Title: "The BGP RIB has no room for the attributes of routes",
		Description: "A table of route attributes is full. The message says which routes are concerned. " +
			"Received routes: Ze does not use a refused route. An older route that it replaces is removed too, because the peer no longer " +
			"announces it, and the best of the other routes is selected. Remedy: make the peer send fewer routes, " +
			"then reset its session with `ze request peer <peer> teardown 4` so that it sends them again. " +
			"Sent routes: the peer has them and keeps them, but Ze cannot send them again when the peer asks for a route refresh. " +
			"Remedy: reduce the routes that Ze holds, then reset the session of that peer. " +
			"Routes that Ze leaks or exports between network instances: the route is not made, and the older one is withdrawn. It comes back when the route that it is made from changes. " +
			"Routes of a monitored peer (BMP): `show rib` does not show them until the monitored router sends them again. " +
			"`ze show metrics pool` shows which table is full.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPRIBTableFull},
	},
	{
		Code:  codeDoctorBGPRIBLongRead,
		Title: "The BGP RIB cannot free the attributes of withdrawn routes",
		Description: "One read of the BGP RIB has lasted for more than 30 seconds, and nothing that it can still see is freed. Routes stay " +
			"correct, but memory grows while routes change. The message names what reads. The report goes when that read ends. " +
			"Remedy: when it does not go, restart the plugin with " + fixRestartConfiguredPlugin + ", and report it as a defect of Ze.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPRIBLongRead},
	},
}

// doctorEventCodes declares the report-bus codes this package raises: events,
// and the active warnings that are cleared when their problem ends.
var doctorEventCodes = []diagnostic.EventCode{
	{Code: codeDoctorBGPAggregateSuppressed},
	{Code: codeDoctorBGPRIBTableFull},
	{Code: codeDoctorBGPRIBLongRead},
	{Code: codeDoctorBGPNLRIUnsplittable},
	{Code: codeDoctorBGPRIBEventNotEmitted},
	{Code: codeDoctorBGPInjectNoSession},
	{Code: codeDoctorBGPInjectedUpdateMalformed},
	{Code: codeDoctorBGPSessionReadyFailed},
	{Code: codeDoctorBGPForwardRefused},
	{Code: codeDoctorBGPRecoveryDestinationUntracked},
}

// registerDoctorCodes registers this package's doctor diagnostic codes.
func registerDoctorCodes() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: rib: doctor code registration refused: " + err.Error())
		}
	}
	for _, ev := range doctorEventCodes {
		if err := diagnostic.RegisterEventCode(ev); err != nil {
			panic("BUG: rib: doctor event code registration refused: " + err.Error())
		}
	}
}
