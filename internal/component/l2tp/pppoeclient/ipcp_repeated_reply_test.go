// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- IPCP replies after IPCP opened
// Related: ipcp_request.go -- answeredBy, the check under test
// Related: ipcp_independent.go -- handleIPCP, reopenOnRepeatedReply
// Related: connected_exchange_test.go -- the scripted peer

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

// reopenedIPCP runs keepaliveLoop and opens IPCP once more, so the session has
// a last Configure-Request that the test knows: the identifier it returns and
// reopenedIPCPOptions. It comes from an IPCP renegotiation, or from an LCP restart. No Echo-Request
// falls due. The test MUST close stop.
func reopenedIPCP(t *testing.T, restart bool, logger *slog.Logger) (w *connectedExchange, s *connectedSession, done, stop chan struct{}, identifier uint8) {
	t.Helper()
	w = newConnectedExchange()
	s, initial := w.session(t)
	s.cfg.keepaliveInterval = 24 * time.Hour
	done, stop = make(chan struct{}), make(chan struct{})
	go keepaliveLoop(s, done, stop, logger)
	synctest.Wait()
	if restart {
		w.openLCP(t, 0, initial.magic)
	} else {
		w.send(ppp.ProtoIPCP, ppp.LCPTerminateAck, 1, nil)
	}
	identifier = w.openIPCP(t, initial.ipcpIdentifier, 0)
	applyPending(t, s)
	return w, s, done, stop, identifier
}

// reopenedIPCPOptions is the options of the last Configure-Request that
// reopenedIPCP leaves.
func reopenedIPCPOptions() []byte {
	return ipcpRequestFor([]byte{3, 6, 198, 51, 100, 2})
}

// TestClientDiscardsInvalidIPCPReply sends IPCP replies that do not answer the
// last Configure-Request, then one that does.
//
// VALIDATES: RFC 1661 Sections 5, 5.2, 5.3 and 5.4: an invalid reply draws no
// packet and moves no state, with IPCP Opened and Stopped. The valid Ack is
// then treated as Section 4.1 says: scr in Opened, sta in Stopped.
// PREVENTS: a late copy of an answered Configure-Nak taking IPv4 down.
func TestClientDiscardsInvalidIPCPReply(t *testing.T) {
	for _, tc := range []struct {
		name string
		code uint8
		old  bool // The Identifier of the request before the last.
		data []byte
	}{
		{name: "ack-old-identifier", code: ppp.LCPConfigureAck, old: true, data: ipcpRequestFor([]byte{3, 6, 198, 51, 100, 2})},
		{name: "ack-other-address", code: ppp.LCPConfigureAck, data: ipcpRequestFor([]byte{3, 6, 198, 51, 100, 9})},
		{name: "ack-empty", code: ppp.LCPConfigureAck},
		{name: "nak-old-identifier", code: ppp.LCPConfigureNak, old: true, data: []byte{3, 6, 198, 51, 100, 2}},
		{name: "nak-past-the-end", code: ppp.LCPConfigureNak, data: []byte{3, 6, 198, 51}},
		{name: "reject-old-identifier", code: ppp.LCPConfigureReject, old: true, data: []byte{129, 6, 0, 0, 0, 0}},
		{name: "reject-other-value", code: ppp.LCPConfigureReject, data: []byte{129, 6, 192, 0, 2, 53}},
		{name: "reject-empty", code: ppp.LCPConfigureReject},
	} {
		for _, stopped := range []bool{false, true} {
			name := tc.name + "-opened"
			if stopped {
				name = tc.name + "-stopped"
			}
			t.Run(name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					w, _, done, stop, last := reopenedIPCP(t, false, slogutil.DiscardLogger())
					options := reopenedIPCPOptions()
					defer close(stop)
					if stopped {
						w.send(ppp.ProtoIPCP, ppp.LCPTerminateRequest, 120, nil)
						w.take(t, ppp.ProtoIPCP, ppp.LCPTerminateAck)
					}
					before := len(w.modes)
					identifier := last
					if tc.old {
						identifier--
					}
					w.send(ppp.ProtoIPCP, tc.code, identifier, tc.data)
					w.quiet(t)
					if workerEnded(done) {
						t.Fatal("an invalid IPCP reply ended the session")
					}
					if len(w.modes) != before {
						t.Fatalf("IPv4 modes %v, want no change after the first %d", w.modes, before)
					}
					w.send(ppp.ProtoIPCP, ppp.LCPConfigureAck, last, options)
					if stopped {
						if ack := w.take(t, ppp.ProtoIPCP, ppp.LCPTerminateAck); ack[3] != last {
							t.Fatalf("Terminate-Ack Identifier %d, want %d", ack[3], last)
						}
						return
					}
					w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest)
				})
			})
		}
	}
}

// TestClientRenegotiatesOnRepeatedIPCPReply repeats a valid reply to the
// request IPCP opened with, after an IPCP renegotiation and after an LCP
// restart.
//
// VALIDATES: RFC 1661 Section 4.1, RCA and RCN in Opened ("tld,scr/6"): IPv4 is
// discarded and one new request follows. It carries the values of a
// Configure-Nak and, by Section 5.4, no option of a Configure-Reject. A
// rejected IP-Address stops IPCP with no further request.
// PREVENTS: the new request asking again for what the peer just rejected.
func TestClientRenegotiatesOnRepeatedIPCPReply(t *testing.T) {
	for _, tc := range []struct {
		name string
		code uint8
		data []byte
		want []byte // The options of the new request, nil when none is owed.
	}{
		{name: "ack", code: ppp.LCPConfigureAck, data: ipcpRequestFor([]byte{3, 6, 198, 51, 100, 2}), want: ipcpRequestFor([]byte{3, 6, 0, 0, 0, 0})},
		{name: "nak", code: ppp.LCPConfigureNak, data: []byte{3, 6, 198, 51, 100, 9}, want: ipcpRequestFor([]byte{3, 6, 198, 51, 100, 9})},
		{name: "reject-dns", code: ppp.LCPConfigureReject, data: []byte{129, 6, 0, 0, 0, 0}, want: []byte{3, 6, 198, 51, 100, 2, 131, 6, 0, 0, 0, 0}},
		{name: "reject-address", code: ppp.LCPConfigureReject, data: []byte{3, 6, 198, 51, 100, 2}},
	} {
		for _, restart := range []bool{false, true} {
			name := tc.name + "-after-renegotiation"
			if restart {
				name = tc.name + "-after-lcp-restart"
			}
			t.Run(name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					w, s, done, stop, last := reopenedIPCP(t, restart, slogutil.DiscardLogger())
					defer close(stop)
					w.send(ppp.ProtoIPCP, tc.code, last, tc.data)
					if tc.want != nil {
						request := w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest)
						if request[3] != last+1 {
							t.Fatalf("Configure-Request Identifier %d, want %d", request[3], last+1)
						}
						if !bytes.Equal(request[6:], tc.want) {
							t.Fatalf("Configure-Request options % x, want % x", request[6:], tc.want)
						}
					}
					w.quiet(t)
					if workerEnded(done) {
						t.Fatal("a repeated IPCP reply ended the session")
					}
					if w.modes[len(w.modes)-1] != pppkernel.NPModeDrop {
						t.Fatalf("IPv4 modes %v, want the last to discard", w.modes)
					}
					if down := pendingResult(t, s); down.LocalIP.IsValid() {
						t.Fatalf("IPv4 %v still published", down.LocalIP)
					}
				})
			})
		}
	}
}

// TestClientBoundsRepeatedIPCPReplies plays a peer that acknowledges every
// Configure-Request twice.
//
// VALIDATES: RFC 1661 Section 4.5: after ncpRepeatsMax renegotiations in a row
// the repeated Ack is ignored, IPv4 keeps passing, and the operator is told. A
// repeat that comes ncpTimeout later renegotiates again.
// PREVENTS: IPv4 going down and up for ever.
func TestClientBoundsRepeatedIPCPReplies(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var log bytes.Buffer
		w, s, done, stop, last := reopenedIPCP(t, false, slog.New(slog.NewTextHandler(&log, nil)))
		options := reopenedIPCPOptions()
		defer close(stop)
		for range ncpRepeatsMax {
			w.send(ppp.ProtoIPCP, ppp.LCPConfigureAck, last, options)
			last = w.openIPCP(t, last, w.passes())
			applyPending(t, s)
		}
		before := len(w.modes)
		w.send(ppp.ProtoIPCP, ppp.LCPConfigureAck, last, options)
		w.quiet(t)
		if workerEnded(done) {
			t.Fatal("a repeated IPCP reply ended the session")
		}
		if len(w.modes) != before {
			t.Fatalf("IPv4 modes %v, want no change after the first %d", w.modes, before)
		}
		if got := strings.Count(log.String(), "code="+codePPPoEClientPeerPPP); got != 1 {
			t.Fatalf("%d warnings, want 1:\n%s", got, log.String())
		}
		// sleep(timer): the quiet period that starts the count again.
		time.Sleep(ncpTimeout)
		w.send(ppp.ProtoIPCP, ppp.LCPConfigureAck, last, options)
		w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest)
	})
}

// TestClientWithheldIPCPReplyTakesBackTheAck acknowledges a peer request and
// then receives one whose answer is too long, while IPCP renegotiates.
//
// VALIDATES: RFC 1661 Section 4.1, RCR- in Ack-Sent: IPCP does not open on the
// earlier Ack, and opens on the next request that fits.
// PREVENTS: this side opening IPCP alone, on a request the peer replaced.
func TestClientWithheldIPCPReplyTakesBackTheAck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newConnectedExchange()
		s, _ := w.session(t)
		s.current.peerMRU = 68
		done, stop := make(chan struct{}), make(chan struct{})
		defer close(stop)
		go keepaliveLoop(s, done, stop, slogutil.DiscardLogger())
		synctest.Wait()
		w.send(ppp.ProtoIPCP, ppp.LCPTerminateAck, 1, nil)
		request := w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest)
		w.send(ppp.ProtoIPCP, ppp.LCPConfigureNak, request[3], []byte{3, 6, 198, 51, 100, 2})
		request = w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest)
		w.send(ppp.ProtoIPCP, ppp.LCPConfigureRequest, 121, []byte{3, 6, 198, 51, 100, 1})
		w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureAck)
		w.send(ppp.ProtoIPCP, ppp.LCPConfigureRequest, 122, repeatOption(130, 6, 0, 0, 0, 0))
		w.quiet(t)
		w.send(ppp.ProtoIPCP, ppp.LCPConfigureAck, request[3], request[6:])
		if early := pendingResult(t, s); early.LocalIP.IsValid() {
			t.Fatalf("IPCP opened with %v on an Ack the peer had replaced", early.LocalIP)
		}
		w.send(ppp.ProtoIPCP, ppp.LCPConfigureRequest, 123, []byte{3, 6, 198, 51, 100, 1})
		w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureAck)
		if up := pendingResult(t, s); !up.LocalIP.IsValid() {
			t.Fatal("IPCP did not open on the request that fits")
		}
		if workerEnded(done) {
			t.Fatal("the session ended")
		}
	})
}

// TestClientWithheldIPv6CPReplyTakesBackTheAck is the same exchange for the
// IPv6CP automaton.
//
// VALIDATES: RFC 1661 Section 4.1, RCR- in Ack-Sent: Req-Sent, with no packet.
// PREVENTS: IPv6CP opening alone, on a request the peer replaced.
func TestClientWithheldIPv6CPReplyTakesBackTheAck(t *testing.T) {
	c, w, buf := startedIPv6CP(t)
	peer := ppp.LCPPacket{Code: ppp.LCPConfigureRequest, Identifier: 1, Data: ipv6cpOption(ppp.IPv6CPInterfaceID{0, 0, 0, 0, 0, 0, 0, 1})}
	if _, err := c.handle(w, buf, peer, slogutil.DiscardLogger()); err != nil {
		t.Fatalf("handle request: %v", err)
	}
	if c.state != ppp.LCPStateAckSent {
		t.Fatalf("state %d after the Ack, want Ack-Sent", c.state)
	}
	c.replyMax = 68
	before := len(w.frames)
	if _, err := c.handle(w, buf, ppp.LCPPacket{Code: ppp.LCPConfigureRequest, Identifier: 2,
		Data: repeatOption(130, 6, 0, 0, 0, 0)}, slogutil.DiscardLogger()); err != nil {
		t.Fatalf("handle oversized request: %v", err)
	}
	if c.state != ppp.LCPStateReqSent {
		t.Fatalf("state %d, want Req-Sent", c.state)
	}
	if len(w.frames) != before {
		t.Fatalf("%d packets written, want none", len(w.frames)-before)
	}
}
