// Design: docs/architecture/bgp/interface-event-reactions.md -- a listener waits for an address the interfaces still owe
//
// The owed question lets BGP tell an address that is on its way from one that
// no interface will ever hold, without importing the interface component. The
// component registers the answer; InterfacePrefixes stays the read of what the
// kernel holds now.

package network

import (
	"net/netip"
	"sync"
)

// AddressOwedReader reports whether the interface configuration gives addr to
// an interface and its apply has not ended well yet. The zone of a link-local
// address names the interface. A caller can hold a lock of its own, so the
// reader MUST NOT block: it waits for no apply, no backend and no kernel.
type AddressOwedReader func(addr netip.Addr) bool

var addressOwed struct {
	sync.Mutex
	owed AddressOwedReader
}

// RegisterAddressOwed installs the one answer to "is this address still owed".
// The interface component calls it from its init(), so this package imports no
// component. A second registration, or a nil reader, is a build defect.
func RegisterAddressOwed(owed AddressOwedReader) {
	if owed == nil {
		panic("BUG: address owed reader registered as nil")
	}
	addressOwed.Lock()
	defer addressOwed.Unlock()
	if addressOwed.owed != nil {
		panic("BUG: address owed reader registered twice")
	}
	addressOwed.owed = owed
}

// AddressOwed reports whether the interfaces still owe addr, through the
// registered reader. A build without the interface component configures no
// address, so nothing is owed there. Safe for concurrent use.
func AddressOwed(addr netip.Addr) bool {
	addressOwed.Lock()
	owed := addressOwed.owed
	addressOwed.Unlock()
	// refuse-by-default: guards AddressOwed -- with no owner nothing is on its way, so BGP refuses the address
	if owed == nil {
		return false
	}
	return owed(addr)
}
