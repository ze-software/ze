// Design: docs/features/interfaces.md -- the leases a late subscriber asks for
// Overview: dhcp_linux.go -- publishDHCP records what this file repeats

//go:build linux

package ifacedhcp

import (
	"maps"
	"net/netip"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/iface"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
)

// heldV4Key is the key of the one DHCPv4 lease a client can hold. A renewal can
// grant another address, and nothing announces the end of the old one.
const heldV4Key = "ipv4"

// heldLeases is what one client last announced for each lease it holds, so that it
// can repeat it to a consumer that subscribed after the announcement. The zero
// value holds nothing. Safe for concurrent use: the DHCPv4 and DHCPv6 workers write
// it, and the event bus reads it.
type heldLeases struct {
	mu     sync.Mutex
	leases map[string]iface.DHCPPayload
}

// note records an announcement. It MUST run before the event is emitted: a consumer
// that subscribes in between then gets the lease twice, and never misses it.
func (h *heldLeases) note(eventType string, payload iface.DHCPPayload) { //nolint:gocritic // the map keeps the copy
	key := heldKey(payload.Address, payload.PrefixLength)
	h.mu.Lock()
	defer h.mu.Unlock()
	if eventType == ifaceevents.EventDHCPExpired {
		delete(h.leases, key)
		return
	}
	if h.leases == nil {
		h.leases = map[string]iface.DHCPPayload{}
	}
	h.leases[key] = payload
}

// all returns the leases held now, in a stable order.
func (h *heldLeases) all() []iface.DHCPPayload {
	h.mu.Lock()
	defer h.mu.Unlock()
	held := make([]iface.DHCPPayload, 0, len(h.leases))
	for _, key := range slices.Sorted(maps.Keys(h.leases)) {
		held = append(held, h.leases[key])
	}
	return held
}

// holds reports whether an address of family f is held that is not in off, and for
// IPv6 whether a delegated prefix is.
func (h *heldLeases) holds(f leaseFamily, off map[string]bool) (address, prefix bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for key := range h.leases {
		if (key == heldV4Key) != (f == familyV4) {
			continue
		}
		if h.leases[key].Delegated {
			prefix = true
			continue
		}
		if !off[key] {
			address = true
		}
	}
	return address, prefix
}

// announced reports whether the lease with that key was announced and did not end.
func (h *heldLeases) announced(key string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.leases[key]
	return ok
}

// forget drops the leases of family f without an announcement, for a worker that
// ended and no longer stands for them.
func (h *heldLeases) forget(f leaseFamily) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for key := range h.leases {
		if (key == heldV4Key) == (f == familyV4) {
			delete(h.leases, key)
		}
	}
}

func heldKey(address string, bits int) string {
	addr, err := netip.ParseAddr(address)
	if err != nil {
		return address
	}
	if addr.Is4() {
		return heldV4Key
	}
	return netip.PrefixFrom(addr, bits).String()
}

// replayLeases answers DHCPReplayRequest. The leases go out as dhcp-held, an event
// of its own, so a consumer that acts on a new or a renewed lease does not act a
// second time because another one asked.
func (c *DHCPClient) replayLeases() {
	held := c.held.all()
	for i := range held {
		// A client that is stopping gives its leases back.
		if c.stopped() {
			return
		}
		c.emitLease(ifaceevents.EventDHCPHeld, held[i])
	}
}
