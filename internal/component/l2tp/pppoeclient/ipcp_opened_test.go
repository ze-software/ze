// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- IPCP requests that do not parse
// Related: ipcp_independent.go -- handleIPCP
// Related: connected_exchange_test.go -- the scripted peer

package pppoeclient

import (
	"testing"
	"testing/synctest"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	pppkernel "github.com/ze-software/ze/internal/component/l2tp/ppp/kernel"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// TestClientDiscardsMalformedIPCPRequest sends an IPCP Configure-Request whose
// options do not parse, then one that is correct.
//
// VALIDATES: RFC 1661 Section 6: the malformed request draws no packet and
// moves no state. An Opened IPCP keeps IPv4 passing, and a Stopped one stays
// Stopped. The correct request is then answered as usual.
// PREVENTS: one corrupt packet taking IPv4 down, or starting IPCP again.
func TestClientDiscardsMalformedIPCPRequest(t *testing.T) {
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{name: "no-length", data: []byte{3}},
		{name: "length-below-header", data: []byte{3, 1}},
		{name: "past-the-end", data: []byte{3, 6, 198, 51}},
		{name: "second-option-past-the-end", data: []byte{3, 6, 198, 51, 100, 1, 129, 6, 0}},
		{name: "address-of-three-octets", data: []byte{3, 5, 198, 51, 100}},
	} {
		for _, stopped := range []bool{false, true} {
			name := tc.name + "-opened"
			if stopped {
				name = tc.name + "-stopped"
			}
			t.Run(name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					w := newConnectedExchange()
					s, _ := w.session(t)
					done, stop := make(chan struct{}), make(chan struct{})
					defer close(stop)
					go keepaliveLoop(s, done, stop, slogutil.DiscardLogger())
					synctest.Wait()
					if stopped {
						w.send(ppp.ProtoIPCP, ppp.LCPTerminateRequest, 110, nil)
						w.take(t, ppp.ProtoIPCP, ppp.LCPTerminateAck)
					}
					before := len(w.modes)
					w.send(ppp.ProtoIPCP, ppp.LCPConfigureRequest, 111, tc.data)
					w.quiet(t)
					if workerEnded(done) {
						t.Fatal("a malformed IPCP request ended the session")
					}
					if len(w.modes) != before {
						t.Fatalf("IPv4 modes %v, want no change after the first %d", w.modes, before)
					}
					w.send(ppp.ProtoIPCP, ppp.LCPConfigureRequest, 112, []byte{3, 6, 198, 51, 100, 1})
					w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest)
					if ack := w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureAck); ack[3] != 112 {
						t.Fatalf("Configure-Ack Identifier %d, want 112", ack[3])
					}
					if w.modes[len(w.modes)-1] != pppkernel.NPModeDrop {
						t.Fatalf("IPv4 modes %v, want IPv4 discarded while IPCP negotiates", w.modes)
					}
				})
			})
		}
	}
}
