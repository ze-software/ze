// Design: docs/architecture/provisioning/dhcp-server.md -- DHCP address pool allocation

package dhcpserver

import (
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/clock"
)

// offerHold is how long an offer that no DHCPREQUEST answers keeps its address.
//
// RFC 2131 Section 3.1: "The server SHOULD mark an address offered to a client
// in a DHCPOFFER message as available if the server receives no DHCPREQUEST
// message from that client."
// RFC 2131 Section 4.3.2 leaves the time to the server: it "may use an
// implementation-specific timeout mechanism to decide when to reuse an offered
// address".
const offerHold = time.Minute

// declineHold is how long a declined address stays unavailable. The device that
// used it may be gone by then. When it is not, the next client finds it in use
// and declines it again, so an address never leaves the pool for good.
const declineHold = 10 * time.Minute

// sweepInterval is the shortest time between two sweeps of expired holds. A
// sweep reads every hold, so a flood of requests must not start one each.
const sweepInterval = time.Second

type poolSegment struct {
	start     netip.Addr
	size      uint32
	allocated uint32
	bitmap    []uint64
	staticSet map[uint32]bool
}

// pool gives out the addresses of one subnet. An address is free, offered,
// bound or declined. macToAddr holds the offered and the bound ones. An offer and
// a decline expire (sweep), and a binding ends with its lease (leaseTable), so
// each state that one client's packets can create also ends.
type pool struct {
	mu        sync.Mutex
	clock     clock.Clock
	segments  []poolSegment
	macToAddr map[string]netip.Addr
	// offers holds the end of each offer that no client has accepted, by MAC.
	// A MAC in macToAddr and not here is bound.
	offers map[string]time.Time
	// declined holds the end of each decline, by address.
	declined map[netip.Addr]time.Time
	// swept is when sweep last read the holds.
	swept time.Time
}

func newPool(ranges []addressRange, statics []staticMapping, clk clock.Clock) *pool {
	p := &pool{
		clock:     clk,
		macToAddr: make(map[string]netip.Addr),
		offers:    make(map[string]time.Time),
		declined:  make(map[netip.Addr]time.Time),
	}

	for _, r := range ranges {
		if !r.Start.IsValid() || !r.Stop.IsValid() {
			continue
		}
		s := addrToUint32(r.Start)
		e := addrToUint32(r.Stop)
		size := e - s + 1
		words := (size + 63) / 64

		seg := poolSegment{
			start:     r.Start,
			size:      size,
			bitmap:    make([]uint64, words),
			staticSet: make(map[uint32]bool),
		}

		for _, sm := range statics {
			ip32 := addrToUint32(sm.IP)
			if ip32 >= s && ip32 <= e {
				seg.staticSet[ip32] = true
				idx := ip32 - s
				word := idx / 64
				bit := idx % 64
				seg.bitmap[word] |= 1 << bit
				seg.allocated++
			}
		}

		p.segments = append(p.segments, seg)
	}

	return p
}

// sweep frees each address whose offer or decline ended. The caller holds p.mu.
func (p *pool) sweep() {
	now := p.clock.Now()
	if now.Sub(p.swept) < sweepInterval {
		return
	}
	p.swept = now
	for mac, end := range p.offers {
		if now.Before(end) {
			continue
		}
		p.withdrawOffer(mac)
	}
	for addr, end := range p.declined {
		if now.Before(end) {
			continue
		}
		p.free(addr)
		delete(p.declined, addr)
	}
}

// free clears the bit of addr, unless addr is a static mapping or lies outside
// every range. The caller holds p.mu.
func (p *pool) free(addr netip.Addr) {
	seg := p.findSegment(addr)
	if seg == nil {
		return
	}
	a := addrToUint32(addr)
	if seg.staticSet[a] {
		return
	}
	idx := a - addrToUint32(seg.start)
	word := idx / 64
	bit := idx % 64
	if seg.bitmap[word]&(1<<bit) == 0 {
		return
	}
	seg.bitmap[word] &^= 1 << bit
	seg.allocated--
}

// withdrawOffer frees the address offered to mac, because mac takes another one.
// The address of a bound client is the lease table's to release. The caller
// holds p.mu.
func (p *pool) withdrawOffer(mac string) {
	if _, offered := p.offers[mac]; !offered {
		return
	}
	p.free(p.macToAddr[mac])
	delete(p.macToAddr, mac)
	delete(p.offers, mac)
}

// extendOffer starts the hold of mac's offer again, because the server offers
// the same address to it again. It does nothing for a bound client.
func (p *pool) extendOffer(mac net.HardwareAddr) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if _, offered := p.offers[string(mac)]; offered {
		p.offers[string(mac)] = p.clock.Now().Add(offerHold)
	}
}

// allocate offers mac a free address, or the one the pool already holds for it.
// The offer ends after offerHold unless reserve binds the address first.
func (p *pool) allocate(mac net.HardwareAddr) (netip.Addr, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sweep()

	if mac != nil {
		if addr, ok := p.macToAddr[string(mac)]; ok {
			return addr, true
		}
	}

	for si := range p.segments {
		seg := &p.segments[si]
		if seg.allocated >= seg.size {
			continue
		}

		s := addrToUint32(seg.start)
		for i := range seg.bitmap {
			if seg.bitmap[i] == ^uint64(0) {
				continue
			}
			for bit := range uint32(64) {
				idx := uint32(i)*64 + bit
				if idx >= seg.size {
					break
				}
				if seg.bitmap[i]&(1<<bit) == 0 {
					seg.bitmap[i] |= 1 << bit
					seg.allocated++
					addr := uint32ToAddr(s + idx)
					if mac != nil {
						p.macToAddr[string(mac)] = addr
						p.offers[string(mac)] = p.clock.Now().Add(offerHold)
					}
					return addr, true
				}
			}
		}
	}

	return netip.Addr{}, false
}

func (p *pool) findSegment(addr netip.Addr) *poolSegment {
	a := addrToUint32(addr)
	for i := range p.segments {
		s := addrToUint32(p.segments[i].start)
		if a >= s && a < s+p.segments[i].size {
			return &p.segments[i]
		}
	}
	return nil
}

// reserve binds addr to mac, and ends the offer mac held. It answers false when
// addr lies outside every range.
func (p *pool) reserve(addr netip.Addr, mac net.HardwareAddr) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.macToAddr[string(mac)] != addr {
		p.withdrawOffer(string(mac))
	}
	delete(p.offers, string(mac))

	seg := p.findSegment(addr)
	if seg == nil {
		if mac != nil {
			p.macToAddr[string(mac)] = addr
		}
		return false
	}

	a := addrToUint32(addr)
	s := addrToUint32(seg.start)
	idx := a - s
	word := idx / 64
	bit := idx % 64
	if seg.bitmap[word]&(1<<bit) == 0 {
		seg.bitmap[word] |= 1 << bit
		seg.allocated++
	}
	if mac != nil {
		p.macToAddr[string(mac)] = addr
	}
	return true
}

// addrFor answers the address the pool holds for mac, offered or bound, and
// false when it holds none. Safe for concurrent use.
func (p *pool) addrFor(mac net.HardwareAddr) (netip.Addr, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	addr, ok := p.macToAddr[string(mac)]
	return addr, ok
}

// contains reports whether addr falls inside one of the pool's ranges. Safe
// for concurrent use: the ranges never change after newPool.
func (p *pool) contains(addr netip.Addr) bool {
	return p.findSegment(addr) != nil
}

// claim takes addr for mac and reports whether it could. addr is free when it
// is already mac's, or when no other client holds it: inside a range, its bit
// is clear and it is no static mapping or declined address; outside every
// range, no other MAC is offered or bound to it. A refused claim changes
// nothing. A claim is an offer until reserve binds it, so it ends like one.
// Safe for concurrent use.
func (p *pool) claim(addr netip.Addr, mac net.HardwareAddr) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sweep()

	key := string(mac)
	if held, ok := p.macToAddr[key]; ok && held == addr {
		return true
	}
	for other, held := range p.macToAddr {
		if held == addr && other != key {
			return false
		}
	}
	seg := p.findSegment(addr)
	if seg == nil {
		p.withdrawOffer(key)
		p.macToAddr[key] = addr
		p.offers[key] = p.clock.Now().Add(offerHold)
		return true
	}
	a := addrToUint32(addr)
	if seg.staticSet[a] {
		return false
	}
	idx := a - addrToUint32(seg.start)
	word := idx / 64
	bit := idx % 64
	if seg.bitmap[word]&(1<<bit) != 0 {
		return false
	}
	p.withdrawOffer(key)
	seg.bitmap[word] |= 1 << bit
	seg.allocated++
	p.macToAddr[key] = addr
	p.offers[key] = p.clock.Now().Add(offerHold)
	return true
}

// decline takes addr out of use for declineHold when the pool gave it to mac,
// and reports whether it did. A client can speak only for its own address: any
// other DHCPDECLINE changes nothing.
func (p *pool) decline(addr netip.Addr, mac net.HardwareAddr) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	// A MAC the pool gave nothing to reads the zero address, which no option
	// can carry as a valid one.
	if p.macToAddr[string(mac)] != addr {
		return false
	}
	delete(p.macToAddr, string(mac))
	delete(p.offers, string(mac))
	p.withhold(addr)
	return true
}

// markUnavailable keeps addr from every client for declineHold. A static
// mapping stays with its client.
func (p *pool) markUnavailable(addr netip.Addr) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.withhold(addr)
}

// withhold is markUnavailable for a caller that holds p.mu.
func (p *pool) withhold(addr netip.Addr) {
	seg := p.findSegment(addr)
	if seg == nil {
		return
	}

	a := addrToUint32(addr)
	s := addrToUint32(seg.start)
	idx := a - s
	word := idx / 64
	bit := idx % 64
	if seg.bitmap[word]&(1<<bit) == 0 {
		seg.bitmap[word] |= 1 << bit
		seg.allocated++
	}
	if seg.staticSet[a] {
		return
	}
	p.declined[addr] = p.clock.Now().Add(declineHold)
}

// release frees addr and forgets its client. A static mapping and a declined
// address stay taken.
func (p *pool) release(addr netip.Addr) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if _, held := p.declined[addr]; held {
		return
	}
	p.free(addr)
	for mac, held := range p.macToAddr {
		if held != addr {
			continue
		}
		delete(p.macToAddr, mac)
		delete(p.offers, mac)
		return
	}
}

func (p *pool) stats() (total, allocated, available uint32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, seg := range p.segments {
		total += seg.size
		allocated += seg.allocated
	}
	return total, allocated, total - allocated
}

func uint32ToAddr(v uint32) netip.Addr {
	var b [4]byte
	b[0] = byte(v >> 24)
	b[1] = byte(v >> 16)
	b[2] = byte(v >> 8)
	b[3] = byte(v)
	return netip.AddrFrom4(b)
}
