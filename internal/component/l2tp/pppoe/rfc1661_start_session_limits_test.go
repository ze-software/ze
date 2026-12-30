// Design: docs/guide/pppoe.md -- LCP limits an operator configures reach the live PPP session
// RFC: standards/rfc/short/rfc1661.md -- Section 4.6, Max-Terminate and Max-Failure
// Related: rfc1661_lcp_timing_linux_test.go -- the Restart timer and Max-Configure over the same copy
// Related: current_core_fixture_test.go -- the wire the real PPP driver runs over

package pppoe

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane"
)

// lcpLimitsRestartTimer is the Restart timer of admitConfiguredLCP's server.
const lcpLimitsRestartTimer = 700 * time.Millisecond

// lcpLimitsConfig gives each LCP limit its own value, none of them a default,
// so a constant or a swapped limit changes what the peer observes.
const lcpLimitsConfig = "set pppoe interface eth0\n" +
	"set pppoe lcp restart-timer 700\n" +
	"set pppoe lcp max-terminate 3\n" +
	"set pppoe lcp max-configure 7\n" +
	"set pppoe lcp max-failure 2\n"

// admitConfiguredLCP admits one subscriber through the production PADR handler
// of a server that holds p, and returns the peer's end of its PPP session. The
// StartSession the real Driver receives is the one handlePADR built. The
// caller MUST run it inside a synctest bubble.
func admitConfiguredLCP(t *testing.T, p *Parameters) *fixtureCurrentPPP {
	t.Helper()
	driver := ppp.NewProductionDriver(slog.Default())
	if err := driver.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Stop)
	old := fixtureOpened(t, "configured-lcp")
	wire := &fixtureCurrentWire{old: old, input: make(chan []byte, 32), output: make(chan []byte, 32), done: make(chan struct{})}
	var discovery [][]byte
	server := newRecordingServer(&discovery, nil, 8)
	server.pppDriver = driver
	server.openSession = func(context.Context, dataplane.Request) (dataplane.OpenedSession, error) {
		return dataplane.NewOpenedSession(wire, wire, fixtureCurrentTransport{old})
	}
	applyInterfaceConfig(server, &p.Interfaces[0], p)
	server.handlePADR(padrFrom(server, [EthALen]byte{2, 0, 0, 0, 0, 0x46}, "", nil, nil))
	return &fixtureCurrentPPP{driver: driver, wire: wire, packets: make(map[uint16][]ppp.LCPPacket)}
}

// TestRFC1661PPPoEServerSessionUsesConfiguredMaxTerminate refuses the server's
// authentication option, which closes the link, and then stays silent.
// METHOD: the peer counts Terminate-Requests on the wire until the Driver
// reports the session down.
// MUTATION: build StartSession with a constant Max-Terminate of two.
//
// RFC requirement: RFC1661-4.6-2 positive -- a PPPoE server configured with "max-terminate 3" sends a silent subscriber exactly three Terminate-Requests, one Restart timer apart, before the session goes down.
func TestRFC1661PPPoEServerSessionUsesConfiguredMaxTerminate(t *testing.T) {
	p := extractFromConfigText(t, lcpLimitsConfig)
	synctest.Test(t, func(t *testing.T) {
		peer := admitConfiguredLCP(t, &p)
		request := peer.read(t, ppp.ProtoLCP, ppp.LCPConfigureRequest)
		options, err := ppp.ParseLCPOptions(request.Data)
		if err != nil {
			t.Fatal(err)
		}
		var auth []byte
		for _, option := range options {
			if option.Type == ppp.LCPOptAuthProto {
				auth = append([]byte{option.Type, byte(len(option.Data) + 2)}, option.Data...)
			}
		}
		if auth == nil {
			t.Fatal("the server asked for no authentication, so refusing it cannot close the link")
		}
		peer.send(t, ppp.ProtoLCP, ppp.LCPConfigureReject, request.Identifier, auth)

		peer.read(t, ppp.ProtoLCP, ppp.LCPTerminateRequest)
		sent := 1
		for previous := time.Now(); ; {
			select {
			case frame := <-peer.wire.output:
				if code := lcpPacket(t, frame).Code; code != ppp.LCPTerminateRequest {
					t.Fatalf("LCP code %d while the link closes, want Terminate-Request", code)
				}
				sent++
				if gap := time.Since(previous); gap != lcpLimitsRestartTimer {
					t.Fatalf("Terminate-Request %d came after %s, want %s", sent, gap, lcpLimitsRestartTimer)
				}
				previous = time.Now()
				continue
			case event := <-peer.driver.EventsOut():
				if _, down := event.(ppp.EventSessionDown); !down {
					continue
				}
			case <-time.After(time.Minute):
				t.Fatalf("the session is still up after %d Terminate-Requests", sent)
			}
			break
		}
		if sent != 3 {
			t.Fatalf("Terminate-Requests = %d, want the configured 3", sent)
		}
	})
}

// TestRFC1661PPPoEServerSessionUsesConfiguredMaxFailure repeats an MRU above
// the PPPoE limit, which the server answers with a Configure-Nak.
// METHOD: the peer reads each reply on the wire by its Identifier.
// MUTATION: build StartSession with a constant Max-Failure of five.
//
// RFC requirement: RFC1661-4.6-4 positive -- a PPPoE server configured with "max-failure 2" answers a repeated unacceptable MRU with exactly two Configure-Naks and then a Configure-Reject of the subscriber's own option.
func TestRFC1661PPPoEServerSessionUsesConfiguredMaxFailure(t *testing.T) {
	p := extractFromConfigText(t, lcpLimitsConfig)
	synctest.Test(t, func(t *testing.T) {
		peer := admitConfiguredLCP(t, &p)
		peer.read(t, ppp.ProtoLCP, ppp.LCPConfigureRequest)
		bad := []byte{ppp.LCPOptMRU, 4, 0x07, 0xd0}
		for index, want := range []uint8{ppp.LCPConfigureNak, ppp.LCPConfigureNak, ppp.LCPConfigureReject} {
			id := uint8(40 + index)
			peer.send(t, ppp.ProtoLCP, ppp.LCPConfigureRequest, id, bad)
			// The bubble's clock stands still while the Driver runs, so no
			// retransmission can come between a request and its reply.
			reply := lcpPacket(t, <-peer.wire.output)
			if reply.Identifier != id {
				t.Fatalf("reply %d Identifier = %d, want %d", index+1, reply.Identifier, id)
			}
			if reply.Code != want {
				t.Fatalf("reply %d code = %d, want %d with max-failure 2", index+1, reply.Code, want)
			}
			if want == ppp.LCPConfigureReject && !bytes.Equal(reply.Data, bad) {
				t.Fatalf("Reject options = %x, want the subscriber's own MRU %x", reply.Data, bad)
			}
		}
	})
}

// lcpPacket parses one frame the server put on the wire as LCP.
func lcpPacket(t *testing.T, frame []byte) ppp.LCPPacket {
	t.Helper()
	proto, payload, _, err := ppp.ParseFrame(frame)
	if err != nil {
		t.Fatal(err)
	}
	if proto != ppp.ProtoLCP {
		t.Fatalf("protocol = %#x, want LCP", proto)
	}
	packet, err := ppp.ParseLCPPacket(payload)
	if err != nil {
		t.Fatal(err)
	}
	return packet
}
