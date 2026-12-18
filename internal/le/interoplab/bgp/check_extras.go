// Design: docs/architecture/testing/interop.md -- scenario-specific peer evidence.
// Related: checkers.go -- common session, route, and adjacency assertions.
// RFC: standards/rfc/short/rfc5709.md -- Section 3.2, the expired last key keeps verifying.
// RFC: standards/rfc/short/rfc3623.md -- Section 3.1, the broadcast helper names X by interface address.
package bgp

import (
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// The RFC 9136 IP Prefix route the EVPN scenarios announce with the ESI as
// its Overlay Index, and the fields FRR must show for it.
const (
	evpnOverlayESI           = "00:01:02:03:04:05:06:07:08:09"
	evpnOverlayPrefixAddress = "10.77.0.0"
	evpnOverlayPrefix        = evpnOverlayPrefixAddress + "/24"
	// frrEVPNOverlayRoute is how FRR keys the route in its EVPN table.
	frrEVPNOverlayRoute = "[5]:[0]:[24]:[" + evpnOverlayPrefixAddress + "]"
	// gobgpEVPNOverlayNLRI is GoBGP's JSON reading of the route's NLRI: the
	// ESI octets 00 01..09 (type 0, arbitrary) beside the prefix and an
	// all-zero GW IP. The A-D routes carry the same ESI, so the needle
	// spans the prefix to pin it on the IP Prefix route.
	gobgpEVPNOverlayNLRI = `"esi":"ESI_ARBITRARY | 01:02:03:04:05:06:07:08:09","etag":0,"prefix":"` + evpnOverlayPrefix + `","gateway":"0.0.0.0"`
)

// srPolicyRouteTargetGoBGP is the Route Target every SR Policy scenario
// configures, target:172.30.0.5:0, as gobgp-paths prints it through GoBGP's
// IPv4AddressSpecificExtended.MarshalJSON (test/interop/Dockerfile.gobgp,
// GoBGP v4.11.0 pkg/packet/bgp/bgp.go): type 1 is transitive
// IPv4-address-specific and sub-type 2 is Route Target (RFC 4360 Sections 3.2
// and 4). GoBGP's String() prints a Route Origin with the same value the same
// way, so only this typed form tells the two apart.
//
// RFC 9830 Section 1: "This is done by attaching one or more Route Target
// extended communities to the advertisement [RFC4360]."
const srPolicyRouteTargetGoBGP = `{"type":1,"subtype":2,"value":"172.30.0.5:0"}`

// The ospf-gr-helper-broadcast-frr facts. FRR's router-id in frr.conf, which is
// deliberately not its eth0 address, and the Ze counter whose "flushed" series
// exists only after a helper session was entered and ended by the flush.
const (
	ospfGRBroadcastFRRRouterID = "10.255.0.3"
	ospfGRHelperExitsMetric    = "ze_ospf_gr_helper_exits_total"
)

// FRR 10.7.1's prepare command persists GR state but does not restart ospfd.
// Signal only the prepared daemon; watchfrr owns its native restart, so no
// manual start can race supervision or restart zebra and the container.
const ospfGRSignalPrepared = `read -r previous < /var/run/frr/ospfd.pid; printf '%s\n' "$previous" > /tmp/ospfd-before-gr.pid; kill -TERM "$previous"`

// The existing Full wait MUST observe the replacement ospfd, not the original
// process between SIGTERM delivery and exit. Missing or unchanged PIDs fail
// this probe inside that same wait, with no extra retry or deadline.
const ospfGRReplacementNeighbor = `read -r previous < /tmp/ospfd-before-gr.pid; read -r current < /var/run/frr/ospfd.pid; test "$current" != "$previous"; exec vtysh -c 'show ip ospf neighbor'`

// Prefixes announced by FRR in bgp-policy-statement-multi-range-frr.
const (
	policyStmtPrimaryPrefix  = injectPrefixFirst
	policyStmtRegionalPrefix = "198.51.100.0/24"
	policyStmtNoExportPrefix = "192.0.2.0/24"
	policyStmtDeniedPrefix   = "203.0.113.0/24"
	policyStmtBirdNextHopZe  = "bgp_next_hop: " + zeLabAddress
)

var ospfAdjacencyContinuity = operation{
	kind:    opRequireAbsent,
	peer:    "ze",
	command: zeCommand("show metrics values"),
	absent:  []string{"ll-down"},
	proof:   []string{"ze_ospf_nsm_events_total", "exchange-done"},
}

var scenarioExtras = map[string][]operation{
	scenarioAS112OriginASFRR: {
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowAS112PrefixJSON}, contains: []string{as112DirectDelegationPrefix, "112"}},
		// BIRD's peer bird-internal sees Ze's global local AS (no asn local
		// override), so the path is exactly 65001. The whole line is matched,
		// so "65001 64512" or "650012" cannot pass.
		{kind: opRequireContains, peer: peerBIRD, command: []string{cmdBirdc, "show route for 192.175.48.0/24 all"}, contains: []string{as112DirectDelegationPrefix, "\tbgp_path: 65001\n"}},
	},
	"as112-redistribute-lab": {
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowAS112PrefixJSON}, contains: []string{as112DirectDelegationPrefix, "65001", "112"}},
	},
	// ze.conf sets `asn 65001` in place of the RFC 7534 default 112, and the FRR
	// session is iBGP, so the AS_PATH FRR holds is exactly [65001]. FRR 10.7.1
	// prints it as the "string" member of the path's "aspath" object
	// (aspath_str_update, bgpd/bgp_aspath.c, one `"key":value` per line), so the
	// closing quote pins the whole path: "65001 112", "112" and "64512 65001"
	// each fail it.
	"as112-redistribute-origin-custom-frr": {
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowAS112PrefixJSON}, contains: []string{as112DirectDelegationPrefix, `"string":"65001"`}},
	},
	"as112-redistribute-origin-frr": {
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowAS112PrefixJSON}, contains: []string{as112DirectDelegationPrefix, "112"}},
		{kind: opRequireContains, peer: peerBIRD, command: []string{cmdBirdc, "show route for 192.175.48.0/24 all"}, contains: []string{as112DirectDelegationPrefix, "65001", "112"}},
	},
	// Both ASNs exceed 65535 (ze 4200000001, FRR 4200000002). FRR 10.7.1's
	// bgp_show_peer (bgpd/bgp_vty.c) prints the configured remoteAs and localAs
	// as plain integers (asn_asn2json) and "4byteAs":"advertisedAndReceived"
	// only when both OPENs carried the RFC 6793 capability; an Established
	// session to remote AS 4200000001 proves ze's OPEN named that AS.
	"bgp-4byte-asn-frr": {
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowZeNeighborJSON}, contains: []string{`"remoteAs":4200000001`, `"localAs":4200000002`, `"4byteAs":"advertisedAndReceived"`, stateEstablished}},
	},
	// FRR 10.3 prints "Paths: (2 available, ...)" and one "AddPath ID: RX <id>,"
	// line per path, so the two identifiers ze wrote as 0.0.0.1 and 0.0.0.2
	// must arrive as 1 and 2.
	scenarioAddPathFRR: {
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show bgp ipv4 unicast 10.10.0.0/24"}, contains: []string{injectPrefixFirst, frrTwoPathsAvailable, "AddPath ID: RX 1,", "AddPath ID: RX 2,"}},
	},
	// RFC 7911 Section 3 reserves no Path Identifier value, so the identifier
	// ze writes as 0.0.0.0 is a path of its own: FRR holds two paths for the
	// prefix and prints "AddPath ID: RX 0," for the first. A sender that reads
	// 0 as "no identifier" leaves FRR one path, or none.
	scenarioAddPathZeroIDFRR: {
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show bgp ipv4 unicast 10.10.0.0/24"}, contains: []string{injectPrefixFirst, frrTwoPathsAvailable, "AddPath ID: RX 0,", "AddPath ID: RX 1,"}},
	},
	scenarioEVPNFRR: {
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowZeNeighborJSON}, contains: []string{"l2VpnEvpn", frrCapabilityNegotiated}},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show bgp l2vpn evpn"}, contains: []string{"00:11:22:33:44:55", "00:11:22:33:44:66"}, timeout: 30 * time.Second},
		// RFC 9136 Section 3.1: FRR accepts the IP Prefix route announced
		// with overlay-index esi. FRR 10.3.1 prints no type-5 ESI in its
		// "route type prefix", "route detail" or "rd <rd> overlay" views,
		// so bgp-evpn-gobgp asserts the ESI octets.
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show bgp l2vpn evpn route type prefix"}, contains: []string{frrEVPNOverlayRoute}, timeout: 30 * time.Second},
	},
	// RFC 7432 Section 8.2.1: the two configured Ethernet A-D per ES routes
	// reach GoBGP with the ESI Label each redundancy-mode requires. GoBGP
	// renders the three label octets as one 24-bit value: 001000 is 4096 and
	// 002000 is 8192.
	scenarioEVPNGoBGP: {
		{kind: opWaitContains, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", "evpn", "-j"}, contains: []string{"00:11:22:33:44:55", "00:11:22:33:44:66",
			`"subtype":1,"label":4096,"is_single_active":false`, `"subtype":1,"label":8192,"is_single_active":true`}, timeout: 30 * time.Second},
		// RFC 9136 Section 3.1: the IP Prefix route announced with
		// overlay-index esi reaches GoBGP with its non-zero ESI and a zero
		// GW IP in the NLRI.
		{kind: opWaitContains, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", "evpn", "-j"}, contains: []string{gobgpEVPNOverlayNLRI}, timeout: 30 * time.Second},
	},
	// RFC 9830 origination: both policies arrive with their NLRI fields, the
	// Binding SID label at the top of the 20-bit range, both Type A segment
	// labels exactly as configured, and the configured Route Target (RFC 9830
	// Section 4.2.1). Before a4fe1b70f3 Ze dropped the Route Target, and from
	// then until 79fa5db993 it refused the route; neither showed here until
	// the Route Target was asserted.
	scenarioSRPolicyGoBGP: {
		{kind: opWaitContains, peer: peerGoBGP, command: []string{cmdGoBGPPaths, gobgpAFIIPv4, gobgpSAFISRPolicy}, contains: []string{srPolicyOriginatedIPv4, srPolicyBindingSIDTop, srPolicySegmentLabel16, srPolicySegmentLabelTop, srPolicyOriginatedBSIDSRv6, srPolicyBindingSIDSRv6, srPolicyRouteTargetGoBGP}, timeout: 60 * time.Second},
		{kind: opWaitContains, peer: peerGoBGP, command: []string{cmdGoBGPPaths, gobgpAFIIPv6, gobgpSAFISRPolicy}, contains: []string{srPolicyOriginatedIPv6, srPolicyBindingSIDTop, srPolicySegmentLabel16, srPolicySegmentLabelTop, srPolicyRouteTargetGoBGP}, timeout: 60 * time.Second},
		{kind: opGoBGPSession, argument: zeLabAddress},
	},
	// RFC 9552 Section 8.2.2: valid BGP-LS Node and Link NLRIs reach GoBGP
	// intact with zero false positives, while a skipable malformed Link-State
	// NLRI sent beside a well-formed survivor is discarded by Ze before it can
	// reach GoBGP. Both valid controls and the survivor act as positive proofs
	// on the absence check, and Ze's peer detail counters require one
	// established connection with zero drops so a reset cannot pass vacuously.
	scenarioBGPLSReceiveGoBGP: {
		{kind: opWaitContains, peer: peerGoBGP, command: []string{cmdGoBGPPaths, gobgpAFIBGPLS, gobgpSAFIBGPLS}, contains: []string{bgplsReceivedNodeControl, bgplsReceivedLinkControl, bgplsReceivedNodeSurvivor}, timeout: 120 * time.Second},
		{kind: opRequireAbsent, peer: peerGoBGP, command: []string{cmdGoBGPPaths, gobgpAFIBGPLS, gobgpSAFIBGPLS}, absent: []string{bgplsReceivedNodeMalformed}, proof: []string{bgplsReceivedNodeControl, bgplsReceivedLinkControl, bgplsReceivedNodeSurvivor}},
		{kind: opGoBGPSession, argument: zeLabAddress},
		// RFC 9552 Section 8.2.2
		{kind: opRequireJSONFields, peer: "ze", command: zeCommand("show bgp peer | limit peer " + gobgpLabAddress), fields: map[string]string{zeFieldConnectionsEstablished: "1", zeFieldConnectionsDropped: "0"}},
	},
	// RFC 9830 Section 5: A, B and the control C arrive well-formed; A beside
	// a 13-octet NLRI is treat-as-withdraw, then B without attribute 23 is.
	// Each absence carries C as its proof, so a dead Ze-GoBGP session or a
	// reset injector session (Ze withdraws C with it, and the injector takes
	// one connection only) fails the step instead of passing it. GoBGP v4.11.0
	// refuses an NLRI of a length other than 96 or 192 bits (SRPolicyNLRI.
	// DecodeFromBytes, pkg/packet/bgp/sr_policy.go), maps the MP_REACH error to
	// AFI/SAFI disable and then turns that into a session reset
	// (pkg/server/fsm.go, handlingError). v3.31.0 kept the session instead, and
	// the revert-red recorded then (2026-10-21, commit f40f1fea9b) went red at
	// A's absence because GoBGP refused the UPDATE and kept A. On v4.10.0 the
	// same revert (2026-10-22) still goes red at A's absence, for another
	// reason: the reset drops C, the step's proof, and the injector has closed
	// by then, so the re-established session never gets C back. That verdict
	// rests on the injector's timing, so the last step reads Ze's own counters
	// for the GoBGP session: one connection established and none dropped,
	// which a reset over a relayed 13-octet NLRI cannot leave behind.
	scenarioSRPolicyMalformedReceiveGoBGP: {
		{kind: opWaitContains, peer: peerGoBGP, command: []string{cmdGoBGPPaths, gobgpAFIIPv4, gobgpSAFISRPolicy}, contains: []string{srPolicyReceivedA, srPolicyReceivedB, srPolicyReceivedControl}, timeout: 120 * time.Second},
		{kind: opWaitAbsent, peer: peerGoBGP, command: []string{cmdGoBGPPaths, gobgpAFIIPv4, gobgpSAFISRPolicy}, absent: []string{srPolicyReceivedA}, proof: []string{srPolicyReceivedControl}, timeout: 120 * time.Second},
		{kind: opWaitAbsent, peer: peerGoBGP, command: []string{cmdGoBGPPaths, gobgpAFIIPv4, gobgpSAFISRPolicy}, absent: []string{srPolicyReceivedB}, proof: []string{srPolicyReceivedControl}, timeout: 120 * time.Second},
		{kind: opRequireContains, peer: peerGoBGP, command: []string{cmdGoBGPPaths, gobgpAFIIPv4, gobgpSAFISRPolicy}, contains: []string{srPolicyReceivedControl}},
		{kind: opGoBGPSession, argument: zeLabAddress},
		// RFC 9830 Section 5
		{kind: opRequireJSONFields, peer: "ze", command: zeCommand("show bgp peer | limit peer " + gobgpLabAddress), fields: map[string]string{zeFieldConnectionsEstablished: "1", zeFieldConnectionsDropped: "0"}},
	},
	scenarioFlowspecFRR: {
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowZeNeighborJSON}, contains: []string{"ipv4Flowspec", frrCapabilityNegotiated}},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show bgp ipv4 flowspec json"}, contains: []string{peerPrefixFirst, peerPrefixSecond}, timeout: 30 * time.Second},
	},
	scenarioMEDIBGPPostSelectionRemovalGoBGP: {
		{kind: opWaitLogContains, peer: "ze", contains: []string{"RAW-MED-DROP: removed MULTI_EXIT_DISC"}, timeout: 120 * time.Second},
		{kind: opRequireContains, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", gobgpFamilyIPv4, medPrefix}, contains: []string{medPrefix, "65005", zeLabAddress, "Med: 100"}},
	},
	scenarioPathASNLeakFRR: {
		// FRR announces both prefixes in one batch, so waiting for the clean
		// route at BIRD does not prove ze has finished with the leaked one. The
		// delay is that settling time, and the query doubles as the proof that
		// ze answers `show rib bgp | sent-received` at all.
		{kind: opDelayRequireContains, peer: "ze", command: zeCommand(zeShowBGPRIB), contains: []string{pathASNCleanPrefix}, delay: 5 * time.Second},
		// The import chain rejected the leaked path before the route was cached,
		// so ze holds the clean prefix and not the leaked one.
		{kind: opRequireAbsent, peer: "ze", command: zeCommand(zeShowBGPRIB), absent: []string{pathASNLeakedPrefix}, proof: []string{pathASNCleanPrefix}},
		// And a foreign daemon downstream never saw it either. The clean prefix
		// is the proof, because it is the route ze DID relay on the same session:
		// a BIRD whose table is empty, or whose session never came up, cannot
		// satisfy it and cannot pass this absence by holding nothing.
		{kind: opBIRDRouteAbsent, argument: pathASNLeakedPrefix, proof: []string{pathASNCleanPrefix}},
		// The session survives the drop. That is the whole point of the filter:
		// a max-prefix teardown would take the clean route with the leak.
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: "ze_leak"},
	},
	"bgp-policy-import-export-frr": {
		// A WAIT, not an immediate read. BIRD reports the session Established as
		// soon as it is up, and the assertions above return at that instant,
		// which is one second before FRR has advertised anything. The needles
		// are the ones an immediate read carried, so this waits for the state it
		// already asserted and asserts nothing less.
		{kind: opWaitContains, peer: peerBIRD, command: []string{cmdBirdc, "show route for 10.39.1.0/24 all"}, contains: []string{"10.39.1.0/24", "bgp_local_pref: 250", "bgp_med: 77"}, timeout: 60 * time.Second},
		// The accepted prefix is the proof, because it is the route ze DID relay
		// on the same session: a BIRD whose table is empty, or whose session with
		// ze never came up, cannot satisfy it and cannot pass this absence by
		// holding nothing. The birdc banner satisfies every one of those states,
		// so it is not evidence that the export policy rejected anything.
		{kind: opBIRDRouteAbsent, argument: "10.39.2.0/24", proof: []string{"10.39.1.0/24"}},
	},
	"bgp-policy-statement-multi-range-frr": {
		// Primary and regional prefixes arrive from FRR in one session and split
		// into distinct LOCAL_PREF/community groups; eBGP export with immediate
		// action accept still rewrites NEXT_HOP to Ze (172.30.0.2) via trailing
		// next-hop:auto and preserves RFC 1997 NO_EXPORT suppression.
		{kind: opWaitContains, peer: peerBIRD, command: []string{cmdBirdc, "show route for " + policyStmtPrimaryPrefix + " all"}, contains: []string{policyStmtPrimaryPrefix, policyStmtBirdNextHopZe, "(65000,200)"}, timeout: 60 * time.Second},
		{kind: opWaitContains, peer: peerBIRD, command: []string{cmdBirdc, "show route for " + policyStmtRegionalPrefix + " all"}, contains: []string{policyStmtRegionalPrefix, policyStmtBirdNextHopZe, "(65000,150)"}, timeout: 60 * time.Second},
		{kind: opWaitContains, peer: "ze", command: zeCommand("show rib bgp | limit exact " + policyStmtPrimaryPrefix + " | received | json compact"), contains: []string{`"prefix":"` + policyStmtPrimaryPrefix + `"`, `"local-preference":{"optional":false,"partial":false,"transitive":true,"value":200}`}, timeout: 30 * time.Second},
		{kind: opWaitContains, peer: "ze", command: zeCommand("show rib bgp | limit exact " + policyStmtRegionalPrefix + " | received | json compact"), contains: []string{`"prefix":"` + policyStmtRegionalPrefix + `"`, `"local-preference":{"optional":false,"partial":false,"transitive":true,"value":150}`}, timeout: 30 * time.Second},
		// Confirm 192.0.2.0/24 entered Ze's RIB with LP 120 and NO_EXPORT
		// before asserting BIRD never received it, so RFC 1997 suppression is
		// non-vacuous.
		{kind: opWaitContains, peer: "ze", command: zeCommand("show rib bgp | limit exact " + policyStmtNoExportPrefix + " | received | json compact"), contains: []string{`"prefix":"` + policyStmtNoExportPrefix + `"`, `"local-preference":{"optional":false,"partial":false,"transitive":true,"value":120}`, `"community":{"optional":true,"partial":false,"transitive":true,"value":["no-export"]}`}, timeout: 30 * time.Second},
		{kind: opBIRDRouteAbsent, argument: policyStmtDeniedPrefix, proof: []string{policyStmtPrimaryPrefix, policyStmtRegionalPrefix}},
		{kind: opBIRDRouteAbsent, argument: policyStmtNoExportPrefix, proof: []string{policyStmtPrimaryPrefix, policyStmtRegionalPrefix}},
	},
	"bgp-relay-withdraw-nexthop-self-frr": relayWithdrawalExtras(injectPrefixFirst),
	"bgp-send-community-suppress-frr": {
		{kind: opRequireAbsent, peer: peerFRR, command: []string{cmdVtysh, "-c", "show bgp ipv4 unicast 10.52.0.0/24"}, absent: []string{suppressedCommunityFirst, suppressedCommunitySecond, suppressedCommunityThird, suppressedLargeCommunity}, proof: []string{"10.52.0.0/24"}},
		{kind: opRequireAbsent, peer: peerFRR, command: []string{cmdVtysh, "-c", "show bgp ipv4 unicast 10.52.1.0/24"}, absent: []string{suppressedCommunityFirst, suppressedCommunitySecond, suppressedCommunityThird, suppressedLargeCommunity}, proof: []string{"10.52.1.0/24"}},
		{kind: opRequireAbsent, peer: peerFRR, command: []string{cmdVtysh, "-c", "show bgp ipv4 unicast 10.52.2.0/24"}, absent: []string{suppressedCommunityFirst, suppressedCommunitySecond, suppressedCommunityThird, suppressedLargeCommunity}, proof: []string{"10.52.2.0/24"}},
		{kind: opRequireAbsent, peer: peerBIRD, command: []string{cmdBirdc, "show route for 10.52.0.0/24 all"}, absent: []string{birdExtendedCommunityAttribute, birdLargeCommunityAttribute}, proof: []string{"10.52.0.0/24", birdSuppressedCommunityFirst, birdSuppressedCommunitySecond}},
		{kind: opRequireAbsent, peer: peerBIRD, command: []string{cmdBirdc, "show route for 10.52.1.0/24 all"}, absent: []string{birdExtendedCommunityAttribute, birdLargeCommunityAttribute}, proof: []string{"10.52.1.0/24", birdSuppressedCommunityFirst, birdSuppressedCommunitySecond}},
		{kind: opRequireAbsent, peer: peerBIRD, command: []string{cmdBirdc, "show route for 10.52.2.0/24 all"}, absent: []string{birdExtendedCommunityAttribute, birdLargeCommunityAttribute}, proof: []string{"10.52.2.0/24", birdSuppressedCommunityFirst, birdSuppressedCommunitySecond}},
	},
	"bgp-srv6-frr": {
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowZeNeighborJSON}, contains: []string{"ipv6Vpn", frrCapabilityNegotiated}},
		// FRR 10.7.1 never exports the default instance's route on its own
		// (srv6IneligibleReexport): the first re-export requests the SID, the
		// second exports the route.
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", srv6IneligibleBGPState}, contains: []string{srv6IneligibleLocatorHeld}, timeout: 60 * time.Second},
		{kind: opExec, peer: peerFRR, command: srv6IneligibleReexport},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", srv6IneligibleBGPState}, contains: []string{srv6IneligibleSIDHeld}, timeout: 60 * time.Second},
		{kind: opExec, peer: peerFRR, command: srv6IneligibleReexport},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowBGPIPv6VPN}, contains: []string{srv6ExportedPrefix}, timeout: 30 * time.Second},
		{kind: opWaitJSONFields, peer: "ze", command: zeCommand("show rib bgp | sent-received | count"), minimum: map[string]int{"count": 1}, timeout: 30 * time.Second},
		{kind: opWaitContains, peer: "ze", command: zeCommand("show rib bgp | received"), contains: []string{srv6ExportedPrefix}, timeout: 30 * time.Second},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	// GoBGP 3.31 was recorded keeping one Multiprotocol capability per AFI, so
	// of ipv4-unicast and l3vpn-ipv4-unicast (both AFI 1) only one family
	// carried routes. Ze's VPN routes and its unicast route both reaching
	// GoBGP's RIB prove v4.11.0 negotiated both families.
	scenarioVPNGoBGP: {
		{kind: opWaitContains, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", "vpnv4", "-j"}, contains: []string{peerPrefixFirst, peerPrefixSecond}, timeout: 30 * time.Second},
		{kind: opWaitContains, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", gobgpFamilyIPv4, "-j"}, contains: []string{vpnSameAFIUnicastPrefix}, timeout: 30 * time.Second},
	},
	// RFC 7854 Section 4.1 message types Ze's sender delivered, as the lab
	// collector recorded them by kind name in bmpCollectorStatusPath: the
	// Initiation, the Peer Up for FRR and a Route Monitoring
	// (bmpCollectorRequired). The wait covers one refused dial and the delivery
	// after it: Ze redials a collector that refused it after 30 s
	// (reconnectMin, internal/component/bgp/plugins/bmp/sender.go).
	"bmp-frr": {
		{kind: opWaitContains, peer: peerBMP, command: []string{cmdCat, bmpCollectorStatusPath}, contains: bmpCollectorStatusNeedles(), timeout: 120 * time.Second},
	},
	// RFC 7854 Section 4.8, read back by a collector that is not ze. Every
	// field the pipeline filters on is pmacct's reading of ze's bytes: the
	// message type it parsed, the peer it attributed the report to, the
	// per-peer flags, and the stat type named out of pmacct's own table.
	scenarioStatisticsPMACCT: {
		{kind: opWaitContains, peer: peerPMACCT, command: []string{"sh", "-c", pmacctStatisticsReport},
			contains: []string{pmacctDuplicateCounterName}, timeout: 60 * time.Second},
		{kind: opWaitContains, peer: peerPMACCT, command: []string{"sh", "-c", pmacctStatisticsPeriodic},
			contains: []string{"periodic"}, timeout: 60 * time.Second},
	},
	"isis-auth-frr": {
		{kind: opDelayRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowISISNeighbor}, contains: []string{"Up"}, delay: 5 * time.Second},
	},
	"isis-dualstack-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowISISDatabase}, contains: []string{"ze-ds"}, timeout: 60 * time.Second},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show ipv6 route isis"}, contains: []string{isisDualStackZePrefix}, timeout: 60 * time.Second},
	},
	"isis-redist-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show ip route isis"}, contains: []string{peerPrefixFirst}, timeout: 60 * time.Second},
		// IS-IS -> BGP: FRR's own IS-IS prefix, learned by Ze over the adjacency,
		// reaches gobgp's RIB through `destination bgp { import isis }`. gobgp is
		// a third router, so the route's next hop (FRR) is not the peer itself.
		{kind: opGoBGPSession, argument: zeLabAddress},
		{kind: opWaitContains, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", gobgpFamilyIPv4}, contains: []string{isisRedistFRRPrefix}, timeout: 90 * time.Second},
	},
	"ospf-ldp-sync-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show ip ospf database router 172.30.0.2"}, contains: []string{frrLabAddress, "TOS 0 Metric: 65535"}, timeout: 45 * time.Second},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show ip ospf database router 172.30.0.2"}, contains: []string{frrLabAddress, "TOS 0 Metric: 10"}, timeout: 120 * time.Second},
	},
	"ospf-multiinstance-frr": {
		{kind: opWaitContains, peer: peerBIRD, command: []string{cmdBirdc, "show ospf neighbors ospf5"}, contains: []string{ospfStateFull}, timeout: 120 * time.Second},
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{zeLabAddress, ospfStateFull}},
		{kind: opDelayRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, delay: 5 * time.Second},
	},
	"ospf-nbma-frr": {
		{kind: opWaitContainsAny, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFDatabaseNetwork}, contains: []string{zeLabAddress, frrLabAddress}, timeout: 60 * time.Second},
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFDatabaseRouter}, contains: []string{zeLabAddress}},
		{kind: opDelayRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, delay: 5 * time.Second},
	},
	"ospf-ptmp-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFDatabaseRouter}, contains: []string{zeLabAddress}, timeout: 60 * time.Second},
		// RFC 2328 Section 9.5: a point-to-multipoint interface elects no
		// Designated Router, so no router originates a network-LSA and FRR omits
		// the whole "Net Link States" section from `show ip ospf database`. FRR
		// prints that section with one row for each network-LSA it holds, so the
		// heading appears the moment a DR election produces one.
		//
		// ze's router id is the proof, because it is the advertising router of the
		// router-LSA FRR holds only over a working adjacency: an empty database, a
		// dead session, and a peer that received nothing each fail it, and none of
		// them can pass this absence by holding nothing. The section heading of the
		// type-filtered `show ip ospf database network` satisfies every one of
		// those states, so it is not evidence that a DR election was avoided.
		{kind: opRequireAbsent, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFDatabase}, absent: []string{"Net Link States"}, proof: []string{zeLabAddress}},
		{kind: opDelayRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, delay: 5 * time.Second},
	},
	// ze, the elected DIS (priority 100 over FRR's 64), originates the LAN's
	// pseudo-node LSP. FRR 10.7.1 prints an LSP ID as <hostname>.<pseudo-id>-<fragment>
	// in lowercase hex (lspid_print, isisd/isis_lsp.c), naming ze by its TLV 137
	// hostname ze-lan. ze numbers the pseudo-node circuit ID * 2 + level
	// (nonZeroCircuitPseudonode, internal/plugins/isis/dis_wiring.go), and eth0 holds
	// circuit ID 1 or 2 by start order, so one of these four is ze's pseudo-node
	// at level 1 or 2. ze's own LSP, ze-lan.00-00, matches none of them.
	"isis-lan-dis-frr": {
		{kind: opWaitContainsAny, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowISISDatabase}, contains: []string{"ze-lan.03-00", "ze-lan.04-00", "ze-lan.05-00", "ze-lan.06-00"}, timeout: 60 * time.Second},
		{kind: opDelayRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowISISNeighbor}, contains: []string{"Up"}, delay: 5 * time.Second},
	},
	"ospf-broadcast-frr": {
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{"Full/", "DR"}},
		// FRR spells the section "Net Link States", and it prints that heading for
		// every area whatever the area holds, so the heading alone says only that
		// vtysh answered. ze's router id is the network-LSA content: ze.conf gives
		// ze OSPF priority 100 so ze wins the election, and FRR reads back ze as
		// the link state id and as an attached router of the LSA ze originated.
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFDatabaseNetwork}, contains: []string{"Net Link States", zeLabAddress}, timeout: 60 * time.Second},
	},
	"ospf-gr-frr": {
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFDatabaseRouter}, contains: []string{zeLabAddress}},
		{kind: opExec, peer: peerFRR, command: []string{cmdVtysh, "-c", "graceful-restart prepare ip ospf"}},
		{kind: opExec, peer: peerFRR, command: []string{"sh", shellErrexitCommand, ospfGRSignalPrepared}},
		{kind: opWaitContains, peer: peerFRR, command: []string{"sh", shellErrexitCommand, ospfGRReplacementNeighbor}, contains: []string{ospfStateFull}, timeout: 30 * time.Second},
		{kind: opDelayRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, delay: 5 * time.Second},
	},
	"ospf-multiaf-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6DatabaseRouter}, contains: []string{zeLabAddress}, timeout: 60 * time.Second},
		{kind: opDelayRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, delay: 5 * time.Second},
	},
	// The interop proof for the OSPF accept-lifetime receive window. FRR signs
	// correctly with the shared key, so nothing is wrong on the wire; Ze's copy of
	// that key is outside its accept-lifetime, so Ze refuses every packet and the
	// adjacency stays below Full. The 45-second delay is longer than the 40-second
	// dead interval, so an adjacency that was going to form has had the time. Ze's
	// own Hellos keep reaching FRR throughout, which is what the zeLabAddress proof
	// anchor asserts: absence of "Full" means refused, not silent.
	"ospf-accept-lifetime-frr": {
		{kind: opDelayRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{zeLabAddress}, delay: 45 * time.Second},
		{kind: opRequireAbsent, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, absent: []string{ospfStateFull}, proof: []string{zeLabAddress}},
		{kind: opRequireContains, peer: "ze", command: zeCommand("show ospf interface"), contains: []string{"\"neighbor-count\": 0"}},
	},
	// The interop proof for RFC 5709 Section 3.2 on receive. Ze's only key has a
	// send-lifetime and an accept-lifetime that both closed in 2020, so it is the
	// chain's expired last key: Ze keeps signing with it (selectSendKey) and keeps
	// verifying FRR with it (lastKeyExtendedIndex). The base operation waits for
	// FRR's Full; Ze's own neighbor table must agree, and the 45-second delay
	// outlasts the 40-second dead interval, so a Full that verification could not
	// hold would have dropped by then. Without the receive extension Ze refuses
	// every FRR packet and FRR never leaves Init, so the base wait goes red.
	"ospf-accept-lifetime-last-key-frr": {
		{kind: opRequireContains, peer: "ze", command: zeCommand("show ospf neighbor"), contains: []string{zeOSPFNeighborFull}},
		{kind: opDelayRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, delay: 45 * time.Second},
		{kind: opRequireContains, peer: "ze", command: zeCommand("show ospf neighbor"), contains: []string{zeOSPFNeighborFull}},
	},
	// Ze as RFC 3623 helper on a broadcast segment, against FRR's real planned
	// restart. FRR's router-id is not its eth0 address, so Ze finds the helped
	// neighbor only by matching the Grace-LSA's IP interface address TLV against
	// neighbor addresses (graceRestarterV4). No helper exit exists before the
	// restart; after it, the flush of FRR's Grace-LSA must end a helper session
	// with reason "flushed", which only a session that was entered and matched by
	// the flushed body can produce. strict-lsa-checking is off in ze.conf, and the
	// 100-second wait is shorter than the 120-second grace period, so neither a
	// topology-change nor a grace-expiry exit can stand in for it. Both spellings
	// of the series are accepted because the metrics text arrives inside a JSON
	// string. This proves acceptance of FRR's Grace-LSA, not the 50044040c5
	// identity fix: an honest FRR names itself in both the TLV and the Advertising
	// Router, so the pre-fix lookup passes too (ze.conf header).
	"ospf-gr-helper-broadcast-frr": {
		{kind: opWaitContains, peer: "ze", command: zeCommand("show ospf neighbor"), contains: []string{zeOSPFNeighborFull, ospfGRBroadcastFRRRouterID}, timeout: 60 * time.Second},
		{kind: opRequireAbsent, peer: "ze", command: zeCommand("show metrics values"), absent: []string{ospfGRHelperExitsMetric}, proof: []string{"ze_ospf_nsm_events_total"}},
		{kind: opExec, peer: peerFRR, command: []string{cmdVtysh, "-c", "graceful-restart prepare ip ospf"}},
		{kind: opExec, peer: peerFRR, command: []string{"sh", shellErrexitCommand, ospfGRSignalPrepared}},
		{kind: opWaitContainsAny, peer: "ze", command: zeCommand("show metrics values"), contains: []string{
			ospfGRHelperExitsMetric + `{family=\"ipv4\",reason=\"flushed\"}`,
			ospfGRHelperExitsMetric + `{family="ipv4",reason="flushed"}`,
		}, timeout: 100 * time.Second},
		{kind: opWaitContains, peer: peerFRR, command: []string{"sh", shellErrexitCommand, ospfGRReplacementNeighbor}, contains: []string{ospfStateFull}, timeout: 60 * time.Second},
		{kind: opRequireContains, peer: "ze", command: zeCommand("show ospf neighbor"), contains: []string{zeOSPFNeighborFull, ospfGRBroadcastFRRRouterID}},
	},
	// The interop proof for OSPF auto-cost: FRR reads the metric Ze derived out of
	// Ze's Router-LSA. Ze sets no `cost` on eth0 and a reference-bandwidth of
	// 470000 Mbit/s; eth0 is a Docker veth, whose driver declares 10 Gbit/s, so the
	// kernel reports 10000 and the derived cost is 47. Ze advertised 1 for every
	// interface with no `cost` before auto-cost existed, so the peer's view of 47 is
	// what discriminates the feature from its absence.
	// The native reload fixture supplies an explicit cost after Full. Restoring
	// the initial config removes that leaf. Each reload must reach FRR's LSDB.
	// InterfaceDown records ll-down in the persistent NSM event counter, so its
	// absence catches even a reset that has already re-established Full.
	"ospf-auto-cost-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFDatabaseRouter}, contains: []string{zeLabAddress, "Metric: 47"}, timeout: 60 * time.Second},
		{kind: opRequireContains, peer: "ze", command: zeCommand("show ospf interface"), contains: []string{"\"cost\": 47"}},
		ospfAdjacencyContinuity,
		{kind: opExec, peer: "ze", command: []string{"sh", "-c", "cp " + zeMountedReloadConfig + " " + zeRunningConfig}},
		{kind: opSignal, peer: "ze", argument: signalHUP},
		{kind: opWaitContains, peer: "ze", command: zeCommand("show ospf interface"), contains: []string{"\"cost\": 17"}, timeout: 30 * time.Second},
		{kind: opRequireContains, peer: "ze", command: zeCommand("show ospf neighbor"), contains: []string{zeOSPFNeighborFull}},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFDatabaseRouter}, contains: []string{zeLabAddress, "Metric: 17"}, timeout: 30 * time.Second},
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}},
		ospfAdjacencyContinuity,
		{kind: opExec, peer: "ze", command: []string{"sh", "-c", "cp " + zeMountedConfig + " " + zeRunningConfig}},
		{kind: opSignal, peer: "ze", argument: signalHUP},
		{kind: opWaitContains, peer: "ze", command: zeCommand("show ospf interface"), contains: []string{"\"cost\": 47"}, timeout: 30 * time.Second},
		{kind: opRequireContains, peer: "ze", command: zeCommand("show ospf neighbor"), contains: []string{zeOSPFNeighborFull}},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFDatabaseRouter}, contains: []string{zeLabAddress, "Metric: 47"}, timeout: 30 * time.Second},
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}},
		ospfAdjacencyContinuity,
	},
	"ospf-p2p-frr": {
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show ip ospf interface"}, contains: []string{"POINTOPOINT"}},
		{kind: opDelayRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, delay: 5 * time.Second},
	},
	// RFC 2328 Section 8.1: Ze sources its packets from the donor, FRR runs
	// the link unnumbered, and each side routes to the other's donor through
	// the link, Ze with the on-link gateway FRR also installs.
	"ospf-p2p-unnumbered-frr": {
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show ip ospf interface eth0"}, contains: []string{"UNNUMBERED", "POINTOPOINT"}},
		{kind: opRequireContains, peer: "ze", command: zeCommand("show ospf neighbor"), contains: []string{zeOSPFNeighborFull, frrUnnumberedDonor}},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show ip route " + zeUnnumberedDonor + "/32"}, contains: []string{"Known via \"ospf\"", "eth0"}, timeout: 30 * time.Second},
		{kind: opWaitContains, peer: "ze", command: []string{"ip", "-4", ipObjectRoute, ipActionShow, frrUnnumberedDonor}, contains: []string{"via " + frrUnnumberedDonor + " dev eth0", "onlink"}, timeout: 30 * time.Second},
		{kind: opDelayRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, delay: 5 * time.Second},
	},
	"ospf-debug-inject-frr": {
		{kind: opExec, peer: "ze", command: zeCommand("debug ospf inject enable")},
		{kind: opExec, peer: "ze", command: zeCommand("debug ip ospf inject opaque scope area id 1 hex 0001000401020304")},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFDatabaseOpaqueArea}, contains: []string{"1"}, timeout: 60 * time.Second},
		{kind: opExec, peer: "ze", command: zeCommand("debug ip ospf inject opaque scope area id 1 withdraw")},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 30 * time.Second},
	},
	// The injected Intra-Area-Prefix LSA (RFC 5340 A.4.10) carries one prefix,
	// 2001:db8:99::/64, referencing Ze's Router-LSA: #Prefixes 1, Referenced
	// LS Type 0x2001, Referenced Link State ID 0, Referenced Advertising Router
	// 172.30.0.2, then PrefixLength 64, PrefixOptions 0, Metric 10 and the
	// prefix's 8 octets. FRR drops a shorter body (ospf6_lsa_examin refuses an
	// Intra-Area-Prefix LSA under OSPF6_INTRA_PREFIX_LSA_MIN_SIZE, 12 octets),
	// and its database summary names a known type by its short name (INP,
	// ospf6_lstype_short_name) and prints one line per prefix, so the prefix
	// is what shows FRR filed the LSA, and its absence after the withdraw that
	// FRR accepted the MaxAge flush.
	"ospfv3-debug-inject-frr": {
		{kind: opExec, peer: "ze", command: zeCommand("debug ospf inject enable")},
		{kind: opExec, peer: "ze", command: zeCommand("debug ipv6 ospf inject lsa scope area type 0x2009 id 1 hex 0001200100000000ac1e00024000000a20010db800990000")},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show ipv6 ospf6 database"}, contains: []string{"2001:db8:99::/64"}, timeout: 60 * time.Second},
		{kind: opExec, peer: "ze", command: zeCommand("debug ipv6 ospf inject lsa scope area type 0x2009 id 1 withdraw")},
		// FRR keeps a flushed LSA in its database at age 3600 and removes it from
		// a timer it starts on receipt, 60 s, and starts again while a neighbor is
		// in Exchange or Loading or the LSA is still held (ospf6_maxage_remove and
		// ospf6_maxage_remover, ospf6d/ospf6_top.c, FRR 10.7.1). The wait covers
		// two of those periods.
		{kind: opWaitAbsent, peer: peerFRR, command: []string{cmdVtysh, "-c", "show ipv6 ospf6 database"}, absent: []string{"2001:db8:99::/64"}, proof: []string{"Area Scoped Link State Database"}, timeout: 130 * time.Second},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, timeout: 30 * time.Second},
	},
	"ospfv3-debug-decode-frr": {
		{kind: opRequireContains, peer: "ze", command: zeCommand("show ospf ipv6 database | limit address-family ipv6-unicast | recursive"), contains: []string{"\"router\"", "\"scope\"", "\"decoded\""}},
	},
	// ospf-ext-prefix-link-frr is a bespoke checker (check_ospf_ext_prefix_link.go):
	// it binds each Extended LSA type to its advertising router, which a substring
	// match over the whole answer cannot.
	"ospf-opaque-frr": {
		{kind: opWaitContains, peer: "ze", command: zeCommand("show ospf database | limit type opaque-area"), contains: []string{frrLabAddress}, timeout: 60 * time.Second},
		{kind: opDelayRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, delay: 5 * time.Second},
	},
	"ospf-ri-frr": {
		{kind: opRequireContains, peer: "ze", command: zeCommand("show ospf database router-information"), contains: []string{zeLabAddress}},
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFDatabaseOpaqueArea}, contains: []string{zeLabAddress}},
		{kind: opDelayRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, delay: 5 * time.Second},
	},
	"ospf-sr-frr": {
		{kind: opRequireContains, peer: "ze", command: zeCommand("show ospf segment-routing"), contains: []string{"16000", zeLabAddress}},
		{kind: opWaitContains, peer: "ze", command: []string{"ip", "-f", ipFamilyMPLS, ipObjectRoute, ipActionShow, "16100"}, contains: []string{"16100"}, timeout: 60 * time.Second},
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show ip ospf database segment-routing"}, contains: []string{zeLabAddress}},
		// Ze's own no-PHP Prefix-SID. FRR 10.7.1 keeps the label: sr_prefix_out_label
		// (ospfd/ospf_sr.c) answers Ze's SRGB plus the index when the NP-Flag is set and
		// the E-Flag is clear, ospf_zebra_update_prefix_sid puts it on the RIB route, and
		// zebra/zebra_vty.c prints it there as ", label 16201". The capture holds labelled
		// packets alone (prepareOSPFSR), and the ping needs Ze to pop and answer.
		{kind: opWaitContains, peer: "ze", command: []string{"ip", "-f", ipFamilyMPLS, ipObjectRoute, ipActionShow, ospfSROwnLabel}, contains: []string{ospfSROwnLabel + " dev lo"}, timeout: 60 * time.Second},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show ip route " + ospfSROwnPrefix}, contains: []string{"label " + ospfSROwnLabel}, timeout: 60 * time.Second},
		{kind: opExec, peer: peerFRR, command: []string{cmdPing, "-n", "-c", "3", "-W", "2", ospfSROwnHost}},
		{kind: opWaitContains, peer: "ze", command: []string{cmdCat, srOwnSIDCapture}, contains: []string{"(label " + ospfSROwnLabel + ",", "> " + ospfSROwnHost + ": ICMP echo request"}, timeout: 10 * time.Second},
		{kind: opDelayRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, delay: 5 * time.Second},
	},
	"ospfv3-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6DatabaseRouter}, contains: []string{zeLabAddress}, timeout: 60 * time.Second},
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}},
		{kind: opDelayRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, delay: 5 * time.Second},
	},
	"ospfv3-gr-frr": {
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}},
		{kind: opDelayRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, delay: 5 * time.Second},
	},
	"ospfv3-ptmp-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6DatabaseRouter}, contains: []string{zeLabAddress}, timeout: 60 * time.Second},
		{kind: opDelayRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, delay: 5 * time.Second},
	},
	"ospfv3-broadcast-frr": {
		// RFC 5340 Section 4.4.3.3: a network-LSA is originated for a link whose
		// Designated Router "is fully adjacent with at least one other router on
		// the link". FRR can therefore show its own side Full before Ze's LSA
		// reaches it, so this waits instead of reading once.
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show ipv6 ospf6 database network"}, contains: []string{zeLabAddress}, timeout: 60 * time.Second},
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show ipv6 ospf6 database link"}, contains: []string{zeLabAddress}},
	},
	"ospfv3-nssa-redist-frr": {
		// RFC 3101 Section 2.4: "NSSA AS boundary routers may only originate
		// Type-7 LSAs into NSSAs." FRR's route table cannot show that: ospf6_route_show
		// prints a type-7-derived route with the same "E1"/"E2" path type as a
		// type-5 one (ospf6_path_type_substr, FRR 10.3.1 and 10.7.1 alike), and no
		// "NSSA" token at all. The LSA type is read from the database instead,
		// filtered to type-7 LSAs that ze (router-id 172.30.0.2) originated, so
		// the prefix appears only when ze sent it as an NSSA-LSA.
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show ipv6 ospf6 database type-7 adv-router " + zeLabAddress}, contains: []string{ospf6NSSAPrefix, "Type7"}},
		// RFC 3101 Section 2.3: an AS-External-LSA is never flooded into an NSSA,
		// so FRR's AS-scoped database holds no LSA at all and its "ASE" type token
		// appears nowhere in the database listing. ze's redistributed prefix is the
		// proof, because FRR holds it only as the payload of the type-7 NSSA-LSA ze
		// originated over a working adjacency: an empty database, a dead session,
		// and a peer that received nothing each fail it, and none of them can pass
		// this absence by holding nothing. A type name spelled in the section
		// heading satisfies every one of those states, so it is not evidence that
		// the type-5 leak was avoided.
		{kind: opRequireAbsent, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Database}, absent: []string{"ASE"}, proof: []string{ospf6NSSAPrefix, zeLabAddress}},
	},
	// FRR ospf6d implements no Router Information LSA: RI lives only in ospfd
	// (ospf_ri.c), ospf6d installs no handler for function code 12
	// (OSPF6_LSTYPE_SIZE is 0x000c) and has no `router-info` or
	// `database router-information` command. It stores and floods Ze's RI
	// LSAs as unknown types because their U-bit is set (RFC 5340 A.4.2.1),
	// and its detail view names an unknown type by its hex code
	// (ospf6_lstype_name), so 0xa00c (area scope) and 0xc00c (AS scope)
	// under Ze's advertising router show FRR kept both.
	"ospfv3-ri-frr": {
		{kind: opRequireContains, peer: "ze", command: zeCommand("show ospf database router-information"), contains: []string{zeLabAddress}},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show ipv6 ospf6 database adv-router * " + zeLabAddress + " detail"}, contains: []string{"Type: 0xa00c", "Type: 0xc00c"}, timeout: 60 * time.Second},
		{kind: opDelayRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, delay: 5 * time.Second},
	},
	scenarioRPKIFRR: {
		{kind: opFRRRoute, argument: "9.43.0.0/24"},
		{kind: opFRRRoute, argument: "10.43.0.0/24"},
		{kind: opFRRRoute, argument: "11.43.0.0/24"},
		{kind: opWaitRPKI, peer: "ze", command: []string{cmdCat, "/tmp/rpki-check.json"}, timeout: 60 * time.Second},
	},
	scenarioShutdownCeaseFRR: {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdCat, frrLogPath}, contains: []string{"Cease", "Administrative Shutdown"}, timeout: 30 * time.Second},
	},
}

func relayWithdrawalExtras(prefix string) []operation {
	var evidence textbuf.Buffer
	update := evidence.Str("rcvd UPDATE about ").Str(prefix).String()
	return []operation{
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdCat, frrLogPath}, contains: []string{update, frrWithdrawnMarker}, timeout: 90 * time.Second},
		{kind: opRequireAbsent, peer: peerFRR, command: []string{cmdCat, frrLogPath}, absent: []string{"Missing well-known attribute", "rcvd UPDATE with errors in attr"}, proof: []string{update, frrWithdrawnMarker}},
	}
}

func zeCommand(command string) []string {
	return []string{"ze", zeCLICommand, "-c", command, "--user", "interop", "--format", "json"}
}
