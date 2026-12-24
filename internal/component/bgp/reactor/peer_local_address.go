// Design: docs/architecture/bgp/interface-event-reactions.md -- a peer starts when this host has its local address
// Related: peer_run.go -- the run loop asks before each start, and before the question to the import filters
// Related: peer_readiness.go -- awaitFilterData, the wait that comes after this one
// Related: listen_wait.go -- a listener that waits for its address

package reactor

import (
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/core/network"
)

// localAddressAskInterval is how long a peer whose local address is absent goes
// without asking again when nothing woke it.
const localAddressAskInterval = 10 * time.Second

// askLocalAddress is the question whether this host has an address in the
// network instance that device names, empty for the default one. It always
// answers yes, so no peer waits; network.ProbeLocalAddress has the same
// signature and asks the kernel. A test replaces it and restores it in
// t.Cleanup.
var askLocalAddress = func(netip.Addr, string) (network.AddressPresence, error) {
	return network.AddressPresent, nil
}

// awaitLocalAddress asks whether this host has the local address of p, and parks
// the run loop while it does not. mayStart is false when the peer stopped or was
// held administratively down: the caller MUST read p.stopping, p.ctx and
// p.adminDown again. waited reports that the peer was held, so its next start
// owes no backoff. A peer that need not wait returns at once with its state
// unchanged.
//
// Only the run loop calls it, and it MUST hold no lock: the question makes
// system calls.
func (p *Peer) awaitLocalAddress() (mayStart, waited bool) {
	for {
		if p.ctx.Err() != nil {
			return false, waited
		}
		if p.adminDown.Load() {
			return false, waited
		}
		if p.localAddressAllowsStart() {
			if waited {
				p.setState(PeerStateConnecting)
			}
			return true, waited
		}
		p.setState(PeerStateIdleHold)
		waited = true
		select {
		case <-p.ctx.Done():
		case <-p.adminWake:
		case <-p.clock.After(localAddressAskInterval):
		}
	}
}

// localAddressAllowsStart reports whether p may start as far as its local
// address is concerned. Only the answer that the address is absent holds it
// back. A question that failed does not: the dial then gives the kernel's own
// answer. A peer whose local address is `auto` or unspecified names no address
// to ask about. The caller MUST NOT hold p.mu.
func (p *Peer) localAddressAllowsStart() bool {
	p.mu.RLock()
	local := p.settings.LocalAddress
	p.mu.RUnlock()
	if !local.IsValid() {
		return true
	}
	if local.IsUnspecified() {
		return true
	}
	// BGP runs in the default network instance only, which has no device.
	presence, err := askLocalAddress(local, "")
	switch presence {
	case network.AddressPresent:
		return true
	case network.AddressAbsent:
		return false
	case network.AddressPresenceUnknown:
	}
	peerLogger().Warn("cannot tell whether this router has the local address of a BGP peer, so the peer starts",
		"code", codeDoctorBGPAddressReadFailed, "peer", p.settings.Address, "address", local,
		"error", err, "fix", "ze show interface | summary")
	return true
}
