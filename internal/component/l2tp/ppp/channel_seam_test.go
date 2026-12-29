// Design: docs/architecture/l2tp/bng-5-pppoe.md -- transport-agnostic non-fd FrameChannel seam
// VALIDATES: AC-13, AC-16 -- PPP runs a subscriber session over a non-fd FrameChannel
// (Opened() == nil) with one frame reader and closes the channel once.
package ppp

import (
	"context"
	"io"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/rtproto"
)

type seamFrameChannel struct {
	input  chan []byte
	output chan []byte
	done   chan struct{}
	once   sync.Once
	closes atomic.Int32
}

func newSeamFrameChannel() *seamFrameChannel {
	return &seamFrameChannel{
		input:  make(chan []byte, 32),
		output: make(chan []byte, 32),
		done:   make(chan struct{}),
	}
}

func (c *seamFrameChannel) Control() io.ReadWriter { return c }
func (*seamFrameChannel) Opened() io.Reader        { return nil }
func (c *seamFrameChannel) Read(b []byte) (int, error) {
	select {
	case frame := <-c.input:
		return copy(b, frame), nil
	case <-c.done:
		return 0, io.EOF
	}
}
func (c *seamFrameChannel) Write(b []byte) (int, error) {
	select {
	case c.output <- append([]byte(nil), b...):
		return len(b), nil
	case <-c.done:
		return 0, io.ErrClosedPipe
	}
}
func (c *seamFrameChannel) InterruptRead() error {
	c.once.Do(func() { close(c.done) })
	return nil
}
func (c *seamFrameChannel) Close() error {
	c.closes.Add(1)
	return c.InterruptRead()
}
func (*seamFrameChannel) Identity() SessionIdentity {
	return SessionIdentity{InterfaceName: "pppoe_session0", NativeIndex: 100}
}
func (*seamFrameChannel) SetMTU(int) error                                            { return nil }
func (*seamFrameChannel) SetAdminUp() error                                           { return nil }
func (*seamFrameChannel) Connect() error                                              { return nil }
func (*seamFrameChannel) Disconnect() error                                           { return nil }
func (*seamFrameChannel) SetReceiveMRU(uint16) error                                  { return nil }
func (*seamFrameChannel) AddAddressP2P(netip.Prefix, netip.Prefix) error              { return nil }
func (*seamFrameChannel) RemoveAddress(netip.Prefix) error                            { return nil }
func (*seamFrameChannel) AddRoute(netip.Prefix, netip.Addr, int, rtproto.Proto) error { return nil }
func (*seamFrameChannel) RemoveRoute(netip.Prefix, netip.Addr, int, rtproto.Proto) error {
	return nil
}
func (*seamFrameChannel) Counters() (SessionCounters, error)                   { return SessionCounters{}, nil }
func (*seamFrameChannel) OpenIPv6Carrier(context.Context) (IPv6Carrier, error) { return nil, io.EOF }

// TestPPPChannelSeam verifies Driver completes LCP, auth, IPCP, SessionUp,
// and single-owner Close over a non-fd FrameChannel with Opened() == nil.
func TestPPPChannelSeam(t *testing.T) {
	ch := newSeamFrameChannel()
	driver := NewProductionDriver(discardLogger())
	go autoAcceptAuth(driver)
	go autoAcceptIP(driver)
	if err := driver.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Stop)

	attempt, err := NewSessionAttempt("pppoe-100-7", ch)
	if err != nil {
		t.Fatal(err)
	}
	lcp, err := NewLCPConfig(3*time.Second, 2, 10, 5)
	if err != nil {
		t.Fatal(err)
	}
	driver.SessionsIn() <- StartSession{
		LCP: lcp, SubscriberID: "pppoe-100-7", Attempt: attempt,
		TunnelID: 100, SessionID: 7, Frames: ch, Dataplane: ch,
		LNSMode: true, MaxMRU: 1492, AuthMethod: AuthMethodNone,
		DisableIPv6CP: true, AuthTimeout: time.Minute, IPTimeout: time.Minute,
		ProxyLCPInitialRecv: []byte{1, 4, 5, 220},
		ProxyLCPLastRecv:    []byte{1, 4, 5, 220},
		ProxyLCPLastSent:    []byte{1, 4, 5, 212},
	}

	ev, ok := waitForEventOfType[EventLCPUp](t, driver.EventsOut(), 5*time.Second)
	if !ok {
		t.Fatal("missing EventLCPUp on non-fd channel")
	}
	_ = ev

	readIPCP := func(code uint8) LCPPacket {
		for range 16 {
			select {
			case frame := <-ch.output:
				proto, payload, _, parseErr := ParseFrame(frame)
				if parseErr != nil {
					t.Fatal(parseErr)
				}
				if proto != ProtoIPCP {
					continue
				}
				pkt, pktErr := ParseLCPPacket(payload)
				if pktErr != nil {
					t.Fatal(pktErr)
				}
				if pkt.Code == code {
					return pkt
				}
			case <-time.After(5 * time.Second):
				t.Fatal("timed out waiting for IPCP packet")
			}
		}
		t.Fatal("no matching IPCP packet")
		return LCPPacket{}
	}
	sendIPCP := func(code, id uint8, data []byte) {
		var buf [128]byte
		off := WriteFrame(buf[:], 0, ProtoIPCP, nil)
		off += WriteLCPPacket(buf[:], off, code, id, data)
		ch.input <- append([]byte(nil), buf[:off]...)
	}

	req := readIPCP(LCPConfigureRequest)
	sendIPCP(LCPConfigureAck, req.Identifier, req.Data)
	peerIP := netip.MustParseAddr("10.0.0.2").As4()
	sendIPCP(LCPConfigureRequest, 0x11, append([]byte{3, 6}, peerIP[:]...))
	readIPCP(LCPConfigureAck)

	assigned, ok := waitForEventOfType[EventSessionIPAssigned](t, driver.EventsOut(), 5*time.Second)
	if !ok {
		t.Fatal("missing EventSessionIPAssigned on non-fd channel")
	}
	if assigned.Peer != netip.MustParseAddr("10.0.0.2") {
		t.Fatalf("assigned peer = %v, want 10.0.0.2", assigned.Peer)
	}

	if _, ok := waitForEventOfType[EventSessionUp](t, driver.EventsOut(), 5*time.Second); !ok {
		t.Fatal("missing EventSessionUp on non-fd channel")
	}

	attempt.Cancel()
	if _, ok := waitForEventOfType[EventSessionDown](t, driver.EventsOut(), 5*time.Second); !ok {
		t.Fatal("missing EventSessionDown after cancel")
	}
	if got := ch.closes.Load(); got != 1 {
		t.Fatalf("channel Close count = %d, want 1", got)
	}
}
