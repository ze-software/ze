// Design: docs/architecture/bgp/interface-event-reactions.md -- bgp-rib is told every address of this router
// Related: reactor_address_watch.go -- addressSync.apply, which announces a change of the addresses
// Related: ../plugins/rib/rib_self_nexthop.go -- the set of own next hops, the one reader
// RFC: standards/rfc/short/rfc4271.md -- Section 5.1.3, no route with this speaker as its next hop is installed

package reactor

import (
	"maps"
	"net/netip"
	"slices"

	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/events"
)

// localAddressesEvent is the typed handle of bgp:local-addresses.
var localAddressesEvent = events.Register[bgpevents.LocalAddresses](
	bgpevents.Namespace, bgpevents.EventLocalAddresses)

// announceLocalAddresses sends the interface addresses of every network instance that
// runs BGP to bgp-rib, internal or forked, also when they are the ones it last sent: a
// start, a reload and a new process have a receiver that heard nothing. Each event
// holds every address of each instance it names.
//
// The caller MUST NOT hold r.mu. Safe for concurrent use.
func (r *Reactor) announceLocalAddresses() {
	if r.eventBus == nil {
		return
	}
	r.localAddressMu.Lock()
	defer r.localAddressMu.Unlock()
	addresses, passErr := r.readLocalAddressesLocked()
	r.sendLocalAddressesLocked(addresses, passErr)
}

// announceChangedAddresses is announceLocalAddresses for a change of the address
// table. It holds localAddressMu across the read and send so an older table never
// follows a newer one, and sends nothing when the addresses are the ones last sent
// and nothing is owed: each subscriber session puts the same gateway address on an
// interface of its own. When a read fails and the fallback addresses match what
// was last sent, it marks localAddressesReadFailed so the next addressSync.apply
// retries without re-sending identical fallback events.
//
// The caller MUST NOT hold r.mu. Safe for concurrent use.
func (r *Reactor) announceChangedAddresses() {
	if r.eventBus == nil {
		return
	}
	r.localAddressMu.Lock()
	defer r.localAddressMu.Unlock()
	addresses, readErr := r.readLocalAddressesLocked()
	if !r.localAddressesOwed && maps.EqualFunc(addresses, r.localAddresses, slices.Equal[[]netip.Addr]) {
		r.localAddressesReadFailed = readErr != nil
		return
	}
	r.sendLocalAddressesLocked(addresses, readErr)
}

// readLocalAddressesLocked reads the addresses of every instance that runs BGP
// through readAddressTablePass. A table that cannot be read leaves what was last
// said of that instance: an empty answer would make bgp-rib elect the routes it
// refused. readInstanceAddresses tells the operator. An instance that was never
// read is left out. Caller MUST hold r.localAddressMu.
func (r *Reactor) readLocalAddressesLocked() (map[string][]netip.Addr, error) {
	instances := r.activeInstances()
	byInstance, passErr := r.readAddressTablePass(instances)
	addresses := make(map[string][]netip.Addr, len(instances))
	for _, instance := range instances {
		if prefixes, ok := byInstance[instance]; ok {
			addresses[instance] = routerAddresses(prefixes)
			continue
		}
		if last, said := r.localAddresses[instance]; said {
			addresses[instance] = last
		}
	}
	return addresses, passErr
}

// sendLocalAddressesLocked sends addresses and records them as the last ones said.
// Caller MUST hold r.localAddressMu.
func (r *Reactor) sendLocalAddressesLocked(addresses map[string][]netip.Addr, readErr error) {
	event := bgpevents.LocalAddresses{Instances: make([]bgpevents.InstanceLocalAddresses, 0, len(addresses))}
	for _, instance := range slices.Sorted(maps.Keys(addresses)) {
		event.Instances = append(event.Instances, bgpevents.InstanceLocalAddresses{
			NetworkInstance: instance, Addresses: addresses[instance],
		})
	}
	_, err := localAddressesEvent.Emit(r.eventBus, event)
	r.localAddresses = addresses
	r.localAddressesOwed = err != nil
	r.localAddressesReadFailed = readErr != nil
	if err != nil {
		reactorLogger().Warn("bgp-rib was not told the addresses of this router, so it can elect a route whose next hop is an address that changed since",
			"code", bgpserver.CodeDoctorBGPPluginEventsUndelivered,
			"fix", bgpserver.PluginEventsUndeliveredFix, "error", err)
	}
}

// localAddressesRetryNeeded reports whether the last announcement failed to
// deliver or read every instance cleanly. Safe for concurrent use; the caller
// MUST NOT hold r.mu.
func (r *Reactor) localAddressesRetryNeeded() bool {
	r.localAddressMu.Lock()
	defer r.localAddressMu.Unlock()
	return r.localAddressesOwed || r.localAddressesReadFailed
}

// routerAddresses answers the addresses of prefixes that name this router wherever
// they are read, sorted and each one once: many interfaces can have the same address. A
// link-local address is left out: another router can hold the same one on another
// link, and a route it sends is not ours.
func routerAddresses(prefixes []netip.Prefix) []netip.Addr {
	addresses := make([]netip.Addr, 0, len(prefixes))
	for _, prefix := range prefixes {
		address := prefix.Addr().Unmap()
		if address.IsLinkLocalUnicast() {
			continue
		}
		addresses = append(addresses, address)
	}
	slices.SortFunc(addresses, netip.Addr.Compare)
	return slices.Compact(addresses)
}
