// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- the bounds on an IPv6CP negotiation that never converges
// Related: ipv6cp_client.go -- receiveReply, receiveNak and tick, under test
// Related: ncp_repeated_reply.go -- the bound on repeated replies
// Related: ipv6cp_repeated_reply_test.go -- runningIPv6CP, and repeated replies once IPv6CP opened

package pppoeclient

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	pppkernel "github.com/ze-software/ze/internal/component/l2tp/ppp/kernel"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// ipv6cpPeerID is the identifier the peer requests for itself.
var ipv6cpPeerID = ppp.IPv6CPInterfaceID{0, 0, 0, 0, 0, 0, 0, 1}

// reopeningIPv6CP takes an Opened IPv6CP to Req-Sent with a Terminate-Ack (RFC
// 1661 Section 4.1, RTA in Opened) and returns the client's new
// Configure-Request.
func reopeningIPv6CP(t *testing.T, w *connectedExchange) []byte {
	t.Helper()
	w.send(ppp.ProtoIPv6CP, ppp.LCPTerminateAck, 1, nil)
	return w.take(t, ppp.ProtoIPv6CP, ppp.LCPConfigureRequest)
}

// ipv6cpSuggestion is the identifier that the peer suggests in its nth Nak.
func ipv6cpSuggestion(n int) ppp.IPv6CPInterfaceID {
	return ppp.IPv6CPInterfaceID{0x02, 0, 0, 0, 0, 0, 1, byte(n)}
}

// peerPPPWarnings counts the coded warnings about the peer in log.
func peerPPPWarnings(log *bytes.Buffer) int {
	return strings.Count(log.String(), "code="+codePPPoEClientPeerPPP)
}

// TestClientBoundsRepeatedIPv6CPRepliesWhileNegotiating plays a peer that
// acknowledges each Configure-Request, answers it once more with an Ack or a
// Nak, and sends no Configure-Request of its own.
//
// VALIDATES: RFC 1661 Section 4.5: ncpRepeatsMax repeats in a row each draw a
// request at once. The next repeat draws none, and the operator is told once.
// One request then follows in each Restart period, and the peer's own
// Configure-Request opens IPv6CP.
// PREVENTS: a new request for each round trip, for ever.
func TestClientBoundsRepeatedIPv6CPRepliesWhileNegotiating(t *testing.T) {
	for _, tc := range []struct {
		name string
		code uint8
		data func(request []byte) []byte
	}{
		{name: "ack", code: ppp.LCPConfigureAck, data: func(request []byte) []byte { return request[6:] }},
		{name: "nak", code: ppp.LCPConfigureNak, data: func([]byte) []byte { return ipv6cpOption(ipv6cpNakID) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var log bytes.Buffer
				var v6 []pppkernel.NPMode
				w, s, done, stop := runningIPv6CP(t, slog.New(slog.NewTextHandler(&log, nil)), &v6)
				defer close(stop)
				request := reopeningIPv6CP(t, w)
				answerTwice := func() {
					w.send(ppp.ProtoIPv6CP, ppp.LCPConfigureAck, request[3], request[6:])
					w.quiet(t)
					w.send(ppp.ProtoIPv6CP, tc.code, request[3], tc.data(request))
				}
				for range ncpRepeatsMax {
					answerTwice()
					request = w.take(t, ppp.ProtoIPv6CP, ppp.LCPConfigureRequest)
				}
				w.quiet(t)
				if got := peerPPPWarnings(&log); got != 0 {
					t.Fatalf("%d warnings before the bound, want none:\n%s", got, log.String())
				}
				for period := range 2 {
					answerTwice()
					w.quiet(t)
					if got := peerPPPWarnings(&log); got != 1 {
						t.Fatalf("period %d: %d warnings, want 1:\n%s", period, got, log.String())
					}
					// sleep(timer): one IPv6CP Restart period.
					time.Sleep(s.ipv6.restartPeriod)
					request = w.take(t, ppp.ProtoIPv6CP, ppp.LCPConfigureRequest)
					w.quiet(t)
				}
				answerTwice()
				w.quiet(t)
				// The peer's request opens IPv6CP at once only from Ack-Rcvd, so
				// this also proves that the bounded repeat kept that state. The
				// loop above does not read the state: the Restart timer writes it
				// after the sleep, and nothing orders that write after the read.
				w.send(ppp.ProtoIPv6CP, ppp.LCPConfigureRequest, 94, ipv6cpOption(ipv6cpPeerID))
				w.take(t, ppp.ProtoIPv6CP, ppp.LCPConfigureAck)
				w.quiet(t)
				if !s.ipv6.opened() {
					t.Fatalf("state %v after the peer's own request, want Opened", s.ipv6.state)
				}
				if v6[len(v6)-1] != pppkernel.NPModePass {
					t.Fatalf("IPv6 modes %v, want the last to pass", v6)
				}
				if workerEnded(done) {
					t.Fatal("repeated IPv6CP replies ended the session")
				}
			})
		})
	}
}

// TestClientStopsIPv6CPOnRejectAfterAck rejects the identifier of a request
// that the peer acknowledged before.
//
// VALIDATES: RFC 5072 Section 4.1 with RFC 1661 Section 5.4: a valid Reject in
// Ack-Rcvd stops IPv6CP with no packet, and spends nothing of the bound on
// repeated replies.
// PREVENTS: the bound swallowing a Reject.
func TestClientStopsIPv6CPOnRejectAfterAck(t *testing.T) {
	c, w, buf := ipv6cpIn(t, ppp.LCPStateAckRcvd)
	for range ncpRepeatsMax {
		c.repeated.admit()
	}
	before := len(w.frames)
	reject := ppp.LCPPacket{Code: ppp.LCPConfigureReject, Identifier: c.identifier, Data: ipv6cpOption(c.local)}
	event, err := c.handle(w, buf, reject, slogutil.DiscardLogger())
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	if event != ipv6cpUnchanged {
		t.Fatalf("event %d, want unchanged", event)
	}
	if c.state != ppp.LCPStateStopped {
		t.Fatalf("state %v, want Stopped", c.state)
	}
	if len(w.frames) != before {
		t.Fatalf("%d packets written, want none", len(w.frames)-before)
	}
}

// TestClientStopsIPv6CPOnEndlessNaks plays a peer that Naks every
// Configure-Request, with its own request unsent (Req-Sent) or acknowledged
// (Ack-Sent), and suggests another identifier each time.
//
// VALIDATES: RFC 5072 Section 4.1: the request after each Nak carries the
// identifier the Nak suggests. RFC 1661 Section 4.5: the first
// ipv6cpConfigureMax-1 Naks each draw it at once. From the next Nak on, one
// request follows in each Restart period and no Nak renews the count, so IPv6CP
// stops when ipv6cpConfigureMax requests are spent. IPv4 is untouched and the
// operator is warned once. The peer's own Configure-Request then opens IPv6CP.
// PREVENTS: a new request for each round trip, a negotiation that never ends,
// and a Nak whose suggestion no request carries.
func TestClientStopsIPv6CPOnEndlessNaks(t *testing.T) {
	for _, state := range []ppp.LCPState{ppp.LCPStateReqSent, ppp.LCPStateAckSent} {
		t.Run(state.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var log bytes.Buffer
				var v6 []pppkernel.NPMode
				w, s, done, stop := runningIPv6CP(t, slog.New(slog.NewTextHandler(&log, nil)), &v6)
				defer close(stop)
				request := reopeningIPv6CP(t, w)
				if state == ppp.LCPStateAckSent {
					w.send(ppp.ProtoIPv6CP, ppp.LCPConfigureRequest, 93, ipv6cpOption(ipv6cpPeerID))
					w.take(t, ppp.ProtoIPv6CP, ppp.LCPConfigureAck)
				}
				naks := 0
				nak := func() {
					if s.ipv6.state != state {
						t.Fatalf("state %v after %d Naks, want %v", s.ipv6.state, naks, state)
					}
					naks++
					w.send(ppp.ProtoIPv6CP, ppp.LCPConfigureNak, request[3], ipv6cpOption(ipv6cpSuggestion(naks)))
				}
				next := func() {
					request = w.take(t, ppp.ProtoIPv6CP, ppp.LCPConfigureRequest)
					if !bytes.Equal(request[6:], ipv6cpOption(ipv6cpSuggestion(naks))) {
						t.Fatalf("options % x after %d Naks, want the last suggestion", request[6:], naks)
					}
					w.quiet(t)
				}
				for range ipv6cpConfigureMax - 1 {
					nak()
					next()
				}
				if got := peerPPPWarnings(&log); got != 0 {
					t.Fatalf("%d warnings before the bound, want none:\n%s", got, log.String())
				}
				// The last request that a Nak drew at once is the first of the count.
				for range ipv6cpConfigureMax - 1 {
					nak()
					w.quiet(t)
					if got := peerPPPWarnings(&log); got != 1 {
						t.Fatalf("%d warnings after %d Naks, want 1:\n%s", got, naks, log.String())
					}
					// sleep(timer): one IPv6CP Restart period.
					time.Sleep(s.ipv6.restartPeriod)
					next()
				}
				nak()
				w.quiet(t)
				// sleep(timer): the Restart period that finds the count spent.
				time.Sleep(s.ipv6.restartPeriod)
				w.quiet(t)
				if s.ipv6.state != ppp.LCPStateStopped {
					t.Fatalf("state %v after %d Naks, want Stopped", s.ipv6.state, naks)
				}
				if got := strings.Count(log.String(), "level=WARN"); got != 1 {
					t.Fatalf("%d warnings, want 1:\n%s", got, log.String())
				}
				// sleep(timer): longer than every IPv6CP Restart period left.
				time.Sleep(2 * ipv6cpConfigureMax * s.ipv6.restartPeriod)
				w.quiet(t)
				if len(w.modes) != 0 {
					t.Fatalf("IPv4 modes %v, want none: IPCP stays Opened", w.modes)
				}
				reopenIPv6CP(t, w)
				if !s.ipv6.opened() {
					t.Fatalf("state %v after the peer's own request, want Opened", s.ipv6.state)
				}
				if v6[len(v6)-1] != pppkernel.NPModePass {
					t.Fatalf("IPv6 modes %v, want the last to pass", v6)
				}
				if workerEnded(done) {
					t.Fatal("IPv6CP Naks ended the session")
				}
			})
		})
	}
}

// TestClientCountsIPv6CPNaksAfreshOnceOpened spends all but one Nak of the
// bound, opens IPv6CP, and Naks the first request of the next negotiation.
//
// VALIDATES: the bound counts the Naks of one negotiation. IPv6CP opens by the
// client's Ack (from Ack-Rcvd) or by the peer's (from Ack-Sent).
// PREVENTS: Naks of a session's earlier negotiations delaying the requests of a
// later one.
func TestClientCountsIPv6CPNaksAfreshOnceOpened(t *testing.T) {
	for _, state := range []ppp.LCPState{ppp.LCPStateAckRcvd, ppp.LCPStateAckSent} {
		t.Run(state.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var v6 []pppkernel.NPMode
				w, s, _, stop := runningIPv6CP(t, slogutil.DiscardLogger(), &v6)
				defer close(stop)
				request := reopeningIPv6CP(t, w)
				for range ipv6cpConfigureMax - 1 {
					w.send(ppp.ProtoIPv6CP, ppp.LCPConfigureNak, request[3], ipv6cpOption(ipv6cpNakID))
					request = w.take(t, ppp.ProtoIPv6CP, ppp.LCPConfigureRequest)
				}
				if state == ppp.LCPStateAckRcvd {
					w.send(ppp.ProtoIPv6CP, ppp.LCPConfigureAck, request[3], request[6:])
				}
				w.send(ppp.ProtoIPv6CP, ppp.LCPConfigureRequest, 95, ipv6cpOption(ipv6cpPeerID))
				w.take(t, ppp.ProtoIPv6CP, ppp.LCPConfigureAck)
				if state == ppp.LCPStateAckSent {
					w.send(ppp.ProtoIPv6CP, ppp.LCPConfigureAck, request[3], request[6:])
				}
				w.quiet(t)
				if !s.ipv6.opened() {
					t.Fatalf("state %v, want Opened", s.ipv6.state)
				}
				request = reopeningIPv6CP(t, w)
				w.send(ppp.ProtoIPv6CP, ppp.LCPConfigureNak, request[3], ipv6cpOption(ipv6cpNakID))
				w.take(t, ppp.ProtoIPv6CP, ppp.LCPConfigureRequest)
			})
		})
	}
}

// TestClientOpensIPv6CPFromADeferredRequest sends the Nak that reaches the
// bound, then the peer's own Configure-Request, before the Restart timer sends
// the client's next request.
//
// VALIDATES: RFC 5072 Section 4.1: the client answers the peer meanwhile, its
// next request carries the suggested identifier, and IPv6CP opens with it.
// PREVENTS: IPv6CP opening with the identifier that the peer refused, by a late
// Ack of the old request or from an Ack-Rcvd that the Nak did not leave.
func TestClientOpensIPv6CPFromADeferredRequest(t *testing.T) {
	for _, state := range []ppp.LCPState{ppp.LCPStateReqSent, ppp.LCPStateAckRcvd, ppp.LCPStateAckSent} {
		t.Run(state.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var v6 []pppkernel.NPMode
				w, s, _, stop := runningIPv6CP(t, slogutil.DiscardLogger(), &v6)
				defer close(stop)
				request := reopeningIPv6CP(t, w)
				for n := range ipv6cpConfigureMax - 1 {
					w.send(ppp.ProtoIPv6CP, ppp.LCPConfigureNak, request[3], ipv6cpOption(ipv6cpSuggestion(n)))
					request = w.take(t, ppp.ProtoIPv6CP, ppp.LCPConfigureRequest)
				}
				peerRequests := func() {
					w.send(ppp.ProtoIPv6CP, ppp.LCPConfigureRequest, 96, ipv6cpOption(ipv6cpPeerID))
					w.take(t, ppp.ProtoIPv6CP, ppp.LCPConfigureAck)
				}
				if state == ppp.LCPStateAckRcvd {
					w.send(ppp.ProtoIPv6CP, ppp.LCPConfigureAck, request[3], request[6:])
				}
				if state == ppp.LCPStateAckSent {
					peerRequests()
				}
				if s.ipv6.state != state {
					t.Fatalf("state %v before the last Nak, want %v", s.ipv6.state, state)
				}
				suggested := ipv6cpSuggestion(ipv6cpConfigureMax)
				w.send(ppp.ProtoIPv6CP, ppp.LCPConfigureNak, request[3], ipv6cpOption(suggested))
				w.quiet(t)
				if state != ppp.LCPStateAckSent {
					peerRequests()
				}
				w.send(ppp.ProtoIPv6CP, ppp.LCPConfigureAck, request[3], request[6:])
				w.quiet(t)
				if s.ipv6.state != ppp.LCPStateAckSent {
					t.Fatalf("state %v before the deferred request, want Ack-Sent", s.ipv6.state)
				}
				// sleep(timer): one IPv6CP Restart period.
				time.Sleep(s.ipv6.restartPeriod)
				request = w.take(t, ppp.ProtoIPv6CP, ppp.LCPConfigureRequest)
				if !bytes.Equal(request[6:], ipv6cpOption(suggested)) {
					t.Fatalf("options % x, want the suggestion % x", request[6:], ipv6cpOption(suggested))
				}
				w.send(ppp.ProtoIPv6CP, ppp.LCPConfigureAck, request[3], request[6:])
				w.quiet(t)
				if got, want := s.ipv6.linkLocal(), ppp.IPv6LinkLocal(suggested); got != want {
					t.Fatalf("link-local %v, want %v", got, want)
				}
				if v6[len(v6)-1] != pppkernel.NPModePass {
					t.Fatalf("IPv6 modes %v, want the last to pass", v6)
				}
			})
		})
	}
}

// TestClientStopsIPv6CPOnRejectOfADeferredRequest rejects the identifier of a
// request that the bound's Nak answered before.
//
// VALIDATES: RFC 5072 Section 4.1: a valid Reject stops IPv6CP, so no later
// request carries the option.
// PREVENTS: the wait for the Restart timer swallowing a Reject.
func TestClientStopsIPv6CPOnRejectOfADeferredRequest(t *testing.T) {
	c, w, buf := startedIPv6CP(t)
	c.naks = ipv6cpConfigureMax - 1
	before := len(w.frames)
	for _, pkt := range []ppp.LCPPacket{
		{Code: ppp.LCPConfigureNak, Identifier: c.identifier, Data: ipv6cpOption(ipv6cpNakID)},
		{Code: ppp.LCPConfigureReject, Identifier: c.identifier, Data: ipv6cpOption(ipv6cpTestEUI64)},
	} {
		if _, err := c.handle(w, buf, pkt, slogutil.DiscardLogger()); err != nil {
			t.Fatalf("handle code %d: %v", pkt.Code, err)
		}
	}
	if c.state != ppp.LCPStateStopped {
		t.Fatalf("state %v, want Stopped", c.state)
	}
	if len(w.frames) != before {
		t.Fatalf("%d packets written, want none", len(w.frames)-before)
	}
}

// TestClientWarnsOnceUntilIPv6CPOpens plays a peer that never lets IPv6CP
// converge, and that starts it again each time with its own Configure-Request.
//
// VALIDATES: one warning until IPv6CP opens, with the later stops at Info, and
// a new warning for a negotiation after that.
// PREVENTS: a warning for each negotiation, for as long as the peer goes on.
func TestClientWarnsOnceUntilIPv6CPOpens(t *testing.T) {
	for _, tc := range []struct {
		name string
		naks bool
	}{{name: "naks", naks: true}, {name: "silent"}} {
		t.Run(tc.name, func(t *testing.T) {
			var log bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&log, nil))
			c, w, buf := startedIPv6CP(t)
			handle := func(code, identifier uint8, id ppp.IPv6CPInterfaceID) {
				t.Helper()
				if _, err := c.handle(w, buf, ppp.LCPPacket{Code: code, Identifier: identifier, Data: ipv6cpOption(id)}, logger); err != nil {
					t.Fatalf("handle code %d: %v", code, err)
				}
			}
			exhaust := func(warnings int) {
				t.Helper()
				for range 3 * ipv6cpConfigureMax {
					if tc.naks {
						handle(ppp.LCPConfigureNak, c.identifier, ipv6cpNakID)
					}
					if err := c.tick(w, buf, logger); err != nil {
						t.Fatalf("tick: %v", err)
					}
					if c.state == ppp.LCPStateStopped {
						break
					}
				}
				if c.state != ppp.LCPStateStopped {
					t.Fatalf("state %v, want Stopped", c.state)
				}
				if got := strings.Count(log.String(), "level=WARN"); got != warnings {
					t.Fatalf("%d warnings, want %d:\n%s", got, warnings, log.String())
				}
			}
			exhaust(1)
			for range 2 {
				told := strings.Count(log.String(), "level=INFO")
				handle(ppp.LCPConfigureRequest, 97, ipv6cpPeerID)
				exhaust(1)
				if strings.Count(log.String(), "level=INFO") == told {
					t.Fatalf("a later stop left no Info line:\n%s", log.String())
				}
			}
			handle(ppp.LCPConfigureRequest, 98, ipv6cpPeerID)
			handle(ppp.LCPConfigureAck, c.identifier, c.local)
			if !c.opened() {
				t.Fatalf("state %v, want Opened", c.state)
			}
			handle(ppp.LCPConfigureRequest, 99, ipv6cpPeerID)
			exhaust(2)
		})
	}
}

// TestClientWarnsOfNaksAfterSilence plays a peer that ignores IPv6CP until it
// stops, then starts IPv6CP itself and Naks every identifier. It then opens
// IPv6CP and Naks every identifier again.
//
// VALIDATES: the two faults each draw their own warning, and Opened renews the
// one about the Naks.
// PREVENTS: the operator keeping the advice for a fault that has passed.
func TestClientWarnsOfNaksAfterSilence(t *testing.T) {
	var log bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&log, nil))
	c, w, buf := startedIPv6CP(t)
	tick := func() {
		t.Helper()
		if err := c.tick(w, buf, logger); err != nil {
			t.Fatalf("tick: %v", err)
		}
	}
	handle := func(code, identifier uint8, id ppp.IPv6CPInterfaceID) {
		t.Helper()
		if _, err := c.handle(w, buf, ppp.LCPPacket{Code: code, Identifier: identifier, Data: ipv6cpOption(id)}, logger); err != nil {
			t.Fatalf("handle code %d: %v", code, err)
		}
	}
	// check wants the one warning about the silence, and nakWarnings others.
	check := func(nakWarnings int) {
		t.Helper()
		if got := strings.Count(log.String(), "access concentrator refuses every"); got != nakWarnings {
			t.Fatalf("%d warnings about Naks, want %d:\n%s", got, nakWarnings, log.String())
		}
		if got := peerPPPWarnings(&log); got != nakWarnings+1 {
			t.Fatalf("%d warnings, want %d:\n%s", got, nakWarnings+1, log.String())
		}
	}
	nakEach := func(identifier uint8) {
		t.Helper()
		handle(ppp.LCPConfigureRequest, identifier, ipv6cpPeerID)
		for range ipv6cpConfigureMax {
			handle(ppp.LCPConfigureNak, c.identifier, ipv6cpNakID)
		}
	}
	for range ipv6cpConfigureMax {
		tick()
	}
	if c.state != ppp.LCPStateStopped {
		t.Fatalf("state %v after silence, want Stopped", c.state)
	}
	check(0)
	nakEach(97)
	check(1)
	tick()
	handle(ppp.LCPConfigureAck, c.identifier, c.local)
	if !c.opened() {
		t.Fatalf("state %v, want Opened", c.state)
	}
	nakEach(98)
	check(2)
}

// TestClientPacesIPv6CPRequestsToAPeerThatAcksAndNaks plays a peer that
// acknowledges each Configure-Request and then Naks it, and sends no request of
// its own. No count ends that exchange, because each Ack renews the request
// count (RFC 1661 Section 4.1, RCA).
//
// VALIDATES: RFC 1661 Section 4.5: once ipv6cpConfigureMax Naks are counted, one
// request follows in each Restart period, for as long as the peer goes on.
// PREVENTS: a new request for each round trip in the exchange that never ends.
func TestClientPacesIPv6CPRequestsToAPeerThatAcksAndNaks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var v6 []pppkernel.NPMode
		w, s, done, stop := runningIPv6CP(t, slogutil.DiscardLogger(), &v6)
		defer close(stop)
		request := reopeningIPv6CP(t, w)
		ackThenNak := func() {
			w.send(ppp.ProtoIPv6CP, ppp.LCPConfigureAck, request[3], request[6:])
			w.quiet(t)
			w.send(ppp.ProtoIPv6CP, ppp.LCPConfigureNak, request[3], ipv6cpOption(ipv6cpNakID))
		}
		// Each count of repeats admits ncpRepeatsMax Naks, so the bound on Naks
		// takes several counts to reach.
		for range 100 {
			if s.ipv6.naks >= ipv6cpConfigureMax {
				break
			}
			ackThenNak()
			if len(w.writes) == 0 {
				// sleep(timer): one IPv6CP Restart period.
				time.Sleep(s.ipv6.restartPeriod)
			}
			request = w.take(t, ppp.ProtoIPv6CP, ppp.LCPConfigureRequest)
		}
		if s.ipv6.naks < ipv6cpConfigureMax {
			t.Fatalf("%d Naks counted, want at least %d", s.ipv6.naks, ipv6cpConfigureMax)
		}
		// Long enough for several more counts of repeats (ncpTimeout each).
		for range 5 * ncpTimeout / s.ipv6.restartPeriod {
			ackThenNak()
			w.quiet(t)
			// sleep(timer): one IPv6CP Restart period.
			time.Sleep(s.ipv6.restartPeriod)
			request = w.take(t, ppp.ProtoIPv6CP, ppp.LCPConfigureRequest)
			w.quiet(t)
		}
		if workerEnded(done) {
			t.Fatal("the exchange ended the session")
		}
	})
}

// TestClientLogsEachIgnoredIPv6CPRepeat repeats an acknowledgment past the
// bound on repeated replies.
//
// VALIDATES: RFC 1661 Section 4.3: "At the very least, this occurance SHOULD be
// logged." The first ignored repeat is a warning and each later one a Debug
// line.
// PREVENTS: a repeat that leaves no trace at any log level.
func TestClientLogsEachIgnoredIPv6CPRepeat(t *testing.T) {
	var log bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	c, w, buf := ipv6cpIn(t, ppp.LCPStateAckRcvd)
	for range ncpRepeatsMax {
		c.repeated.admit()
	}
	ack := ppp.LCPPacket{Code: ppp.LCPConfigureAck, Identifier: c.identifier, Data: ipv6cpOption(c.local)}
	for earlier := range 3 {
		if _, err := c.handle(w, buf, ack, logger); err != nil {
			t.Fatalf("handle: %v", err)
		}
		if got := peerPPPWarnings(&log); got != 1 {
			t.Fatalf("%d warnings, want 1:\n%s", got, log.String())
		}
		if got := strings.Count(log.String(), "level=DEBUG"); got != earlier {
			t.Fatalf("%d Debug lines, want %d:\n%s", got, earlier, log.String())
		}
	}
}
