// Design: standards/rfc/short/rfc5881.md -- single-hop UDP encapsulation
// Design: standards/rfc/short/rfc5883.md -- multi-hop UDP encapsulation
// Related: loopback.go, udp.go, dual.go -- Transport implementations
//
// Package transport provides UDP I/O for BFD Control packets and an
// in-memory loopback implementation used by engine-level tests.
//
// The Transport interface lets the engine treat single-hop, multi-hop,
// and loopback paths uniformly. Each Transport reads incoming packets
// from a single goroutine that pushes onto a buffered channel; the
// engine's express loop drains the channel and dispatches by
// discriminator.
//
// Sockets and goroutines are owned by the Transport. Stop drains and
// releases them.
package transport

import (
	"net/netip"

	"github.com/ze-software/ze/internal/component/bfd/api"
)

// Inbound is a single received BFD packet handed to the engine.
//
// Bytes points into a per-Transport pool buffer that is recycled when
// the engine releases the Inbound. Callers MUST NOT retain Bytes
// across the engine's processing of this Inbound.
type Inbound struct {
	// From is the source IP address as observed on the wire. The port
	// is intentionally absent: BFD demultiplexing uses the address only.
	From netip.Addr

	// Local is the destination IP address (local receiver). Used for
	// multi-hop first-packet demux where two sessions to the same peer
	// from different local addresses must not collide.
	Local netip.Addr

	// VRF is the routing instance the packet arrived in.
	VRF string

	// Interface is the ingress interface name, and single-hop ONLY: it is
	// empty for every multi-hop packet, because a routed session's key carries
	// no interface and the engine's first-packet index is an exact match.
	// (*UDP).ingressInterface is where that holds; udp_ingress_test.go pins it.
	Interface string

	// Mode records whether the packet arrived on the single-hop or
	// multi-hop port.
	Mode api.HopMode

	// TTL is the IP TTL/hop-limit at receive. Used by the engine to
	// enforce GTSM (single-hop) or min-TTL (multi-hop). Zero means
	// the transport could not extract the TTL.
	TTL uint8

	// Bytes holds the wire-encoded BFD Control packet, including any
	// authentication section.
	Bytes []byte

	// release returns Bytes to the transport pool. The engine MUST
	// call Release exactly once.
	release func()
}

// Release returns the Inbound's buffer to its transport pool. The engine
// MUST call Release exactly once after parsing.
func (in *Inbound) Release() {
	if in.release != nil {
		in.release()
		in.release = nil
	}
}

// Outbound is a single BFD packet the engine wants to send.
type Outbound struct {
	To netip.Addr

	// Local is the source address the packet MUST leave with: the local
	// address in the session's key, which a pinned `local` leaf or a
	// single-hop link derivation put there. An invalid Local means the
	// session's key carries none, and the kernel chooses the source as it
	// routes the packet. Echo packets leave it invalid: RFC 5881 Section 4
	// gives their source address its own rules.
	Local netip.Addr

	VRF       string
	Interface string
	Mode      api.HopMode
	Bytes     []byte
}

// Transport is the wire layer between the engine and the network. It
// is satisfied by the UDP transports in this package and by the
// in-memory loopback used in tests.
//
// Caller MUST call Start exactly once before sending or receiving and
// MUST call Stop exactly once when finished. Stop blocks until the
// receive goroutine has exited and any allocated sockets are closed.
type Transport interface {
	Start() error
	Stop() error
	Send(Outbound) error
	RX() <-chan Inbound
}
