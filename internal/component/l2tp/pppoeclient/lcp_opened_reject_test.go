// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- rejects, reply limits and the end of a session
// Related: lcp_opened.go -- lcpFatalReject, replyWithheld, stopRejectedCode
// Related: lcp_opened_test.go -- eachOpenedPhase, the loops these tests share
// Related: network_phase.go -- keepaliveLoop, whose failure count is tested here

package pppoeclient

import (
	"bytes"
	"io"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	pppkernel "github.com/ze-software/ze/internal/component/l2tp/ppp/kernel"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// rejectedLCP is the Data of a Protocol-Reject that names LCP.
var rejectedLCP = []byte{0xc0, 0x21, 1, 1, 0, 4}

// repeatOption concatenates count copies of one encoded option.
func repeatOption(count int, option ...byte) []byte {
	return bytes.Repeat(option, count)
}

// unknownOptions is 1494 octets of options with six Types no PPP protocol here
// knows, so the Configure-Reject they earn is 1498 octets.
func unknownOptions() []byte {
	var data []byte
	for i, length := range []int{255, 255, 255, 255, 255, 219} {
		option := make([]byte, length)
		option[0], option[1] = uint8(200+i), uint8(length)
		data = append(data, option...)
	}
	return data
}

// TestClientFatalRejectEndsTheSession rejects each Code LCP needs, and LCP.
//
// VALIDATES: RFC 1661 Section 4.3 (RXJ-) in every phase after LCP opened: one
// Terminate-Request with the next LCP Identifier, and the loop ends at once.
// PREVENTS: a session that stays up with a peer that cannot run LCP.
func TestClientFatalRejectEndsTheSession(t *testing.T) {
	type fatal struct {
		name string
		code uint8
		data []byte
	}
	cases := []fatal{{name: "protocol-reject-lcp", code: ppp.LCPProtocolReject, data: rejectedLCP}}
	for code := uint8(1); code <= 8; code++ {
		cases = append(cases, fatal{name: ppp.LCPCodeName(code), code: ppp.LCPCodeReject, data: []byte{code, 1, 0, 4}})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prepare := func(s *connectedSession) { s.lcpIdentifier = 30 }
			eachOpenedPhase(t, prepare, func(t *testing.T, w *connectedExchange, _ *connectedSession, _, ended chan struct{}) {
				w.send(ppp.ProtoLCP, tc.code, 90, tc.data)
				if request := w.take(t, ppp.ProtoLCP, ppp.LCPTerminateRequest); request[3] != 31 {
					t.Fatalf("Terminate-Request Identifier %d, want 31", request[3])
				}
				w.quiet(t)
				if !workerEnded(ended) {
					t.Fatal("the session went on after a reject LCP cannot work without")
				}
			})
		})
	}
}

// TestClientFatalRejectStopsNetworkTraffic rejects Configure-Request while
// IPv4 and IPv6 pass, and while IPCP renegotiates with IPv6 still passing.
//
// VALIDATES: RFC 1661 Section 4.1 (RXJ- in Opened, "tld,irc,str"): both
// protocols are discarded and withdrawn, IPv4 before the first packet.
// PREVENTS: network traffic on a link the client is closing.
func TestClientFatalRejectStopsNetworkTraffic(t *testing.T) {
	for _, renegotiating := range []bool{false, true} {
		name := "both-opened"
		if renegotiating {
			name = "ipcp-renegotiating"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var v6 []pppkernel.NPMode
				w, s, done := ipcpIndependence(t, true, &v6)
				stop := make(chan struct{})
				defer close(stop)
				go keepaliveLoop(s, done, stop, slogutil.DiscardLogger())
				synctest.Wait()
				if renegotiating {
					w.send(ppp.ProtoIPCP, ppp.LCPTerminateAck, 1, nil)
					w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest)
				}
				if v6[len(v6)-1] != pppkernel.NPModePass {
					t.Fatalf("IPv6 modes %v, want IPv6 passing before the reject", v6)
				}
				w.send(ppp.ProtoLCP, ppp.LCPCodeReject, 91, []byte{ppp.LCPConfigureRequest, 1, 0, 4})
				w.take(t, ppp.ProtoLCP, ppp.LCPTerminateRequest)
				if w.events[0] != "drop" {
					t.Fatalf("events %v, want IPv4 discarded before the first packet", w.events)
				}
				if v6[len(v6)-1] != pppkernel.NPModeDrop {
					t.Fatalf("IPv6 modes %v, want the last to discard", v6)
				}
				down := pendingResult(t, s)
				if down.LocalIP.IsValid() {
					t.Fatalf("IPv4 %v still published", down.LocalIP)
				}
				if down.LinkLocal.IsValid() {
					t.Fatalf("IPv6 %v still published", down.LinkLocal)
				}
				if !workerEnded(done) {
					t.Fatal("the session went on")
				}
			})
		})
	}
}

// negotiatingLCP starts negotiateLCP over a scripted peer. The test MUST close
// stop. result and err are valid once ended is closed.
type negotiatingLCP struct {
	w           *connectedExchange
	s           *connectedSession
	request     []byte
	stop, ended chan struct{}
	result      lcpResult
	err         error
}

func startNegotiatingLCP(t *testing.T) *negotiatingLCP {
	t.Helper()
	n := &negotiatingLCP{w: newConnectedExchange(), stop: make(chan struct{}), ended: make(chan struct{})}
	n.s, _ = n.w.session(t)
	go func() {
		defer close(n.ended)
		var buf [ppp.MaxFrameBufLen]byte
		n.result, n.err = negotiateLCP(n.w, n.s.reader, buf[:], n.s.cfg, clientMagic, nil, n.stop, slogutil.DiscardLogger(), &n.s.lcpIdentifier)
	}()
	n.request = n.w.take(t, ppp.ProtoLCP, ppp.LCPConfigureRequest)
	return n
}

// TestClientRejectsWhileLCPNegotiates sends each kind of reject before LCP
// opened.
//
// VALIDATES: RFC 1661 Section 4.1 (RXJ- in Req-Sent is "tlf": the attempt ends
// with no Terminate-Request), Section 4.3 for an Echo Code, and Section 5.7
// for a Protocol-Reject outside Opened, which is discarded.
// PREVENTS: retransmitting a Configure-Request the peer said it cannot read.
func TestClientRejectsWhileLCPNegotiates(t *testing.T) {
	t.Run("fatal-code-reject", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			n := startNegotiatingLCP(t)
			defer close(n.stop)
			n.w.send(ppp.ProtoLCP, ppp.LCPCodeReject, 92, n.request[ppp.ProtoFieldLen:])
			n.w.quiet(t)
			if !workerEnded(n.ended) {
				t.Fatal("negotiation went on after a Code-Reject of Configure-Request")
			}
			if n.err == nil {
				t.Fatal("negotiation succeeded")
			}
			if !strings.Contains(n.err.Error(), "configure-request") {
				t.Fatalf("error %q does not name the rejected Code", n.err)
			}
		})
	})
	t.Run("echo-code-reject", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			n := startNegotiatingLCP(t)
			defer close(n.stop)
			n.w.send(ppp.ProtoLCP, ppp.LCPCodeReject, 93, []byte{ppp.LCPEchoRequest, 1, 0, 8})
			n.w.quiet(t)
			if workerEnded(n.ended) {
				t.Fatalf("a Code-Reject of Echo-Request ended LCP: %v", n.err)
			}
			if !n.s.cfg.echoRejected.request {
				t.Fatal("the Code-Reject of Echo-Request was not recorded")
			}
		})
	})
	t.Run("protocol-reject", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			n := startNegotiatingLCP(t)
			defer close(n.stop)
			n.w.send(ppp.ProtoLCP, ppp.LCPProtocolReject, 94, rejectedLCP)
			n.w.quiet(t)
			if workerEnded(n.ended) {
				t.Fatalf("a Protocol-Reject before LCP opened ended LCP: %v", n.err)
			}
			// The original request still counts, so LCP opens on its Ack.
			n.w.send(ppp.ProtoLCP, ppp.LCPConfigureRequest, 91, exchangePeerOptions(0))
			n.w.take(t, ppp.ProtoLCP, ppp.LCPConfigureAck)
			n.w.send(ppp.ProtoLCP, ppp.LCPConfigureAck, n.request[3], n.request[6:])
			n.w.quiet(t)
			if !workerEnded(n.ended) {
				t.Fatal("LCP did not open after the discarded Protocol-Reject")
			}
			if n.err != nil {
				t.Fatalf("negotiateLCP: %v", n.err)
			}
		})
	})
}

// TestClientWarnsOnceWithoutKeepalive Code-Rejects Echo-Request twice.
//
// VALIDATES: the operator is told once that a dead peer goes unnoticed.
// PREVENTS: the loss of the keepalive hidden at Info, or logged for each
// repeated Code-Reject.
func TestClientWarnsOnceWithoutKeepalive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newConnectedExchange()
		s, _ := w.session(t)
		var log bytes.Buffer
		done, stop := make(chan struct{}), make(chan struct{})
		defer close(stop)
		go keepaliveLoop(s, done, stop, slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelWarn})))
		synctest.Wait()
		for id := uint8(1); id <= 2; id++ {
			w.send(ppp.ProtoLCP, ppp.LCPCodeReject, id, []byte{ppp.LCPEchoRequest, 1, 0, 8})
		}
		w.quiet(t)
		if got := strings.Count(log.String(), "can no longer detect a dead peer on this session"); got != 1 {
			t.Fatalf("%d warnings, want 1:\n%s", got, log.String())
		}
	})
}

// TestClientProtocolRejectOfAuthentication rejects the authentication protocol
// in use, after a reject of the other one.
//
// VALIDATES: RFC 1661 Section 5.7: no further packet of the rejected protocol,
// and an error that names it.
// PREVENTS: PAP requests repeated until the retry limit.
func TestClientProtocolRejectOfAuthentication(t *testing.T) {
	pap, chap := []byte{0xc0, 0x23}, []byte{0xc2, 0x23}
	for _, tc := range []struct {
		name          string
		proto         uint16
		inUse, unused []byte
	}{
		{name: "PAP", proto: ppp.ProtoPAP, inUse: pap, unused: chap},
		{name: "CHAP", proto: ppp.ProtoCHAP, inUse: chap, unused: pap},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newConnectedExchange()
				s, _ := w.session(t)
				stop, ended := make(chan struct{}), make(chan struct{})
				defer close(stop)
				var err error
				go func() {
					defer close(ended)
					var buf [ppp.MaxFrameBufLen]byte
					err = runClientAuth(w, s.reader, buf[:], lcpResult{authProto: tc.proto, identifier: &s.lcpIdentifier}, s.cfg, 1, stop, slogutil.DiscardLogger(), new(uint8))
				}()
				if tc.proto == ppp.ProtoPAP {
					w.take(t, ppp.ProtoPAP, 1)
				}
				w.send(ppp.ProtoLCP, ppp.LCPProtocolReject, 95, tc.unused)
				if workerEnded(ended) {
					t.Fatalf("a reject of a protocol not in use ended authentication: %v", err)
				}
				w.send(ppp.ProtoLCP, ppp.LCPProtocolReject, 96, tc.inUse)
				w.quiet(t)
				if !workerEnded(ended) {
					t.Fatal("authentication went on with a rejected protocol")
				}
				if err == nil {
					t.Fatal("authentication succeeded")
				}
				if !strings.Contains(err.Error(), "asked for "+tc.name+" and then rejected it") {
					t.Fatalf("error %q does not name %s", err, tc.name)
				}
			})
		})
	}
}

// TestClientRepliesFitItsOwnMTU sends packets of 1498 octets to a client with
// an MTU of 1492, from a peer that negotiated no MRU, which means 1500.
//
// VALIDATES: RFC 2516 Section 7 with RFC 1661 Section 5: an Echo-Reply, a
// Code-Reject and a Protocol-Reject are cut to 1492 octets, in the network
// phase and during an IPCP renegotiation.
// PREVENTS: a reply too long for the PPPoE session.
func TestClientRepliesFitItsOwnMTU(t *testing.T) {
	for _, renegotiating := range []bool{false, true} {
		name := "network"
		if renegotiating {
			name = "ipcp-renegotiating"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newConnectedExchange()
				s, _ := w.session(t)
				s.current.peerMRU = 0
				done, stop := make(chan struct{}), make(chan struct{})
				defer close(stop)
				go keepaliveLoop(s, done, stop, slogutil.DiscardLogger())
				synctest.Wait()
				if renegotiating {
					w.send(ppp.ProtoIPCP, ppp.LCPTerminateAck, 1, nil)
					w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest)
				}
				data := make([]byte, 1494) // The zero Magic-Number of a peer that negotiated none.
				for _, tc := range []struct {
					proto       uint16
					code, reply uint8
				}{
					{ppp.ProtoLCP, ppp.LCPEchoRequest, ppp.LCPEchoReply},
					{ppp.ProtoLCP, 12, ppp.LCPCodeReject},
					{0x8099, 1, ppp.LCPProtocolReject},
				} {
					w.send(tc.proto, tc.code, 97, data)
					if got := len(w.take(t, ppp.ProtoLCP, tc.reply)) - ppp.ProtoFieldLen; got != 1492 {
						t.Fatalf("%s is %d octets, want 1492", ppp.LCPCodeName(tc.reply), got)
					}
				}
			})
		})
	}
}

// TestClientWithholdsOversizedLCPReply sends Configure-Requests whose answer
// is longer than the link carries.
//
// VALIDATES: RFC 1661 Section 5: neither a Configure-Ack nor a
// Configure-Reject above the limit is sent, and LCP opens only on a later
// request that fits (Section 4.1, RCR-).
// PREVENTS: LCP opening on an Ack the peer never received, or on one for a
// request the peer replaced.
func TestClientWithholdsOversizedLCPReply(t *testing.T) {
	t.Run("ack", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			n := startNegotiatingLCP(t)
			defer close(n.stop)
			// MRU 68, then a Magic-Number eleven times: an Ack of 74 octets.
			n.w.send(ppp.ProtoLCP, ppp.LCPConfigureRequest, 98,
				append([]byte{1, 4, 0, 68}, repeatOption(11, 5, 6, 0x55, 0x66, 0x77, 0x88)...))
			n.w.quiet(t)
			n.w.send(ppp.ProtoLCP, ppp.LCPConfigureAck, n.request[3], n.request[6:])
			if workerEnded(n.ended) {
				t.Fatal("LCP opened on a request that was never acknowledged")
			}
			n.w.send(ppp.ProtoLCP, ppp.LCPConfigureRequest, 99, exchangePeerOptions(0))
			n.w.take(t, ppp.ProtoLCP, ppp.LCPConfigureAck)
			if !workerEnded(n.ended) {
				t.Fatal("LCP did not open on the request that fits")
			}
			if n.err != nil {
				t.Fatalf("negotiateLCP: %v", n.err)
			}
			if n.result.peerMRU != 1400 {
				t.Fatalf("peer MRU %d, want that of the acknowledged request, 1400", n.result.peerMRU)
			}
		})
	})
	// RFC 1661 Section 4.1, RCR- in Ack-Sent: the peer replaced the request
	// acknowledged before, so that Ack no longer counts.
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{name: "ack-after-ack", data: append([]byte{1, 4, 0, 68}, repeatOption(11, 5, 6, 0x55, 0x66, 0x77, 0x88)...)},
		{name: "reject", data: unknownOptions()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				n := startNegotiatingLCP(t)
				defer close(n.stop)
				n.w.send(ppp.ProtoLCP, ppp.LCPConfigureRequest, 100, exchangePeerOptions(0))
				n.w.take(t, ppp.ProtoLCP, ppp.LCPConfigureAck)
				n.w.send(ppp.ProtoLCP, ppp.LCPConfigureRequest, 101, tc.data)
				n.w.quiet(t)
				n.w.send(ppp.ProtoLCP, ppp.LCPConfigureAck, n.request[3], n.request[6:])
				if workerEnded(n.ended) {
					t.Fatal("LCP opened on the Ack of a request the peer had replaced")
				}
				n.w.send(ppp.ProtoLCP, ppp.LCPConfigureRequest, 102, exchangePeerOptions(0))
				n.w.take(t, ppp.ProtoLCP, ppp.LCPConfigureAck)
				if !workerEnded(n.ended) {
					t.Fatal("LCP did not open on the request that fits")
				}
				if n.err != nil {
					t.Fatalf("negotiateLCP: %v", n.err)
				}
			})
		})
	}
}

// TestClientWithholdsOversizedIPCPReply sends IPCP Configure-Requests whose
// answer is longer than the peer's MRU of 68.
//
// VALIDATES: RFC 1661 Section 5 for IPCP: no reply, and an Opened IPCP stays
// Opened with IPv4 passing. A renegotiating one still answers what fits.
// PREVENTS: one request that cannot be answered taking IPv4 down.
func TestClientWithholdsOversizedIPCPReply(t *testing.T) {
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{name: "ack", data: repeatOption(11, 3, 6, 198, 51, 100, 1)},
		{name: "reject", data: repeatOption(11, 130, 6, 0, 0, 0, 0)},
	} {
		for _, renegotiating := range []bool{false, true} {
			name := tc.name + "-opened"
			if renegotiating {
				name = tc.name + "-renegotiating"
			}
			t.Run(name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					w := newConnectedExchange()
					s, _ := w.session(t)
					s.current.peerMRU = 68
					done, stop := make(chan struct{}), make(chan struct{})
					defer close(stop)
					go keepaliveLoop(s, done, stop, slogutil.DiscardLogger())
					synctest.Wait()
					if renegotiating {
						w.send(ppp.ProtoIPCP, ppp.LCPTerminateAck, 1, nil)
						w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest)
					}
					w.send(ppp.ProtoIPCP, ppp.LCPConfigureRequest, 102, tc.data)
					w.quiet(t)
					if workerEnded(done) {
						t.Fatal("a request that cannot be answered ended the session")
					}
					if renegotiating {
						w.send(ppp.ProtoIPCP, ppp.LCPConfigureRequest, 103, []byte{3, 6, 198, 51, 100, 1})
						w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureAck)
						return
					}
					if len(w.modes) != 0 {
						t.Fatalf("IPv4 modes %v, want none: IPCP stays Opened", w.modes)
					}
				})
			})
		}
	}
}

// TestClientWithholdsOversizedIPv6CPReply sends an Opened IPv6CP a request
// whose Configure-Reject is longer than the limit.
//
// VALIDATES: RFC 1661 Section 5 for IPv6CP: no packet, no event, still Opened.
// PREVENTS: one request that cannot be answered taking IPv6 down.
func TestClientWithholdsOversizedIPv6CPReply(t *testing.T) {
	c, w, buf := openedIPv6CP(t)
	c.replyMax = 68
	before := len(w.frames)
	event, err := c.handle(w, buf, ppp.LCPPacket{Code: ppp.LCPConfigureRequest, Identifier: 104,
		Data: repeatOption(11, 130, 6, 0, 0, 0, 0)}, slogutil.DiscardLogger())
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	if event != ipv6cpUnchanged {
		t.Fatalf("event %d, want unchanged", event)
	}
	if !c.opened() {
		t.Fatalf("state %d, want Opened", c.state)
	}
	if len(w.frames) != before {
		t.Fatalf("%d packets written, want none", len(w.frames)-before)
	}
}

// TestClientCreditsEchoReplyDuringIPCPRenegotiation answers the only
// Echo-Request the failure count allows while IPCP renegotiates.
//
// VALIDATES: an Echo-Reply proves the peer alive in every part of LCP Opened.
// PREVENTS: a session dropped although every Echo-Request was answered.
func TestClientCreditsEchoReplyDuringIPCPRenegotiation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var v6 []pppkernel.NPMode
		w, s, done := ipcpIndependence(t, true, &v6)
		s.cfg.keepaliveFailures = 1
		stop := make(chan struct{})
		defer close(stop)
		go keepaliveLoop(s, done, stop, slogutil.DiscardLogger())
		synctest.Wait()
		// sleep(timer): the first echo deadline.
		time.Sleep(testKeepaliveInterval)
		echo := w.take(t, ppp.ProtoLCP, ppp.LCPEchoRequest)
		w.send(ppp.ProtoIPCP, ppp.LCPTerminateAck, 1, nil)
		w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest)
		w.send(ppp.ProtoLCP, ppp.LCPEchoReply, echo[3], magicData(0))
		// A rejected IPCP ends the renegotiation and leaves IPv6 up.
		w.send(ppp.ProtoLCP, ppp.LCPProtocolReject, 105, []byte{0x80, 0x21})
		w.quiet(t)
		// sleep(timer): the deadline that judges the first Echo-Request.
		time.Sleep(testKeepaliveInterval)
		w.take(t, ppp.ProtoLCP, ppp.LCPEchoRequest)
		if workerEnded(done) {
			t.Fatal("the session ended although its Echo-Request was answered")
		}
	})
}

// TestClientAcknowledgesTerminateWhenIPv6CannotStop fails the IPv6 discard
// while IPCP renegotiates and the peer terminates LCP.
//
// VALIDATES: RFC 1661 Section 5.5: the Terminate-Ack is sent all the same.
// PREVENTS: a peer left retransmitting its Terminate-Request.
func TestClientAcknowledgesTerminateWhenIPv6CannotStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var v6 []pppkernel.NPMode
		w, s, done := ipcpIndependence(t, true, &v6)
		s.setIPv6Mode = func(pppkernel.NPMode) error { return io.ErrClosedPipe }
		stop := make(chan struct{})
		defer close(stop)
		go keepaliveLoop(s, done, stop, slogutil.DiscardLogger())
		synctest.Wait()
		w.send(ppp.ProtoIPCP, ppp.LCPTerminateAck, 1, nil)
		w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest)
		w.send(ppp.ProtoLCP, ppp.LCPTerminateRequest, 106, nil)
		if ack := w.take(t, ppp.ProtoLCP, ppp.LCPTerminateAck); ack[3] != 106 {
			t.Fatalf("Terminate-Ack Identifier %d, want 106", ack[3])
		}
		if !workerEnded(done) {
			t.Fatal("the session went on with IPv6 that cannot be stopped")
		}
	})
}

// TestClientWithdrawsBeforeTheWaitInAnLCPRestart terminates LCP in each phase
// of an LCP restart.
//
// VALIDATES: RFC 1661 Section 3.7: the IPv4 addresses, the DNS servers and the
// IPv6 link-local address are withdrawn when the Terminate-Ack is sent, and the
// client still waits one Restart time.
// PREVENTS: addresses, a default route and DNS servers of a closed link left
// on the host for the whole wait.
func TestClientWithdrawsBeforeTheWaitInAnLCPRestart(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reach func(t *testing.T, w *connectedExchange, magic uint32)
	}{
		{"lcp", func(t *testing.T, w *connectedExchange, _ uint32) {
			w.send(ppp.ProtoLCP, ppp.LCPConfigureRequest, 91, exchangePeerOptions(0))
			w.take(t, ppp.ProtoLCP, ppp.LCPConfigureRequest)
			w.take(t, ppp.ProtoLCP, ppp.LCPConfigureAck)
		}},
		{"authentication", func(t *testing.T, w *connectedExchange, magic uint32) {
			w.openLCP(t, ppp.ProtoCHAP, magic)
		}},
		{"ipcp", func(t *testing.T, w *connectedExchange, magic uint32) {
			w.openLCP(t, 0, magic)
			w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var v6 []pppkernel.NPMode
				w, s, done := ipcpIndependence(t, true, &v6)
				s.current.primaryDNS = s.current.peerIP
				s.current.secondaryDNS = s.current.peerIP
				stop := make(chan struct{})
				defer close(stop)
				go keepaliveLoop(s, done, stop, slogutil.DiscardLogger())
				synctest.Wait()
				tc.reach(t, w, s.current.magic)
				if tc.name == "ipcp" {
					// IPv6CP starts beside IPCP.
					w.take(t, ppp.ProtoIPv6CP, ppp.LCPConfigureRequest)
				}
				w.send(ppp.ProtoLCP, ppp.LCPTerminateRequest, 107, nil)
				w.take(t, ppp.ProtoLCP, ppp.LCPTerminateAck)
				down := pendingResult(t, s)
				// The interface installs the default route from the peer address.
				if down.LocalIP.IsValid() || down.PeerIP.IsValid() {
					t.Fatalf("IPv4 %v/%v still published during the wait", down.LocalIP, down.PeerIP)
				}
				if down.PrimaryDNS.IsValid() || down.SecondaryDNS.IsValid() {
					t.Fatalf("DNS servers %v and %v still published during the wait", down.PrimaryDNS, down.SecondaryDNS)
				}
				if down.LinkLocal.IsValid() {
					t.Fatalf("IPv6 link-local %v still published during the wait", down.LinkLocal)
				}
				if workerEnded(done) {
					t.Fatal("the client did not wait after its Terminate-Ack")
				}
				// sleep(timer): the Restart time.
				time.Sleep(lcpRestartInterval)
				synctest.Wait()
				if !workerEnded(done) {
					t.Fatal("the client did not disconnect after the Restart time")
				}
			})
		})
	}
}

// TestKeepaliveGivesEachRequestAFullInterval leaves N Echo-Requests
// unanswered, for a failure count of N.
//
// VALIDATES: N requests, one per interval, and the end exactly one interval
// after the last, with no further request.
// PREVENTS: a failure count of 1 ending every session at its first request.
func TestKeepaliveGivesEachRequestAFullInterval(t *testing.T) {
	for _, tc := range []struct {
		name     string
		failures int
	}{{"one", 1}, {"three", 3}} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newConnectedExchange()
				s, _ := w.session(t)
				s.cfg.keepaliveFailures = tc.failures
				done, stop := make(chan struct{}), make(chan struct{})
				defer close(stop)
				go keepaliveLoop(s, done, stop, slogutil.DiscardLogger())
				synctest.Wait()
				// sleep(timer): one answered request first, which counts for nothing.
				time.Sleep(testKeepaliveInterval)
				echo := w.take(t, ppp.ProtoLCP, ppp.LCPEchoRequest)
				w.send(ppp.ProtoLCP, ppp.LCPEchoReply, echo[3], magicData(0))
				for range tc.failures {
					// sleep(timer): the next echo deadline.
					time.Sleep(testKeepaliveInterval)
					w.take(t, ppp.ProtoLCP, ppp.LCPEchoRequest)
				}
				// sleep(timer): one nanosecond short of the last full interval.
				time.Sleep(testKeepaliveInterval - time.Nanosecond)
				w.quiet(t)
				if workerEnded(done) {
					t.Fatal("the session ended before the last Echo-Request had a full interval")
				}
				// sleep(timer): the end of that interval.
				time.Sleep(time.Nanosecond)
				w.quiet(t)
				if !workerEnded(done) {
					t.Fatalf("the session stayed up after %d unanswered Echo-Requests", tc.failures)
				}
			})
		})
	}
}
