// Design: docs/architecture/bgp/interface-event-reactions.md -- a peer starts when this host has its local address
// Related: peer_run.go -- the run loop asks before each start, and before the question to the import filters
// Related: peer_readiness.go -- awaitFilterData, the wait that comes after this one
// Related: listen_wait.go -- a listener that waits for its address
// Related: peer_reason.go -- stateReasonLocked, which shows the wait as address-wait
// Related: peer_admin.go -- refuseHeldInbound, which answers a connection of a waiting peer
// Related: doctor_live.go -- livePeerFindings, which reports addressWaitFinding
// Related: reactor_metrics.go -- bindPeerGauges, which owns the gauge of the wait

package reactor

import (
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// localAddressAskInterval is how long a peer whose local address is absent goes
// without asking again when nothing woke it.
const localAddressAskInterval = 10 * time.Second

// addressWaitReportAfter is how long a peer waits for its local address before
// show doctor reports it. A shorter wait is normal at a start, when the
// interfaces are being set up.
const addressWaitReportAfter = time.Minute

// interfaceShowFix lists the addresses of this router's interfaces.
const interfaceShowFix = "ze show interface | summary"

// addressWait is the wait of a peer whose local address is on no interface. The
// zero value is a peer that does not wait. Peer.mu guards every field, and
// setAddressWaitLocked is the one writer of local and since, so that the gauge
// follows them.
type addressWait struct {
	local netip.Addr // the address the peer waits for, invalid when it waits for none
	since time.Time  // when the wait began
	// unanswered says that the last question got no answer and that the log says
	// so. The next answer clears it.
	unanswered bool
	gauge      metrics.Gauge // nil when the peer owns no series
}

// askLocalAddress is the question whether this host has an address in the
// network instance that device names, empty for the default one. It is
// network.ProbeLocalAddress, which asks the kernel; a test replaces it and
// restores it in t.Cleanup.
var askLocalAddress = network.ProbeLocalAddress

// awaitLocalAddress asks whether this host has the local address of p, and parks
// the run loop while it does not. mayStart is false when the peer stopped or was
// held administratively down: the caller MUST read p.stopping, p.ctx and
// p.adminDown again. waited reports that the peer was held, so its next start
// owes no backoff. A peer that need not wait returns at once with its state
// unchanged.
//
// A wake, localAddressAskInterval and a connection of the neighbor each make the
// waiting peer ask again. That connection is for the session the peer starts when
// the address is there, and is refused when it is not.
//
// Only the run loop calls it, and it MUST hold no lock: the question makes
// system calls.
func (p *Peer) awaitLocalAddress() (mayStart, waited bool) {
	for {
		if p.ctx.Err() != nil {
			p.endAddressWait()
			return false, waited
		}
		if p.stopping.Load() {
			p.endAddressWait()
			return false, waited
		}
		if p.adminDown.Load() {
			// Disable ended the wait when it set the flag.
			return false, waited
		}
		// Read before the question: a connection that arrives after the answer is
		// not judged by it. Its wakeup ends the select below.
		connected := p.inboundWaits()
		local, allows := p.localAddressAllowsStart()
		if allows {
			if waited {
				p.endAddressWait()
				p.setState(PeerStateConnecting)
				peerLogger().Info("peer starts after the wait for its local address", "peer", p.settings.Address)
			}
			return true, waited
		}
		if p.startAddressWait(local) {
			peerLogger().Info("peer waits for its local address",
				"peer", p.settings.Address, "why", addressWaitDetail(local))
		}
		p.setState(PeerStateIdleHold)
		waited = true
		if connected {
			p.refuseUnaddressedInbound()
		}
		select {
		case <-p.ctx.Done():
		case <-p.adminWake:
		case <-p.addressWake:
		case <-p.inboundNotify:
		case <-p.clock.After(localAddressAskInterval):
		}
	}
}

// refuseUnaddressedInbound refuses the connection in the inbound slot of a peer
// whose local address is absent. The caller MUST hold no lock.
//
// RFC 4486 Section 4: "If a BGP speaker decides to disallow a BGP connection
// (e.g., the peer is not configured locally) after the speaker accepts a
// transport protocol connection, then the BGP speaker SHOULD send a NOTIFICATION
// message with the Error Code Cease and the Error Subcode "Connection
// Rejected"."
func (p *Peer) refuseUnaddressedInbound() {
	if inbound := p.takeInboundConnection(); inbound != nil {
		// RFC 4486 Section 4
		p.refuseHeldInbound(inbound, inboundRefusedAddressAbsent)
	}
}

// addressLostSinceWake reports whether a wake came since the last question and
// the local address of p is absent. With no wake it asks nothing, so a session
// that waits for its first connection can call it on each turn of its loop. The
// caller MUST hold no lock: the question makes system calls.
func (p *Peer) addressLostSinceWake() bool {
	select {
	case <-p.addressWake:
	default: // nothing changed
		return false
	}
	_, allows := p.localAddressAllowsStart()
	return !allows
}

// localAddressAllowsStart reports whether p may start as far as its local
// address is concerned, and answers the address it asked about. Only the answer
// that the address is absent holds the peer back. A question that failed does
// not: the dial then gives the kernel's own answer.
//
// Two peers are not asked about. One whose local address is `auto` or
// unspecified names no address. A member of a listen range exists because its
// neighbor connected to the address. The caller MUST NOT hold p.mu.
func (p *Peer) localAddressAllowsStart() (local netip.Addr, allows bool) {
	p.mu.RLock()
	local = p.settings.LocalAddress
	member := p.settings.IsDynamic
	p.mu.RUnlock()
	if member {
		return local, true
	}
	if !local.IsValid() {
		return local, true
	}
	if local.IsUnspecified() {
		return local, true
	}
	device := p.vrfDevice()
	presence, err := askLocalAddress(local, device)
	unanswered := presence == network.AddressPresenceUnknown
	if p.noteAddressUnanswered(unanswered) {
		peerLogger().Warn("cannot tell whether this router has the local address of a BGP peer, so the peer starts",
			"code", codeDoctorBGPAddressReadFailed, "network-instance", p.networkInstanceLabel(),
			"peer", p.settings.Address, "address", local, "device", device,
			"error", err, "fix", interfaceShowFix)
	}
	return local, presence != network.AddressAbsent
}

// noteAddressUnanswered records whether the last question got no answer, and
// reports whether that is news: a peer that retries asks each time, and the log
// says it once. The caller MUST NOT hold p.mu.
func (p *Peer) noteAddressUnanswered(unanswered bool) (news bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	news = unanswered && !p.addressWait.unanswered
	p.addressWait.unanswered = unanswered
	return news
}

// startAddressWait records that p waits for local, and reports whether that is
// news. A peer that already waits for local keeps the time its wait began. A
// peer that is held administratively down or stops records nothing. The caller
// MUST NOT hold p.mu.
func (p *Peer) startAddressWait(local netip.Addr) (news bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// Disable sets the flag under p.mu, so a wait it raced records nothing.
	if p.adminDown.Load() {
		return false
	}
	if p.stopping.Load() {
		return false
	}
	if p.addressWait.local == local {
		return false
	}
	p.setAddressWaitLocked(local)
	return true
}

// endAddressWait records that p waits for no address. The caller MUST NOT hold
// p.mu.
func (p *Peer) endAddressWait() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.endAddressWaitLocked()
}

// endAddressWaitLocked is endAddressWait for a caller that MUST hold p.mu for
// writing.
func (p *Peer) endAddressWaitLocked() {
	p.setAddressWaitLocked(netip.Addr{})
}

// setAddressWaitLocked is the one writer of the address p waits for and of the
// time the wait began, so that the gauge follows them. An invalid local ends the
// wait. The caller MUST hold p.mu for writing.
func (p *Peer) setAddressWaitLocked(local netip.Addr) {
	p.addressWait.local = local
	p.addressWait.since = time.Time{}
	if local.IsValid() {
		p.addressWait.since = p.clock.Now()
	}
	if p.addressWait.gauge != nil {
		p.addressWait.gauge.Set(p.addressWaitGaugeValueLocked())
	}
}

// addressWaitGaugeValueLocked returns 1 while the peer waits for its local
// address, and 0 otherwise. The caller MUST hold p.mu.
func (p *Peer) addressWaitGaugeValueLocked() float64 {
	if p.addressWait.local.IsValid() {
		return 1
	}
	return 0
}

// wakeAddress makes a peer that waits for its local address ask again at once.
// A token that finds no such wait stays, and costs one early question later.
// Safe for concurrent use, and under any lock.
func (p *Peer) wakeAddress() {
	select {
	case p.addressWake <- struct{}{}:
	default: // a wake is already pending
	}
}

// addressWaitDetail is the reason-detail of a peer that waits for local.
func addressWaitDetail(local netip.Addr) string {
	var b textbuf.Buffer
	return b.Str("no interface has the local address ").Str(local.String()).
		Str("; the peer starts when it is there").String()
}

// addressWaitFinding is the show doctor row of a peer that has waited for its
// local address longer than addressWaitReportAfter, ok false for any other.
// settings are the peer's. The caller MUST NOT hold p.mu.
func (p *Peer) addressWaitFinding(settings *PeerSettings) (row diagnostic.Diagnostic, ok bool) {
	p.mu.RLock()
	local, since := p.addressWait.local, p.addressWait.since
	p.mu.RUnlock()
	if !local.IsValid() {
		return diagnostic.Diagnostic{}, false
	}
	if p.clock.Now().Sub(since) <= addressWaitReportAfter {
		return diagnostic.Diagnostic{}, false
	}
	var message textbuf.Buffer
	message.Str("BGP peer ").Str(p.addrString)
	if settings.Name != "" {
		message.Str(" (").Str(settings.Name).Byte(')')
	}
	if inst := canonicalInstance(settings.NetworkInstance); inst != "" {
		message.Str(" in network instance ").Str(inst)
	}
	message.Str(" has waited since ").Str(since.UTC().Format(time.RFC3339)).
		Str(" for its local address ").Str(local.String()).
		Str(", which no interface has, and Ze starts no session with it until then. Put the address on an interface, or change it with `set ").
		Str(peerListenOwner(settings)).Str(" connection local ip <address>`")
	return liveDiagnostic(codeDoctorBGPPeerAwaitsAddress, diagnostic.SeverityWarning, message.String(), interfaceShowFix), true
}
