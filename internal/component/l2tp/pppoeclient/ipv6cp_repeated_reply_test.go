// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- IPv6CP replies after IPv6CP opened
// Related: ipv6cp_client.go -- receiveReply and answeredBy, under test
// Related: ncp_repeated_reply.go -- the bound
// Related: ipcp_repeated_reply_test.go -- the same behavior of IPCP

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

// ipv6cpNakID is the identifier the peer suggests in a repeated Configure-Nak.
var ipv6cpNakID = ppp.IPv6CPInterfaceID{0x02, 0, 0, 0, 0, 0, 0, 0x77}

// runningIPv6CP runs keepaliveLoop on a session with IPCP and IPv6CP Opened,
// and records each IPv6 mode in v6. No Echo-Request falls due. The test MUST
// close stop.
func runningIPv6CP(t *testing.T, logger *slog.Logger, v6 *[]pppkernel.NPMode) (w *connectedExchange, s *connectedSession, done, stop chan struct{}) {
	t.Helper()
	w, s, done = ipcpIndependence(t, true, v6)
	s.cfg.keepaliveInterval = 24 * time.Hour
	stop = make(chan struct{})
	go keepaliveLoop(s, done, stop, logger)
	synctest.Wait()
	return w, s, done, stop
}

// reopenIPv6CP plays the peer that opens IPv6CP again: it sends its own
// Configure-Request and acknowledges the client's. It returns the client's
// Configure-Request.
func reopenIPv6CP(t *testing.T, w *connectedExchange) []byte {
	t.Helper()
	w.send(ppp.ProtoIPv6CP, ppp.LCPConfigureRequest, 94, ipv6cpOption(ppp.IPv6CPInterfaceID{0, 0, 0, 0, 0, 0, 0, 1}))
	request := w.take(t, ppp.ProtoIPv6CP, ppp.LCPConfigureRequest)
	w.take(t, ppp.ProtoIPv6CP, ppp.LCPConfigureAck)
	w.send(ppp.ProtoIPv6CP, ppp.LCPConfigureAck, request[3], request[6:])
	w.quiet(t)
	return request
}

// TestClientRenegotiatesOnRepeatedIPv6CPReply repeats a valid reply to the
// request IPv6CP opened with.
//
// VALIDATES: RFC 1661 Section 4.1, RCA and RCN in Opened ("tld,scr/6"): IPv6
// is discarded, the link-local address is withdrawn, IPv4 stays, and one new
// request follows with the identifier of a Configure-Nak. A Configure-Reject
// of the identifier stops IPv6CP with no further request (RFC 5072 Section
// 4.1).
// PREVENTS: the bound on repeated replies turning into a refusal of the first.
func TestClientRenegotiatesOnRepeatedIPv6CPReply(t *testing.T) {
	for _, tc := range []struct {
		name string
		code uint8
		data []byte
		want []byte // The options of the new request, nil when none is owed.
	}{
		{name: "ack", code: ppp.LCPConfigureAck, data: ipv6cpOption(ipv6cpTestEUI64), want: ipv6cpOption(ipv6cpTestEUI64)},
		{name: "nak", code: ppp.LCPConfigureNak, data: ipv6cpOption(ipv6cpNakID), want: ipv6cpOption(ipv6cpNakID)},
		{name: "reject", code: ppp.LCPConfigureReject, data: ipv6cpOption(ipv6cpTestEUI64)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var v6 []pppkernel.NPMode
				w, s, done, stop := runningIPv6CP(t, slogutil.DiscardLogger(), &v6)
				defer close(stop)
				last := s.ipv6.identifier
				w.send(ppp.ProtoIPv6CP, tc.code, last, tc.data)
				if tc.want != nil {
					request := w.take(t, ppp.ProtoIPv6CP, ppp.LCPConfigureRequest)
					if request[3] != last+1 {
						t.Fatalf("Configure-Request Identifier %d, want %d", request[3], last+1)
					}
					if !bytes.Equal(request[6:], tc.want) {
						t.Fatalf("Configure-Request options % x, want % x", request[6:], tc.want)
					}
				}
				w.quiet(t)
				if workerEnded(done) {
					t.Fatal("a repeated IPv6CP reply ended the session")
				}
				if v6[len(v6)-1] != pppkernel.NPModeDrop {
					t.Fatalf("IPv6 modes %v, want the last to discard", v6)
				}
				if len(w.modes) != 0 {
					t.Fatalf("IPv4 modes %v, want none: IPCP stays Opened", w.modes)
				}
				down := pendingResult(t, s)
				if down.LinkLocal.IsValid() {
					t.Fatalf("link-local %v still published", down.LinkLocal)
				}
				if !down.LocalIP.IsValid() {
					t.Fatal("the IPv4 address was withdrawn with IPv6CP")
				}
			})
		})
	}
}

// TestClientBoundsRepeatedIPv6CPReplies plays a peer that answers every
// Configure-Request twice, the second time with an Ack, a Nak or a Reject.
//
// VALIDATES: RFC 1661 Section 4.5: after ncpRepeatsMax repeats in a row the
// next one is ignored, IPv6CP stays Opened, IPv6 keeps passing, and the
// operator is told once. A repeat that comes ncpTimeout later takes IPv6CP out
// of Opened again.
// PREVENTS: IPv6 going down and up for ever.
func TestClientBoundsRepeatedIPv6CPReplies(t *testing.T) {
	for _, tc := range []struct {
		name string
		code uint8
		data func(request []byte) []byte
	}{
		{name: "ack", code: ppp.LCPConfigureAck, data: func(request []byte) []byte { return request[6:] }},
		{name: "nak", code: ppp.LCPConfigureNak, data: func([]byte) []byte { return ipv6cpOption(ipv6cpNakID) }},
		{name: "reject", code: ppp.LCPConfigureReject, data: func(request []byte) []byte { return request[6:] }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var log bytes.Buffer
				var v6 []pppkernel.NPMode
				w, s, done, stop := runningIPv6CP(t, slog.New(slog.NewTextHandler(&log, nil)), &v6)
				defer close(stop)
				request := exchangeFrame(ppp.ProtoIPv6CP, ppp.LCPConfigureRequest, s.ipv6.identifier, ipv6cpOption(s.ipv6.local))
				for range ncpRepeatsMax {
					w.send(ppp.ProtoIPv6CP, tc.code, request[3], tc.data(request))
					request = reopenIPv6CP(t, w)
				}
				if v6[len(v6)-1] != pppkernel.NPModePass {
					t.Fatalf("IPv6 modes %v, want the last to pass", v6)
				}
				before := len(v6)
				w.send(ppp.ProtoIPv6CP, tc.code, request[3], tc.data(request))
				w.quiet(t)
				if workerEnded(done) {
					t.Fatal("a repeated IPv6CP reply ended the session")
				}
				if len(v6) != before {
					t.Fatalf("IPv6 modes %v, want no change after the first %d", v6, before)
				}
				if !s.ipv6.opened() {
					t.Fatalf("IPv6CP state %v, want Opened", s.ipv6.state)
				}
				if got := strings.Count(log.String(), "code="+codePPPoEClientPeerPPP); got != 1 {
					t.Fatalf("%d warnings, want 1:\n%s", got, log.String())
				}
				// sleep(timer): the quiet period that starts the count again.
				time.Sleep(ncpTimeout)
				w.send(ppp.ProtoIPv6CP, tc.code, request[3], tc.data(request))
				if len(v6) != before+1 {
					t.Fatalf("IPv6 modes %v, want one more after the quiet period", v6)
				}
				if v6[before] != pppkernel.NPModeDrop {
					t.Fatalf("IPv6 modes %v, want the last to discard", v6)
				}
			})
		})
	}
}

// ipv6cpIn drives an automaton into state, one of those this client enters.
func ipv6cpIn(t *testing.T, state ppp.LCPState) (*clientIPv6CP, *ipv6cpWire, []byte) {
	t.Helper()
	logger := slogutil.DiscardLogger()
	c, w, buf := startedIPv6CP(t)
	ack := ppp.LCPPacket{Code: ppp.LCPConfigureAck, Identifier: c.identifier, Data: ipv6cpOption(c.local)}
	peer := ppp.LCPPacket{Code: ppp.LCPConfigureRequest, Identifier: 1, Data: ipv6cpOption(ppp.IPv6CPInterfaceID{0, 0, 0, 0, 0, 0, 0, 1})}
	var received []ppp.LCPPacket
	// Only the states that packets lead to are listed.
	//exhaustive:ignore
	switch state {
	case ppp.LCPStateInitial:
		c.lowerDown()
	case ppp.LCPStateAckRcvd:
		received = []ppp.LCPPacket{ack}
	case ppp.LCPStateAckSent:
		received = []ppp.LCPPacket{peer}
	case ppp.LCPStateOpened:
		received = []ppp.LCPPacket{peer, ack}
	case ppp.LCPStateStopped:
		received = []ppp.LCPPacket{peer, ack, {Code: ppp.LCPTerminateRequest, Identifier: 2}}
	}
	for _, pkt := range received {
		if _, err := c.handle(w, buf, pkt, logger); err != nil {
			t.Fatalf("handle code %d: %v", pkt.Code, err)
		}
	}
	if c.state != state {
		t.Fatalf("state %v, want %v", c.state, state)
	}
	return c, w, buf
}

// TestClientDiscardsInvalidIPv6CPReply sends IPv6CP replies that do not answer
// an outstanding Configure-Request, in every state this client enters.
//
// VALIDATES: RFC 1661 Sections 5, 5.2, 5.3 and 5.4: an invalid reply draws no
// packet, moves no state and changes no identifier. In Initial, where LCP took
// IPv6CP down, no reply is valid, one to the last request included.
// PREVENTS: a late copy of an answered Configure-Nak taking IPv6 down, and a
// late Configure-Reject stopping an IPv6CP that has not started.
func TestClientDiscardsInvalidIPv6CPReply(t *testing.T) {
	other := ipv6cpOption(ppp.IPv6CPInterfaceID{9})
	own := ipv6cpOption(ipv6cpTestEUI64)
	for _, tc := range []struct {
		name  string
		code  uint8
		old   bool // The Identifier of the request before the last.
		data  []byte
		valid bool // Invalid only where no request is outstanding.
	}{
		{name: "ack-old-identifier", code: ppp.LCPConfigureAck, old: true, data: own},
		{name: "ack-other-value", code: ppp.LCPConfigureAck, data: other},
		{name: "ack-empty", code: ppp.LCPConfigureAck},
		{name: "nak-old-identifier", code: ppp.LCPConfigureNak, old: true, data: other},
		{name: "nak-past-the-end", code: ppp.LCPConfigureNak, data: other[:6]},
		{name: "reject-old-identifier", code: ppp.LCPConfigureReject, old: true, data: own},
		{name: "reject-other-value", code: ppp.LCPConfigureReject, data: other},
		{name: "reject-empty", code: ppp.LCPConfigureReject},
		{name: "ack-last-request", code: ppp.LCPConfigureAck, data: own, valid: true},
		{name: "nak-last-request", code: ppp.LCPConfigureNak, data: other, valid: true},
		{name: "reject-last-request", code: ppp.LCPConfigureReject, data: own, valid: true},
	} {
		for _, state := range []ppp.LCPState{ppp.LCPStateInitial, ppp.LCPStateReqSent, ppp.LCPStateAckRcvd,
			ppp.LCPStateAckSent, ppp.LCPStateOpened, ppp.LCPStateStopped} {
			if tc.valid && state != ppp.LCPStateInitial {
				continue
			}
			t.Run(tc.name+"-"+state.String(), func(t *testing.T) {
				c, w, buf := ipv6cpIn(t, state)
				before, local, requests := len(w.frames), c.local, c.requests
				identifier := c.identifier
				if tc.old {
					identifier--
				}
				event, err := c.handle(w, buf, ppp.LCPPacket{Code: tc.code, Identifier: identifier, Data: tc.data}, slogutil.DiscardLogger())
				if err != nil {
					t.Fatalf("handle: %v", err)
				}
				if event != ipv6cpUnchanged {
					t.Fatalf("event %d, want unchanged", event)
				}
				if c.state != state {
					t.Fatalf("state %v, want %v", c.state, state)
				}
				if len(w.frames) != before {
					t.Fatalf("%d packets written, want none", len(w.frames)-before)
				}
				if c.local != local {
					t.Fatalf("identifier %x, want %x", c.local, local)
				}
				if c.requests != requests {
					t.Fatalf("request count %d, want %d", c.requests, requests)
				}
			})
		}
	}
}

// TestClientTerminateAcksIPv6CPReplyWhileStopped sends a valid reply to the
// last Configure-Request once IPv6CP is Stopped.
//
// VALIDATES: RFC 1661 Section 4.1, RCA and RCN in Stopped ("sta/3"): one
// Terminate-Ack with the Identifier of the reply, and no other change.
// PREVENTS: a peer that believes IPv6CP is running never learning that it
// stopped.
func TestClientTerminateAcksIPv6CPReplyWhileStopped(t *testing.T) {
	for _, tc := range []struct {
		name string
		code uint8
		data []byte
	}{
		{name: "ack", code: ppp.LCPConfigureAck, data: ipv6cpOption(ipv6cpTestEUI64)},
		{name: "nak", code: ppp.LCPConfigureNak, data: ipv6cpOption(ipv6cpNakID)},
		{name: "reject", code: ppp.LCPConfigureReject, data: ipv6cpOption(ipv6cpTestEUI64)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, w, buf := ipv6cpIn(t, ppp.LCPStateStopped)
			before := len(w.frames)
			last := c.identifier
			event, err := c.handle(w, buf, ppp.LCPPacket{Code: tc.code, Identifier: last, Data: tc.data}, slogutil.DiscardLogger())
			if err != nil {
				t.Fatalf("handle: %v", err)
			}
			if event != ipv6cpUnchanged {
				t.Fatalf("event %d, want unchanged", event)
			}
			if c.state != ppp.LCPStateStopped {
				t.Fatalf("state %v, want Stopped", c.state)
			}
			if len(w.frames) != before+1 {
				t.Fatalf("%d packets written, want one", len(w.frames)-before)
			}
			reply := lastIPv6CP(t, w)
			if reply.Code != ppp.LCPTerminateAck {
				t.Fatalf("code %d, want Terminate-Ack", reply.Code)
			}
			if reply.Identifier != last {
				t.Fatalf("Terminate-Ack Identifier %d, want %d", reply.Identifier, last)
			}
		})
	}
}
