// Design: docs/architecture/ospf/ospf-af-unify.md -- interface address/identity helpers.
//
// These resolve an OSPF interface's live OS properties (IPv4 address, mask, MTU,
// ifindex) through the iface component, the inputs the engine feeds into the iface
// runtime config and LSA origination. They live apart from instance.go to keep that
// file within the size budget.
//
// RFC: standards/rfc/short/rfc5340.md (App A.4.7 / A.4.8 forwarding-address eligibility, sec 3.4.3
// Interface ID = MIB-II ifIndex)

package ospf

import (
	"net/netip"

	ifcomp "github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

const (
	interfaceFamilyIPv4 = "ipv4"
	interfaceFamilyIPv6 = "ipv6"
)

func interfaceNetworkMask(name string) [4]byte {
	// Passive / loopback interfaces skip the transport open that loads the iface
	// backend, so an OSPF-only config (no interface{} block) with only such
	// interfaces would otherwise read no backend here and originate a Router-LSA
	// advertising 0.0.0.0. Ensure the default backend is loaded (no-op otherwise).
	_ = ifcomp.EnsureBackend()
	addrs, err := ifcomp.Addresses(name)
	if err != nil {
		return [4]byte{}
	}
	for _, addr := range addrs {
		if addr.Family != interfaceFamilyIPv4 || addr.PrefixLength < 0 || addr.PrefixLength > 32 {
			continue
		}
		return maskFromPrefixLength(addr.PrefixLength)
	}
	return [4]byte{}
}

// interfaceIPv4Inventory belongs to one topology pass. Its zero has no addresses;
// the accompanying read error distinguishes an empty inventory from a failed read.
type interfaceIPv4Inventory struct {
	address           [4]byte
	mask              [4]byte
	secondaryPrefixes []netip.Prefix
}

// readInterfaceIPv4Inventory derives the primary address and mask together with
// secondary prefixes from one live read. Callers MUST use that paired outcome
// so a failed later lookup cannot replace a known subnet mask with zero.
// Prefixes retain host bits for loopback and PtMP host links.
// RFC 2328 Section 1.2: "It is possible for one physical network to be assigned
// multiple IP network/subnet numbers."
func readInterfaceIPv4Inventory(name string) (interfaceIPv4Inventory, error) {
	var inventory interfaceIPv4Inventory
	if err := ifcomp.EnsureBackend(); err != nil {
		return inventory, err
	}
	addrs, err := ifcomp.Addresses(name)
	if err != nil {
		return inventory, err
	}
	primaryFound := false
	for _, addr := range addrs {
		if addr.Family != interfaceFamilyIPv4 {
			continue
		}
		parsed, err := netip.ParseAddr(addr.Address)
		if err != nil {
			continue
		}
		if !parsed.Is4() {
			continue
		}
		prefix := netip.PrefixFrom(parsed, addr.PrefixLength)
		if !prefix.IsValid() {
			continue
		}
		mask := maskFromPrefixLength(addr.PrefixLength)
		if !primaryFound {
			inventory.address = parsed.As4()
			inventory.mask = mask
			primaryFound = true
			continue
		}
		if parsed.As4() == inventory.address {
			if mask == inventory.mask {
				continue
			}
		}
		inventory.secondaryPrefixes = append(inventory.secondaryPrefixes, prefix)
	}
	return inventory, nil
}

func interfaceIPv4Address(name string) [4]byte {
	// See interfaceNetworkMask: ensure the iface backend is loaded so a
	// passive/loopback-only OSPF config does not advertise 0.0.0.0.
	_ = ifcomp.EnsureBackend()
	addrs, err := ifcomp.Addresses(name)
	if err != nil {
		return [4]byte{}
	}
	for _, addr := range addrs {
		if addr.Family != interfaceFamilyIPv4 {
			continue
		}
		parsed, err := netip.ParseAddr(addr.Address)
		if err == nil && parsed.Is4() {
			return parsed.As4()
		}
	}
	return [4]byte{}
}

// v6UsableForwardingAddress reports whether addr may be advertised as an OSPFv3
// AS-External-LSA / NSSA-LSA forwarding address. RFC 5340 App A.4.7 forbids the IPv6
// Unspecified Address and any IPv6 Link-Local Address there, and App A.4.8 requires a
// global address for an NSSA-LSA an area border router propagates; loopback and multicast
// are likewise unroutable across the AS. It is the single eligibility rule
// interfaceIPv6ForwardingAddress applies to every candidate interface address.
func v6UsableForwardingAddress(addr netip.Addr) bool {
	if !addr.Is6() || addr.Is4In6() {
		return false
	}
	return !addr.IsLinkLocalUnicast() && !addr.IsLoopback() && !addr.IsUnspecified() && !addr.IsMulticast()
}

func interfaceIPv6ForwardingAddress(name string) ([16]byte, bool) {
	// See interfaceNetworkMask: ensure the iface backend is loaded, or an NSSA border
	// router whose interfaces skipped the transport open finds no global address and
	// propagates no forwarding address although the interface carries one.
	_ = ifcomp.EnsureBackend()
	addrs, err := ifcomp.Addresses(name)
	if err != nil {
		return [16]byte{}, false
	}
	for _, addr := range addrs {
		if addr.Family != interfaceFamilyIPv6 {
			continue
		}
		parsed, err := netip.ParseAddr(addr.Address)
		if err != nil || !v6UsableForwardingAddress(parsed) {
			continue
		}
		return parsed.As16(), true
	}
	return [16]byte{}, false
}

func interfaceMTU(name string) uint16 {
	infos, err := ifcomp.ListInterfaces()
	if err != nil {
		return 1500
	}
	for idx := range infos {
		info := &infos[idx]
		if info.Name != name && info.OsName != name {
			continue
		}
		if info.MTU <= 0 || info.MTU > 65535 {
			return 1500
		}
		return uint16(info.MTU)
	}
	return 1500
}

// interfaceIndex returns the live OS ifindex, the default OSPFv3 Interface ID
// (RFC 5340 sec 3.4.3). grInterfaceID substitutes a restored protocol ID after a
// graceful restart. It returns 0 when the interface is not found.
func interfaceIndex(name string) uint32 {
	infos, err := ifcomp.ListInterfaces()
	if err != nil {
		return 0
	}
	for idx := range infos {
		info := &infos[idx]
		if info.Name != name && info.OsName != name {
			continue
		}
		if info.Index > 0 {
			return uint32(info.Index)
		}
		return 0
	}
	return 0
}

func maskFromPrefixLength(prefix int) [4]byte {
	var mask uint32
	if prefix > 0 {
		mask = ^uint32(0) << uint(32-prefix)
	}
	return [4]byte{byte(mask >> 24), byte(mask >> 16), byte(mask >> 8), byte(mask)}
}

// allOnesMask is the /32 network mask.
var allOnesMask = [4]byte{255, 255, 255, 255}

// interfaceUnnumbered reports whether an OSPFv2 interface is an unnumbered
// point-to-point link: a point-to-point network whose IPv4 address is a /32.
// That is the shape iface `ipv4 unnumbered <donor>` installs (the donor address
// as a /32, as FRR does), and a /32 holds no subnet a neighbor can share, so
// the link has no address of its own in the RFC 2328 sense.
func interfaceUnnumbered(network networkType, mask [4]byte) bool {
	if network != types.NetworkPointToPoint {
		return false
	}
	return mask == allOnesMask
}

// helloNetworkMask is the Network Mask an OSPFv2 Hello carries on an interface.
//
// RFC 2328 Section 9.5: "On unnumbered point-to-point networks and on virtual
// links this field should be set to 0.0.0.0".
func helloNetworkMask(network networkType, mask [4]byte) [4]byte {
	if interfaceUnnumbered(network, mask) {
		return [4]byte{}
	}
	return mask
}
