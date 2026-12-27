// Design: docs/architecture/bgp/interface-event-reactions.md -- which addresses the interfaces still owe
//
// With the VPP backend a commit can report success before its addresses exist:
// VPP can still be starting, and Linux gets each address through the pair of
// the VPP interface. BGP opens its listeners meanwhile, so it asks here, through
// network.AddressOwed and network.AddressOwedInInstance, whether an address is
// on its way (register.go).

package iface

import (
	"net/netip"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

// owedAddresses is the addresses that the configuration gives to an interface
// in each network instance ("" for default, or the named VRF), and whose apply
// has not ended well. Each map is keyed by instance, then by interface name.
//
// Its lock is a leaf: BGP asks under the lock of its reactor, and applyMu is
// held for as long as a whole apply takes. Nothing here may wait for either.
type owedAddresses struct {
	mu sync.Mutex
	// commit is the addresses of the commit that runs now.
	commit map[string]map[string][]netip.Addr
	// deferred is the addresses of the config that owedApply names.
	deferred map[string]map[string][]netip.Addr
	// started says that every plugin of the start of Ze is ready.
	started bool
	// withheld is the addresses that the start withdrew. The interfaces have
	// their configuration before BGP opens its listeners, so BGP would refuse
	// the start over an address that a commit would have refused alone. They
	// count as owed until started.
	withheld map[string]map[string][]netip.Addr
}

var addressesOwed owedAddresses

// owes reports whether addr is still owed in the default network instance. A
// zone names the interface that the configuration gives the address to.
func (o *owedAddresses) owes(addr netip.Addr) bool {
	return o.owesInInstance("", addr)
}

// owesInInstance reports whether addr is still owed in instance ("" or
// "default" for the default network instance, or a named VRF). A zone names the
// interface that the configuration gives the address to.
func (o *owedAddresses) owesInInstance(instance string, addr netip.Addr) bool {
	if instance == networkinstance.DefaultName {
		instance = ""
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if namesOwedAddress(o.commit[instance], addr) {
		return true
	}
	if namesOwedAddress(o.deferred[instance], addr) {
		return true
	}
	return namesOwedAddress(o.withheld[instance], addr)
}

func namesOwedAddress(owed map[string][]netip.Addr, addr netip.Addr) bool {
	zone := addr.Zone()
	bare := addr.WithZone("").Unmap()
	for name, addrs := range owed {
		if zone != "" && zone != name {
			continue
		}
		if slices.Contains(addrs, bare) {
			return true
		}
	}
	return false
}

// begin says that the commit, or the apply, of cfg starts: what cfg names is
// owed until end.
func (o *owedAddresses) begin(cfg *ifaceConfig) {
	owed := owedBy(cfg)
	o.mu.Lock()
	defer o.mu.Unlock()
	o.commit = owed
}

// end says that the commit, or the apply, is over. What it could not bring to
// the data plane is in owedApply, which followOwedApply reads.
func (o *owedAddresses) end() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.commit = nil
}

// followOwedApply makes the deferred addresses those of owedApply, and none
// when no apply is owed. It MUST run after each change of owedApply, with
// applyMu held.
func (o *owedAddresses) followOwedApply() {
	owed := owedBy(owedApply.cfg)
	o.mu.Lock()
	defer o.mu.Unlock()
	o.deferred = owed
}

// applying is begin for applyConfig. The answer ends it, and MUST run with
// applyMu held.
func (o *owedAddresses) applying(cfg *ifaceConfig) (applied func()) {
	o.begin(cfg)
	return func() {
		// In this order, so an address of a deferred apply is owed throughout.
		o.followOwedApply()
		o.end()
	}
}

// withdraw says that the addresses of the interface name will not reach Ze's
// Linux, although the apply goes on: the interface got no Linux side, or one
// outside Ze's network namespace (host_side_apply.go). They stay withdrawn until
// the next commit or owed apply names them again. While Ze starts they are
// withheld instead: BGP then runs with its other peers and reports the listener.
func (o *owedAddresses) withdraw(name string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for instance, byIface := range o.commit {
		if !o.started {
			if addrs, found := byIface[name]; found {
				if o.withheld == nil {
					o.withheld = make(map[string]map[string][]netip.Addr)
				}
				if o.withheld[instance] == nil {
					o.withheld[instance] = make(map[string][]netip.Addr)
				}
				o.withheld[instance][name] = addrs
			}
		}
		delete(byIface, name)
	}
	for _, byIface := range o.deferred {
		delete(byIface, name)
	}
}

// startEnded says that the listeners of the start are open or wait. From here on
// a withdrawn address is owed no longer, so a commit that adds a BGP neighbor on
// it is refused. A listener that waits already goes on waiting.
func (o *owedAddresses) startEnded() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.started, o.withheld = true, nil
}

// owedBy answers the addresses that an apply of cfg brings, grouped by network
// instance ("" for default, or the named VRF) and interface name. It is nil for
// the kernel backend, which has them in place when the apply returns.
func owedBy(cfg *ifaceConfig) map[string]map[string][]netip.Addr {
	if cfg == nil {
		return nil
	}
	if cfg.Backend != vppBackendName {
		return nil
	}
	// No device is bound yet, so each entry stands under its configured name.
	desired, _, _ := cfg.desiredState(nil)
	layout := cfg.instanceLayout(nil)
	owed := make(map[string]map[string][]netip.Addr)
	for name, cidrs := range desired {
		instance := layout.places[name].Instance
		for _, cidr := range cidrs {
			prefix, err := netip.ParsePrefix(cidr)
			// refuse-by-default: guards owedAddresses.owes -- an address that does not parse is never owed, and the apply reports it
			if err != nil {
				continue
			}
			if owed[instance] == nil {
				owed[instance] = make(map[string][]netip.Addr)
			}
			owed[instance][name] = append(owed[instance][name], prefix.Addr().Unmap())
		}
	}
	return owed
}
