// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- LCP packets received after LCP opened
// Related: lcp_opened.go -- openedLCP, the treatment every phase shares
// Related: connected_exchange_test.go -- connectedExchange, the scripted peer
//
// The tests named for a phase table run one script against the production loop
// of each phase that follows LCP Opened: authentication, IPCP and the network
// phase.

package pppoeclient

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	pppkernel "github.com/ze-software/ze/internal/component/l2tp/ppp/kernel"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// openedPeerMagic is the Magic-Number exchangePeerOptions negotiates.
const openedPeerMagic uint32 = 0x55667788

// openedPhase is one production loop that reads LCP packets in LCP Opened.
type openedPhase struct {
	name string
	// entry is the protocol of the Configure-Request the loop writes first,
	// zero when it writes nothing.
	entry uint16
	run   func(w *connectedExchange, s *connectedSession, stop <-chan struct{}, logger *slog.Logger)
}

func openedPhases() []openedPhase {
	return []openedPhase{
		{name: "authentication", run: func(w *connectedExchange, s *connectedSession, stop <-chan struct{}, logger *slog.Logger) {
			var buf [ppp.MaxFrameBufLen]byte
			lcp := lcpResult{authProto: ppp.ProtoCHAP, peerMRU: s.current.peerMRU, peerMagic: s.current.peerMagic, identifier: &s.lcpIdentifier}
			_ = runClientAuth(w, s.reader, buf[:], lcp, s.cfg, s.current.magic, stop, logger, new(uint8)) // The wire is the assertion.
		}},
		{name: "ipcp", entry: ppp.ProtoIPCP, run: func(w *connectedExchange, s *connectedSession, stop <-chan struct{}, logger *slog.Logger) {
			var buf [ppp.MaxFrameBufLen]byte
			_, _ = runIPCP(w, s.reader, buf[:], s.current.magic, s.current.peerMRU, nil, &s.ipcpIdentifier, stop, logger, &s.ipcpCodeRejectID,
				ipcpRun{lcpIdentifier: &s.lcpIdentifier, peerMagic: s.current.peerMagic, echoRejected: s.cfg.echoRejected,
					lcpRestartTimer: s.cfg.lcpRestartTimer}) // The wire is the assertion.
		}},
		{name: "network", run: func(_ *connectedExchange, s *connectedSession, stop <-chan struct{}, logger *slog.Logger) {
			keepaliveLoop(s, make(chan struct{}), stop, logger)
		}},
	}
}

// eachOpenedPhase runs script against every phase in its own fake-time bubble.
// prepare changes the session before the loop starts. script MAY close stop.
func eachOpenedPhase(t *testing.T, prepare func(*connectedSession), script func(t *testing.T, w *connectedExchange, s *connectedSession, stop, ended chan struct{})) {
	t.Helper()
	for _, phase := range openedPhases() {
		t.Run(phase.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newConnectedExchange()
				s, _ := w.session(t)
				prepare(s)
				stop, ended := make(chan struct{}), make(chan struct{})
				defer func() {
					select {
					case <-stop:
					default:
						close(stop)
					}
					<-ended
				}()
				go func() {
					defer close(ended)
					phase.run(w, s, stop, slogutil.DiscardLogger())
				}()
				if phase.entry != 0 {
					w.take(t, phase.entry, ppp.LCPConfigureRequest)
				}
				w.quiet(t)
				script(t, w, s, stop, ended)
			})
		})
	}
}

// magicData is the Data of an Echo packet: magic, then extra.
func magicData(magic uint32, extra ...byte) []byte {
	return append(binary.BigEndian.AppendUint32(nil, magic), extra...)
}

// TestClientCodeRejectsUnknownLCPCode sends LCP packets whose Code RFC 1661
// does not define, longer than the peer's MRU, and then one packet of each
// defined Code that no phase answers.
//
// VALIDATES: RFC 1661 Section 5.6 in every phase after LCP opened: one
// Code-Reject per packet, a new Identifier each time from the session's LCP
// sequence, and a Rejected-Packet cut to the peer's MRU.
// PREVENTS: the silence that left a peer retransmitting an RFC 1570
// Identification packet.
func TestClientCodeRejectsUnknownLCPCode(t *testing.T) {
	const peerMRU = 100
	prepare := func(s *connectedSession) {
		s.current.peerMRU = peerMRU
		s.lcpIdentifier = 30
	}
	eachOpenedPhase(t, prepare, func(t *testing.T, w *connectedExchange, _ *connectedSession, _, ended chan struct{}) {
		data := bytes.Repeat([]byte{0xab}, 200)
		for i, code := range []uint8{0, 12, 13, 255} {
			w.send(ppp.ProtoLCP, code, 50, data)
			reject := w.take(t, ppp.ProtoLCP, ppp.LCPCodeReject)
			if want := uint8(31 + i); reject[3] != want {
				t.Fatalf("Code %d: Code-Reject Identifier %d, want %d", code, reject[3], want)
			}
			if got := len(reject) - ppp.ProtoFieldLen; got != peerMRU {
				t.Fatalf("Code %d: Code-Reject is %d octets, want the peer's MRU %d", code, got, peerMRU)
			}
			rejected := exchangeFrame(ppp.ProtoLCP, code, 50, data)[ppp.ProtoFieldLen:]
			if !bytes.Equal(reject[6:], rejected[:peerMRU-4]) {
				t.Fatalf("Code %d: Rejected-Packet % x", code, reject[6:])
			}
		}
		w.send(ppp.ProtoLCP, ppp.LCPTerminateAck, 51, nil)
		w.send(ppp.ProtoLCP, ppp.LCPCodeReject, 52, []byte{ppp.LCPDiscardRequest, 1, 0, 4})
		w.send(ppp.ProtoLCP, ppp.LCPEchoReply, 53, magicData(0))
		w.send(ppp.ProtoLCP, ppp.LCPDiscardRequest, 54, magicData(0))
		w.quiet(t)
		if workerEnded(ended) {
			t.Fatal("an LCP packet that needs no action ended the session")
		}
	})
}

// TestClientCodeRejectsUnknownLCPCodeWhileNegotiating sends the unknown Code
// between this client's Configure-Request and the peer's Configure-Ack.
//
// VALIDATES: RFC 1661 Section 5.6 before LCP opens, and that the Code-Reject
// leaves the outstanding Configure-Request answerable.
// PREVENTS: the Code-Reject advancing the Identifier the Configure-Ack is
// matched with, which would stop LCP from opening.
func TestClientCodeRejectsUnknownLCPCodeWhileNegotiating(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newConnectedExchange()
		s, _ := w.session(t)
		stop, ended := make(chan struct{}), make(chan struct{})
		defer close(stop)
		var result lcpResult
		var negotiateErr error
		go func() {
			defer close(ended)
			var buf [ppp.MaxFrameBufLen]byte
			result, negotiateErr = negotiateLCP(w, s.reader, buf[:], s.cfg, clientMagic, nil, stop, slogutil.DiscardLogger(), &s.lcpIdentifier)
		}()
		request := w.take(t, ppp.ProtoLCP, ppp.LCPConfigureRequest)
		w.send(ppp.ProtoLCP, 12, 50, magicData(0))
		reject := w.take(t, ppp.ProtoLCP, ppp.LCPCodeReject)
		if reject[3] == request[3] {
			t.Fatalf("Code-Reject reused the Identifier %d of the Configure-Request", reject[3])
		}
		if !bytes.Equal(reject[6:], exchangeFrame(ppp.ProtoLCP, 12, 50, magicData(0))[ppp.ProtoFieldLen:]) {
			t.Fatalf("Rejected-Packet % x", reject[6:])
		}
		w.send(ppp.ProtoLCP, ppp.LCPConfigureRequest, 91, exchangePeerOptions(0))
		w.take(t, ppp.ProtoLCP, ppp.LCPConfigureAck)
		w.send(ppp.ProtoLCP, ppp.LCPConfigureAck, request[3], request[6:])
		if !workerEnded(ended) {
			t.Fatal("LCP did not open on the Configure-Ack of the outstanding request")
		}
		if negotiateErr != nil {
			t.Fatalf("negotiateLCP: %v", negotiateErr)
		}
		if result.peerMagic != openedPeerMagic {
			t.Fatalf("peer Magic-Number %08x, want %08x", result.peerMagic, openedPeerMagic)
		}
	})
}

// TestClientEchoReplyFitsThePeersMRU answers an Echo-Request longer than the
// peer's own MRU.
//
// VALIDATES: RFC 1661 Section 5: the Echo-Reply is exactly the peer's MRU, and
// keeps the local Magic-Number and the first octets of the request's Data.
// PREVENTS: an Echo-Reply the peer discards as too long.
func TestClientEchoReplyFitsThePeersMRU(t *testing.T) {
	const peerMRU = 100
	prepare := func(s *connectedSession) {
		s.current.peerMRU = peerMRU
		s.current.peerMagic = openedPeerMagic
	}
	eachOpenedPhase(t, prepare, func(t *testing.T, w *connectedExchange, s *connectedSession, _, _ chan struct{}) {
		filler := bytes.Repeat([]byte{0xcd}, 200)
		w.send(ppp.ProtoLCP, ppp.LCPEchoRequest, 60, magicData(openedPeerMagic, filler...))
		reply := w.take(t, ppp.ProtoLCP, ppp.LCPEchoReply)
		if got := len(reply) - ppp.ProtoFieldLen; got != peerMRU {
			t.Fatalf("Echo-Reply is %d octets, want the peer's MRU %d", got, peerMRU)
		}
		if !bytes.Equal(reply[6:], magicData(s.current.magic, filler[:peerMRU-8]...)) {
			t.Fatalf("Echo-Reply Data % x", reply[6:])
		}
	})
}

// TestClientChecksEchoMagicNumber sends Echo-Requests with a Magic-Number that
// is not the peer's, then one with the right number.
//
// VALIDATES: RFC 1661 Section 6.4 for an Echo-Request in every phase, for a
// peer that negotiated a Magic-Number and for one that did not.
// PREVENTS: answering this client's own Echo-Request on a looped link.
func TestClientChecksEchoMagicNumber(t *testing.T) {
	for _, tc := range []struct {
		name    string
		peer    uint32
		foreign []uint32
	}{
		{name: "negotiated", peer: openedPeerMagic, foreign: []uint32{0, 1, 0x12345678}},
		{name: "none", peer: 0, foreign: []uint32{1, openedPeerMagic, 0x12345678}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prepare := func(s *connectedSession) { s.current.peerMagic = tc.peer }
			eachOpenedPhase(t, prepare, func(t *testing.T, w *connectedExchange, _ *connectedSession, _, _ chan struct{}) {
				for _, magic := range tc.foreign {
					w.send(ppp.ProtoLCP, ppp.LCPEchoRequest, 61, magicData(magic))
				}
				w.send(ppp.ProtoLCP, ppp.LCPEchoRequest, 62, []byte{0, 0, 0})
				w.quiet(t)
				w.send(ppp.ProtoLCP, ppp.LCPEchoRequest, 63, magicData(tc.peer))
				if reply := w.take(t, ppp.ProtoLCP, ppp.LCPEchoReply); reply[3] != 63 {
					t.Fatalf("Echo-Reply Identifier %d, want 63", reply[3])
				}
			})
		})
	}
}

// TestClientLoopedLinkEndsTheSession returns every Echo-Request to the client,
// first as it was sent and then as an Echo-Reply with the same Magic-Number.
//
// VALIDATES: RFC 1661 Section 6.4: an Echo-Reply that carries the local
// Magic-Number does not clear the failure count, and one that carries the
// peer's does.
// PREVENTS: a looped link that answers itself staying up for ever.
func TestClientLoopedLinkEndsTheSession(t *testing.T) {
	for _, looped := range []bool{true, false} {
		name := "answered"
		if looped {
			name = "looped"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newConnectedExchange()
				s, initial := w.session(t)
				s.current.peerMagic = openedPeerMagic
				done, stop := make(chan struct{}), make(chan struct{})
				defer close(stop)
				go keepaliveLoop(s, done, stop, slogutil.DiscardLogger())
				synctest.Wait()
				for tick := range testKeepaliveFailures {
					// sleep(timer): reach the next echo deadline in fake time.
					time.Sleep(testKeepaliveInterval)
					echo := w.take(t, ppp.ProtoLCP, ppp.LCPEchoRequest)
					if tick == testKeepaliveFailures-1 {
						break
					}
					if looped {
						w.send(ppp.ProtoLCP, ppp.LCPEchoRequest, echo[3], echo[6:])
						w.send(ppp.ProtoLCP, ppp.LCPEchoReply, echo[3], magicData(initial.magic))
						w.quiet(t)
					} else {
						w.send(ppp.ProtoLCP, ppp.LCPEchoReply, echo[3], magicData(openedPeerMagic))
					}
				}
				if workerEnded(done) {
					t.Fatal("the session ended before the last Echo-Request had a full interval")
				}
				// sleep(timer): the interval in which the last request can be answered.
				time.Sleep(testKeepaliveInterval)
				synctest.Wait()
				if got := workerEnded(done); got != looped {
					t.Fatalf("session ended = %v one interval after %d Echo-Requests, want %v", got, testKeepaliveFailures, looped)
				}
			})
		})
	}
}

// TestClientKeepsThePeersMagicAcrossRestart restarts LCP with a peer that
// first negotiated no Magic-Number and now negotiates one.
//
// VALIDATES: RFC 1661 Section 6.4 against the number of the current LCP epoch.
// PREVENTS: a restart that loses the peer's number, after which every good
// Echo-Reply is dropped and the session times out.
func TestClientKeepsThePeersMagicAcrossRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newConnectedExchange()
		s, initial := w.session(t)
		done, stop := make(chan struct{}), make(chan struct{})
		defer close(stop)
		go keepaliveLoop(s, done, stop, slogutil.DiscardLogger())
		synctest.Wait()
		w.openLCP(t, 0, initial.magic)
		w.openIPCP(t, initial.ipcpIdentifier, 0)
		applyPending(t, s)
		w.send(ppp.ProtoLCP, ppp.LCPEchoRequest, 64, magicData(0))
		w.quiet(t)
		w.send(ppp.ProtoLCP, ppp.LCPEchoRequest, 65, magicData(openedPeerMagic))
		w.take(t, ppp.ProtoLCP, ppp.LCPEchoReply)
	})
}

// TestClientWaitsOneRestartTimeAfterTerminateAck drives the peer's LCP
// Terminate-Request in each phase and watches the wire until the loop ends.
// The echo interval is far below the Restart timer, so an Echo-Request would
// fall due during the wait.
//
// VALIDATES: RFC 1661 Section 3.7: no disconnect before one Restart time, and
// none later either; a repeated Terminate-Request and an unknown Code are
// still answered, and nothing else is sent.
// PREVENTS: the client disconnecting before a lost Terminate-Ack can be asked
// for again.
func TestClientWaitsOneRestartTimeAfterTerminateAck(t *testing.T) {
	prepare := func(s *connectedSession) {
		s.cfg.lcpRestartTimer = 2 * time.Second
		s.cfg.keepaliveInterval = 100 * time.Millisecond
	}
	eachOpenedPhase(t, prepare, func(t *testing.T, w *connectedExchange, _ *connectedSession, _, ended chan struct{}) {
		w.send(ppp.ProtoLCP, ppp.LCPTerminateRequest, 70, nil)
		if ack := w.take(t, ppp.ProtoLCP, ppp.LCPTerminateAck); ack[3] != 70 {
			t.Fatalf("Terminate-Ack Identifier %d, want 70", ack[3])
		}
		// sleep(timer): half of the Restart time.
		time.Sleep(time.Second)
		w.quiet(t)
		w.send(ppp.ProtoLCP, ppp.LCPTerminateRequest, 71, nil)
		if ack := w.take(t, ppp.ProtoLCP, ppp.LCPTerminateAck); ack[3] != 71 {
			t.Fatalf("second Terminate-Ack Identifier %d, want 71", ack[3])
		}
		w.send(ppp.ProtoLCP, 12, 72, nil)
		w.take(t, ppp.ProtoLCP, ppp.LCPCodeReject)
		w.send(ppp.ProtoLCP, ppp.LCPEchoRequest, 73, magicData(0))
		w.send(ppp.ProtoLCP, ppp.LCPConfigureRequest, 74, exchangePeerOptions(0))
		w.send(ppp.ProtoIPCP, ppp.LCPConfigureRequest, 75, []byte{3, 6, 198, 51, 100, 1})
		// sleep(timer): one nanosecond short of the Restart time.
		time.Sleep(time.Second - time.Nanosecond)
		w.quiet(t)
		if workerEnded(ended) {
			t.Fatal("the client disconnected before one Restart time had passed")
		}
		// sleep(timer): the Restart time, counted from the first Terminate-Ack.
		time.Sleep(time.Nanosecond)
		w.quiet(t)
		if !workerEnded(ended) {
			t.Fatal("the client did not disconnect once the Restart time had passed")
		}
	})
}

// TestClientTerminationWaitEndsAtOnce ends the wait by each cause that makes
// it pointless. A PADT and a local stop both close the link's stop channel.
//
// VALIDATES: no time passes between the cause and the end of the loop.
// PREVENTS: a stopped client holding its session for a Restart time.
func TestClientTerminationWaitEndsAtOnce(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cause func(w *connectedExchange, stop chan struct{})
	}{
		{"stop-or-padt", func(_ *connectedExchange, stop chan struct{}) { close(stop) }},
		{"read-failure", func(w *connectedExchange, _ chan struct{}) { w.frames <- readFrame{err: io.ErrClosedPipe} }},
		{"write-failure", func(w *connectedExchange, _ chan struct{}) {
			w.writeFailure = io.ErrClosedPipe
			w.send(ppp.ProtoLCP, ppp.LCPTerminateRequest, 77, nil)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eachOpenedPhase(t, func(*connectedSession) {}, func(t *testing.T, w *connectedExchange, _ *connectedSession, stop, ended chan struct{}) {
				w.send(ppp.ProtoLCP, ppp.LCPTerminateRequest, 76, nil)
				w.take(t, ppp.ProtoLCP, ppp.LCPTerminateAck)
				if workerEnded(ended) {
					t.Fatal("the client did not wait after its Terminate-Ack")
				}
				before := time.Now()
				tc.cause(w, stop)
				synctest.Wait()
				if !workerEnded(ended) {
					t.Fatal("the client went on waiting")
				}
				if waited := time.Since(before); waited != 0 {
					t.Fatalf("the client waited %s more", waited)
				}
			})
		})
	}
}

// TestClientTerminationStopsNetworkTraffic terminates LCP while IPv4 and IPv6
// pass, and while IPCP renegotiates with IPv6 still passing.
//
// VALIDATES: RFC 1661 Section 3.7: both protocols are discarded and withdrawn
// before the Terminate-Ack, so none is carried during the wait.
// PREVENTS: the client sending network traffic on a link the peer closed.
func TestClientTerminationStopsNetworkTraffic(t *testing.T) {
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
					t.Fatalf("IPv6 modes %v, want IPv6 passing before the termination", v6)
				}
				w.send(ppp.ProtoLCP, ppp.LCPTerminateRequest, 78, nil)
				w.take(t, ppp.ProtoLCP, ppp.LCPTerminateAck)
				if w.events[0] != "drop" {
					t.Fatalf("events %v, want IPv4 discarded before the first packet", w.events)
				}
				if w.passes() != 0 {
					t.Fatalf("IPv4 modes %v, want discard only", w.modes)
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
				if workerEnded(done) {
					t.Fatal("the client did not wait after its Terminate-Ack")
				}
			})
		})
	}
}

// TestClientProtocolRejectOfIPCP rejects IPCP while it is Opened, while it
// renegotiates, as the only NCP, and before it first opened.
//
// VALIDATES: RFC 1661 Section 5.7 and RFC 7084 WLL-3: no IPCP packet follows,
// IPv4 is discarded and withdrawn, IPv6 keeps passing, and the peer's own
// Configure-Request starts IPCP again.
// PREVENTS: IPv4 passing after the peer said it does not run IPCP.
func TestClientProtocolRejectOfIPCP(t *testing.T) {
	rejectIPCP := []byte{0x80, 0x21, 1, 41, 0, 4}
	for _, renegotiating := range []bool{false, true} {
		name := "opened"
		if renegotiating {
			name = "renegotiating"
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
				w.send(ppp.ProtoLCP, ppp.LCPProtocolReject, 80, rejectIPCP)
				// sleep(timer): past the 3-second IPCP retransmission, before an echo.
				time.Sleep(5 * time.Second)
				w.quiet(t)
				if workerEnded(done) {
					t.Fatal("a rejected IPCP ended the session")
				}
				if len(w.modes) != 1 || w.modes[0] != pppkernel.NPModeDrop {
					t.Fatalf("IPv4 modes %v, want [drop]", w.modes)
				}
				if v6[len(v6)-1] != pppkernel.NPModePass {
					t.Fatalf("IPv6 modes %v, want IPv6 still passing", v6)
				}
				down := pendingResult(t, s)
				if down.LocalIP.IsValid() {
					t.Fatalf("IPv4 %v still published", down.LocalIP)
				}
				if !down.LinkLocal.IsValid() {
					t.Fatal("the IPv6 link-local address was withdrawn")
				}
				w.send(ppp.ProtoIPCP, ppp.LCPConfigureRequest, 81, []byte{3, 6, 198, 51, 100, 1})
				w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest)
				w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureAck)
			})
		})
	}

	t.Run("only-ncp", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w, s, done := ipcpIndependence(t, false, nil)
			s.noNCPIdleTimeout = 4 * time.Second
			stop := make(chan struct{})
			defer close(stop)
			go keepaliveLoop(s, done, stop, slogutil.DiscardLogger())
			synctest.Wait()
			w.send(ppp.ProtoLCP, ppp.LCPProtocolReject, 82, rejectIPCP)
			w.quiet(t)
			if workerEnded(done) {
				t.Fatal("a rejected IPCP ended LCP at once")
			}
			// sleep(timer): the no-NCP idle period.
			time.Sleep(4 * time.Second)
			w.take(t, ppp.ProtoLCP, ppp.LCPTerminateRequest)
			if !workerEnded(done) {
				t.Fatal("the session stayed up with no NCP after the idle period")
			}
		})
	})

	t.Run("before-first-open", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newConnectedExchange()
			s, _ := w.session(t)
			stop, ended := make(chan struct{}), make(chan struct{})
			defer close(stop)
			var err error
			go func() {
				defer close(ended)
				var buf [ppp.MaxFrameBufLen]byte
				_, err = negotiateIPCP(w, s.reader, buf[:], 1, 0, nil, new(uint8), stop, slogutil.DiscardLogger(), new(uint8), nil)
			}()
			w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest)
			w.send(ppp.ProtoLCP, ppp.LCPProtocolReject, 83, rejectIPCP)
			if !workerEnded(ended) {
				t.Fatal("the client went on asking for an address with a rejected protocol")
			}
			if _, ok := errors.AsType[ipcpStoppedError](err); !ok {
				t.Fatalf("negotiateIPCP: %v, want IPCP stopped", err)
			}
		})
	})
}

// TestClientStopsCodeRejectedEchoRequest Code-Rejects the keepalive, then
// restarts LCP.
//
// VALIDATES: RFC 1661 Section 4.3 (RXJ+): no further Echo-Request, before or
// after an LCP restart, and no failure counted, so the session stays up.
// PREVENTS: a working session dropped because the peer does not support Echo.
func TestClientStopsCodeRejectedEchoRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newConnectedExchange()
		s, initial := w.session(t)
		done, stop := make(chan struct{}), make(chan struct{})
		defer close(stop)
		go keepaliveLoop(s, done, stop, slogutil.DiscardLogger())
		synctest.Wait()
		// sleep(timer): the first echo deadline.
		time.Sleep(testKeepaliveInterval)
		echo := w.take(t, ppp.ProtoLCP, ppp.LCPEchoRequest)
		w.send(ppp.ProtoLCP, ppp.LCPCodeReject, 84, echo[ppp.ProtoFieldLen:])
		// sleep(timer): past the deadline that would end an unanswered session.
		time.Sleep((testKeepaliveFailures + 2) * testKeepaliveInterval)
		w.quiet(t)
		if workerEnded(done) {
			t.Fatal("the session ended for want of an Echo-Reply the peer cannot send")
		}
		w.openLCP(t, 0, initial.magic)
		w.openIPCP(t, initial.ipcpIdentifier, 0)
		applyPending(t, s)
		// sleep(timer): the same span after the restart armed the ticker again.
		time.Sleep((testKeepaliveFailures + 2) * testKeepaliveInterval)
		w.quiet(t)
		if workerEnded(done) {
			t.Fatal("the restarted session ended for want of an Echo-Reply")
		}
	})
}

// TestClientStopsCodeRejectedEchoReply Code-Rejects the client's Echo-Reply.
//
// VALIDATES: RFC 1661 Section 4.3 (RXJ+) for the Echo-Reply in every phase.
// PREVENTS: sending a packet type the peer said it does not know.
func TestClientStopsCodeRejectedEchoReply(t *testing.T) {
	eachOpenedPhase(t, func(*connectedSession) {}, func(t *testing.T, w *connectedExchange, _ *connectedSession, _, ended chan struct{}) {
		w.send(ppp.ProtoLCP, ppp.LCPEchoRequest, 85, magicData(0))
		reply := w.take(t, ppp.ProtoLCP, ppp.LCPEchoReply)
		w.send(ppp.ProtoLCP, ppp.LCPCodeReject, 86, reply[ppp.ProtoFieldLen:])
		w.send(ppp.ProtoLCP, ppp.LCPEchoRequest, 87, magicData(0))
		w.quiet(t)
		if workerEnded(ended) {
			t.Fatal("a Code-Rejected Echo-Reply ended the session")
		}
	})
}
