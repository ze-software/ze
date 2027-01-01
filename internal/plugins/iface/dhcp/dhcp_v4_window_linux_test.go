// Related: dhcp_v4_exchange_linux.go -- v4Window, which these tests drive through the library

package ifacedhcp

import (
	"errors"
	"net"
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"
	"github.com/insomniacslk/dhcp/dhcpv4/nclient4"

	"github.com/ze-software/ze/internal/core/clock"
)

// offeringConn answers every read with a DHCPOFFER for the last request, every
// pause, as a host on the link that wants to hold the exchange open would.
type offeringConn struct {
	net.PacketConn
	pause  time.Duration
	asked  chan []byte
	offer  []byte
	closed chan struct{}
}

func (c *offeringConn) WriteTo(b []byte, _ net.Addr) (int, error) {
	c.asked <- b
	return len(b), nil
}

func (c *offeringConn) ReadFrom(b []byte) (int, net.Addr, error) {
	if c.offer == nil {
		select {
		case request := <-c.asked:
			message, err := dhcpv4.FromBytes(request)
			if err != nil {
				return 0, nil, err
			}
			offer, err := dhcpv4.NewReplyFromRequest(message, dhcpv4.WithMessageType(dhcpv4.MessageTypeOffer))
			if err != nil {
				return 0, nil, err
			}
			c.offer = offer.ToBytes()
		case <-c.closed:
			return 0, nil, net.ErrClosed
		}
	}
	select {
	case <-time.After(c.pause):
		return copy(b, c.offer), &net.UDPAddr{IP: net.IPv4(192, 0, 2, 66), Port: 67}, nil
	case <-c.closed:
		return 0, nil, net.ErrClosed
	}
}

func (c *offeringConn) Close() error { close(c.closed); return nil }

// VALIDATES: an exchange ends at its window while messages that do not answer it
// arrive, and its result is no answer.
// PREVENTS: a host on the link stopping the renewal until the lease ends, with one
// message for each window.
func TestForeignMessagesDoNotHoldAnExchangeOpen(t *testing.T) {
	const window = 200 * time.Millisecond
	conn := &offeringConn{pause: window / 4, asked: make(chan []byte, 4), closed: make(chan struct{})}
	mac := net.HardwareAddr{2, 0, 0, 0, 0, 1}
	client, err := nclient4.NewWithConn(conn, mac, nclient4.WithRetry(1), nclient4.WithTimeout(window))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	request, err := dhcpv4.New(dhcpv4.WithHwAddr(mac), dhcpv4.WithMessageType(dhcpv4.MessageTypeRequest))
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := v4Window(t.Context(), clock.RealClock{}, window)
	defer cancel()
	ended := make(chan error, 1)
	go func() {
		_, err := client.SendAndRead(ctx, nclient4.DefaultServers, request, v4ExtendAccepts(true, nil))
		ended <- err
	}()
	select {
	case err := <-ended:
		if !errors.Is(err, errV4WindowEnded) {
			t.Fatalf("the exchange ended with %v", err)
		}
		if reply := v4ReplyFromError(err, time.Time{}); reply.outcome != v4OutcomeNoAnswer {
			t.Errorf("the outcome is %v, want no answer", reply.outcome)
		}
	case <-time.After(20 * window):
		t.Fatal("messages that answer nothing hold the exchange open")
	}
}
