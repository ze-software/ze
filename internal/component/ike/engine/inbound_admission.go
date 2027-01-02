// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- what a flood of IKE datagrams can use up
// Related: register.go -- dispatchInbound and dispatchNATTInbound, which ask for each datagram

package engine

const (
	// strangerRate and strangerBurst bound the datagrams that name no IKE SA Ze
	// holds. Each one can cost the work of a new handshake, and anybody can send
	// them from any address.
	strangerRate  = 100
	strangerBurst = 200
	// knownRate and knownBurst bound the datagrams that name an IKE SA Ze holds.
	// They belong to every SA of the socket, so they leave room for the liveness
	// checks and rekeys of thousands of peers.
	knownRate  = 2000
	knownBurst = 4000
)

// inboundAdmission decides which datagrams of one socket are worked on. The SPIs
// of an SA are random numbers of 64 bits each, which only its peer and a host on
// the path know. A datagram that names one is therefore counted apart from every
// other datagram, and a flood from strangers cannot spend what keeps the tunnels
// that are up alive.
type inboundAdmission struct {
	known    *inboundRateLimiter
	stranger *inboundRateLimiter
}

func newInboundAdmission() *inboundAdmission {
	return &inboundAdmission{
		known:    newInboundRateLimiter(knownRate, knownBurst),
		stranger: newInboundRateLimiter(strangerRate, strangerBurst),
	}
}

// admits reports whether the datagram with these SPIs is worked on.
func (a *inboundAdmission) admits(table *SATable, iSPI, rSPI [8]byte, isResponse bool) bool {
	if namesHeldSA(table, iSPI, rSPI, isResponse) {
		return a.known.allow()
	}
	return a.stranger.allow()
}

// namesHeldSA reports whether the SPIs name an IKE SA of table: both of them, or
// the initiator's of an SA whose IKE_SA_INIT response this is (including a zero-rSPI
// COOKIE or INVALID_KE_PAYLOAD response). A request with no responder SPI opens a
// handshake (or repeats one), so it stays on the stranger budget. Finding the SA of
// a repeated one reads the whole table, which is why it is limited first.
func namesHeldSA(table *SATable, iSPI, rSPI [8]byte, isResponse bool) bool {
	if rSPI == [8]byte{} {
		return isResponse && table.Lookup(iSPI, [8]byte{}) != nil
	}
	if table.Lookup(iSPI, rSPI) != nil {
		return true
	}
	return table.Lookup(iSPI, [8]byte{}) != nil
}
