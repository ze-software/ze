// Design: docs/architecture/testing/interop.md — bgp-as-migration-local-as checks ze's WARN for a refused OPEN
// Related: check_open_refused.go — openRefusedWarnLine, requireZeWarnsOpenRefused

package bgp

import "testing"

// TestOpenRefusedWarnLine pins what the bgp-as-migration-local-as scenario
// accepts as ze's WARN for FRR refusing ze's first OPEN with Bad Peer AS (2/2)
// (AC-3 of spec-bgp-open-session-rfc-defects).
//
// VALIDATES: a `notification received` WARN for the FRR peer with code 2/2 is
// accepted only when its state is OPENSENT or OPENCONFIRM; the same line with
// state ESTABLISHED, with no state, at INFO, for another peer, with another
// code, or with another OPEN Message Error subcode is refused.
// PREVENTS: the scenario passing on a NOTIFICATION that reached a session which
// came up, which proves nothing about a refused OPEN.
//
// Method: the accepted line is the shape Session.logNotificationReceived
// writes (as test/plugin/open-refused-notification-warn.ci matches it); each
// refused line changes one attribute of it.
func TestOpenRefusedWarnLine(t *testing.T) {
	const peerAttr = "peer=172.30.0.3 "
	cases := []struct {
		name string
		line string
		want bool
	}{
		{"OpenSent", openRefusedTestLine("WARN", "172.30.0.3", " state=OPENSENT", badPeerASRefusalCodes), true},
		{"OpenConfirm", openRefusedTestLine("WARN", "172.30.0.3", " state=OPENCONFIRM", badPeerASRefusalCodes), true},
		{"Established", openRefusedTestLine("WARN", "172.30.0.3", " state=ESTABLISHED", badPeerASRefusalCodes), false},
		{"no state", openRefusedTestLine("WARN", "172.30.0.3", "", badPeerASRefusalCodes), false},
		{"INFO level", openRefusedTestLine("INFO", "172.30.0.3", " state=OPENCONFIRM", badPeerASRefusalCodes), false},
		{"another peer", openRefusedTestLine("WARN", "172.30.0.30", " state=OPENCONFIRM", badPeerASRefusalCodes), false},
		{"another code", openRefusedTestLine("WARN", "172.30.0.3", " state=OPENCONFIRM",
			`notify-code=Cease notify-code-number=6 code=doctor-bgp-notification-received subcode="Administrative Shutdown" subcode-number=2`), false},
		{"another subcode", openRefusedTestLine("WARN", "172.30.0.3", " state=OPENCONFIRM",
			`notify-code="OPEN Message Error" notify-code-number=2 code=doctor-bgp-notification-received subcode=Unspecific subcode-number=0`), false},
		{"old code key", openRefusedTestLine("WARN", "172.30.0.3", " state=OPENCONFIRM",
			`code="OPEN Message Error" code-number=2 subcode="Bad Peer AS" subcode-number=2`), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := openRefusedWarnLine(tc.line, peerAttr, badPeerASRefusalCodes); got != tc.want {
				t.Errorf("openRefusedWarnLine(%q) = %v, want %v", tc.line, got, tc.want)
			}
		})
	}
}

// openRefusedTestLine builds a `notification received` line in the shape
// Session.logNotificationReceived writes. state is the whole " state=<STATE>"
// attribute, or empty for a line that names none.
func openRefusedTestLine(level, peer, state, codes string) string {
	return "time=2026-10-21T04:00:00Z level=" + level + ` msg="notification received"` +
		" subsystem=bgp.reactor.session peer=" + peer + state + " " + codes
}

// openRefusedRecordedLine is the WARN line the operation recorders answer for
// opZeOpenRefusedWarn, received from peer in state.
func openRefusedRecordedLine(peer, state, codes string) string {
	return openRefusedTestLine("WARN", peer, " state="+state, codes)
}
