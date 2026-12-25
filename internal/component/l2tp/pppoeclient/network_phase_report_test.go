// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- what the network phase tells the operator
// Related: network_phase.go -- keepaliveLoop, whose warnings are under test
// Related: lcp_opened.go -- magicIsPeers
// Related: connected_exchange_test.go -- the scripted peer

package pppoeclient

import (
	"bytes"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	pppkernel "github.com/ze-software/ze/internal/component/l2tp/ppp/kernel"
	"github.com/ze-software/ze/internal/core/report"
)

// TestClientNetworkPhaseProblemsCarryACode meets each problem of an open
// session that the operator can act on.
//
// VALIDATES: each problem gives one warning with the doctor code that
// describes it, and one event of that code in "ze show errors". Its text names
// the cause. The session ends only when Ze cannot go on with it.
// PREVENTS: a problem that only the log holds, one under the code of another
// problem, and a warning that stays active after the client reconnected.
func TestClientNetworkPhaseProblemsCarryACode(t *testing.T) {
	rejectIPCP := []byte{0x80, 0x21, 1, 41, 0, 4}
	for _, tc := range []struct {
		name        string
		modeFails   bool
		writeFails  bool
		packet      uint8
		data        func(s *connectedSession) []byte
		codes       []string
		text        string
		sessionEnds bool
	}{
		{name: "ipcp-rejected", packet: ppp.LCPProtocolReject,
			data:  func(*connectedSession) []byte { return rejectIPCP },
			codes: []string{codePPPoEClientPeerPPP}, text: "rejected IPCP"},
		{name: "foreign-magic", packet: ppp.LCPEchoReply,
			data:  func(*connectedSession) []byte { return magicData(9) },
			codes: []string{codePPPoEClientPeerPPP}, text: "(received 9, expected 0, local 305419896)"},
		{name: "looped-link", packet: ppp.LCPEchoRequest,
			data:  func(s *connectedSession) []byte { return magicData(s.current.magic) },
			codes: []string{codePPPoEClientPeerPPP}, text: "the link is looped back"},
		{name: "terminate-ack-not-written", writeFails: true, packet: ppp.LCPTerminateRequest,
			codes: []string{codePPPoEClientLCPWrite}, text: "after the access concentrator closed the session", sessionEnds: true},
		{name: "terminate-traffic-not-stopped", modeFails: true, packet: ppp.LCPTerminateRequest,
			codes: []string{codePPPoEClientTrafficStop}, text: "could not be stopped", sessionEnds: true},
		{name: "terminate-both-fail", modeFails: true, writeFails: true, packet: ppp.LCPTerminateRequest,
			codes: []string{codePPPoEClientTrafficStop, codePPPoEClientLCPWrite}, text: "Terminate-Ack write failed", sessionEnds: true},
		{name: "rejected-ipcp-not-stopped", modeFails: true, packet: ppp.LCPProtocolReject,
			data:  func(*connectedSession) []byte { return rejectIPCP },
			codes: []string{codePPPoEClientPeerPPP, codePPPoEClientTrafficStop}, text: "could not be stopped", sessionEnds: true},
		{name: "echo-reply-not-written", writeFails: true, packet: ppp.LCPEchoRequest,
			data:  func(*connectedSession) []byte { return magicData(0) },
			codes: []string{codePPPoEClientLCPWrite}, text: "LCP reply write failed", sessionEnds: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			synctest.Test(t, func(t *testing.T) {
				w := newConnectedExchange()
				s, _ := w.session(t)
				if tc.modeFails {
					w.modeFailure = pppkernel.NPModeDrop
				}
				if tc.writeFails {
					w.writeFailure = io.ErrShortWrite
				}
				var data []byte
				if tc.data != nil {
					data = tc.data(s)
				}
				var log bytes.Buffer
				done, stop := make(chan struct{}), make(chan struct{})
				defer func() {
					close(stop)
					<-done
				}()
				go keepaliveLoop(s, done, stop, slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelWarn})))
				synctest.Wait()
				w.send(ppp.ProtoLCP, tc.packet, 140, data)
				if got := workerEnded(done); got != tc.sessionEnds {
					t.Fatalf("session ended = %v, want %v", got, tc.sessionEnds)
				}
				if got := warnedCodes(t, log.String()); !slices.Equal(got, tc.codes) {
					t.Fatalf("codes of the warnings %q, want %q:\n%s", got, tc.codes, log.String())
				}
				if !strings.Contains(log.String(), tc.text) {
					t.Fatalf("no warning holds %q:\n%s", tc.text, log.String())
				}
				raised := make([]string, 0, len(tc.codes))
				for _, issue := range report.Errors(0) {
					raised = append(raised, issue.Code)
				}
				slices.Reverse(raised) // The bus answers the newest event first.
				if !slices.Equal(raised, tc.codes) {
					t.Fatalf("events %q, want %q", raised, tc.codes)
				}
				if active := report.Warnings(); len(active) != 0 {
					t.Fatalf("warnings %+v stay active, and no code clears them", active)
				}
			})
		})
	}
}

// warnedCodes answers the code attribute of each warning in log, and fails the
// test on a warning that has none.
func warnedCodes(t *testing.T, log string) []string {
	t.Helper()
	var codes []string
	for line := range strings.Lines(log) {
		_, after, found := strings.Cut(line, " code=")
		if !found {
			t.Fatalf("a warning carries no code: %s", line)
		}
		code, _, _ := strings.Cut(strings.TrimSpace(after), " ")
		codes = append(codes, code)
	}
	return codes
}
