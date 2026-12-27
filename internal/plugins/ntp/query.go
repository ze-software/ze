// Design: docs/guide/configuration.md -- NTP Client: how long Ze waits for one server
// Related: ntp.go -- syncWorker.doSync, which asks each server through queryServer
// Related: doctor_clock_skew.go -- the doctor check, which asks through queryWithin

package ntp

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"time"

	"github.com/beevik/ntp"

	"github.com/ze-software/ze/internal/core/network"
)

// Where the fields kissTimes reads and writes stand in an NTP packet.
//
//	octet  1       Stratum
//	octets 32-39   Receive Timestamp
//	octets 40-47   Transmit Timestamp
//
// RFC 5905 Section 7.3, Figure 8.
const (
	packetStratum  = 1
	packetReceive  = 32
	packetTransmit = 40
)

// discardedTime is the timestamp kissTimes writes. It is not zero, because the
// library refuses an empty transmit time. It is a moment of the year 2036.
const discardedTime = 1

// kissTimes is a query extension that discards the two times of a server in a
// packet with stratum 0. The library refuses a reply whose transmit time is empty
// or earlier than its receive time, and it does so before anyone can read the
// kiss code. A server that said RATE then looks silent, and a silent server gets
// a burst. The library checks the length, the mode and the origin timestamp after
// this, and acceptReply refuses every reply with stratum 0.
//
// RFC 5905 Section 7.4: "The Receive Timestamp and the Transmit Timestamp (set by the server)
// are undefined when in a KoD packet and MUST NOT be relied upon to
// have valid values and MUST be discarded."
type kissTimes struct{}

func (kissTimes) ProcessQuery(*bytes.Buffer) error { return nil }

func (kissTimes) ProcessResponse(reply []byte) error {
	if len(reply) < sntpPacketLen {
		return nil // the library refuses it
	}
	if reply[packetStratum] != 0 {
		return nil
	}
	binary.BigEndian.PutUint64(reply[packetReceive:], discardedTime)
	binary.BigEndian.PutUint64(reply[packetTransmit:], discardedTime)
	return nil
}

// queryPartTimeout bounds each of the two parts of one query: resolving the name
// of the server, and waiting for its reply. A query thus ends within twice this,
// and the ApplyBudget in runNTPPlugin leaves room for one of them.
const queryPartTimeout = 4 * time.Second

// clockStepSlack is how far the system clock and the monotonic clock may differ
// over one query before Ze says that somebody stepped the system clock.
const clockStepSlack = 10 * time.Millisecond

// errClockSteppedInQuery is the last-error of a query during which the system
// clock was stepped. Ze asks again, as after a lost reply.
var errClockSteppedInQuery = errors.New("the system clock was changed while Ze waited for the reply, so the offset cannot be computed; Ze asks again")

// steppedBetween reports whether the system clock was stepped between two readings
// of one clock. The library reads the system clock when it sends and when the reply
// arrives, and it takes the offset from both. A step in between puts half of itself
// into the offset. serverTimesAgree does not see a forward step, because the wait
// looks longer. A slew moves both clocks together and is no step.
//
// On Linux the monotonic clock stands still during a suspend, so a suspend looks
// like a step.
func steppedBetween(sent, replied time.Time) bool {
	// Round(0) drops the monotonic parts, so Sub compares what the two times say.
	wall := replied.Round(0).Sub(sent.Round(0))
	return absDuration(wall-replied.Sub(sent)) > clockStepSlack
}

// errNotAnAddress refuses a server name that reached the query. addressOf looks the
// name up first (lookup.go).
var errNotAnAddress = errors.New("BUG: ntp: a server name reached the query without a lookup")

// watchedConn closes its underlying UDP socket as soon as its context cancels
// (for example when a VRF device disappears mid-query), unblocking beevik/ntp
// without waiting for the full query timeout.
type watchedConn struct {
	net.Conn
	stop func() bool
}

func (c *watchedConn) Close() error {
	if c.stop != nil {
		c.stop()
	}
	return c.Conn.Close()
}

// queryServer asks one server for the time using auto source selection. It
// takes an address, with or without a port, and refuses a name so syncWorker
// resolves through addressOf first.
func queryServer(address string) (*ntp.Response, error) {
	return queryServerFromContext(context.Background(), address, network.SourceAddressAuto(), "")
}

// queryServerFrom asks one server for the time from src. It takes an address,
// with or without a port, and refuses a name or an unstated/unresolved source
// before opening any socket.
func queryServerFrom(address string, src network.SourceAddress) (*ntp.Response, error) {
	return queryServerFromContext(context.Background(), address, src, "")
}

// queryServerFromContext asks one server for the time from src inside instance,
// closing any in-flight UDP socket when ctx cancels.
func queryServerFromContext(ctx context.Context, address string, src network.SourceAddress, instance string) (*ntp.Response, error) {
	if !src.IsStated() {
		return nil, network.ErrUnstatedSource
	}
	if src.IsListener() {
		return nil, network.ErrListenerSourceUnresolved
	}
	host, _ := splitServer(address)
	if _, err := netip.ParseAddr(host); err != nil {
		return nil, errNotAnAddress
	}
	return queryWithinFromContext(ctx, address, src, instance, queryPartTimeout)
}

// queryWithin asks one server for the time using auto source selection.
// partTimeout bounds the name resolution and then, on its own, the wait for
// the reply.
//
// The library's own dialer resolves a name with no time limit. Like it, this one
// prefers IPv4: a host can have an IPv6 route that leads nowhere, and a UDP
// socket does not show that when it opens.
func queryWithin(address string, partTimeout time.Duration) (*ntp.Response, error) {
	return queryWithinFromContext(context.Background(), address, network.SourceAddressAuto(), "", partTimeout)
}

// queryWithinFrom asks one server for the time bound to src. SourceUnstated
// and SourceListener return an error without opening a socket or resolving any
// name. Hostname targets resolve exclusively through network.DialUDPContext
// (IPv4 first, constrained to src's family when concrete).
func queryWithinFrom(address string, src network.SourceAddress, partTimeout time.Duration) (*ntp.Response, error) {
	return queryWithinFromContext(context.Background(), address, src, "", partTimeout)
}

// queryWithinFromContext asks one server for the time bound to src inside
// instance, resolving hostnames through network.DialUDPContextInDevice and
// dropping the in-flight socket if ctx cancels.
func queryWithinFromContext(ctx context.Context, address string, src network.SourceAddress, instance string, partTimeout time.Duration) (*ntp.Response, error) {
	if !src.IsStated() {
		return nil, network.ErrUnstatedSource
	}
	if src.IsListener() {
		return nil, network.ErrListenerSourceUnresolved
	}
	host, _ := splitServer(address)
	if err := network.CheckSourceFamily(src, host); err != nil {
		return nil, err
	}
	return ntp.QueryWithOptions(address, ntp.QueryOptions{
		Timeout: partTimeout,
		// RFC 5905 Section 7.4: the times of a kiss-o'-death are discarded unread.
		Extensions: []ntp.Extension{kissTimes{}},
		Dialer: func(_, remoteAddress string) (net.Conn, error) {
			dialCtx, cancel := context.WithTimeout(ctx, partTimeout)
			defer cancel()
			conn, err := network.DialUDPContextInDevice(dialCtx, "udp", src, remoteAddress, instance)
			if err != nil {
				return nil, err
			}
			stopWatch := context.AfterFunc(ctx, func() {
				//nolint:errcheck // best-effort unblock on context/VRF device cancellation
				_ = conn.Close()
			})
			return &watchedConn{Conn: conn, stop: stopWatch}, nil
		},
	})
}
