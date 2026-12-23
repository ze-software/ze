// Design: docs/architecture/testing/interop.md -- typed scenario registry.
// Related: check_engine.go -- operation semantics and fail-closed assertions.
package bgp

import (
	"context"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	showTableJSON    = "show bgp ipv4 unicast json"
	zeInjectorASPath = "65001 65004"
	frrIPv4Unicast   = "ipv4 unicast"
	zeIPv4Unicast    = "ipv4/unicast"
)

// checkers returns the complete typed checker registry for test/interop/scenarios.
func checkers() map[string]interoplab.Checker {
	checkers := make(map[string]interoplab.Checker, len(scenarioOperations))
	for name := range scenarioOperations {
		scenarioName := name
		checkers[name] = func(ctx context.Context, check *interoplab.CheckContext) error {
			return checkScenario(ctx, check, scenarioName)
		}
	}
	for name, checker := range specialCheckers {
		checkers[name] = specialChecker(name, checker)
	}
	return checkers
}

// specialChecker runs a scenario-specific checker and attaches the peer logs
// to a bare error it returns, under assertion 0 because the checker named no
// assertion.
func specialChecker(name string, checker interoplab.Checker) interoplab.Checker {
	return func(ctx context.Context, check *interoplab.CheckContext) error {
		if err := checker(ctx, check); err != nil {
			return checkerFailure(ctx, check.Lab, name, 0, err)
		}
		return nil
	}
}

// bgpRoleFRROperations returns the steps of bgp-role-frr and its forked twin:
// FRR (local-role customer) reaches Established with Ze (import provider) and
// holds a route Ze advertised. FRR 10.7.1 bgp_role_violation (bgpd/bgp_open.c)
// sends a Role Mismatch NOTIFICATION for a Role that does not pair with its
// own, so a wrong Role from Ze keeps the session down. Each call returns a
// fresh slice, so the two scenarios never share an operation.
func bgpRoleFRROperations() []operation {
	return []operation{
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: peerPrefixFirst, timeout: 30 * time.Second},
		{kind: opFRRSession, argument: zeLabAddress},
	}
}

var scenarioOperations = map[string][]operation{
	"as112-community-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: as112DirectDelegationPrefix},
		{kind: opFRRRoute, argument: as112DNAMERedirectionPrefix},
		{kind: opFRRCommunity, argument: as112DirectDelegationPrefix, contains: []string{communityNoExport}},
		{kind: opFRRCommunity, argument: as112DNAMERedirectionPrefix, contains: []string{communityNoPeer}},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	scenarioAS112OriginASFRR: {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: birdZeProtocol},
		{kind: opFRRRoute, argument: as112DirectDelegationPrefix},
		// The row that makes `local-options [ replace-as ]` in this scenario's
		// ze.conf load-bearing. RFC 7705 Section 3.3: toward a peer carrying that
		// option the speaker "MUST NOT append the globally configured ASN from the
		// AS_PATH attribute". FRR peers with the local-as 112 and must never see
		// 65001 behind it. Until the announce rail learned the two-ASN form
		// (localASPrepend, peer_forward_facts.go) it prepended 112 alone whatever
		// the configuration said, so deleting replace-as changed nothing here and
		// every assertion below held anyway. opFRRNoAS requires the ROUTE first,
		// so the absence cannot pass because FRR never received it.
		{kind: opFRRNoAS, argument: as112DirectDelegationPrefix, absent: []string{zeGlobalASN}},
		{kind: opBIRDRoute, argument: as112DirectDelegationPrefix},
		{kind: opFRRRoute, argument: as112DNAMERedirectionPrefix},
		{kind: opFRRNoAS, argument: as112DNAMERedirectionPrefix, absent: []string{zeGlobalASN}},
		{kind: opBIRDRoute, argument: as112DNAMERedirectionPrefix},
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: birdZeProtocol},
	},
	"as112-redistribute-community-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: as112DirectDelegationPrefix},
		{kind: opFRRRoute, argument: as112DNAMERedirectionPrefix},
		{kind: opFRRCommunity, argument: as112DirectDelegationPrefix, contains: []string{communityNoPeer}},
		{kind: opFRRCommunity, argument: as112DNAMERedirectionPrefix, contains: []string{communityNoPeer}},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	"as112-redistribute-lab": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: as112DirectDelegationPrefix},
		{kind: opFRRRoute, argument: as112DNAMERedirectionPrefix},
		{kind: opFRRRouteAbsent, argument: as112DirectDelegationHostRoute},
		{kind: opFRRRouteAbsent, argument: as112DNAMERedirectionHostRoute},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	"as112-redistribute-origin-custom-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: as112DirectDelegationPrefix},
		{kind: opFRRRoute, argument: as112DNAMERedirectionPrefix},
		{kind: opFRRRouteAbsent, argument: as112DirectDelegationHostRoute},
		{kind: opFRRRouteAbsent, argument: as112DNAMERedirectionHostRoute},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	"as112-redistribute-origin-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: birdZeProtocol},
		{kind: opFRRRoute, argument: as112DirectDelegationPrefix},
		{kind: opBIRDRoute, argument: as112DirectDelegationPrefix},
		{kind: opFRRRoute, argument: as112DNAMERedirectionPrefix},
		{kind: opBIRDRoute, argument: as112DNAMERedirectionPrefix},
		{kind: opFRRRouteAbsent, argument: as112DirectDelegationHostRoute},
		{kind: opFRRRouteAbsent, argument: as112DNAMERedirectionHostRoute},
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: birdZeProtocol},
	},
	// RFC 6793 Section 4.2.3, judged by FRR rather than by ze's own decoder. A
	// raw injector holds a session ze pins to two octets and announces
	// mixedWidthPrefix with AS_TRANS in AS_PATH and 4200000123 in the AS4_PATH
	// companion. ze reconciles the pair once, at ingest, and relays the route to
	// an FRR that negotiated four octets. Whether the AS number ze wrote is the
	// AS number another implementation reads is a question ze cannot answer
	// about itself.
	//
	// THE PAIR AND THE ABSENCE ARE BOTH NEEDED, and neither is the other's
	// restatement. A relay that dropped the AS4_PATH and widened the AS_PATH
	// prints "65004 23456": the pair is missing AND 23456 is present. A relay
	// that merged the wrong way round, or prepended the AS4_PATH to itself,
	// prints a path holding both, so the pair alone would pass. opFRRNoAS
	// requires the route to be in FRR's table before it reads an absence out of
	// the answer, which is what keeps a failed query from passing as a negative.
	//
	// FRR IS THE NEW SPEAKER HERE, so neither FRR-side fact
	// as-path-prepend-two-octet-peer records applies:
	// dont-capability-negotiate is absent, remote-as carries ze's mappable
	// 65001, and enforce-first-as stays on because the first AS FRR sees is
	// ze's own prepend. frr.conf says the same in full.
	"as-path-mixed-width-relay-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: mixedWidthPrefix, timeout: 90 * time.Second},
		// THE PEER'S JUDGEMENT COMES FIRST, because it is the evidence. The
		// absence is asserted before the pair so that a run against a broken
		// reconciliation says what FRR READ ("AS_PATH contains AS 23456")
		// rather than only what it failed to read.
		{kind: opFRRNoAS, argument: mixedWidthPrefix, absent: []string{mixedWidthASTrans}},
		{
			kind:     opWaitContains,
			peer:     peerFRR,
			command:  []string{cmdVtysh, "-c", frrShowMixedWidthPrefixJSON},
			contains: []string{mixedWidthRealPair},
			timeout:  60 * time.Second,
		},
		// ZE'S OWN VIEW COMES LAST, and it is not evidence of interop: it
		// SPLITS a failure. Reached only once FRR's assertions are green, it
		// says the route ze holds agrees with the route ze relayed, so a reader
		// of a red above knows whether to look at the ingest reconciliation or
		// at the relay.
		{
			kind:     opWaitContains,
			peer:     "ze",
			command:  zeCommand(zeShowBGPRIB),
			contains: []string{mixedWidthPrefix, mixedWidthRealAS},
			timeout:  60 * time.Second,
		},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	// RFC 8669 Section 6, judged by FRR. A raw injector announces an SRv6
	// L3VPN route whose Prefix-SID carries the SRv6 L3 Service TLV twice, and
	// ze relays it to FRR over iBGP. "All the occurrences of the TLV other than
	// the first one SHALL be discarded", and ze does that at ingest.
	//
	// THE SESSION AND ROUTE ASSERTIONS ARE THE DISCRIMINATING ONES. FRR's
	// parser refuses a second type-5 TLV with a NOTIFICATION (UPDATE Message
	// Error, Malformed Attribute List), so a relay that copied the attribute
	// as received never holds the session up long enough to deliver the route.
	// With the discard reverted on 2026-10-03, ze image
	// sha256:4952f40ee73e69ec338da1a39cb52ba013c794c1ef1067034767b54d9727b420,
	// the scenario went red at assertion 1: 44 sessions established and
	// dropped, FRR showing the relayed UPDATE with both type-5 TLVs. The SID
	// pair then says WHICH TLV survived: the first SID present and the second
	// absent, read from one answer that also names the prefix. The log absence
	// comes last and only after FRR logged the adjacency, so silence in an
	// unread log cannot pass.
	// RFC 9774 Section 3, both halves, judged by FRR. "BGP speakers: MUST NOT
	// advertise BGP UPDATE messages containing AS_SETs or AS_CONFED_SETs and
	// MUST use the "treat-as-withdraw" error handling behavior per [RFC7606]
	// upon reception of BGP UPDATE messages containing AS_SETs".
	//
	// THE PRESENCES COME FIRST, AND EACH ONE IS THE PROOF FOR AN ABSENCE. The
	// injector sends the set route before the control on one session, and ze
	// sends its single-route static UPDATEs in prefix order, the set route's
	// prefix being the lower, so FRR holding both clean prefixes means ze has
	// already judged both set routes.
	// FRR runs with `no bgp reject-as-sets`, so a set that reached it would
	// still be in the one table read that must name both clean prefixes.
	//
	// ZE'S OWN VIEW CARRIES THE RECEIVE HALF. The send guard alone keeps a
	// relayed set off FRR, so with the receive scan reverted FRR's table is
	// unchanged; ze's `show rib bgp | sent-received` then holds the injected set prefix, and
	// the treat-as-withdraw log line is missing.
	"bgp-rfc9774-as-set-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: rfc9774InjectedControlPrefix, timeout: 90 * time.Second},
		{kind: opFRRRoute, argument: rfc9774StaticCleanPrefix, timeout: 60 * time.Second},
		{
			kind:    opRequireAbsent,
			peer:    peerFRR,
			command: []string{cmdVtysh, "-c", showTableJSON},
			absent:  []string{rfc9774InjectedSetPrefix, rfc9774StaticSetPrefix},
			proof:   []string{rfc9774InjectedControlPrefix, rfc9774StaticCleanPrefix},
		},
		{
			kind:     opWaitContains,
			peer:     "ze",
			command:  zeCommand(zeShowBGPRIB),
			contains: []string{rfc9774InjectedControlPrefix},
			timeout:  60 * time.Second,
		},
		{
			kind:    opRequireAbsent,
			peer:    "ze",
			command: zeCommand(zeShowBGPRIB),
			absent:  []string{rfc9774InjectedSetPrefix},
			proof:   []string{rfc9774InjectedControlPrefix},
		},
		{kind: opWaitLogContains, peer: "ze", contains: []string{rfc9774ReceiveVerdict}, timeout: 30 * time.Second},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	// RFC 9774 Section 3 binds sets "in the AS_PATH or AS4_PATH", the
	// UPDATE's own, and FRR (bgp_attr_unknown) and BIRD (bgp_decode_unknown)
	// never look inside an ATTR_SET. So an AS_SET inside one keeps the route,
	// and both peers must hold it with the ATTR_SET ze relayed. An AS 0 inside
	// one makes the included AS_PATH malformed itself (RFC 6368 Section 5),
	// so that route is treated as withdrawn and neither peer holds it.
	//
	// The injector sends the set route, then the AS 0 route, then the control
	// on one session, so a peer holding the control means ze has judged both.
	// The set route is the discriminating presence: with the included paths
	// judged under the zero receive policy again, ze withdraws it and neither
	// peer holds it. FRR prints nothing for a transit attribute, so the
	// ATTR_SET is read out of FRR's capture of what ze sent.
	//
	// Red walk of 2026-10-24: with validateAttrSetDepth's included-attribute
	// policy put back to receivePolicy{} (the code before f9a295a7cf) in a
	// `git archive` export of HEAD, the harness-built image 1f9ce84d62c8 failed
	// assertion 5 (FRR never held 10.97.80.0/24) and ze logged the ATTR_SET
	// treat-as-withdraw. Restored, image a7c2e27a049c passed.
	"bgp-attr-set-included-as-set-frr-bird": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: birdZeProtocol},
		{kind: opFRRRoute, argument: attrSetIncludedControlPrefix, timeout: 90 * time.Second},
		{kind: opBIRDRoute, argument: attrSetIncludedControlPrefix, timeout: 60 * time.Second},
		{kind: opFRRRoute, argument: attrSetIncludedSetPrefix, timeout: 30 * time.Second},
		{kind: opBIRDRoute, argument: attrSetIncludedSetPrefix, timeout: 30 * time.Second},
		{
			kind:     opRequireContains,
			peer:     peerFRR,
			command:  []string{"sh", shellErrexitCommand, attrSetIncludedUpdateDumpHex},
			contains: []string{attrSetIncludedSetNLRI, attrSetIncludedASSetSegment},
		},
		{
			kind:    opRequireAbsent,
			peer:    peerFRR,
			command: []string{cmdVtysh, "-c", showTableJSON},
			absent:  []string{attrSetIncludedASZeroPrefix},
			proof:   []string{attrSetIncludedSetPrefix, attrSetIncludedControlPrefix},
		},
		{kind: opBIRDRouteAbsent, argument: attrSetIncludedASZeroPrefix, proof: []string{attrSetIncludedSetPrefix, attrSetIncludedControlPrefix}},
		{
			kind:    opRequireAbsent,
			peer:    "ze",
			command: zeCommand(zeShowBGPRIB),
			absent:  []string{attrSetIncludedASZeroPrefix},
			proof:   []string{attrSetIncludedSetPrefix, attrSetIncludedControlPrefix},
		},
		{kind: opWaitLogContains, peer: "ze", contains: []string{attrSetIncludedASZeroVerdict}, timeout: 30 * time.Second},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	// RFC 9774 Section 3 lets "a network operator" configure otherwise than
	// treat-as-withdraw, and `session as-set accept` is that configuration.
	// FRR and frr-sink each build a real AS_SET (a summary-only as-set
	// aggregate over contributors the other router sends with its own extra
	// AS) and send it to ze: FRR to the peer that has the leaf, frr-sink to
	// the twin peer that has none.
	//
	// Each router's own table proves the route it sends holds a set, so ze
	// is judged on a set FRR built, not on bytes a test wrote. The kept
	// aggregate in ze's RIB is the discriminating presence: with the accept
	// path disabled, ze treats it as withdrawn like the twin's and never holds
	// it. The set member in ze's RIB shows the path ze kept is the one with
	// the set. The verdict log line then proves the twin's set route reached
	// ze and was treated as withdrawn, so its absence is ze's judgement and
	// not a route that never arrived; the twin's control route on the same
	// session proves that session delivered.
	//
	// Red walk (2026-10-24): with the accept peer's policy forced off in
	// session_validation_receive.go and the image rebuilt, the scenario fails
	// at assertion 5, the ze RIB wait: both control prefixes are present and
	// 10.98.0.0/16 never arrives. With the accept path restored it passes.
	"bgp-as-set-accept-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{
			kind:     opWaitContains,
			peer:     peerFRRSink,
			command:  frrNeighborCommand(zeLabAddress),
			contains: []string{frrSessionEstablished},
			timeout:  90 * time.Second,
		},
		{
			kind:     opWaitContains,
			peer:     peerFRR,
			command:  []string{cmdVtysh, "-c", frrShowASSetAcceptKeptJSON},
			contains: []string{asSetAcceptKeptSet},
			timeout:  90 * time.Second,
		},
		{
			kind:     opWaitContains,
			peer:     peerFRRSink,
			command:  []string{cmdVtysh, "-c", frrShowASSetAcceptWithdrawnJSON},
			contains: []string{asSetAcceptWithdrawnSet},
			timeout:  90 * time.Second,
		},
		{
			kind:     opWaitContains,
			peer:     "ze",
			command:  zeCommand(zeShowBGPRIB),
			contains: []string{asSetAcceptKeptControlPrefix, asSetAcceptTwinControlPrefix, asSetAcceptKeptPrefix},
			timeout:  90 * time.Second,
		},
		{
			kind:     opRequireContains,
			peer:     "ze",
			command:  zeCommand(zeShowBGPRIB),
			contains: []string{asSetAcceptKeptMember},
		},
		{kind: opWaitLogContains, peer: "ze", contains: []string{rfc9774ReceiveVerdict}, timeout: 30 * time.Second},
		{
			kind:    opRequireAbsent,
			peer:    "ze",
			command: zeCommand(zeShowBGPRIB),
			absent:  []string{asSetAcceptWithdrawnPrefix},
			proof:   []string{asSetAcceptTwinControlPrefix, asSetAcceptKeptPrefix},
		},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	"bgp-prefix-sid-duplicate-tlv-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: prefixSIDDuplicatePrefix, family: frrFamilyIPv4VPN, timeout: 90 * time.Second},
		{
			kind:     opWaitContains,
			peer:     peerFRR,
			command:  []string{cmdVtysh, "-c", frrShowPrefixSIDDuplicatePrefix},
			contains: []string{prefixSIDDuplicatePrefix, prefixSIDDuplicateFirstSID},
			timeout:  30 * time.Second,
		},
		{
			kind:    opRequireAbsent,
			peer:    peerFRR,
			command: []string{cmdVtysh, "-c", frrShowPrefixSIDDuplicatePrefix},
			absent:  []string{prefixSIDDuplicateSecondSID},
			proof:   []string{prefixSIDDuplicatePrefix, prefixSIDDuplicateFirstSID},
		},
		{
			kind:    opRequireAbsent,
			peer:    peerFRR,
			command: []string{cmdCat, frrLogPath},
			absent:  []string{prefixSIDDuplicateFRRRefusal},
			proof:   []string{prefixSIDDuplicateFRRSessionUp},
		},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	// RFC 9252 Section 7: "The path having any such Prefix-SID attribute
	// without any valid SRv6 SID information MUST be considered ineligible
	// during the selection of the best path for the corresponding prefix."
	// FRR's path (valid SID, LOCAL_PREF 100) must be ze's best before the
	// injector sends, which also proves ze reads FRR's SID as valid. Once ze
	// holds the injector's path (invalid SID Structure, LOCAL_PREF 200 by
	// import policy), FRR must still be the best peer: without the gate the
	// injector's path wins on LOCAL_PREF. ze keys the route on RD and prefix
	// with the label stripped (nlrisplit keyVPN), so the paths compete
	// whatever labels they carry. The best table is read by peer, not prefix:
	// `show rib bgp | best` renders a VPN NLRI as a CIDR (journal,
	// silent-fall-through.md). FRR exports the route from its default
	// instance (frr.conf, export vpn), so no Linux VRF device is needed: a
	// "router bgp ... vrf" instance stayed inactive on a Docker kernel with no
	// VRF device type and exported nothing.
	"bgp-srv6-invalid-sid-ineligible-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		// FRR 10.7.1 never exports the default instance's route on its own:
		// the export runs before zebra has sent the locator, and neither the
		// locator nor the SID arriving reruns it (srv6IneligibleReexport). The
		// first re-export requests the SID, the second exports the route.
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", srv6IneligibleBGPState}, contains: []string{srv6IneligibleLocatorHeld}, timeout: 60 * time.Second},
		{kind: opExec, peer: peerFRR, command: srv6IneligibleReexport},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", srv6IneligibleBGPState}, contains: []string{srv6IneligibleSIDHeld}, timeout: 60 * time.Second},
		{kind: opExec, peer: peerFRR, command: srv6IneligibleReexport},
		// The FRR-side wait proves the route was exported before ze is asked
		// about it, so an empty best table is never judged.
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowBGPIPv6VPN}, contains: []string{srv6IneligiblePrefix}, timeout: 60 * time.Second},
		{kind: opWaitContains, peer: "ze", command: zeCommand("show rib bgp | best"), contains: []string{srv6IneligibleFRRAddress}, timeout: 90 * time.Second},
		{kind: opWaitContains, peer: "ze", command: zeCommand("show rib bgp | received"), contains: []string{srv6IneligibleInjectorAddress}, timeout: 60 * time.Second},
		{
			kind:    opRequireAbsent,
			peer:    "ze",
			command: zeCommand("show rib bgp | best"),
			absent:  []string{srv6IneligibleInjectorAddress},
			proof:   []string{srv6IneligibleFRRAddress},
		},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	// RFC 8669 Sections 3.1, 4.1 and 6 and RFC 9252 Section 7, judged by FRR
	// on what ze relays. The VPN control comes first: it proves the VPN
	// session carries routes, so the absence of the treat-as-withdraw prefix
	// later is not an empty table. Each labeled-unicast prefix must arrive.
	// 10.0.1.0/24 must show no label index, because ze discarded the
	// attribute; the valid-index control 10.0.5.0/24 proves the word FRR
	// prints ("Label Index"). FRR prints nothing for an Originator SRGB, so
	// the SRGB-only prefix 10.0.4.0/24 is judged on the bytes ze sent: FRR's
	// MRT dump of every received UPDATE must not hold frame (d)'s SRGB TLV,
	// while it holds that frame's NLRI and frame (e)'s Label-Index TLV. Red
	// walks of 2026-10-20: with the Label-Index length check off, FRR resets
	// the session on the relayed 6-octet TLV (assertion 1); with the Service
	// TLV overrun judged attribute-discard, FRR keeps 10.0.2.0/24 (the
	// withdrawn-prefix assertion); with the RFC 8669 Section 4.1 check off,
	// the capture holds frame (d)'s SRGB TLV (the capture assertion).
	"bgp-prefix-sid-malformed-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: prefixSIDMalformedControlPrefix, family: frrFamilyIPv4VPN, timeout: 90 * time.Second},
		{kind: opFRRRoute, argument: prefixSIDMalformedLabelIndexPrefix, family: frrFamilyIPv4Labeled, timeout: 30 * time.Second},
		{kind: opFRRRoute, argument: prefixSIDMalformedSRGBOnlyPrefix, family: frrFamilyIPv4Labeled, timeout: 30 * time.Second},
		{kind: opFRRRoute, argument: prefixSIDMalformedValidIndexPrefix, family: frrFamilyIPv4Labeled, timeout: 30 * time.Second},
		{
			kind:     opRequireContains,
			peer:     peerFRR,
			command:  []string{cmdVtysh, "-c", frrShowPrefixSIDMalformedValidIndexPrefix},
			contains: []string{prefixSIDMalformedValidIndexPrefix, prefixSIDMalformedFRRLabelIndex},
		},
		{
			kind:    opRequireAbsent,
			peer:    peerFRR,
			command: []string{cmdVtysh, "-c", frrShowPrefixSIDMalformedLabelIndexPrefix},
			absent:  []string{prefixSIDMalformedFRRLabelIndex},
			proof:   []string{prefixSIDMalformedLabelIndexPrefix},
		},
		{
			kind:    opRequireAbsent,
			peer:    peerFRR,
			command: []string{"sh", shellErrexitCommand, prefixSIDMalformedUpdateDumpHex},
			absent:  []string{prefixSIDMalformedSRGBOnlyTLV},
			proof:   []string{prefixSIDMalformedSRGBOnlyNLRI, prefixSIDMalformedValidIndexTLV},
		},
		{kind: opFRRRouteAbsent, argument: prefixSIDMalformedWithdrawnPrefix, family: frrFamilyIPv4VPN, timeout: 30 * time.Second},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	// RFC 6793 Section 4.2.2, judged by FRR rather than by ze's own encoder. Ze
	// prepends its non-mappable local AS twice toward a peer that refused the
	// four-octet AS capability, so the segment ze splices into the AS_PATH has
	// to be two-octet and has to carry AS_TRANS. Ze's unit tests pin the octets
	// ze writes; only a second implementation says whether they can be read.
	//
	// Written on 2026-09-06 with the scenario directory
	// test/interop/scenarios/as-path-prepend-two-octet-peer, for
	// spec-as-path-prepend-encodes-at-the-negotiated-width, and first executed
	// on 2026-09-08. The command that runs it is
	// `INTEROP_SCENARIO=as-path-prepend-two-octet-peer ./le test integration interop`;
	// `./le test integration scenario` is not an action and fails immediately.
	//
	// FRR NEEDS THE REAL FOUR-OCTET ASN IN remote-as EVEN HERE, because
	// dont-capability-negotiate suppresses only what FRR sends: it still reads
	// ze's four-octet AS capability and answers a disagreeing remote-as with
	// "2/2 (OPEN Message Error/Bad Peer AS)". FRR's enforce-first-as is off in
	// this scenario for a second FRR-side reason, a leading AS_TRANS that
	// RFC 6793 Section 4.2.2 requires and FRR reads as an incorrect first AS.
	//
	// THE TWO ABSENCES ARE WHAT MAKE THE RUN DISCRIMINATE. A prepend encoded at
	// four octets over a two-octet payload has two possible ends. It malforms
	// the attribute, and then FRR answers with a NOTIFICATION and the session
	// assertions never settle; or it is read as a longer path whose members are
	// the two halves of 4200000001, and then the prefix still arrives and the
	// path still holds AS numbers, so every containment assertion passes.
	// opFRRNoAS is the half that sees the second case, and it requires the
	// route to be present before it reads an absence out of the answer.
	"as-path-prepend-two-octet-peer": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: prependTwoOctetPrefix},
		{
			kind:     opWaitContainsAny,
			peer:     peerFRR,
			command:  []string{cmdVtysh, "-c", frrShowPrependPrefixJSON},
			contains: []string{prependTwoOctetASTransPair, prependTwoOctetRealASPair},
			timeout:  60 * time.Second,
		},
		{kind: opFRRNoAS, argument: prependTwoOctetPrefix, absent: []string{prependTwoOctetHighHalf}},
		{kind: opFRRNoAS, argument: prependTwoOctetPrefix, absent: []string{prependTwoOctetLowHalf}},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	"bgp-4byte-asn-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
	},
	// RFC 7911 Section 2: "A BGP speaker that re-advertises a route MUST
	// generate its own Path Identifier to be associated with the re-advertised
	// route." The injector announces two paths of 10.0.0.0/8 through bgp-rr to
	// FRR, an ADD-PATH receiving client. Two paths at FRR prove both that the
	// capability was negotiated (without it FRR holds one) and that Ze sent
	// each under its own identifier. Stopping the injector is the departure:
	// FRR must then drop every path, which it does only when the withdrawals
	// name the identifiers Ze advertised to it rather than the source's. A
	// session reset would also clear them, so the final read requires the one
	// session FRR established at the start to be the one still up: FRR counts
	// an Established session in "Connections established" and its loss in
	// "dropped", and a reset and reconnect reads "established 2; dropped 1".
	"bgp-addpath-departure-reflector-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show bgp ipv4 unicast " + addPathDeparturePrefix},
			contains: []string{frrTwoPathsAvailable}, timeout: 90 * time.Second},
		{kind: opSignal, peer: peerInject, argument: signalTERM},
		{kind: opFRRRouteAbsent, argument: addPathDeparturePrefix, timeout: 60 * time.Second},
		{kind: opRequireContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show bgp neighbor " + zeLabAddress},
			contains: []string{"BGP state = Established", "Connections established 1; dropped 0"}},
	},
	// RFC 7705, both mechanisms in one lab (names.go, rfc7705Prefix).
	//
	// FRR: the session establishing at all is the Section 4.2 fallback, because
	// FRR refuses ze's first OPEN (AS 65001) with Bad Peer AS and accepts only
	// the migration AS 65002. The route arriving with an empty AS_PATH is the
	// "native iBGP" treatment (RFC 4271 Section 5.1.2 b): an external verdict
	// would prepend 65001. opFRREmptyASPath requires FRR's empty form on every
	// path, so it refuses 65001 and every other ASN.
	//
	// FRR's refusal is also the only real refusal of ze's OPEN the interop suite
	// holds, so the twelfth operation requires the WARN ze logs for it
	// (opZeOpenRefusedWarn): FRR's Bad Peer AS (2/2), received in OPENSENT or
	// OPENCONFIRM. test/plugin/open-refused-notification-warn.ci proves the
	// line in ESTABLISHED and hands this state to this scenario. It runs last,
	// so the numbers earlier failure reports cite stay those of the eleven
	// before it; ze logs at WARN by default, so its 400-line tail still holds
	// the line.
	//
	// BIRD: the whole AS_PATH line is the Local AS alone, which is
	// `replace-as`. Without it ze sends "65020 65001", which the exact line
	// does not match and the absence clause refuses.
	//
	// GoBGP: a Local AS session with no option carries both AS numbers, the
	// Local AS outermost, which is the order Section 3.3 documents.
	"bgp-as-migration-local-as": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: birdZeProtocol},
		{kind: opGoBGPSession, argument: zeLabAddress},
		{kind: opGoBGPRoute, argument: rfc7705Prefix, timeout: 60 * time.Second},
		{kind: opRequireContains, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", gobgpFamilyIPv4, rfc7705Prefix, "-j"}, contains: []string{rfc7705GoBGPASNs}},
		{kind: opFRRRoute, argument: rfc7705Prefix, timeout: 60 * time.Second},
		{kind: opFRREmptyASPath, argument: rfc7705Prefix},
		{kind: opBIRDRoute, argument: rfc7705Prefix, timeout: 60 * time.Second},
		{kind: opRequireContains, peer: peerBIRD, command: []string{cmdBirdc, rfc7705BIRDShowAll}, contains: []string{rfc7705BIRDASPath}},
		{kind: opRequireAbsent, peer: peerBIRD, command: []string{cmdBirdc, rfc7705BIRDShowAll}, absent: []string{rfc7705GlobalAS}, proof: []string{rfc7705BIRDASPath}},
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: birdZeProtocol},
		{kind: opZeOpenRefusedWarn, argument: frrLabAddress, contains: []string{badPeerASRefusalCodes}},
	},
	// RFC 6793 Section 4.2.2, judged by BIRD rather than by ze's own encoder. The
	// route reaches BIRD over a session ze holds to two octets, so the four-octet
	// aggregating AS can only arrive in the AS4_AGGREGATOR companion. Asking BIRD
	// for it is what makes this an interop test: ze's unit tests pin the octets ze
	// writes, and only a second implementation says whether they can be read.
	"bgp-aggregator-as4-downgrade-bird": {
		{kind: opBIRDSession, argument: birdZeProtocol},
		{kind: opBIRDRoute, argument: aggregatorDowngradePrefix, timeout: 90 * time.Second},
		{kind: opRequireContains, peer: peerBIRD, command: []string{cmdBirdc, "show route for " + aggregatorDowngradePrefix + " all"}, contains: []string{aggregatorDowngradePrefix, aggregatorDowngradeAS}},
		{kind: opBIRDSession, argument: birdZeProtocol},
	},
	// RFC 5880 Section 6.7.2 Simple Password, judged by BIRD rather than by ze's
	// own verifier. The session reaches Up only when BIRD accepts the section ze
	// signs AND ze accepts the section BIRD signs, so a disagreement over the
	// Auth Len arithmetic, the Key ID placement, or where the password starts
	// leaves it down. ze's unit tests pin the bytes ze writes; only a second
	// implementation says whether they can be read.
	"bfd-simple-password-bird": {
		{kind: opWaitContains, peer: peerBIRD, command: []string{cmdBirdc, birdShowBFDSessions}, contains: []string{zeLabAddress, birdBFDStateUp}, timeout: 90 * time.Second},
	},
	// RFC 5880 Section 6.7.2 hexadecimal password form, judged by BIRD. ze
	// writes the password as `secret-hex` and BIRD as the ASCII string those
	// digits encode, so the session reaches Up only when ze decodes the digits
	// into the same bytes; a ze that keyed on the digit text itself stays down.
	"bfd-simple-password-hex-bird": {
		{kind: opWaitContains, peer: peerBIRD, command: []string{cmdBirdc, birdShowBFDSessions}, contains: []string{zeLabAddress, birdBFDStateUp}, timeout: 90 * time.Second},
	},
	scenarioAddPathFRR: {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: injectPrefixFirst},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	scenarioAddPathZeroIDFRR: {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: injectPrefixFirst},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	"bgp-community-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: injectPrefixFirst},
		{kind: opFRRRoute, argument: injectPrefixSecond},
		{kind: opFRRCommunity, argument: injectPrefixFirst, contains: []string{"65001:100"}},
		{kind: opFRRCommunity, argument: injectPrefixFirst, contains: []string{"65001:200"}},
		{kind: opFRRCommunity, argument: injectPrefixSecond, contains: []string{"65001:0:1"}},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	"bgp-ebgp-gobgp": {
		{kind: opGoBGPSession, argument: zeLabAddress},
	},
	"bgp-ebgp-ipv4-bird": {
		{kind: opBIRDSession, argument: birdZeProtocol},
	},
	"bgp-ebgp-ipv4-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
	},
	// RFC 4271 Section 6.3 and RFC 7947 Section 2.2.2.2, judged behind FRR as
	// a transparent route server: the default withdraws the relayed route,
	// enforce-first-as false keeps it (check_enforce_first_as.go).
	scenarioEnforceFirstASFRR:         enforceFirstASDefaultOperations(),
	scenarioEnforceFirstASDisabledFRR: enforceFirstASDisabledOperations(),
	scenarioEVPNFRR: {
		{kind: opFRRSession, argument: zeLabAddress},
	},
	scenarioEVPNGoBGP: {
		{kind: opGoBGPSession, argument: zeLabAddress},
	},
	"bgp-extended-community-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: injectPrefixFirst},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	scenarioFlowspecFRR: {
		{kind: opFRRSession, argument: zeLabAddress},
	},
	"bgp-flowspec-sctp-gobgp": {
		{kind: opGoBGPSession, argument: zeLabAddress},
		{kind: opExec, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, gobgpAdd, flowspecMatchPrefix, gobgpNextHop, "172.30.0.5"}},
		{kind: opExec, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", gobgpFamilyIPv4Flowspec, gobgpAdd, "match", "destination", flowspecMatchPrefix, "protocol", "==sctp", "then", "discard"}},
		{kind: opWaitContains, peer: "ze", command: []string{cmdNft, nftActionList, nftObjectRuleset}, contains: []string{flowspecMatchSCTP, flowspecMatchPrefix}, timeout: 30 * time.Second},
		// A unicast-only change must remove and restore the existing filter;
		// the peer never reannounces its FlowSpec between these assertions.
		{kind: opExec, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "del", flowspecMatchPrefix}},
		{kind: opWaitAbsent, peer: "ze", command: []string{cmdNft, "-j", nftActionList, nftObjectRuleset}, absent: []string{flowspecMatchSCTPJSON}, proof: []string{"\"nftables\""}, timeout: 30 * time.Second},
		{kind: opExec, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, gobgpAdd, flowspecMatchPrefix, gobgpNextHop, "172.30.0.5"}},
		{kind: opWaitContains, peer: "ze", command: []string{cmdNft, nftActionList, nftObjectRuleset}, contains: []string{flowspecMatchSCTP, flowspecMatchPrefix}, timeout: 30 * time.Second},
		{kind: opExec, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", gobgpFamilyIPv4Flowspec, "del", "match", "destination", flowspecMatchPrefix, "protocol", "==sctp", "then", "discard"}},
		{kind: opWaitAbsent, peer: "ze", command: []string{cmdNft, "-j", nftActionList, nftObjectRuleset}, absent: []string{flowspecMatchSCTPJSON}, proof: []string{"\"nftables\""}, timeout: 30 * time.Second},
		{kind: opGoBGPSession, argument: zeLabAddress},
	},
	"bgp-gtsm-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
	},
	"bgp-ibgp-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
	},
	"bgp-ipv6-ebgp-bird": {
		{kind: opBIRDSession, argument: birdZeProtocol},
		{kind: opBIRDRoute, argument: injectPrefixV6First},
		{kind: opBIRDRoute, argument: injectPrefixV6Second},
		{kind: opBIRDRoute, argument: injectPrefixV6Third},
		{kind: opBIRDSession, argument: birdZeProtocol},
	},
	"bgp-ipv6-ebgp-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: injectPrefixV6First, family: frrFamilyIPv6Unicast},
		{kind: opFRRRoute, argument: injectPrefixV6Second, family: frrFamilyIPv6Unicast},
		{kind: opFRRRoute, argument: injectPrefixV6Third, family: frrFamilyIPv6Unicast},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	"bgp-ipv6-ebgp-gobgp": {
		{kind: opGoBGPSession, argument: zeLabAddress},
		{kind: opGoBGPRoute, argument: injectPrefixV6First, family: frrFamilyIPv6Unicast},
		{kind: opGoBGPRoute, argument: injectPrefixV6Second, family: frrFamilyIPv6Unicast},
		{kind: opGoBGPRoute, argument: injectPrefixV6Third, family: frrFamilyIPv6Unicast},
		{kind: opGoBGPSession, argument: zeLabAddress},
	},
	// `bgp update-delay` judged by FRR rather than by ze's own log alone.
	//
	// The scenario configures TWO peers and runs ONE, so the hold can never
	// converge and only max-delay can end it. That makes the middle of the hold
	// a stable window an assertion can be taken in.
	//
	// The order is the proof. FRR reaches Established while ze holds, which is
	// what says the hold gates ADVERTISEMENT and not negotiation. FRR's own
	// table then shows the prefix ABSENT, which no unit test over ze can show,
	// because only the second implementation can say what reached its RIB. The
	// release line follows, and the prefix arrives after it.
	//
	// NON-VACUITY (ai/rules/interop-and-goal-validation.md). The absence row
	// alone would pass against a ze that advertises nothing at all, so the last
	// row requires the SAME prefix to arrive on the SAME session. Deleting the
	// hold reddens the absence row; breaking the release reddens the arrival
	// row. The `proof` string on the absence row is FRR's own JSON envelope, so
	// a command that failed to run cannot be read as an empty table.
	//
	// Every row reads FRR, and none reads ze's own log. The scenario's ze runs
	// at the WARN default, and the hold's own lines are INFO, so a log row would
	// have been a timeout rather than an assertion. It is also the wrong witness
	// here: what an interop scenario is for is the peer's answer, and the peer
	// says the prefix is absent while ze holds and present after.
	//
	// The absence row is taken immediately after FRR reports Established, and
	// the wait for that is bounded WELL INSIDE the scenario's `max-delay 90`.
	// The two numbers are one fact: a session wait longer than max-delay would
	// let the hold release before the absence row ran, and the test would then
	// fail for a reason that has nothing to do with the product. 30s against
	// 90s leaves the row three times the margin it needs.
	"bgp-update-delay-frr": {
		{kind: opFRRSession, argument: zeLabAddress, timeout: 30 * time.Second},
		{kind: opRequireAbsent, peer: peerFRR, command: []string{cmdVtysh, "-c", showTableJSON},
			absent: []string{injectPrefixFirst}, proof: []string{"vrfName"}},
		{kind: opFRRRoute, argument: injectPrefixFirst, timeout: 240 * time.Second},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	"bgp-max-prefix-cease-frr": {
		{kind: opWaitLogContains, peer: "ze", contains: []string{"prefix count exceeded maximum"}, timeout: 90 * time.Second},
		{kind: opWaitAbsent, peer: peerFRR, command: []string{cmdVtysh, "-c", "show bgp neighbor 172.30.0.2"}, absent: []string{"BGP state = Established"}, proof: []string{"BGP neighbor is"}, timeout: 30 * time.Second},
		{kind: opExec, peer: peerFRR, command: []string{cmdVtysh, "-c", frrConfigureTerminal, "-c", "no ip route 10.45.1.0/24 Null0"}},
		{kind: opFRRSession, argument: zeLabAddress, timeout: 60 * time.Second},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	"bgp-md5-auth-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
	},
	scenarioMEDIBGPPostSelectionRemovalGoBGP: {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opGoBGPSession, argument: zeLabAddress},
		{kind: opGoBGPRoute, argument: medPrefix},
	},
	"bgp-multihop-ebgp-bird": {
		{kind: opBIRDSession, argument: birdZeProtocol},
		{kind: opBIRDRoute, argument: injectPrefixFirst},
		{kind: opBIRDRoute, argument: injectPrefixSecond},
		{kind: opBIRDSession, argument: birdZeProtocol},
	},
	"bgp-multihop-ebgp-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: injectPrefixFirst},
		{kind: opFRRRoute, argument: injectPrefixSecond},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	"bgp-multihop-ebgp-gobgp": {
		{kind: opGoBGPSession, argument: zeLabAddress},
		{kind: opGoBGPRoute, argument: injectPrefixFirst},
		{kind: opGoBGPRoute, argument: injectPrefixSecond},
		{kind: opGoBGPSession, argument: zeLabAddress},
	},
	// RFC 7454 Section 9: the peer that leaks its transit loses the leaked route
	// and keeps the session. The clean route from the SAME session is what makes
	// the run discriminate, so it is waited for at BIRD before any absence is
	// read (check_extras.go carries the two absences).
	scenarioPathASNLeakFRR: {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: "ze_leak"},
		{kind: opBIRDRoute, argument: pathASNCleanPrefix},
	},
	"bgp-policy-import-export-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: "ze_policy"},
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: "ze_policy"},
	},
	"bgp-policy-statement-multi-range-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: "ze_stmt"},
	},
	"bgp-redist-late-join-dynamic-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: peerPrefixFirst},
	},
	// A reload that changes the global router-id reaches both kinds of peer.
	// BIRD is a static peer: it sees the startup Identifier, then the new one
	// after Ze restarts the session. FRR is added after the reload with
	// `create bgp peer`, which builds it in AddDynamicPeer from the reactor's
	// globals. FRR's own remoteRouterId is the proof: before b40379c07c the
	// reactor kept its startup copy and FRR saw 10.255.0.1. A range-accepted
	// dynamic peer would not discriminate: it takes its router-id from the
	// group template, which the reload rebuilds from the new tree.
	"bgp-reload-global-router-id": {
		{kind: opWaitContains, peer: peerBIRD, command: []string{cmdBirdc, birdShowZeProtocolAll}, contains: []string{stateEstablished, reloadRouterIDBefore}, timeout: 90 * time.Second},
		{kind: opExec, peer: "ze", command: []string{"sh", "-c", "cp " + zeMountedReloadConfig + " " + zeRunningConfig}},
		{kind: opSignal, peer: "ze", argument: signalHUP},
		{kind: opWaitContains, peer: peerBIRD, command: []string{cmdBirdc, birdShowZeProtocolAll}, contains: []string{stateEstablished, reloadRouterIDAfter}, timeout: 120 * time.Second},
		{kind: opExec, peer: "ze", command: zeCommand("create bgp peer " + frrLabAddress + " asn 65001 local-address " + zeLabAddress)},
		// The session first, then the Identifier on its own, so a wrong one fails
		// by naming the value FRR holds rather than as a timeout.
		{kind: opWaitJSONFields, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowZeNeighborJSON}, timeout: 90 * time.Second,
			fields: map[string]string{frrSessionStateKey: stateEstablished}},
		{kind: opRequireJSONFields, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowZeNeighborJSON},
			fields: map[string]string{"remoteRouterId": reloadRouterIDAfter}},
	},
	"bgp-relay-withdraw-nexthop-self-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: injectPrefixFirst, timeout: 60 * time.Second},
		{kind: opFRRRouteAbsent, argument: injectPrefixFirst, timeout: 90 * time.Second},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	"bgp-remove-private-as-as4path-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: birdZeProtocol},
		{kind: opExec, peer: peerBIRD, command: []string{cmdBirdc, "enable static_routes"}},
		{kind: opFRRRoute, argument: peerPrefixSecond},
		{kind: opFRRNoAS, argument: peerPrefixSecond, absent: []string{"4200000000"}},
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: birdZeProtocol},
	},
	"bgp-remove-private-as-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opGoBGPSession, argument: zeLabAddress},
		{kind: opExec, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, gobgpAdd, peerPrefixFirst, "-a", gobgpFamilyIPv4, gobgpNextHop, gobgpLabAddress}},
		{kind: opFRRRoute, argument: peerPrefixFirst},
		{kind: opFRRNoAS, argument: peerPrefixFirst, absent: []string{"64512"}},
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opGoBGPSession, argument: zeLabAddress},
	},
	"bgp-rfc7606-speaker-dup-attr": {
		{kind: opWaitLogFields, peer: peerSpeaker, timeout: 120 * time.Second, fields: map[string]string{fieldEstablished: logValueYes, "result": speakerResultPass}, minimum: map[string]int{"route-bearing-updates": 1}},
	},
	// RFC 4271 Section 4.3, judged by GoBGP. The injector sends attribute 241
	// flagged 0xCF; GoBGP's JSON prints the flags octet of an unrecognized
	// attribute, and 224 (0xE0) is Optional, Transitive and the Partial bit
	// RFC 4271 Section 5 stamps, with the low nibble cleared. 239 (0xEF) is the
	// same octet with the nibble left set. The GoBGP-originated 10.20.0.0/24 is
	// the injector's barrier: Ze relays it there once the GoBGP session is up.
	"bgp-attr-flags-low-nibble-gobgp": {
		{kind: opGoBGPSession, argument: zeLabAddress},
		{kind: opExec, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, gobgpAdd, peerPrefixFence, "-a", gobgpFamilyIPv4, gobgpNextHop, gobgpLabAddress}},
		{kind: opGoBGPRoute, argument: injectPrefixFirst, timeout: 90 * time.Second},
		{kind: opRequireContains, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", gobgpFamilyIPv4, injectPrefixFirst, "-j"}, contains: []string{`"type":241`, `"flags":224`}},
		{kind: opRequireAbsent, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", gobgpFamilyIPv4, injectPrefixFirst, "-j"}, absent: []string{`"flags":239`}, proof: []string{`"type":241`}},
		{kind: opGoBGPSession, argument: zeLabAddress},
	},
	// RFC 8092 Section 3, judged by GoBGP. The relayed route carries 65000:1:1
	// and 65000:3:3, and Ze's export policy adds 65000:1:1 and 65000:2:2 twice.
	// GoBGP v4.10.0 prints the values in wire order inside one bracket pair,
	// `{LargeCommunity: [ a, b, c]}` (PathAttributeLargeCommunities.String,
	// pkg/packet/bgp/bgp.go), so the whole attribute is matched: each value
	// once, in the order Ze appends them. That read cannot go red: GoBGP
	// removes repeats on receipt, as RFC 8092 Section 3 requires of a
	// receiver. v4.10.0's DecodeFromBytes keeps every value, and
	// ValidateAttribute (pkg/packet/bgp/validate.go), run on every received
	// UPDATE, then drops each repeat. With the egress removal reverted, the
	// read still printed each value once on v3.31.0 (2026-10-21) and on
	// v4.10.0 (2026-10-22), so the native speaker's oracle is the proof.
	"bgp-large-community-no-repeat-gobgp": {
		{kind: opGoBGPSession, argument: zeLabAddress},
		{kind: opExec, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, gobgpAdd, peerPrefixFence, "-a", gobgpFamilyIPv4, gobgpNextHop, gobgpLabAddress}},
		{kind: opGoBGPRoute, argument: injectPrefixFirst, timeout: 90 * time.Second},
		{kind: opRequireContains, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", gobgpFamilyIPv4, injectPrefixFirst}, contains: []string{"{LargeCommunity: [ 65000:1:1, 65000:3:3, 65000:2:2]}"}},
		{kind: opGoBGPSession, argument: zeLabAddress},
		// GoBGP removes repeats on receipt, so the discriminating read is the
		// native speaker's: its oracle judges the LARGE_COMMUNITY as sent, and
		// with the egress removal reverted it fails on 65000:1:1 and 65000:2:2
		// transmitted twice in one UPDATE (GoBGP v4.10.0, 2026-10-22). The
		// injected route carries three distinct values once tagged (1:1, 3:3,
		// 2:2) and GoBGP's fence two, so a distinct count of 3 proves the
		// injected route reached the speaker with its egress tags.
		{kind: opWaitLogFields, peer: peerSpeaker, timeout: 120 * time.Second, fields: map[string]string{fieldEstablished: logValueYes, "result": speakerResultPass}, minimum: map[string]int{"route-bearing-updates": 1, speakerFieldLargeCommunityUpdates: 1, speakerFieldLargeCommunityDistinct: 3}},
	},
	// draft-ietf-bess-mup-safi Section 3.1.3.1, judged by GoBGP. K
	// (10.0.0.1/32) arrives well-formed first; then K' (same key, malformed)
	// and L (10.0.0.2/32) arrive in one UPDATE. Ze treats K' as withdrawn, so
	// GoBGP must lose K, hold L, and keep the session up.
	// RFC 9830: GoBGP reads Ze's originated SR Policies. The NLRI and label
	// assertions are in scenarioExtras.
	scenarioSRPolicyGoBGP: {
		{kind: opGoBGPSession, argument: zeLabAddress},
	},
	// RFC 9552 Section 8.2.2, judged by GoBGP downstream of Ze. peerPrefixFence
	// (10.20.0.0/24) wakes the injector once GoBGP is established, and
	// injectPrefixFirst (10.10.0.0/24) is the injector's trailing fence proving
	// Ze processed and relayed every preceding BGP-LS UPDATE. The BGP-LS NLRI
	// and session-stability assertions are in scenarioExtras.
	scenarioBGPLSReceiveGoBGP: {
		{kind: opGoBGPSession, argument: zeLabAddress},
		{kind: opExec, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, gobgpAdd, peerPrefixFence, "-a", gobgpFamilyIPv4, gobgpNextHop, gobgpLabAddress}},
		{kind: opGoBGPRoute, argument: injectPrefixFirst, timeout: 120 * time.Second},
	},
	// RFC 9830 Section 5, judged by GoBGP downstream of Ze. The route added
	// here is the injector's barrier: Ze relays it upstream once GoBGP is up.
	// The SR Policy assertions are in scenarioExtras.
	scenarioSRPolicyMalformedReceiveGoBGP: {
		{kind: opGoBGPSession, argument: zeLabAddress},
		{kind: opExec, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, gobgpAdd, peerPrefixFence, "-a", gobgpFamilyIPv4, gobgpNextHop, gobgpLabAddress}},
	},
	"bgp-mup-malformed-t1st-withdraw-gobgp": {
		{kind: opGoBGPSession, argument: zeLabAddress},
		{kind: opExec, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, gobgpAdd, peerPrefixFence, "-a", gobgpFamilyIPv4, gobgpNextHop, gobgpLabAddress}},
		{kind: opWaitContains, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", gobgpFamilyIPv4MUP}, contains: []string{"10.0.0.1/32"}, timeout: 90 * time.Second},
		{kind: opWaitContains, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", gobgpFamilyIPv4MUP}, contains: []string{"10.0.0.2/32"}, timeout: 120 * time.Second},
		{kind: opWaitAbsent, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, "-a", gobgpFamilyIPv4MUP}, absent: []string{"10.0.0.1/32"}, proof: []string{"10.0.0.2/32"}, timeout: 30 * time.Second},
		{kind: opGoBGPSession, argument: zeLabAddress},
	},
	// RFC 9234 Section 3.1, judged by FRR as Ze's Provider. Ze's own control
	// route proves the session carries Ze's routes, and Ze's RIB counting the
	// injected route proves it reached Ze, so its absence at FRR is the
	// egress filter's verdict.
	"bgp-role-rs-client-learned-not-upward-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: "10.77.4.0/24", timeout: 60 * time.Second},
		{kind: opWaitJSONFields, peer: "ze", command: zeCommand(zeShowBGPRIBStatus), minimum: map[string]int{fieldRoutesIn: 1}, timeout: 60 * time.Second},
		{kind: opFRRRouteAbsent, argument: injectPrefixFirst, timeout: 30 * time.Second},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	// RFC 7999 Section 3.1, judged by FRR, an eBGP neighbor with no BLACKHOLE
	// agreement. BIRD sends the tagged 10.200.0.1/32 and the untagged
	// 10.201.0.0/24 in one session; Ze's RIB counts both, FRR holds the
	// control and never the tagged route.
	"bgp-rfc7999-blackhole-readvertise-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: birdZeProtocol},
		{kind: opFRRRoute, argument: "10.201.0.0/24", timeout: 60 * time.Second},
		{kind: opWaitJSONFields, peer: "ze", command: zeCommand(zeShowBGPRIBStatus), minimum: map[string]int{fieldRoutesIn: 2}, timeout: 60 * time.Second},
		{kind: opFRRRouteAbsent, argument: "10.200.0.1/32", timeout: 30 * time.Second},
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: birdZeProtocol},
	},
	"bgp-role-frr": bgpRoleFRROperations(),
	// The same FRR steps with bgp-role forked: only ze.conf's plugin block differs.
	"bgp-role-frr-forked": bgpRoleFRROperations(),
	"bgp-role-gobgp": {
		{kind: opGoBGPSession, argument: zeLabAddress},
		// GoBGP has no RFC 9234 support, so the scenario proves the non-strict
		// case (RFC 9234 Section 4.2): Ze, with a role, advertises the Role
		// capability, and the session to a peer that sends none stays up.
		{kind: opDelayRequireContains, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpNeighbor, zeLabAddress}, contains: []string{gobgpDetailEstablished, gobgpRoleCapabilityReceived}, delay: 5 * time.Second},
	},
	"bgp-route-reflection-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: "ze_rr"},
		{kind: opBIRDRoute, argument: "10.38.0.0/24"},
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: "ze_rr"},
	},
	"bgp-route-withdrawal-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: injectPrefixFirst},
		{kind: opFRRRoute, argument: injectPrefixSecond},
		{kind: opFRRRoute, argument: injectPrefixThird},
		{kind: opFRRRoute, argument: injectPrefixFirst},
		{kind: opFRRRoute, argument: injectPrefixSecond},
		{kind: opFRRRoute, argument: injectPrefixThird},
		{kind: opFRRRouteAbsent, argument: injectPrefixSecond, timeout: 30 * time.Second},
		{kind: opFRRRouteAbsent, argument: injectPrefixSecond},
		{kind: opFRRRoute, argument: injectPrefixFirst},
		{kind: opFRRRoute, argument: injectPrefixThird},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	"bgp-routes-from-bird": {
		{kind: opBIRDSession, argument: birdZeProtocol},
		{kind: opBIRDRoute, argument: "10.0.0.0/24"},
		{kind: opBIRDRoute, argument: "10.0.1.0/24"},
		{kind: opBIRDRoute, argument: "10.0.2.0/24"},
		{kind: opRequireJSONFields, peer: "ze", command: zeCommand(zeShowBGPRIBStatus), minimum: map[string]int{fieldRoutesIn: 3}},
		{kind: opBIRDSession, argument: birdZeProtocol},
	},
	"bgp-routes-from-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: "10.0.0.0/24"},
		{kind: opFRRRoute, argument: "10.0.1.0/24"},
		{kind: opFRRRoute, argument: "10.0.2.0/24"},
		{kind: opRequireJSONFields, peer: "ze", command: zeCommand(zeShowBGPRIBStatus), minimum: map[string]int{fieldRoutesIn: 3}},
		{kind: opFRRSession, argument: zeLabAddress},
	},
	"bgp-routes-gobgp": {
		{kind: opGoBGPSession, argument: zeLabAddress},
		{kind: opGoBGPRoute, argument: injectPrefixFirst},
		{kind: opGoBGPRoute, argument: injectPrefixSecond},
		{kind: opExec, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, gobgpAdd, peerPrefixFence, "-a", gobgpFamilyIPv4, gobgpNextHop, gobgpLabAddress}},
		{kind: opExec, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, gobgpAdd, "10.20.1.0/24", "-a", gobgpFamilyIPv4, gobgpNextHop, gobgpLabAddress}},
		{kind: opRequireJSONFields, peer: "ze", command: zeCommand(zeShowBGPRIBStatus), minimum: map[string]int{fieldRoutesIn: 2}},
		{kind: opGoBGPSession, argument: zeLabAddress},
	},
	"bgp-routes-to-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: injectPrefixFirst},
		{kind: opFRRRoute, argument: injectPrefixSecond},
		{kind: opFRRRoute, argument: injectPrefixThird},
	},
	"bgp-send-community-suppress-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: birdZeProtocol},
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opBIRDSession, argument: birdZeProtocol},
	},
	"bgp-speaker-two-instance": {
		{kind: opWaitLogFields, peer: peerSpeaker, timeout: 90 * time.Second, fields: map[string]string{fieldEstablished: logValueYes}},
		{kind: opWaitLogFields, peer: peerSpeaker2, timeout: 90 * time.Second, fields: map[string]string{fieldEstablished: logValueYes}},
	},
	"bgp-srv6-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
	},
	"bgp-triangle": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRSession, argument: "172.30.0.4"},
		{kind: opBIRDSession, argument: birdZeProtocol},
		{kind: opBIRDSession, argument: "frr_peer"},
		{kind: opBIRDRoute, argument: peerPrefixFirst},
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRSession, argument: "172.30.0.4"},
		{kind: opBIRDSession, argument: birdZeProtocol},
	},
	scenarioVPNGoBGP: {
		{kind: opGoBGPSession, argument: zeLabAddress},
	},
	"bmp-frr": {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: "10.44.0.0/24"},
	},
	// RFC 7854 Section 4.8 Statistics Report, SENDER side, read by a collector
	// that is not ze. The BGP session with FRR is what gives the report a peer
	// to describe: ze writes one report per established peer, so a run whose
	// session never came up produces no Statistics Report at all.
	scenarioStatisticsPMACCT: {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: "10.45.0.0/24"},
	},
	// RFC 9069 Loc-RIB monitoring, SENDER side, read by a collector that is not
	// ze. pmacct decodes the per-peer header, the Peer Up Information TLVs and
	// the Peer Down reason itself, so every needle below is pmacct's reading of
	// ze's bytes.
	//
	// RFC 9069 Section 5.1 is what the two identity assertions carry: "Peer
	// Autonomous System (AS): Set to the primary router BGP autonomous system
	// number (ASN)", and "Peer BGP ID: ... otherwise, set to the global instance
	// router-id." ze.conf configures 65044 and 172.30.0.2, and pmacct must print
	// both. Section 5.2.1 is the table name: "The default value of "global" MUST
	// be used for the default Loc-RIB instance with a zero-filled
	// distinguisher."
	//
	// The scenario OVERRIDES both values on the FRR session, to 65099 and
	// 10.99.99.99, and that override is what makes the row below discriminate.
	// A router that overrides neither has one identity, so a Loc-RIB header
	// built from a cached sent OPEN and one built from configuration carry the
	// same two numbers and no assertion can tell them apart.
	// scenarioLocRIBPMACCT ("bmp-locrib-pmacct") runs through
	// checkBMPLocRIBPMACCT in check_bmp_locrib_pmacct.go (registered in
	// register_bmp_locrib_pmacct.go), which checks both RFC 9069 identity/
	// teardown and RFC 7854 Section 5 Loc-RIB dump order on pmacct.
	// RFC 9069 Loc-RIB monitoring, RECEIVER side. FRR's bmpd sends a Loc-RIB
	// feed at ze's BMP listener, so what ze parses is a third party's fabricated
	// OPEN rather than its own.
	//
	// RFC 9069 Section 6.1.1: "Each emulated peer instance MUST send a Peer Up
	// with the OPEN message indicating the address family capabilities. A BMP
	// receiver MUST process these capabilities to know which peer belongs to
	// which address family." `show bmp | peers` is where ze reports that reading,
	// so the family, the AS and the BGP ID together prove the OPEN was parsed:
	// a receiver that walked the OPEN bytes as Information TLVs records none of
	// the three.
	scenarioLocRIBReceiverFRR: {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opWaitContains, peer: "ze", command: zeCommand(zeShowBMPPeers),
			contains: []string{"65045", frrLabAddress, zeIPv4Unicast},
			timeout:  120 * time.Second},
	},
	"isis-auth-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowISISNeighbor}, contains: []string{"Up"}, timeout: 90 * time.Second},
	},
	"isis-convergence-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowISISNeighbor}, contains: []string{"Up"}, timeout: 90 * time.Second},
		{kind: opExec, peer: peerFRR, command: []string{"ip", ipObjectLink, ipActionSet, containerInterface, linkDown}},
		{kind: opWaitAbsent, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowISISNeighbor}, absent: []string{"Up"}, proof: []string{"System"}, timeout: 30 * time.Second},
		{kind: opExec, peer: peerFRR, command: []string{"ip", ipObjectLink, ipActionSet, containerInterface, "up"}},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowISISNeighbor}, contains: []string{"Up"}, timeout: 90 * time.Second},
	},
	"isis-dualstack-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowISISNeighbor}, contains: []string{"Up"}, timeout: 90 * time.Second},
	},
	"isis-lan-dis-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowISISNeighbor}, contains: []string{"Up"}, timeout: 90 * time.Second},
	},
	// bgp-bfd-strict-frr is the interoperability half of
	// draft-ietf-idr-bgp-bfd-strict-mode Section 1: "always using 'strict-mode'
	// would preclude BGP operation in an environment where not all routers
	// support BFD strict-mode".
	//
	// Ze runs strict mode. FRR 10.3.1 does not implement the draft -- its bgpd
	// binary carries no BFD strict-mode capability, only the RFC 9234
	// local-role strict-mode of a different feature -- so its OPEN carries no
	// capability 74 and BfdStrictNegotiated stays FALSE on both sides.
	//
	// The scenario's frr.conf configures NO BFD at all, and that is what makes
	// it DISCRIMINATE rather than merely pass. Ze's own BFD session to FRR
	// therefore never leaves Down, so the negotiation half of the condition is
	// the ONLY thing that can let this session establish. Drop that half and
	// the session hangs in OpenSent forever.
	//
	// A first cut configured FRR's bfdd, and it was NOT discriminating: with
	// BFD genuinely Up, removing the negotiation test changed nothing, because
	// the bfd.SessionState half of the condition released the session anyway.
	//
	// bgp-bfd-strict-speaker is the POSITIVE half of
	// draft-ietf-idr-bgp-bfd-strict-mode: a peer that DOES implement the draft.
	//
	// The lab's own wire-level speaker advertises capability 74 and answers BFD
	// only after a silent window, so BfdStrictNegotiated is TRUE on both sides
	// and ze's BFD session cannot leave Down for the length of that window. The
	// speaker's own oracle judges the ORDERING, which is the only thing the
	// draft actually changes: ze must send no KEEPALIVE while the BFD session
	// is down (Section 8.5.5), and must send one once it is up (Section 8.5.1).
	// A capability byte echoed back would prove neither.
	//
	// `result: PASS` is that oracle's verdict; `established: yes` is the second
	// half of it stated separately, so a run that failed for a reason the
	// oracle did not name still shows which of the two facts was missing.
	// bgp-bfd-strict-preup-speaker is the SHARED-SESSION path: a top-level
	// pinned `single-hop-session` and a strict BGP peer naming the same
	// neighbor, with matching `local` leaves so api.SessionRequest.Key
	// collides and the engine holds ONE session serving both, which is what
	// RFC 5882 Section 4.4 requires of two clients for one neighbor.
	//
	// It proves that arrangement establishes. The class of defect it guards
	// against, an optional leaf that silently participates in an identity, is
	// plan/journal/absent-value-is-a-distinct-identity.md.
	//
	// WHAT IT DOES NOT PROVE, measured rather than assumed: it does not
	// discriminate the Subscribe snapshot. Removing the snapshot leaves it
	// GREEN, because the pinned session and the BGP peer are created by one
	// daemon start, so the peer subscribes BEFORE the session can reach Up and
	// learns Up from a transition it is already subscribed for. The scenario
	// that DOES reach the pre-up condition is bgp-bfd-strict-reload-speaker
	// above, which adds the strict peer by SIGHUP reload once BFD is already
	// Up.
	// bgp-bfd-strict-reload-speaker is the PRE-UP path, the one arrangement of
	// this lab that reaches it. ze starts with the pinned session and no peer to
	// the speaker, so BFD reaches Up against the speaker's responder while no
	// BGP peer exists. The checker then replaces the running config and sends
	// SIGHUP: applyPinned keeps the live handle of the unchanged pinned entry,
	// so the session stays Up, and the strict peer the reload adds subscribes to
	// a session that has no further transition to give it.
	//
	// Remove the Subscribe snapshot and this goes RED: the peer reads Down
	// forever, withholds its KEEPALIVE under
	// draft-ietf-idr-bgp-bfd-strict-mode Section 8.5.5, and never establishes.
	//
	// The refcount assertion is RFC 5882 Section 4.4 end to end: one session
	// serving the pinned entry and the BGP peer, not two sessions on one link.
	"bgp-bfd-strict-reload-speaker": {
		{kind: opWaitContains, peer: "ze", command: zeCommand(zeShowBFDSessions), contains: []string{bfdStateUpJSON}, timeout: 90 * time.Second},
		{kind: opExec, peer: "ze", command: []string{"sh", "-c", "cp " + zeMountedReloadConfig + " " + zeRunningConfig}},
		{kind: opSignal, peer: "ze", argument: signalHUP},
		{kind: opWaitContains, peer: "ze", command: zeCommand("show bgp peer"), contains: []string{peerStateEstablishedJSON}, timeout: 120 * time.Second},
		{kind: opRequireContains, peer: "ze", command: zeCommand(zeShowBFDSessions), contains: []string{bfdRefcountTwoJSON}},
		{kind: opWaitLogFields, peer: peerSpeaker, timeout: 150 * time.Second, fields: map[string]string{
			fieldResult: speakerResultPass, fieldEstablished: logValueYes, fieldBFDUp: logValueYes,
		}},
	},
	"bgp-bfd-strict-preup-speaker": {
		{kind: opWaitLogFields, peer: peerSpeaker, timeout: 150 * time.Second, fields: map[string]string{
			fieldResult: speakerResultPass, fieldEstablished: logValueYes, fieldBFDUp: logValueYes,
		}},
	},
	// bgp-bfd-strict-admindown-speaker is the RFC 5882 Section 4.1 release: the
	// speaker is silent, then sends BFD AdminDown while ze waits in OpenSent.
	// `bfd-up: no` shows that only the neighbor's AdminDown can have released the
	// wait, and that field exists only when the responder ran. The oracle requires
	// ze's OPEN inside the silence and its KEEPALIVE after the first AdminDown
	// (judgeBFDAdminDown). `capture-complete: yes` says ze kept the session.
	// `established: yes` says only that the speaker read one KEEPALIVE, which a ze
	// that ran its keepalive timer in OpenSent would send too, so ze itself must
	// report Established.
	"bgp-bfd-strict-admindown-speaker": {
		{kind: opWaitContains, peer: "ze", command: zeCommand("show bgp peer"), contains: []string{peerStateEstablishedJSON}, timeout: 90 * time.Second},
		{kind: opWaitLogFields, peer: peerSpeaker, timeout: 150 * time.Second, fields: map[string]string{
			fieldResult: speakerResultPass, fieldEstablished: logValueYes, fieldBFDUp: "no",
			fieldCaptureComplete: logValueYes,
		}},
	},
	// bgp-bfd-shutdown-lifted-speaker lifts ze's own BFD shutdown under an
	// Established session (RFC 5882 Section 3.3). Before the reload, `show bfd` must
	// name AdminDown and two clients. Without that the reload could lift nothing, or
	// lift a session the BGP peer does not use, and the run would still pass. The
	// peer and the pinned entry are the only clients, so a count of two means one
	// session. A reload then brings BFD up, and `capture-complete: yes` says the
	// speaker's one connection lasted to the end: a close sends a NOTIFICATION,
	// which ends the capture early.
	"bgp-bfd-shutdown-lifted-speaker": {
		{kind: opWaitContains, peer: "ze", command: zeCommand("show bgp peer"), contains: []string{peerStateEstablishedJSON}, timeout: 90 * time.Second},
		{kind: opRequireContains, peer: "ze", command: zeCommand(zeShowBFDSessions), contains: []string{bfdStateAdminDownJSON, bfdRefcountTwoJSON}},
		{kind: opExec, peer: "ze", command: []string{"sh", "-c", "cp " + zeMountedReloadConfig + " " + zeRunningConfig}},
		{kind: opSignal, peer: "ze", argument: signalHUP},
		{kind: opWaitContains, peer: "ze", command: zeCommand(zeShowBFDSessions), contains: []string{bfdStateUpJSON}, timeout: 60 * time.Second},
		{kind: opRequireContains, peer: "ze", command: zeCommand("show bgp peer"), contains: []string{peerStateEstablishedJSON}},
		{kind: opWaitLogFields, peer: peerSpeaker, timeout: 150 * time.Second, fields: map[string]string{
			fieldResult: speakerResultPass, fieldCaptureComplete: logValueYes, fieldBFDUp: logValueYes,
		}},
	},
	"bgp-bfd-strict-speaker": {
		{kind: opWaitLogFields, peer: peerSpeaker, timeout: 150 * time.Second, fields: map[string]string{
			fieldResult: speakerResultPass, fieldEstablished: logValueYes, fieldBFDUp: logValueYes,
		}},
	},
	"bgp-bfd-strict-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowZeNeighborJSON}, contains: []string{stateEstablished}, timeout: 90 * time.Second},
		// Ze's own side of the same fact: a strict-mode peer whose neighbor
		// never advertised capability 74 must reach ESTABLISHED, not sit in
		// OPENSENT waiting for a BFD session the far end will never gate on.
		{kind: opWaitContains, peer: "ze", command: zeCommand("show bgp peer"), contains: []string{peerStateEstablishedJSON}, timeout: 60 * time.Second},
	},
	"isis-redist-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowISISNeighbor}, contains: []string{"Up"}, timeout: 60 * time.Second},
	},
	"ospf-accept-lifetime-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{zeLabAddress}, timeout: 90 * time.Second},
	},
	"ospf-accept-lifetime-last-key-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospf-auth-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospf-auto-cost-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospf-bfd-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowBFDPeers}, contains: []string{zeLabAddress, bfdStatusUp}, timeout: 60 * time.Second},
		{kind: opExec, peer: peerFRR, command: []string{"ip", ipObjectLink, ipActionSet, containerInterface, linkDown}},
		{kind: opWaitAbsent, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, absent: []string{ospfStateFull}, proof: []string{ospfNeighborHeading}, timeout: 15 * time.Second},
		{kind: opExec, peer: peerFRR, command: []string{"ip", ipObjectLink, ipActionSet, containerInterface, "up"}},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowBFDPeers}, contains: []string{zeLabAddress, bfdStatusUp}, timeout: 60 * time.Second},
	},
	"ospf-broadcast-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospf-convergence-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
		{kind: opExec, peer: peerFRR, command: []string{"ip", ipObjectLink, ipActionSet, containerInterface, linkDown}},
		{kind: opWaitAbsent, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, absent: []string{ospfStateFull}, proof: []string{ospfNeighborHeading}, timeout: 30 * time.Second},
		{kind: opExec, peer: peerFRR, command: []string{"ip", ipObjectLink, ipActionSet, containerInterface, "up"}},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospf-debug-inject-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospf-debug-te-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospf-gr-fib-retention": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospf-gr-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospf-gr-helper-broadcast-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospf-ipsec-ah-frr": {
		ospfIPsecPeerSetup(xfrmProtoAH, "0x101"),
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
		{kind: opRequireContains, peer: "ze", command: []string{"ip", "-6", ipObjectXfrm, xfrmObjectState}, contains: []string{xfrmProtoAH, xfrmModeTransport, xfrmAuthTruncSHA256}},
		{kind: opRequireContains, peer: peerFRR, command: []string{"ip", "-6", ipObjectXfrm, xfrmObjectState}, contains: []string{xfrmProtoAH, xfrmModeTransport, xfrmAuthTruncSHA256}},
		{kind: opRequireAbsent, peer: "ze", command: []string{"ip", "-6", ipObjectXfrm, xfrmObjectState}, absent: []string{" enc "}, proof: []string{xfrmProtoAH, xfrmModeTransport}},
		{kind: opRequireContains, peer: "ze", command: []string{"ip", "-6", ipObjectXfrm, "policy"}, contains: []string{"dir out", "proto ospf", "tmpl", xfrmProtoAH, xfrmModeTransport}},
	},
	"ospf-ipsec-frr": {
		ospfIPsecPeerSetup(xfrmProtoESP, "0x100"),
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
		{kind: opRequireContains, peer: "ze", command: []string{"ip", "-6", ipObjectXfrm, xfrmObjectState}, contains: []string{xfrmProtoESP, xfrmModeTransport, xfrmAuthTruncSHA256}},
		{kind: opRequireContains, peer: peerFRR, command: []string{"ip", "-6", ipObjectXfrm, xfrmObjectState}, contains: []string{xfrmProtoESP, xfrmModeTransport, xfrmAuthTruncSHA256}},
		{kind: opRequireContains, peer: "ze", command: []string{"ip", "-6", ipObjectXfrm, "policy"}, contains: []string{"dir out", "proto ospf", "tmpl", xfrmProtoESP, xfrmModeTransport}},
	},
	"ospf-ldp-sync-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospf-multiaf-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	// Ze against a second Ze (ze-peer.conf): FRR ospf6d has no IPv4-unicast
	// address family (assumption A-9). The second Ze must run the
	// IPv4-unicast-over-OSPFv3 instance (RFC 5838, Instance ID 64), and its
	// kernel must hold 10.99.0.0/24, a static prefix only Ze has, which Ze
	// redistributes as an AS-External LSA carrying an IPv4 prefix (RFC 5838
	// sec 2.7). The peer computes that route only after SPF reaches Ze through
	// the two-way Router-LSA check, which needs a Full adjacency (RFC 2328
	// sec 16.1), and installs it through Ze's address on the lab link. Ze
	// installs every FIB route with rtm_protocol 250 (rtproto.FIBKernel), and
	// the peer has no other source for the prefix, so proto 250 names the
	// OSPF route; -N prints the number whatever rt_protos maps it to.
	"ospf-multiaf-v4-frr": {
		{kind: opWaitContains, peer: peerZePeer, command: zeCommand("show ospf ipv6 instance"), contains: []string{zeOSPFv3IPv4AF, zeOSPFv3IPv4InstanceID}, timeout: 60 * time.Second},
		// The peer's own view of its IPv4-unicast adjacency: only that address family
		// runs, so the one row it answers is the Ze under test (router-id 172.30.0.2 in
		// ze.conf), Full. Read from the IPv6-unicast engine alone, as every OSPFv3 view
		// was before, the answer is empty and this step stays red.
		{kind: opWaitContains, peer: peerZePeer, command: zeCommand("show ospf ipv6 neighbor | limit address-family ipv4-unicast"), contains: []string{zeOSPFv3IPv4AF, zeOSPFv3IPv4InstanceID, `"router-id": "172.30.0.2"`, zeOSPFNeighborFull}, timeout: 90 * time.Second},
		{kind: opWaitContains, peer: peerZePeer, command: []string{"ip", "-N", "-4", ipObjectRoute, ipActionShow, "10.99.0.0/24"}, contains: []string{"10.99.0.0/24", "via " + zeLabAddress, "proto 250"}, timeout: 120 * time.Second},
		// The peer's own view of the route it installed: the ospf provider of show rib reads
		// the routes each engine's last SPF run selected, the same set that run handed the
		// installer (spf.Computer.Run, c.last), so the AS-External 10.99.0.0/24 the kernel
		// holds above is a row here, computed by the OSPFv3 IPv4-unicast instance: version 3,
		// Instance ID 64 (RFC 5838 Section 2.1), family ipv4/unicast. An answer that read the
		// IPv6-unicast engine alone would hold no row of 10.99.0.0/24, so this step would stay
		// red.
		{kind: opWaitContains, peer: peerZePeer, command: zeCommand(zeShowRIBOSPF + " | limit exact 10.99.0.0/24"), contains: []string{`"family": "ipv4/unicast"`, `"version": 3`, zeOSPFv3IPv4InstanceID, `"prefix": "10.99.0.0/24"`}, timeout: 60 * time.Second},
	},
	"ospf-multiarea-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospf-multiinstance-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 120 * time.Second},
	},
	"ospf-nbma-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 120 * time.Second},
	},
	"ospf-opaque-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospf-p2p-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	// FRR's eth0 loses Docker's subnet and takes the /32 its lo holds, the form
	// FRR runs as unnumbered; Ze's eth0 is unnumbered through its own config.
	// The flush also takes FRR's default route, and Docker starts every lab
	// namespace with loose reverse-path filtering (rp_filter 2), which drops a
	// packet whose source has no route at all: FRR then never receives a Hello
	// from Ze's donor 10.255.0.2 (measured 2026-10-20, IPReversePathFilter
	// counting each one, Hello Rx 0) and never learns the route that would
	// admit it. /proc/sys is read-only in the container, so FRR gets back a
	// default route out of eth0, the shape Ze's side keeps from Docker. OSPF's
	// /32s are more specific, so the route checks below still see OSPF's.
	"ospf-p2p-unnumbered-frr": {
		{kind: opExec, peer: peerFRR, command: []string{"sh", "-c", "ip -4 addr flush dev eth0 && ip addr add " + frrUnnumberedDonor + "/32 dev lo && ip addr add " + frrUnnumberedDonor + "/32 dev eth0 && ip route add default dev eth0"}},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull, zeUnnumberedDonor}, timeout: 90 * time.Second},
	},
	"ospf-ptmp-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospf-redist-static-tag-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
		// The route's own `tag 4242` reaches FRR as the External Route Tag of the
		// Type 5, ahead of the `tag 7` the `ospf` container sets for the static
		// source; the untagged route takes that 7. Reading the LSA by Link State ID
		// keeps each tag tied to its own prefix.
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show ip ospf database external 10.99.0.0"}, contains: []string{"External Route Tag: 4242"}, timeout: 90 * time.Second},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", "show ip ospf database external 10.98.0.0"}, contains: []string{"External Route Tag: 7"}, timeout: 90 * time.Second},
	},
	"ospf-ri-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospf-self-lsa-flush-frr": ospfSelfLSAFlushOperations,
	"ospf-sr-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPFNeighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospfv3-bfd-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowBFDPeers}, contains: []string{bfdStatusUp}, timeout: 60 * time.Second},
		{kind: opExec, peer: peerFRR, command: []string{"ip", ipObjectLink, ipActionSet, containerInterface, linkDown}},
		{kind: opWaitAbsent, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, absent: []string{ospfStateFull}, proof: []string{ospfNeighborHeading}, timeout: 15 * time.Second},
		{kind: opExec, peer: peerFRR, command: []string{"ip", ipObjectLink, ipActionSet, containerInterface, "up"}},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowBFDPeers}, contains: []string{bfdStatusUp}, timeout: 60 * time.Second},
	},
	"ospfv3-broadcast-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospfv3-debug-decode-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospfv3-debug-inject-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospfv3-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospfv3-gr-fib-retention": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospfv3-gr-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospfv3-multiarea-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Route}, contains: []string{"2001:db8:a1::/64"}, timeout: 90 * time.Second},
	},
	"ospfv3-nbma-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}},
	},
	"ospfv3-nssa-redist-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
		{kind: opGoBGPSession, argument: zeLabAddress},
		{kind: opExec, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, gobgpAdd, ospf6NSSAPrefix, "-a", "ipv6", gobgpNextHop, "fd00:1e:0::5"}},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Route}, contains: []string{ospf6NSSAPrefix}, timeout: 90 * time.Second},
	},
	"ospfv3-ptmp-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, timeout: 120 * time.Second},
	},
	"ospfv3-redist-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
		{kind: opGoBGPSession, argument: zeLabAddress},
		{kind: opExec, peer: peerGoBGP, command: []string{cmdGoBGP, gobgpGlobal, gobgpRIB, gobgpAdd, "2001:db8:5e5::/48", "-a", "ipv6", gobgpNextHop, "fd00:1e:0::5"}},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Route}, contains: []string{"2001:db8:5e5::/48"}, timeout: 90 * time.Second},
	},
	"ospfv3-ri-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
	},
	"ospfv3-stub-frr": {
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Neighbor}, contains: []string{ospfStateFull}, timeout: 90 * time.Second},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowOSPF6Route}, contains: []string{"::/0"}, timeout: 90 * time.Second},
	},
	scenarioRPKIFRR: {
		{kind: opFRRSession, argument: zeLabAddress},
	},
	scenarioShutdownCeaseFRR: {
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opFRRRoute, argument: injectPrefixFirst, timeout: 60 * time.Second},
		{kind: opFRRRoute, argument: injectPrefixFirst},
		{kind: opSignal, peer: "ze", argument: signalTERM},
		{kind: opFRRRouteAbsent, argument: injectPrefixFirst, timeout: 30 * time.Second},
	},
	"vrrp-mastership-keepalived": {
		{kind: opWaitContains, peer: "ze", command: []string{"ip", "-o", "-f", ipFamilyInet, ipObjectAddr}, contains: []string{vrrpVirtualAddress}, timeout: 40 * time.Second},
		{kind: opRequireAbsent, peer: peerKeepalived, command: []string{"ip", "-o", "-f", ipFamilyInet, ipObjectAddr}, absent: []string{vrrpVirtualAddress}, proof: []string{containerInterface}},
		{kind: opSignal, peer: "ze", argument: signalTERM},
		{kind: opWaitContains, peer: peerKeepalived, command: []string{"ip", "-o", "-f", ipFamilyInet, ipObjectAddr}, contains: []string{vrrpVirtualAddress}, timeout: 12 * time.Second},
		{kind: opStart, peer: "ze"},
		{kind: opWaitContains, peer: "ze", command: []string{"ip", "-o", "-f", ipFamilyInet, ipObjectAddr}, contains: []string{vrrpVirtualAddress}, timeout: 40 * time.Second},
		{kind: opRequireAbsent, peer: peerKeepalived, command: []string{"ip", "-o", "-f", ipFamilyInet, ipObjectAddr}, absent: []string{vrrpVirtualAddress}, proof: []string{containerInterface}},
	},
	// RFC 3768 Section 7.1: the VRRPv2 address owner discards every
	// advertisement. keepalived claims ze's owned address at priority 255 from
	// a greater source address, which demotes a router that processes it.
	// keepalived holding the address shows it runs as Master and advertises.
	// The owner counter shows its advertisements reached ze. The /32 on ze's
	// virtual-MAC interface, still present after several advertisement
	// intervals, shows ze stayed Master.
	"vrrp-v2-owner-keepalived": {
		{kind: opWaitContains, peer: "ze", command: []string{"ip", "-o", "-f", ipFamilyInet, ipObjectAddr}, contains: []string{vrrpOwnerVirtualInterfaceAddress}, timeout: 40 * time.Second},
		{kind: opWaitContains, peer: peerKeepalived, command: []string{"ip", "-o", "-f", ipFamilyInet, ipObjectAddr}, contains: []string{vrrpOwnerAddress}, timeout: 20 * time.Second},
		{kind: opDelayRequireContains, peer: "ze", command: []string{"ip", "-o", "-f", ipFamilyInet, ipObjectAddr}, contains: []string{vrrpOwnerVirtualInterfaceAddress}, delay: 8 * time.Second},
		{kind: opRequireJSONFields, peer: "ze", command: zeCommand("show vrrp | statistics"), minimum: map[string]int{vrrpOwnerDiscardField: 3}},
	},
}

// ospfIPsecPeerSetup keys FRR's kernel for the ospf-ipsec scenarios, which is what
// FRR ospf6d cannot do from frr.conf. It mirrors what ze installs (RFC 4552 §7, one manual
// SPI and key on every state; buildIPsecInterfaceSAs, internal/plugins/ospf): one
// transport-mode state per OSPF destination FRR has, the two multicast groups, its own
// link-local and ze's, and an out and an in policy for protocol 89. Ze's link-local is
// derived from its MAC (EUI-64, which is how the kernel assigned it) after one ping to
// its lab address fills FRR's neighbor cache. proto is the "proto esp" or "proto ah"
// token `ip xfrm` prints, and spi the hex SPI the scenario's ze.conf configures.
//
// The peer state keyed on ze's link-local is what lets FRR's Database Description reach
// ze. The one keyed on FRR's own link-local is what ze's Database Description resolves
// on arrival, and the matching outbound state on ze's side is installed by ze itself when
// FRR's first Hello arrives: without it the adjacency stops at ExStart, which is the red
// this scenario was measured against.
func ospfIPsecPeerSetup(proto, spi string) operation {
	proto = strings.TrimPrefix(proto, "proto ")
	encryption := ""
	if proto == "esp" {
		encryption = " enc cipher_null ''"
	}
	script := "set -e\n" +
		"key=0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef\n" +
		"local=$(ip -6 addr show dev eth0 scope link | awk '/inet6/ {sub(\"/.*\", \"\", $2); print $2; exit}')\n" +
		"ping -c 1 -W 2 " + zeLabAddress + " >/dev/null 2>&1 || true\n" +
		"mac=$(ip neigh show " + zeLabAddress + " dev eth0 | awk '{for (i = 1; i <= NF; i++) if ($i == \"lladdr\") print $(i + 1)}')\n" +
		"test -n \"$local\" -a -n \"$mac\"\n" +
		"set -- $(echo \"$mac\" | tr ':' ' ')\n" +
		"peer=$(printf 'fe80::%02x%s:%sff:fe%s:%s%s' $(( 0x$1 ^ 2 )) \"$2\" \"$3\" \"$4\" \"$5\" \"$6\")\n" +
		"for dst in ff02::5 ff02::6 \"$local\" \"$peer\"; do\n" +
		"  ip -6 xfrm state add src :: dst \"$dst\" proto " + proto + " spi " + spi +
		" mode transport auth-trunc 'hmac(sha256)' \"$key\" 128" + encryption +
		" sel src ::/0 dst ::/0 proto ospf\n" +
		"done\n" +
		"ip -6 xfrm policy add dir out src ::/0 dst ::/0 proto ospf tmpl proto " + proto + " mode transport\n" +
		"ip -6 xfrm policy add dir in src ::/0 dst ::/0 proto ospf tmpl proto " + proto + " mode transport\n" +
		"echo \"ospf-ipsec: frr keyed local=$local peer=$peer\"\n"
	return operation{kind: opExec, peer: peerFRR, command: []string{"sh", "-c", script}}
}
