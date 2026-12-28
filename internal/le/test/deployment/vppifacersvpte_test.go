// Design: docs/architecture/testing/interop.md -- real VPP RSVP-TE transit swap proof

package testdeployment

import (
	"encoding/binary"
	"net/netip"
	"strings"
	"testing"
)

// VALIDATES: RSVP-TE raw Ethernet/IPv4/protocol-46 PATH, RESV, and PathTear
// wire builders, matchers, and decoders, including Router Alert options,
// variable-IHL parsing, checksums, and config generation.
// PREVENTS: malformed RSVP frames or variable-IHL match bugs silently failing
// wire capture on peer containers.
func TestRSVPTESwapWirePacketBuildAndParse(t *testing.T) {
	pathFrame, err := buildRSVPPathFrame()
	if err != nil {
		t.Fatalf("buildRSVPPathFrame: %v", err)
	}
	if !matchRSVPWireFrame(pathFrame, rsvpWireMsgPath) {
		t.Fatal("matchRSVPWireFrame missed Router Alert PATH")
	}
	if matchRSVPWireFrame(pathFrame, rsvpWireMsgResv) {
		t.Fatal("matchRSVPWireFrame matched PATH as RESV")
	}
	decodedPath, err := decodeRSVPWireFrame(pathFrame)
	if err != nil {
		t.Fatalf("decodeRSVPWireFrame(PATH): %v", err)
	}
	if !decodedPath.hasRouterAlert || decodedPath.msgType != rsvpWireMsgPath {
		t.Fatalf("decoded PATH = %+v, want hasRouterAlert=true msgType=1", decodedPath)
	}
	if problem := verifyRelayedRSVPMessage(decodedPath, rsvpWireMsgPath, rsvptePeerUpIPBytes, rsvpteEgressIPBytes, rsvptePeerUpIPBytes); problem != "" {
		t.Fatalf("verifyRelayedRSVPMessage(PATH): %s", problem)
	}

	resvFrame, err := buildRSVPResvFrame(rsvpteDownstreamLabel)
	if err != nil {
		t.Fatalf("buildRSVPResvFrame: %v", err)
	}
	if !matchRSVPWireFrame(resvFrame, rsvpWireMsgResv) {
		t.Fatal("matchRSVPWireFrame missed RESV")
	}
	decodedResv, err := decodeRSVPWireFrame(resvFrame)
	if err != nil {
		t.Fatalf("decodeRSVPWireFrame(RESV): %v", err)
	}
	if decodedResv.hasRouterAlert || !decodedResv.hasLabel || decodedResv.label != rsvpteDownstreamLabel {
		t.Fatalf("decoded RESV = %+v, want label=%d without Router Alert", decodedResv, rsvpteDownstreamLabel)
	}
	if problem := verifyRelayedRSVPMessage(decodedResv, rsvpWireMsgResv, rsvptePeerDnIPBytes, rsvpteDnLocalBytes, rsvptePeerDnIPBytes); problem != "" {
		t.Fatalf("verifyRelayedRSVPMessage(RESV): %s", problem)
	}

	tearFrame, err := buildRSVPPathTearFrame()
	if err != nil {
		t.Fatalf("buildRSVPPathTearFrame: %v", err)
	}
	if !matchRSVPWireFrame(tearFrame, rsvpWireMsgPathTear) {
		t.Fatal("matchRSVPWireFrame missed Router Alert PathTear")
	}
	decodedTear, err := decodeRSVPWireFrame(tearFrame)
	if err != nil {
		t.Fatalf("decodeRSVPWireFrame(PathTear): %v", err)
	}
	if problem := verifyRelayedRSVPMessage(decodedTear, rsvpWireMsgPathTear, rsvptePeerUpIPBytes, rsvpteEgressIPBytes, rsvptePeerUpIPBytes); problem != "" {
		t.Fatalf("verifyRelayedRSVPMessage(PathTear): %s", problem)
	}

	// Reject out-of-range RESV labels, truncated frames, non-RSVP protocol, and bad checksums.
	for _, badLabel := range []uint32{0, 15, mplsLabelMax + 1} {
		if _, err := buildRSVPResvFrame(badLabel); err == nil {
			t.Errorf("buildRSVPResvFrame accepted invalid label %d", badLabel)
		}
	}
	if matchRSVPWireFrame(pathFrame[:20], rsvpWireMsgPath) {
		t.Error("matchRSVPWireFrame matched truncated frame")
	}
	wrongProto := append([]byte(nil), resvFrame...)
	wrongProto[14+9] = 17
	if matchRSVPWireFrame(wrongProto, rsvpWireMsgResv) {
		t.Error("matchRSVPWireFrame matched UDP protocol 17")
	}
	badChecksum := append([]byte(nil), pathFrame...)
	badChecksum[len(badChecksum)-1] ^= 0xff
	if _, err := decodeRSVPWireFrame(badChecksum); err == nil {
		t.Error("decodeRSVPWireFrame accepted corrupted RSVP checksum")
	}

	cfg := rsvpteTransitSwapConfig("")
	for _, needle := range []string{
		"lcp { enabled true; }",
		"backend vpp;",
		"os-name host-veth-up;",
		"os-name host-veth-dn;",
		"router-id 10.91.1.1;",
		"refresh-period 2;",
		"interface up0 {",
		"interface dn0 {",
	} {
		if !strings.Contains(cfg, needle) {
			t.Errorf("rsvpteTransitSwapConfig missing %q:\n%s", needle, cfg)
		}
	}
	if decodedPath.srcIP != netip.MustParseAddr(rsvptePeerUpIP) {
		t.Errorf("PATH srcIP = %s, want %s", decodedPath.srcIP, rsvptePeerUpIP)
	}
}

// VALIDATES: multi-label 0x8847 Ethernet frame encoding and decoding, including
// EOS=0 two-label stacks, uniform TTL check helpers, and malformed stack bounds.
// PREVENTS: EOS=0 stack encoding errors or truncated-stack false positives.
func TestRSVPTESwapTwoLabelMPLSStack(t *testing.T) {
	tag := []byte("ze-rsvpte-stack-unit")
	frame, err := buildMPLSStackFrame(rsvpteVPPUpMACBytes, rsvptePeerUpMACBytes, []mplsStackEntry{
		{label: 5000, bos: false, ttl: 63},
		{label: 9000, bos: true, ttl: 32},
	}, rsvptePeerUpIPBytes, rsvpteEgressIPBytes, tag)
	if err != nil {
		t.Fatalf("buildMPLSStackFrame: %v", err)
	}

	stack, payload, err := decodeMPLSStack(frame)
	if err != nil {
		t.Fatalf("decodeMPLSStack: %v", err)
	}
	if !twoLabelSwapMatches(stack, payload, 5000, 63, 9000, 32, tag) {
		t.Fatalf("twoLabelSwapMatches failed for decoded stack %+v", stack)
	}
	if twoLabelSwapMatches(stack, payload, 5000, 64, 9000, 32, tag) {
		t.Fatal("twoLabelSwapMatches accepted wrong outer TTL 64")
	}
	if singleSwapMatches(stack, payload, 5000, 63, tag) {
		t.Fatal("singleSwapMatches accepted a two-label stack")
	}

	eos1, err := buildMPLSStackFrame(rsvpteVPPUpMACBytes, rsvptePeerUpMACBytes, []mplsStackEntry{
		{label: 5000, bos: true, ttl: 63},
	}, rsvptePeerUpIPBytes, rsvpteEgressIPBytes, tag)
	if err != nil {
		t.Fatalf("buildMPLSStackFrame(EOS=1): %v", err)
	}
	stack1, payload1, err := decodeMPLSStack(eos1)
	if err != nil {
		t.Fatalf("decodeMPLSStack(EOS=1): %v", err)
	}
	if !singleSwapMatches(stack1, payload1, 5000, 63, tag) {
		t.Fatalf("singleSwapMatches failed for %+v", stack1)
	}

	// Reject empty stack, invalid BoS ordering, out-of-range labels, and non-MPLS frames.
	if _, err := buildMPLSStackFrame(rsvpteVPPUpMACBytes, rsvptePeerUpMACBytes, nil, rsvptePeerUpIPBytes, rsvpteEgressIPBytes, tag); err == nil {
		t.Error("buildMPLSStackFrame accepted empty stack")
	}
	if _, err := buildMPLSStackFrame(rsvpteVPPUpMACBytes, rsvptePeerUpMACBytes, []mplsStackEntry{
		{label: 5000, bos: true, ttl: 64},
		{label: 9000, bos: true, ttl: 32},
	}, rsvptePeerUpIPBytes, rsvpteEgressIPBytes, tag); err == nil {
		t.Error("buildMPLSStackFrame accepted BoS=true on outer label")
	}
	if _, err := buildMPLSStackFrame(rsvpteVPPUpMACBytes, rsvptePeerUpMACBytes, []mplsStackEntry{
		{label: 15, bos: true, ttl: 64},
	}, rsvptePeerUpIPBytes, rsvpteEgressIPBytes, tag); err == nil {
		t.Error("buildMPLSStackFrame accepted reserved label 15")
	}
	nonMPLS := append([]byte(nil), frame...)
	binary.BigEndian.PutUint16(nonMPLS[12:14], ethTypeIPv4)
	if _, _, err := decodeMPLSStack(nonMPLS); err == nil {
		t.Error("decodeMPLSStack accepted EtherType 0x0800")
	}
	if _, _, err := decodeMPLSStack(frame[:18]); err == nil {
		t.Error("decodeMPLSStack accepted frame missing bottom-of-stack LSE")
	}
}

// VALIDATES: vppMPLSFIBHasSwap requires both eos and neos entries for inLabel
// with a resolved single-label labels:[[outLabel ...]] swap path toward exact
// nextHop (rejecting dpo-drop and multi-label stacks), and mplsForwardingListsSwap
// matches only swap rows with exact outLabel and nextHop.
// PREVENTS: half-installed swaps, dpo-drop entries, pop entries, or wrong-label swaps passing.
func TestRSVPTESwapVPPAndForwardingMatchers(t *testing.T) {
	const vppSwapFixture = `MPLS-VRF:0, fib_index:0 locks:[interface:4, CLI:1, API:1, ]
16:eos/21 fib:0 index:30 locks:2
  API refs:1 src-flags:added,contributing,active,
    path-list:[45] locks:4 flags:shared, uPRF-list:35 len:1 itfs:[2, ]
      path:[61] pl-index:45 ip4 weight=1 pref=0 attached-nexthop:  oper-flags:resolved,
        10.91.2.2 host-veth-dn
    Extensions:
     path:61  labels:[[5000 uniform ttl:0 exp:0]]
 forwarding:   mpls-eos-chain
  [@0]: dpo-load-balance: [proto:mpls index:34 buckets:1 uRPF:35 to:[0:0]]
    [0] [@0]: mpls-label[1]:[5000:64:0:eos]
16:neos/21 fib:0 index:31 locks:2
  API refs:1 src-flags:added,contributing,active,
    path-list:[45] locks:4 flags:shared, uPRF-list:35 len:1 itfs:[2, ]
      path:[61] pl-index:45 ip4 weight=1 pref=0 attached-nexthop:  oper-flags:resolved,
        10.91.2.2 host-veth-dn
    Extensions:
     path:61  labels:[[5000 uniform ttl:0 exp:0]]
 forwarding:   mpls-neos-chain
  [@0]: dpo-load-balance: [proto:mpls index:35 buckets:1 uRPF:35 to:[0:0]]
    [0] [@0]: mpls-label[1]:[5000:64:0:neos]
`
	if !vppMPLSFIBHasSwap(vppSwapFixture, 16, 5000, rsvptePeerDnIP) {
		t.Fatal("vppMPLSFIBHasSwap missed valid eos+neos swap fixture")
	}
	dropChain := strings.ReplaceAll(vppSwapFixture, "mpls-label[1]:[5000:64:0:eos]", "dpo-drop mpls")
	if vppMPLSFIBHasSwap(dropChain, 16, 5000, rsvptePeerDnIP) {
		t.Fatal("vppMPLSFIBHasSwap accepted dpo-drop mpls forwarding chain")
	}
	twoLabels := strings.ReplaceAll(vppSwapFixture, "labels:[[5000 uniform ttl:0 exp:0]]", "labels:[[5000 uniform ttl:0 exp:0][9000 uniform ttl:0 exp:0]]")
	if vppMPLSFIBHasSwap(twoLabels, 16, 5000, rsvptePeerDnIP) {
		t.Fatal("vppMPLSFIBHasSwap accepted two-label stack")
	}

	onlyEOS, _, found := strings.Cut(vppSwapFixture, "16:neos/21")
	if !found {
		t.Fatal("fixture missing neos entry")
	}
	if vppMPLSFIBHasSwap(onlyEOS, 16, 5000, rsvptePeerDnIP) {
		t.Fatal("vppMPLSFIBHasSwap accepted eos-only swap")
	}
	if vppMPLSFIBHasSwap(vppSwapFixture, 16, 5001, rsvptePeerDnIP) {
		t.Fatal("vppMPLSFIBHasSwap accepted wrong out-label 5001")
	}
	if vppMPLSFIBHasSwap(vppSwapFixture, 16, 5000, "10.91.2.20") {
		t.Fatal("vppMPLSFIBHasSwap accepted wrong next-hop 10.91.2.20")
	}
	if vppMPLSFIBHasSwap(vppMPLSFIBPop, 16, 5000, rsvptePeerDnIP) {
		t.Fatal("vppMPLSFIBHasSwap accepted an egress pop fixture as a swap")
	}
	if vppMPLSFIBHasSwap(vppSwapFixture, 15, 5000, rsvptePeerDnIP) {
		t.Fatal("vppMPLSFIBHasSwap accepted reserved in-label 15")
	}

	entries, err := parseMPLSForwardingJSON([]byte(`[{"in-label":16,"operation":"swap","out-labels":[5000],"next-hop":"10.91.2.2"}]`))
	if err != nil {
		t.Fatalf("parseMPLSForwardingJSON: %v", err)
	}
	if !mplsForwardingListsSwap(entries, 16, 5000, rsvptePeerDnIP) {
		t.Fatal("mplsForwardingListsSwap missed valid swap row")
	}
	if mplsForwardingListsSwap(entries, 16, 5001, rsvptePeerDnIP) {
		t.Fatal("mplsForwardingListsSwap accepted wrong out-label")
	}
	if mplsForwardingListsSwap(entries, 16, 5000, "10.91.2.3") {
		t.Fatal("mplsForwardingListsSwap accepted wrong next-hop")
	}
	popEntries, err := parseMPLSForwardingJSON([]byte(`[{"in-label":16,"operation":"pop"}]`))
	if err != nil {
		t.Fatalf("parseMPLSForwardingJSON(pop): %v", err)
	}
	if mplsForwardingListsSwap(popEntries, 16, 5000, rsvptePeerDnIP) {
		t.Fatal("mplsForwardingListsSwap accepted pop row as swap")
	}
}
