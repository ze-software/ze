// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- the MTU of a dialed PPPoE interface
// Related: phases.go -- negotiatePhases, which takes the size from LCP
// Related: connected_exchange_test.go -- the peer's side of LCP and IPCP
// Related: ../rfc1332_mtu_integration_linux_test.go -- the packets Linux sends at a given MTU
//
// VALIDATES: the MTU the PPPoE client asks the kernel for, from the LCP
// Configure-Request of the access concentrator to the client's MTU write.
// PREVENTS: an RFC 1332 Section 2.1 claim that rests on the PPP driver of the
// servers, which the client does not use.

package pppoeclient

import (
	"bytes"
	"io"
	"log/slog"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
)

// TestRFC1332ClientAsksForTheLargestPPPoEMTU dials a server whose LCP
// Configure-Request holds no MRU option, which means 1500 octets.
//
// RFC 2516 Section 7: "the PPP MTU MUST NOT be greater than 1492."
//
// RFC requirement: RFC1332-2.1-3 positive -- with a client MTU of 1492, the default, and a server that sends no MRU option, the one MTU the PPPoE client asks the kernel for is 1492, the largest PPPoE allows. This test sends no packet: TestRFC1332DefaultMRUCarries1500Whole reads packets, on an L2TP session
func TestRFC1332ClientAsksForTheLargestPPPoEMTU(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		options := exchangePeerOptions(0)[4:] // The Magic-Number alone.
		if asked := mtuAskedFor(t, options); !slices.Equal(asked, []int{1492}) {
			t.Fatalf("the client asked for MTU %v, want 1492 once", asked)
		}
	})
}

// TestRFC1332ClientAsksForNoMoreThanTheServersMRU dials a server whose LCP
// Configure-Request holds an MRU of 1400.
//
// RFC requirement: RFC1332-2.1-3 negative -- with a client MTU of 1492, the default, and a server that sends an MRU of 1400, the one MTU the PPPoE client asks the kernel for is 1400, not the 1492 PPPoE allows. This test sends no packet: TestRFC1332NothingAboveNegotiatedMRUIsSent reads packets, on an L2TP session
func TestRFC1332ClientAsksForNoMoreThanTheServersMRU(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		if asked := mtuAskedFor(t, exchangePeerOptions(0)); !slices.Equal(asked, []int{1400}) {
			t.Fatalf("the client asked for MTU %v, want 1400 once", asked)
		}
	})
}

// mtuAskedFor runs the interface's PPPoE client against a server whose LCP
// Configure-Request holds options, until the session is up, and returns each
// MTU the client asked for. The caller MUST be inside a synctest bubble.
func mtuAskedFor(t *testing.T, options []byte) []int {
	t.Helper()
	w := newConnectedExchange()
	s, _ := w.session(t)
	w.unit = w.frames // Before the session is up, IPCP arrives on the channel too.
	backend := &changeConsumerBackend{release: make(chan struct{})}
	close(backend.release)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	client := iface.NewPPPoEClient(iface.PPPoEClientConfig{Name: "wan", MTU: sessionMTUMax, Timing: testDialTiming},
		&negotiatingDialer{exchange: w, session: s, writer: consumerNativeWriter{backend}}, logger)
	client.Start()
	defer func() {
		if err := client.Stop(); err != nil {
			t.Error(err)
		}
	}()

	request := w.take(t, ppp.ProtoLCP, ppp.LCPConfigureRequest)
	w.send(ppp.ProtoLCP, ppp.LCPConfigureRequest, 91, options)
	ack := w.take(t, ppp.ProtoLCP, ppp.LCPConfigureAck)
	if !bytes.Equal(ack, exchangeFrame(ppp.ProtoLCP, ppp.LCPConfigureAck, 91, options)) {
		t.Fatalf("the client acknowledged %x, want the options %x", ack, options)
	}
	w.send(ppp.ProtoLCP, ppp.LCPConfigureAck, request[3], request[6:])
	w.openIPCP(t, 0, 0)
	synctest.Wait()
	return slices.Clone(backend.mtus)
}

// negotiatingDialer stands for Dialer without discovery and /dev/ppp: the
// negotiation and its result are the client's own, and the session carries
// that result as Dialer.Dial does.
type negotiatingDialer struct {
	exchange *connectedExchange
	session  *connectedSession
	writer   iface.NativePPPWriter
}

func (d *negotiatingDialer) Dial(_ iface.PPPoEClientConfig, stop <-chan struct{}, logger *slog.Logger) (iface.PPPoESession, error) { //nolint:gocritic // the interface PPPoEDialer fixes the signature
	var ipcp, lcp, pap, reject uint8
	state, err := negotiatePhases(d.exchange, d.session.reader, d.session.cfg, 0, nil, &ipcp, stop, logger, &lcp, &pap, &reject, nil)
	if err != nil {
		return iface.PPPoESession{}, err
	}
	result := connectedResult(state, d.session.reader, reject, ipcp, lcp, pap)
	return iface.PPPoESession{
		UnitNum: 7, SessionID: 42, LocalIP: result.localIP, PeerIP: result.peerIP, NegMTU: result.negMTU,
		NativeWriter: d.writer, Done: make(chan struct{}), Cleanup: func() error { return nil },
	}, nil
}
