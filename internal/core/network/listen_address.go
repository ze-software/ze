// Design: docs/architecture/behavior/peer-lifecycle.md — a listener on an address no interface holds, in the operator's terms
// Overview: listen_error.go — ListenError, which answers this refusal for EADDRNOTAVAIL
// Related: connected.go — interfaceAddressesInInstance, the addresses it names

package network

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// refusedAddressesNamedMax bounds the addresses one refusal names. A router with
// more has the count of the rest, and `show interface` lists them all.
const refusedAddressesNamedMax = 8

// interfaceAddresses reads the addresses of one network instance. It is a
// variable so a test can answer for the host.
var interfaceAddresses = interfaceAddressesInInstance

// addressRefusal explains EADDRNOTAVAIL: no interface of the site's network
// instance holds the address. It names the addresses the instance has. When
// exactly one of them is in the network of the site's far end, the fix sets it.
// Otherwise only the operator can choose, so the fix names the setting and
// leaves its value open: Ze never proposes an address it guessed.
func addressRefusal(site ListenSite, problem string, cause error) *opererr.Error {
	configured := site.Endpoint.Addr().Unmap()
	var why, fix textbuf.Buffer
	why.Str("no interface ")
	router := "This router"
	if isDefaultInstance(site.Instance) {
		why.Str("on this host")
	} else {
		why.Str("in network instance ").Str(site.Instance)
		router = "That network instance"
	}
	if site.AddressComing {
		why.Str(" can use the address ").Addr(configured).Str(" yet")
		return opererr.Wrap(cause, problem, why.String(), "ze show interface")
	}

	held, err := interfaceAddresses(site.Instance)
	if holder, found := holderOf(held, configured); found {
		return heldRefusal(problem, configured, holder, cause)
	}
	if site.AddressConfigured {
		why.Str(" has the address ").Addr(configured).
			Str(" yet. The interface configuration has it, so the listener can open once the address is in place")
		return opererr.Wrap(cause, problem, why.String(), "ze show interface")
	}
	why.Str(" holds the address ").Addr(configured).Str(". ")
	if err != nil {
		why.Str("Ze cannot list the addresses to use in its place (").Err(err).Str("). ")
	} else {
		held = bindableAddresses(held, configured)
		writeAddresses(&why, router, configured, held)
	}

	if site.AddressSetting == "" {
		why.Str("Check with `show interface`")
		fix.Str("add ").Addr(configured).Str(" to an interface, or configure an address that an interface has")
		return opererr.Wrap(cause, problem, why.String(), fix.String())
	}
	fix.Str("set ").Str(site.AddressSetting).Byte(' ')
	if local, found := addressFacing(held, site.Remote); found {
		why.Addr(local).Str(" is in the network of ").Addr(site.Remote.Unmap()).
			Str(": use it, or add ").Addr(configured).Str(" to an interface")
		return opererr.Wrap(cause, problem, why.String(), fix.Addr(local).String())
	}
	why.Str("Check with `show interface`, then use one that an interface has, or add ").
		Addr(configured).Str(" to an interface")
	return opererr.Wrap(cause, problem, why.String(), fix.Str("<address>").String())
}

// holderOf answers the interface of held that has configured. A zone names the
// one interface that counts.
func holderOf(held []InterfaceAddress, configured netip.Addr) (InterfaceAddress, bool) {
	zone := configured.Zone()
	for _, candidate := range held {
		if candidate.Prefix.Addr() != configured.WithZone("") {
			continue
		}
		if zone == "" {
			return candidate, true
		}
		if zone == candidate.Interface {
			return candidate, true
		}
	}
	return InterfaceAddress{}, false
}

// heldRefusal explains a refusal of an address that holder has. An IPv6 address
// that another host on the link has too stays in the table, and the kernel lets no
// socket use it. Any other address came after the bind and before this read, so the
// same request now works. Another address of this router would hide either cause, so
// the fix proposes none.
func heldRefusal(problem string, configured netip.Addr, holder InterfaceAddress, cause error) *opererr.Error {
	var why, fix textbuf.Buffer
	if !holder.Unusable {
		why.Str("the interface ").Str(holder.Interface).Str(" has the address ").Addr(configured).
			Str(" now, and did not have it when Ze asked for it")
		return opererr.Wrap(cause, problem, why.String(), "commit the change again, or start Ze again")
	}
	why.Str("the interface ").Str(holder.Interface).Str(" has the address ").Addr(configured).
		Str(", but the kernel lets no program use it. An IPv6 address is in this state while duplicate address detection runs, ").
		Str("and stays in it when another host on the link has the same address. Check with `show interface`")
	fix.Str("remove ").Addr(configured).Str(" from the other host that has it, or configure another address on ").Str(holder.Interface)
	return opererr.Wrap(cause, problem, why.String(), fix.String())
}

// bindableAddresses answers the addresses of held that could take the place of
// configured: usable now, of the same family, and a loopback or a link-local one
// only when configured is one too, because no other host reaches the first and the
// second needs its interface beside it.
func bindableAddresses(held []InterfaceAddress, configured netip.Addr) []InterfaceAddress {
	kept := make([]InterfaceAddress, 0, len(held))
	for _, candidate := range held {
		if candidate.Unusable {
			continue
		}
		addr := candidate.Prefix.Addr()
		if addr.Is4() != configured.Is4() {
			continue
		}
		if addr.IsLoopback() != configured.IsLoopback() {
			continue
		}
		if addr.IsLinkLocalUnicast() != configured.IsLinkLocalUnicast() {
			continue
		}
		kept = append(kept, candidate)
	}
	return kept
}

// writeAddresses writes the sentence that names held, the addresses that could
// take the place of configured.
func writeAddresses(why *textbuf.Buffer, router string, configured netip.Addr, held []InterfaceAddress) {
	why.Str(router).Str(" has ")
	if len(held) == 0 {
		family := "IPv6"
		if configured.Is4() {
			family = "IPv4"
		}
		why.Str("no other ").Str(family).Str(" address to use. ")
		return
	}
	named := min(len(held), refusedAddressesNamedMax)
	for i := range named {
		if i > 0 {
			why.Str(", ")
		}
		why.Prefix(held[i].Prefix).Str(" on ").Str(held[i].Interface)
	}
	if rest := len(held) - named; rest > 0 {
		why.Str(", and ").Int(int64(rest)).Str(" more")
	}
	why.Str(". ")
}

// addressFacing answers the one address of held whose network holds remote. Two
// different addresses there, or none, answer false: Ze cannot tell which one the
// operator means. A link-local remote says nothing, because every interface is in
// its network.
func addressFacing(held []InterfaceAddress, remote netip.Addr) (netip.Addr, bool) {
	remote = remote.Unmap()
	// refuse-by-default: guards addressRefusal -- with no far end to compare, no address is the right one
	if !remote.IsValid() {
		return netip.Addr{}, false
	}
	if remote.IsLinkLocalUnicast() {
		return netip.Addr{}, false
	}
	var facing netip.Addr
	for _, candidate := range held {
		addr := candidate.Prefix.Addr()
		if !candidate.Prefix.Contains(remote) {
			continue
		}
		if addr == remote {
			continue
		}
		if addr == facing {
			continue
		}
		if facing.IsValid() {
			return netip.Addr{}, false
		}
		facing = addr
	}
	return facing, facing.IsValid()
}
