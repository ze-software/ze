// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- an Echo-Reply not read before the last deadline
// Related: network_phase.go -- keepaliveLoop
// Related: receive.go -- frameReader.holdsFrame

package pppoeclient

import (
	"encoding/binary"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	pppkernel "github.com/ze-software/ze/internal/component/l2tp/ppp/kernel"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// TestKeepaliveReadsWhatWaitedForTheInterface lets the last deadline pass while
// the session waits for the interface to apply a renegotiated address. Nothing
// is read during that wait.
//
// VALIDATES: an Echo-Reply that waited is read before the count is judged, and
// a peer that sent none still ends the session one interval later.
// PREVENTS: a live session dropped because the interface was slow.
func TestKeepaliveReadsWhatWaitedForTheInterface(t *testing.T) {
	for _, answered := range []bool{true, false} {
		name := "silent"
		if answered {
			name = "answered"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newConnectedExchange()
				s, initial := w.session(t)
				s.cfg.keepaliveFailures = 1
				done, stop := make(chan struct{}), make(chan struct{})
				defer close(stop)
				go keepaliveLoop(s, done, stop, slogutil.DiscardLogger())
				synctest.Wait()
				// sleep(timer): the first echo deadline.
				time.Sleep(testKeepaliveInterval)
				echo := w.take(t, ppp.ProtoLCP, ppp.LCPEchoRequest)
				w.send(ppp.ProtoIPCP, ppp.LCPTerminateAck, 1, nil)
				w.openIPCP(t, initial.ipcpIdentifier, 0)
				if answered {
					w.send(ppp.ProtoLCP, ppp.LCPEchoReply, echo[3], magicData(0))
				}
				// sleep(timer): the deadline that judges the Echo-Request.
				time.Sleep(testKeepaliveInterval)
				applyPending(t, s)
				w.quiet(t)
				if workerEnded(done) {
					t.Fatal("the session ended before the packets that waited were read")
				}
				// sleep(timer): the interval that starts once packets are read again.
				time.Sleep(testKeepaliveInterval)
				if answered {
					w.take(t, ppp.ProtoLCP, ppp.LCPEchoRequest)
					if workerEnded(done) {
						t.Fatal("the session ended although its Echo-Request was answered")
					}
					return
				}
				w.quiet(t)
				if !workerEnded(done) {
					t.Fatal("the session stayed up with a silent peer")
				}
			})
		})
	}
}

// gatedIPv6CP holds each IPv6CP write until release closes, which keeps the
// session worker busy while a test makes other inputs ready.
type gatedIPv6CP struct {
	*connectedExchange
	release chan struct{}
}

func (g gatedIPv6CP) Write(frame []byte) (int, error) {
	if binary.BigEndian.Uint16(frame) == ppp.ProtoIPv6CP {
		<-g.release
	}
	return g.connectedExchange.Write(frame)
}

// endsWithFrameInHand makes one LCP packet of code and the last deadline ready
// together, while the worker writes an IPv6CP retransmission, and reports
// whether the session then ended. extended says the count already had its extra
// interval. A select takes either input at random, so the caller repeats it.
func endsWithFrameInHand(t *testing.T, code uint8, extended bool) bool {
	t.Helper()
	ended := false
	synctest.Test(t, func(t *testing.T) {
		var v6 []pppkernel.NPMode
		w, s, done := ipcpIndependence(t, true, &v6)
		s.cfg.keepaliveFailures = 1
		s.echoExtended = extended
		release := make(chan struct{})
		s.transport = gatedIPv6CP{connectedExchange: w, release: release}
		s.ipv6.state = ppp.LCPStateReqSent
		s.ipv6.requests = 0
		s.ipv6.restart.Reset(testKeepaliveInterval + testKeepaliveInterval/2)
		stop := make(chan struct{})
		defer close(stop)
		go keepaliveLoop(s, done, stop, slogutil.DiscardLogger())
		synctest.Wait()
		// sleep(timer): the first echo deadline.
		time.Sleep(testKeepaliveInterval)
		echo := w.take(t, ppp.ProtoLCP, ppp.LCPEchoRequest)
		// sleep(timer): the IPv6CP retransmission, which now blocks the worker.
		time.Sleep(testKeepaliveInterval / 2)
		w.send(ppp.ProtoLCP, code, echo[3], magicData(0))
		// sleep(timer): past the deadline that judges the Echo-Request.
		time.Sleep(testKeepaliveInterval)
		close(release)
		synctest.Wait()
		ended = workerEnded(done)
	})
	return ended
}

// TestKeepaliveLetsAReplyInHandWin has the Echo-Reply in hand at the last
// deadline. The case runs 16 times (endsWithFrameInHand).
//
// VALIDATES: the session goes on whichever input is taken first.
// PREVENTS: an answered Echo-Request ending the session at random.
func TestKeepaliveLetsAReplyInHandWin(t *testing.T) {
	for range 16 {
		if endsWithFrameInHand(t, ppp.LCPEchoReply, false) {
			t.Fatal("the session ended with the Echo-Reply in hand")
		}
	}
}

// TestKeepaliveExtendsACountOnce plays a peer that answers no Echo-Request and
// keeps the client busy at each deadline, with an IPCP renegotiation or with
// another frame in hand.
//
// VALIDATES: one failure count gets one extra interval, whichever of the two
// asks for it, and is judged at the end of it.
// PREVENTS: a dead peer's session held up for ever by its other packets.
func TestKeepaliveExtendsACountOnce(t *testing.T) {
	t.Run("ipcp-renegotiations", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newConnectedExchange()
			s, initial := w.session(t)
			s.cfg.keepaliveFailures = 1
			done, stop := make(chan struct{}), make(chan struct{})
			defer close(stop)
			go keepaliveLoop(s, done, stop, slogutil.DiscardLogger())
			synctest.Wait()
			// sleep(timer): the first echo deadline.
			time.Sleep(testKeepaliveInterval)
			w.take(t, ppp.ProtoLCP, ppp.LCPEchoRequest)
			identifier := initial.ipcpIdentifier
			for round := range 2 {
				w.send(ppp.ProtoIPCP, ppp.LCPTerminateAck, 1, nil)
				identifier = w.openIPCP(t, identifier, round)
				// sleep(timer): the deadline, which passes before the interface applied the result.
				time.Sleep(testKeepaliveInterval)
				applyPending(t, s)
				w.quiet(t)
				if got, want := workerEnded(done), round == 1; got != want {
					t.Fatalf("session ended = %v after %d deadlines, want %v", got, round+1, want)
				}
			}
		})
	})
	t.Run("frame-in-hand", func(t *testing.T) {
		for range 16 {
			if !endsWithFrameInHand(t, ppp.LCPDiscardRequest, true) {
				t.Fatal("a frame in hand bought the same count a second interval")
			}
		}
	})
}
