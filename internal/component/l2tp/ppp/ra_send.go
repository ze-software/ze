// Design: docs/research/l2tpv2-ze-integration.md -- Router Advertisement transmission for PPP IPv6.
// RFC: standards/rfc/short/rfc4861.md -- Sections 6.2.4, 6.2.5, 6.2.6.
// Related: ra.go -- RA message building.
// Related: ra_schedule.go -- when each advertisement is due.
// Related: ra_linux.go -- opens the ICMPv6 socket and starts these loops.

package ppp

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"sync/atomic"
	"syscall"

	"golang.org/x/net/ipv6"

	"github.com/ze-software/ze/internal/core/ndp"
)

// raWriter writes one Router Advertisement to the link. *ipv6.PacketConn
// implements it.
//
// The simpler design holds *ipv6.PacketConn directly. It was rejected because
// the order stopRASender guarantees, final advertisement before close, is then
// provable only from a raw ICMPv6 socket, which needs both Linux and root. The
// seam is the same one vppOps uses for the same reason (ai/rules/testing.md).
type raWriter interface {
	WriteTo(b []byte, cm *ipv6.ControlMessage, dst net.Addr) (int, error)
}

// raSender sends Router Advertisements for one PPP subscriber interface.
// Safe for concurrent use: failed is atomic, and *ipv6.PacketConn is itself
// safe for concurrent use.
type raSender struct {
	ctx     context.Context
	conn    raWriter
	dst     net.Addr
	ifIndex int
	ifname  string
	logger  *slog.Logger
	failed  atomic.Bool
}

// isTeardownError reports whether a Router Advertisement write failed because
// the session carrier or subscriber interface was already torn down.
func (s *raSender) isTeardownError(lifetime uint16, err error) bool {
	if s.ctx != nil && normalIPv6CarrierStop(s.ctx, err) {
		return true
	}
	if lifetime == raCeaseLifetime &&
		(errors.Is(err, net.ErrClosed) || errors.Is(err, io.ErrClosedPipe) || errors.Is(err, context.Canceled)) {
		return true
	}
	return errors.Is(err, syscall.ENODEV) || errors.Is(err, syscall.ENXIO)
}

// send writes one Router Advertisement carrying lifetime seconds in the Router
// Lifetime field. A failure is not returned: an unsolicited advertisement is
// repeated at the next scheduled one, and the final one is best effort because
// an abrupt teardown can remove the interface first. Live send failures warn
// and raise once per failure condition via reportIPv6Failure until a
// subsequent send succeeds.
func (s *raSender) send(lifetime uint16) {
	var buf [256]byte
	n := BuildRA(buf[:], RAConfig{
		CurHopLimit:    64,
		Managed:        true,
		OtherConfig:    true,
		RouterLifetime: lifetime,
	})
	// RFC 4861 Section 6.1.2: "A node MUST silently discard any received
	// Router Advertisement messages that do not satisfy all of the following
	// validity checks: ... The IP Hop Limit field has a value of 255". The
	// field is set here as well as on the socket, because these are two
	// independent paths to the same octet and a subscriber that never sees an
	// advertisement gives no signal that one of them was missed.
	cm := &ipv6.ControlMessage{IfIndex: s.ifIndex, HopLimit: ndp.MessageHopLimit}
	if _, err := s.conn.WriteTo(buf[:n], cm, s.dst); err != nil {
		// refuse-by-default: guards raSenderLoop -- abrupt teardown removes the interface or closes the carrier before the final Router Advertisement completes; live send failures are reported once per failure condition until recovery.
		if s.isTeardownError(lifetime, err) {
			s.logger.Debug("ppp: RA send skipped during teardown", "error", err, "iface", s.ifname)
			return
		}
		if s.failed.CompareAndSwap(false, true) {
			reportIPv6Failure(s.logger, s.ifname, "Router Advertisement send", err)
		} else {
			s.logger.Debug("ppp: RA send failed (condition already reported)", "error", err, "iface", s.ifname)
		}
		return
	}
	s.failed.Store(false)
}

// raSenderLoop advertises for as long as the session is up. It sends one
// advertisement as soon as the interface becomes an advertising interface, then
// one whenever sched says the next is due. A Router Solicitation coalesced onto
// rsCh moves that time earlier, never later, and sched decides by how much.
//
// The loop closes senderDone when it returns, so stopRASender can wait for it
// and then own sched. It returns only when ctx is canceled.
//
// A fresh timer is armed on each pass rather than one timer reset in place: the
// schedule moves whenever a solicitation arrives, and a timer that is created,
// waited on, and stopped inside one iteration can deliver nothing to the next
// one. The cost is one timer per advertisement, on a path that carries a few
// events per subscriber per raMinRtrAdvInterval.
func raSenderLoop(ctx context.Context, sender *raSender, sched *raSchedule, rsCh <-chan struct{}, senderDone chan<- struct{}) {
	defer close(senderDone)

	// RFC 4861 Section 6.2.4: an interface that becomes an advertising
	// interface advertises at once, so the subscriber finds the router
	// without waiting out an interval or sending a solicitation. It is the
	// first multicast advertisement on this interface, so no rate limit
	// applies to it.
	sender.send(raRouterLifetime)
	sched.advertised()

	for {
		due := make(chan struct{})
		timer := sched.clk.AfterFunc(sched.wait(), func() { close(due) })

		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-rsCh:
			timer.Stop()
			sched.solicit()
		case <-due:
			// A failed write is recorded as a send, which delays the
			// next advertisement and never brings it forward. Treating
			// it as unsent would turn a dead interface into a tight
			// retry loop, and sender.send already logs the failure.
			sender.send(raRouterLifetime)
			sched.advertised()
		}
	}
}

// stopRASender ceases advertisement on the subscriber's interface. It cancels
// the sender goroutine, waits for it to leave so no advertisement can follow
// the final one, waits out the rate limit, sends one Router Advertisement with
// a Router Lifetime of zero, and only then closes the socket. The caller MUST
// NOT use conn afterwards, and MUST pass the senderDone channel that
// raSenderLoop closes together with the sched that loop used.
//
// RFC 4861 Section 6.2.5: a router whose interface ceases to be an advertising
// interface "SHOULD transmit one or more (but not more than
// MAX_FINAL_RTR_ADVERTISEMENTS) final multicast Router Advertisements on the
// interface with a Router Lifetime field of zero". A PPP session teardown is
// that case: the interface stops advertising, as it does when an operator
// disables it. Without the final advertisement the subscriber keeps this router
// as its default router until raRouterLifetime expires.
//
// Ze sends one of the three the RFC permits. The subscriber drops the default
// route on the first, and RFC 4861 Section 6.2.6 rate limits consecutive
// multicast advertisements to one every MIN_DELAY_BETWEEN_RAS seconds, so the
// other two would hold the session's teardown for six seconds. That rate limit
// covers the final advertisement as well, which is what sched.ceaseWait
// measures: it is zero in steady state and at most MIN_DELAY_BETWEEN_RAS when a
// session is torn down just after it advertised.
func stopRASender(cancel context.CancelFunc, senderDone <-chan struct{}, sender *raSender, sched *raSchedule, conn io.Closer) {
	cancel()
	<-senderDone

	sched.clk.Sleep(sched.ceaseWait())
	sender.send(raCeaseLifetime)

	if err := conn.Close(); err != nil {
		sender.logger.Warn("ppp: RA close failed", "error", err)
	}
}
