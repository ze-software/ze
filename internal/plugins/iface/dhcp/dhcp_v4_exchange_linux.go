// Design: docs/features/interfaces.md -- DHCPv4 client lifecycle
// Overview: dhcp_v4_linux.go -- DHCPv4 lease state machine
// RFC: standards/rfc/short/rfc2131.md

//go:build linux

package ifacedhcp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"
	"github.com/insomniacslk/dhcp/dhcpv4/nclient4"

	"github.com/ze-software/ze/internal/core/clock"
)

// v4Outcome is what one DHCPv4 exchange produced.
type v4Outcome uint8

const (
	v4OutcomeUnspecified v4Outcome = iota
	// v4OutcomeAck: a DHCPACK the attempt's matcher accepted.
	v4OutcomeAck
	// v4OutcomeNak: a DHCPNAK the attempt's matcher accepted.
	v4OutcomeNak
	// v4OutcomeNoAnswer: the message went out and nothing acceptable came back
	// within the listen window.
	v4OutcomeNoAnswer
	// v4OutcomeFailed: the message could not be sent (device, socket, builder,
	// or the exchange was canceled by Stop).
	v4OutcomeFailed
)

// v4Delivery is how an extending DHCPREQUEST leaves the host.
type v4Delivery uint8

const (
	v4DeliveryUnspecified v4Delivery = iota
	// v4DeliveryUnicast: RENEWING, from the leased address to the server.
	v4DeliveryUnicast
	// v4DeliveryBroadcast: REBINDING, or RENEWING when no server identifier is
	// known, to 255.255.255.255 over the raw socket.
	v4DeliveryBroadcast
)

// v4Reply is the result of one exchange.
type v4Reply struct {
	outcome v4Outcome
	// msg is the DHCPACK or DHCPNAK. It is nil for no answer and for failure.
	msg *dhcpv4.DHCPv4
	// offerServer is the server identifier of the DHCPOFFER the acquisition
	// answered. It names the leasing server when the ACK omits option 54.
	offerServer net.IP
	// sent is the instant the DHCPREQUEST that msg answers was sent, read on
	// the client's clock. Lease deadlines are measured from it.
	sent time.Time
	err  error
}

// v4Attempt is one extending DHCPREQUEST, fully decided by the lease loop:
// the message, where it goes, which answers count, and how long to listen.
type v4Attempt struct {
	device   string // kernel device, resolved for this attempt
	request  *dhcpv4.DHCPv4
	delivery v4Delivery
	source   net.IP // the leased address, the unicast source
	server   net.IP // the unicast destination
	accept   nclient4.Matcher
	window   time.Duration
}

// v4Exchanger sends DHCPv4 messages and reads the answers. The lease loop owns
// every timing decision; an exchanger performs one acquisition (DORA) or one
// transmission of one extending DHCPREQUEST per call.
type v4Exchanger interface {
	// acquire runs DISCOVER, OFFER, REQUEST and reads the ACK or NAK on device.
	acquire(ctx context.Context, device string, mods []dhcpv4.Modifier) v4Reply
	// extend sends attempt.request once and listens for attempt.window.
	extend(ctx context.Context, attempt v4Attempt) v4Reply
}

// nclient4Exchanger is the production exchanger over the vendored nclient4.
// It opens a fresh client per call on the kernel device it is given, so a
// logical name never reaches a socket.
type nclient4Exchanger struct {
	clock clock.Clock
}

var _ v4Exchanger = nclient4Exchanger{}

func (x nclient4Exchanger) acquire(ctx context.Context, device string, mods []dhcpv4.Modifier) v4Reply {
	client, err := nclient4.New(device)
	if err != nil {
		return v4Reply{outcome: v4OutcomeFailed, err: err}
	}
	defer closeV4Client(client, device)

	ctx, cancel := v4Window(ctx, x.clock, v4AcquireWindow)
	defer cancel()
	offer, err := client.DiscoverOffer(ctx, mods...)
	if err != nil {
		return v4ReplyFromError(err, time.Time{})
	}
	sent := x.clock.Now()
	lease, err := client.RequestFromOffer(ctx, offer, mods...)
	if nak, ok := errors.AsType[*nclient4.ErrNak](err); ok {
		return v4Reply{outcome: v4OutcomeNak, msg: nak.Nak, offerServer: offer.ServerIdentifier(), sent: sent}
	}
	if err != nil {
		return v4ReplyFromError(err, sent)
	}
	return v4Reply{outcome: v4OutcomeAck, msg: lease.ACK, offerServer: offer.ServerIdentifier(), sent: sent}
}

// v4AcquireWindow bounds one acquisition. The library sends each of its two
// messages three times and waits 5, 10 and 20 seconds, so an acquisition that no
// forged answer disturbs ends by itself, within 70 seconds, before this.
const v4AcquireWindow = 90 * time.Second

// errV4WindowEnded ends an exchange that no answer ended in its window.
var errV4WindowEnded = errors.New("iface dhcp v4: no answer in the time of the exchange")

// v4Window answers a context that ends window after now on clk. The library
// starts its own timeout again for each message that does not answer the request,
// and the transaction ID is in the broadcast request, so a host on the link could
// hold an exchange open until the lease ended.
func v4Window(ctx context.Context, clk clock.Clock, window time.Duration) (context.Context, context.CancelFunc) {
	listen, cancel := context.WithCancelCause(ctx)
	timer := clk.AfterFunc(window, func() { cancel(errV4WindowEnded) })
	return v4WindowContext{listen}, func() {
		timer.Stop()
		cancel(nil)
	}
}

// v4WindowContext answers the cause as its error, because the library passes
// Err on and the caller reads errV4WindowEnded from it.
type v4WindowContext struct{ context.Context }

func (c v4WindowContext) Err() error { return context.Cause(c.Context) }

func (x nclient4Exchanger) extend(ctx context.Context, attempt v4Attempt) v4Reply {
	// One transmission per call: the lease loop schedules retransmission
	// (RFC 2131 Section 4.4.5), so the library's own retry is disabled.
	opts := []nclient4.ClientOpt{nclient4.WithRetry(1), nclient4.WithTimeout(attempt.window)}
	var client *nclient4.Client
	var err error
	destination := nclient4.DefaultServers
	switch attempt.delivery {
	case v4DeliveryUnicast:
		// RFC 2131 Section 4.1
		destination = &net.UDPAddr{IP: attempt.server, Port: nclient4.ServerPort}
		client, err = newV4UnicastClient(attempt, append(opts, nclient4.WithServerAddr(destination)))
	case v4DeliveryBroadcast:
		// RFC 2131 Section 4.3.2
		client, err = nclient4.New(attempt.device, append(opts, nclient4.WithServerAddr(destination))...)
	case v4DeliveryUnspecified:
		panic("BUG: iface dhcp v4: extend called with no delivery")
	}
	if err != nil {
		return v4Reply{outcome: v4OutcomeFailed, sent: x.clock.Now(), err: err}
	}
	defer closeV4Client(client, attempt.device)

	ctx, cancel := v4Window(ctx, x.clock, attempt.window)
	defer cancel()
	sent := x.clock.Now()
	answer, err := client.SendAndRead(ctx, destination, attempt.request, attempt.accept)
	if err != nil {
		return v4ReplyFromError(err, sent)
	}
	if answer.MessageType() == dhcpv4.MessageTypeNak {
		return v4Reply{outcome: v4OutcomeNak, msg: answer, sent: sent}
	}
	return v4Reply{outcome: v4OutcomeAck, msg: answer, sent: sent}
}

// newV4UnicastClient opens the client of a RENEWING exchange on a
// v4UnicastConn: sent from the leased address, read from the device.
func newV4UnicastClient(attempt v4Attempt, opts []nclient4.ClientOpt) (*nclient4.Client, error) {
	device, err := net.InterfaceByName(attempt.device)
	if err != nil {
		return nil, fmt.Errorf("unicast renewal on %s: %w", attempt.device, err)
	}
	receive, err := nclient4.NewRawUDPConn(attempt.device, nclient4.ClientPort)
	if err != nil {
		return nil, fmt.Errorf("unicast renewal on %s: raw socket: %w", attempt.device, err)
	}
	send, err := net.ListenUDP("udp4", &net.UDPAddr{IP: attempt.source, Port: nclient4.ClientPort})
	if err != nil {
		closeV4Socket(receive, attempt.device)
		return nil, fmt.Errorf("unicast renewal from %s: %w", attempt.source, err)
	}
	conn := &v4UnicastConn{send: send, receive: receive}
	client, err := nclient4.NewWithConn(conn, device.HardwareAddr, opts...)
	if err != nil {
		closeV4Socket(conn, attempt.device)
		return nil, fmt.Errorf("unicast renewal on %s: %w", attempt.device, err)
	}
	return client, nil
}

// v4UnicastConn is the socket pair of a RENEWING exchange. The DHCPREQUEST
// leaves through a kernel UDP socket bound to the leased address, so the
// kernel routes it to the server and resolves the server's hardware address.
// The answer is read from the device's raw socket, which sees every datagram
// for the client port: a server unicasts its DHCPACK to ciaddr, but with
// giaddr zero it broadcasts its DHCPNAK (RFC 2131 Section 4.1), and a socket
// bound to the leased address never receives a datagram addressed to
// 255.255.255.255.
//
// Owned by one nclient4.Client, which closes it once from Client.Close.
type v4UnicastConn struct {
	send    *net.UDPConn
	receive net.PacketConn
}

var _ net.PacketConn = (*v4UnicastConn)(nil)

func (u *v4UnicastConn) ReadFrom(b []byte) (int, net.Addr, error) { return u.receive.ReadFrom(b) }

func (u *v4UnicastConn) WriteTo(b []byte, addr net.Addr) (int, error) {
	return u.send.WriteTo(b, addr)
}

func (u *v4UnicastConn) Close() error {
	return errors.Join(u.send.Close(), u.receive.Close())
}

func (u *v4UnicastConn) LocalAddr() net.Addr { return u.send.LocalAddr() }

func (u *v4UnicastConn) SetDeadline(t time.Time) error {
	return errors.Join(u.send.SetDeadline(t), u.receive.SetDeadline(t))
}

func (u *v4UnicastConn) SetReadDeadline(t time.Time) error { return u.receive.SetReadDeadline(t) }

func (u *v4UnicastConn) SetWriteDeadline(t time.Time) error { return u.send.SetWriteDeadline(t) }

func closeV4Socket(conn net.PacketConn, device string) {
	// refuse-by-default: guards newV4UnicastClient -- best-effort close of a temporary socket during failed client construction; the caller already returns the setup error
	if err := conn.Close(); err != nil {
		loggerPtr.Load().Debug("iface dhcp v4: socket close failed", "device", device, "err", err)
	}
}

// v4ReplyFromError classifies an nclient4 error: the library's "no response"
// is no answer, anything else (socket, cancel) a failed exchange.
func v4ReplyFromError(err error, sent time.Time) v4Reply {
	if errors.Is(err, nclient4.ErrNoResponse) {
		return v4Reply{outcome: v4OutcomeNoAnswer, sent: sent, err: err}
	}
	if errors.Is(err, errV4WindowEnded) {
		return v4Reply{outcome: v4OutcomeNoAnswer, sent: sent, err: err}
	}
	return v4Reply{outcome: v4OutcomeFailed, sent: sent, err: err}
}

func closeV4Client(client *nclient4.Client, device string) {
	// refuse-by-default: guards nclient4Exchanger -- best-effort close of a per-exchange DHCPv4 client after the exchange returns; no caller or operator action remains
	if err := client.Close(); err != nil {
		loggerPtr.Load().Debug("iface dhcp v4: client close failed", "device", device, "err", err)
	}
}

// v4ExtendAccepts is the matcher for the answers to an extending DHCPREQUEST.
// RENEWING accepts only the leasing server; REBINDING accepts any server.
func v4ExtendAccepts(rebinding bool, server net.IP) nclient4.Matcher {
	answers := nclient4.IsMessageType(dhcpv4.MessageTypeAck, dhcpv4.MessageTypeNak)
	if rebinding {
		// RFC 2131 Section 4.4.5
		return answers
	}
	// RFC 2131 Section 4.4.5
	return nclient4.IsAll(nclient4.IsCorrectServer(server), answers)
}
