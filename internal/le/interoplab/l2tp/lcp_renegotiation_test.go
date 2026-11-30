// Design: docs/labs/l2tp-interop.md -- LCP renegotiation of an established session against pppd.
// Related: lcp_renegotiation.go -- the predicates under test.
package l2tp

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// pppControlPacket builds one PPP control packet: Code, Identifier, Length and
// data, Length counting all of it (RFC 1661 Section 5).
func pppControlPacket(code, identifier byte, data []byte) []byte {
	packet := make([]byte, 4+len(data))
	packet[0] = code
	packet[1] = identifier
	binary.BigEndian.PutUint16(packet[2:], uint16(len(packet)))
	copy(packet[4:], data)
	return packet
}

// chapChallenge builds a CHAP Challenge with a 4-octet Value and the Name "ze".
func chapChallenge(identifier, value byte) []byte {
	return pppControlPacket(codeCHAPChallenge, identifier, []byte{4, value, value, value, value, 'z', 'e'})
}

// authOption is the Authentication-Protocol option naming CHAP with MD5.
var authOption = []byte{lcpOptionAuthenticationProtocol, 5, 0xc2, 0x23, chapAlgorithmMD5}

// renegotiationCapture is a capture of one session: startup authentication
// and IPCP, the injection, both LCP renegotiations, the given frames between
// LCP reopening and IPCP, then IPCP's reopen.
func renegotiationCapture(zeOptions []byte, authenticated ...pppFrame) []pppFrame {
	frames := []pppFrame{
		{relayFromZe, protocolCHAP, chapChallenge(1, 0xaa)},
		{relayFromLAC, protocolCHAP, pppControlPacket(codeCHAPResponse, 1, []byte{1, 0})},
		{relayFromZe, protocolCHAP, pppControlPacket(codeCHAPSuccess, 1, nil)},
		{relayFromZe, protocolIPCP, pppControlPacket(codeConfigureAck, 1, nil)},
		{relayFromLAC, protocolIPCP, pppControlPacket(codeConfigureAck, 1, nil)},
		{relayInjected, protocolLCP, pppControlPacket(codeConfigureRequest, lcpRenegotiateIdentifier, nil)},
		{relayFromZe, protocolLCP, pppControlPacket(codeConfigureRequest, 7, zeOptions)},
		{relayFromZe, protocolLCP, pppControlPacket(codeConfigureAck, lcpRenegotiateIdentifier, nil)},
		{relayFromLAC, protocolLCP, pppControlPacket(codeConfigureRequest, 3, nil)},
		{relayFromLAC, protocolLCP, pppControlPacket(codeConfigureAck, 7, zeOptions)},
		{relayFromZe, protocolLCP, pppControlPacket(codeConfigureAck, 3, nil)},
	}
	frames = append(frames, authenticated...)
	return append(frames,
		pppFrame{relayFromZe, protocolIPCP, pppControlPacket(codeConfigureAck, 2, nil)},
		pppFrame{relayFromLAC, protocolIPCP, pppControlPacket(codeConfigureAck, 2, nil)})
}

// reauthRound is the renegotiated CHAP round: a fresh Challenge, pppd's
// Response and Ze's Success.
func reauthRound(identifier, value byte) []pppFrame {
	return []pppFrame{
		{relayFromZe, protocolCHAP, chapChallenge(identifier, value)},
		{relayFromLAC, protocolCHAP, pppControlPacket(codeCHAPResponse, identifier, []byte{1, 0})},
		{relayFromZe, protocolCHAP, pppControlPacket(codeCHAPSuccess, identifier, nil)},
	}
}

// without drops the frame at index from a copy of frames.
func without(frames []pppFrame, index int) []pppFrame {
	kept := make([]pppFrame, 0, len(frames))
	kept = append(kept, frames[:index]...)
	return append(kept, frames[index+1:]...)
}

// VALIDATES: the renegotiation scenario's wire predicates accept a capture in
// which LCP and IPCP reopen after the one injection and no authentication runs
// (AC-17).
// PREVENTS: a Ze that names an Authentication-Protocol, re-authenticates,
// ignores the injection, or never reopens LCP or IPCP passing the scenario,
// and the startup negotiation's Acks being read as the reopen.
func TestLCPRenegotiationEvidence(t *testing.T) {
	frames := renegotiationCapture(nil)
	if err := ipcpReopenedAfterRenegotiation(frames); err != nil {
		t.Fatalf("a reopened IPCP was refused: %v", err)
	}
	if err := lcpRenegotiated(frames); err != nil {
		t.Fatalf("a renegotiated LCP was refused: %v", err)
	}
	if err := renegotiatedAuthentication(frames, false); err != nil {
		t.Fatalf("an unauthenticated renegotiation was refused: %v", err)
	}
	if err := ipcpReopenedAfterRenegotiation(frames[:len(frames)-2]); err == nil {
		t.Fatal("the startup IPCP Acks were read as the reopen")
	}
	if err := ipcpReopenedAfterRenegotiation(frames[:5]); err == nil {
		t.Fatal("a capture with no injection was accepted")
	}
	named := renegotiationCapture(authOption)
	if err := renegotiatedAuthentication(named, false); err == nil {
		t.Fatal("an Authentication-Protocol in ze's renegotiated request was accepted outside re-authentication")
	}
	reauthenticated := renegotiationCapture(nil, reauthRound(2, 0xbb)...)
	if err := renegotiatedAuthentication(reauthenticated, false); err == nil {
		t.Fatal("a CHAP round on the renegotiated link was accepted outside re-authentication")
	}
	for _, missing := range []struct {
		index int
		what  string
	}{
		{6, "ze's own Configure-Request"},
		{7, "ze's answer to the injected request"},
		{9, "pppd's Configure-Ack"},
		{10, "ze's Configure-Ack of pppd's request"},
	} {
		if err := lcpRenegotiated(without(frames, missing.index)); err == nil {
			t.Fatalf("a renegotiation without %s was accepted", missing.what)
		}
	}
	twice := append(append([]pppFrame{}, frames...),
		pppFrame{relayInjected, protocolLCP, pppControlPacket(codeConfigureRequest, lcpRenegotiateIdentifier, nil)})
	if err := lcpRenegotiated(twice); err == nil {
		t.Fatal("two injections were accepted")
	}
	terminated := append(append([]pppFrame{}, frames...),
		pppFrame{relayFromZe, protocolLCP, pppControlPacket(codeTerminateRequest, 9, nil)})
	if err := lcpRenegotiated(terminated); err == nil {
		t.Fatal("an LCP Terminate-Request after the injection was accepted")
	}
}

// VALIDATES: under periodic re-authentication the predicates accept a
// renegotiated request naming CHAP with MD5 and one fresh CHAP round that
// completes before Ze sends IPCP (AC-25).
// PREVENTS: a dropped Authentication-Protocol, a reused Challenge Identifier
// or Value, a missing Response or Success, and IPCP before the round.
func TestLCPRenegotiationReauthEvidence(t *testing.T) {
	frames := renegotiationCapture(authOption, reauthRound(2, 0xbb)...)
	if err := renegotiatedAuthentication(frames, true); err != nil {
		t.Fatalf("a renegotiated CHAP round was refused: %v", err)
	}
	if err := lcpRenegotiated(frames); err != nil {
		t.Fatalf("a renegotiated LCP was refused: %v", err)
	}
	if err := renegotiatedAuthentication(renegotiationCapture(nil, reauthRound(2, 0xbb)...), true); err == nil {
		t.Fatal("a renegotiated request without Authentication-Protocol was accepted under re-authentication")
	}
	pap := []byte{lcpOptionAuthenticationProtocol, 4, 0xc0, 0x23}
	if err := renegotiatedAuthentication(renegotiationCapture(pap, reauthRound(2, 0xbb)...), true); err == nil {
		t.Fatal("PAP in the renegotiated request was accepted as CHAP with MD5")
	}
	if err := renegotiatedAuthentication(renegotiationCapture(authOption, reauthRound(1, 0xbb)...), true); err == nil {
		t.Fatal("a renegotiated Challenge reusing the Identifier was accepted")
	}
	if err := renegotiatedAuthentication(renegotiationCapture(authOption, reauthRound(2, 0xaa)...), true); err == nil {
		t.Fatal("a renegotiated Challenge reusing the Value was accepted")
	}
	round := reauthRound(2, 0xbb)
	for index, what := range []string{"Challenge", "Response", "Success"} {
		if err := renegotiatedAuthentication(renegotiationCapture(authOption, without(round, index)...), true); err == nil {
			t.Fatalf("a renegotiated round without its %s was accepted", what)
		}
	}
	early := append([]pppFrame{{relayFromZe, protocolIPCP, pppControlPacket(codeConfigureRequest, 2, nil)}}, round...)
	if err := renegotiatedAuthentication(renegotiationCapture(authOption, early...), true); err == nil {
		t.Fatal("ze's IPCP before the renegotiated CHAP Success was accepted")
	}
}

// VALIDATES: lcpAuthenticationProtocol finds the option among others and
// refuses an option list it cannot walk.
// PREVENTS: a malformed request read as one naming no Authentication-Protocol.
func TestLCPAuthenticationProtocol(t *testing.T) {
	magic := []byte{5, 6, 1, 2, 3, 4}
	data, named, err := lcpAuthenticationProtocol(pppControlPacket(codeConfigureRequest, 1, append(append([]byte{}, magic...), authOption...)))
	if err != nil {
		t.Fatal(err)
	}
	if !named {
		t.Fatal("the Authentication-Protocol after a Magic-Number was not found")
	}
	if !bytes.Equal(data, authOption[2:]) {
		t.Fatalf("option data %x, want %x", data, authOption[2:])
	}
	_, named, err = lcpAuthenticationProtocol(pppControlPacket(codeConfigureRequest, 1, magic))
	if err != nil {
		t.Fatalf("a request without the option was refused: %v", err)
	}
	if named {
		t.Fatal("a request without the option was read as naming one")
	}
	for _, options := range [][]byte{{1}, {1, 1}, {1, 9, 0}} {
		if _, _, err := lcpAuthenticationProtocol(pppControlPacket(codeConfigureRequest, 1, options)); err == nil {
			t.Fatalf("the option list %x was accepted", options)
		}
	}
}

// VALIDATES: renegotiationAccounting accepts one session's RADIUS log with
// the wanted Access-Request count, one Start and one Stop carrying the
// Start's Acct-Session-Id.
// PREVENTS: a renegotiation that sent a second Start, an early Stop, another
// Acct-Session-Id, an extra Access-Request or another User-Name passing.
func TestRenegotiationAccounting(t *testing.T) {
	access := "RADIUS-RX Access-Request User-Name=alice NAS-Port-Id=lns1:1.1"
	start := "RADIUS-RX Accounting-Request Acct-Status-Type=Start User-Name=alice Acct-Session-Id=A1"
	stop := "RADIUS-RX Accounting-Request Acct-Status-Type=Stop User-Name=alice Acct-Session-Id=A1 Acct-Terminate-Cause=6"
	if err := renegotiationAccounting([]string{access, start, stop}, "alice", "A1", 1); err != nil {
		t.Fatalf("one session's accounting was refused: %v", err)
	}
	if err := renegotiationAccounting([]string{access, start, access, stop}, "alice", "A1", 2); err != nil {
		t.Fatalf("a periodic round's second Access-Request was refused: %v", err)
	}
	for _, tc := range []struct {
		what  string
		lines []string
		want  int
	}{
		{"a second Access-Request", []string{access, start, access, stop}, 1},
		{"a missing Access-Request", []string{access, start, stop}, 2},
		{"a second Start", []string{access, start, start, stop}, 1},
		{"an early Stop", []string{access, start, stop, stop}, 1},
		{"no Stop", []string{access, start}, 1},
		{"another Acct-Session-Id", []string{access, start, "RADIUS-RX Accounting-Request Acct-Status-Type=Stop Acct-Session-Id=B2"}, 1},
		{"another User-Name", []string{"RADIUS-RX Access-Request User-Name=bob", start, stop}, 1},
	} {
		if err := renegotiationAccounting(tc.lines, "alice", "A1", tc.want); err == nil {
			t.Fatalf("accounting with %s was accepted", tc.what)
		}
	}
	if err := renegotiationAccounting([]string{access, "RADIUS-RX Accounting-Request Acct-Session-Id=A1", stop}, "alice", "A1", 1); err == nil {
		t.Fatal("an Accounting-Request with no Acct-Status-Type was accepted")
	}
}

// VALIDATES: readRadiusLog sees the Admin Reset Accounting-Stop, and only it,
// as the end of the session.
// PREVENTS: a Stop for another cause, such as the one a renegotiation that
// ended the network lifetime would send, ending the wait, and a Stop with no
// Acct-Terminate-Cause read as one.
func TestReadRadiusLogAdminReset(t *testing.T) {
	start := "RADIUS-RX Accounting-Request Acct-Status-Type=Start Acct-Session-Id=A1"
	text := "noise\n" + start + "\nRADIUS-RX Accounting-Request Acct-Status-Type=Stop Acct-Session-Id=A1 Acct-Terminate-Cause=6\n"
	log, err := readRadiusLog(text)
	if err != nil {
		t.Fatal(err)
	}
	if !log.adminReset {
		t.Fatal("the Admin Reset Stop was not seen")
	}
	if len(log.lines) != 2 {
		t.Fatalf("kept %d RADIUS lines, want 2", len(log.lines))
	}
	log, err = readRadiusLog(start + "\nRADIUS-RX Accounting-Request Acct-Status-Type=Stop Acct-Session-Id=A1 Acct-Terminate-Cause=1\n")
	if err != nil {
		t.Fatal(err)
	}
	if log.adminReset {
		t.Fatal("a User Request Stop was read as the Admin Reset Stop")
	}
	if _, err := readRadiusLog("RADIUS-RX Accounting-Request Acct-Status-Type=Stop Acct-Session-Id=A1\n"); err == nil {
		t.Fatal("a Stop with no Acct-Terminate-Cause was accepted")
	}
}

// VALIDATES: both renegotiation scenarios are discovered from their
// directories, prepared with the RADIUS peer, Ze, the relay and the LAC in
// start order on distinct hosts, the relay where xl2tpd.conf dials it, and
// built with the RADIUS and relay images.
// PREVENTS: a scenario name prepareScenario refuses, or an image
// standardImageBuilds leaves unbuilt, surfacing only at the first lab run.
func TestLCPRenegotiationScenarioPreparation(t *testing.T) {
	root := l2tpCheckout(t)
	want := []string{peerRadius, peerZe, peerAVPRelay, peerLAC}
	for _, scenario := range []string{scenarioLCPRenegotiation, scenarioLCPRenegotiationReauth} {
		t.Run(scenario, func(t *testing.T) {
			plans, needsKernel, err := plansAt(root, scenario, testEnvironment())
			if err != nil {
				t.Fatal(err)
			}
			if !needsKernel {
				t.Fatal("scenario omitted the kernel preflight")
			}
			if len(plans) != 1 {
				t.Fatalf("selected %d plans, want 1", len(plans))
			}
			prepared, err := plans[0].Prepare(t.Context(), interoplab.PrepareContext{
				Source: plans[0].Source, Network: interoplab.Network{Name: "renegotiation", IPv4: netip.MustParsePrefix("172.29.0.0/24")},
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(prepared.Peers) != len(want) {
				t.Fatalf("peers = %d, want %d", len(prepared.Peers), len(want))
			}
			hosts := make(map[uint8]string, len(prepared.Peers))
			for index, name := range want {
				peer := prepared.Peers[index]
				if peer.Name != name {
					t.Fatalf("peer %d = %s, want %s", index, peer.Name, name)
				}
				if other, taken := hosts[peer.Host]; taken {
					t.Fatalf("%s and %s share host %d", other, peer.Name, peer.Host)
				}
				hosts[peer.Host] = peer.Name
				if peer.Name == peerAVPRelay && peer.Host != 4 {
					t.Fatalf("relay on host %d, but xl2tpd.conf dials 172.29.0.4", peer.Host)
				}
			}
			built := make(map[string]bool)
			for _, image := range imageBuilds(root, plans, "frr-under-test") {
				built[image.Name] = true
			}
			if !built[imageAVPRelay] {
				t.Fatal("the relay image is not built")
			}
			if !built[imageRadius] {
				t.Fatal("the RADIUS image is not built")
			}
		})
	}
}
