// Design: docs/architecture/ldp/mpls-ldp.md -- local FEC origination (AC-3)
// Related: lib.go -- EnsureLocal allocates the per-FEC local label
// Related: register.go -- OnStarted programs egress pop and advertises mappings
//
// An LSR originates label bindings for the FECs it is the egress for: its own
// LSR-ID (the router address other LSRs build LSPs toward) and the prefixes
// directly connected on the interfaces LDP runs on (RFC 5036 Section 1.3 -- the
// FEC "address prefix"). These are advertised downstream-unsolicited once a
// session is operational, and each gets an egress pop entry in the kernel FIB.
//
// LDP runs in-process (a goroutine sharing the daemon's iface backend), so it
// resolves the configured interfaces it advertises FECs for through the shared
// iface resolver (honoring the os-name / mac-match selectors). The all-interfaces
// reachability scan reads the address table of the default network instance instead
// (network.InterfaceAddrs), because it names no interface.
package ldp

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
)

// localFECs returns the FECs this LSR originates: the LSR-ID as a host route
// followed by the connected prefixes, normalised to their network address and
// de-duplicated. Invalid prefixes are dropped; order is stable (LSR-ID first).
func localFECs(lsrID netip.Addr, connected []netip.Prefix) []netip.Prefix {
	seen := make(map[string]struct{}, len(connected)+1)
	out := make([]netip.Prefix, 0, len(connected)+1)
	add := func(p netip.Prefix) {
		if !p.IsValid() {
			return
		}
		p = p.Masked()
		key := p.String()
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		out = append(out, p)
	}
	if lsrID.IsValid() {
		add(netip.PrefixFrom(lsrID, lsrID.BitLen()))
	}
	for _, p := range connected {
		add(p)
	}
	return out
}

// prefixFromIPNet converts a net.IPNet to a netip.Prefix, returning false for
// addresses that must not be advertised as FECs: loopback, link-local,
// unspecified and multicast.
func prefixFromIPNet(n *net.IPNet) (netip.Prefix, bool) {
	addr, ok := netip.AddrFromSlice(n.IP)
	if !ok {
		return netip.Prefix{}, false
	}
	ones, _ := n.Mask.Size()
	return advertisablePrefix(addr, ones)
}

// advertisableAddr unmaps addr and reports whether it may be advertised as a
// local interface address or FEC prefix (RFC 5036 Section 1.3 / Section 3.5.5).
func advertisableAddr(addr netip.Addr) (netip.Addr, bool) {
	addr = addr.Unmap()
	if !addr.IsValid() {
		return netip.Addr{}, false
	}
	if addr.IsLoopback() {
		return netip.Addr{}, false
	}
	if addr.IsLinkLocalUnicast() {
		return netip.Addr{}, false
	}
	if addr.IsUnspecified() {
		return netip.Addr{}, false
	}
	if addr.IsMulticast() {
		return netip.Addr{}, false
	}
	return addr, true
}

// advertisablePrefix normalizes addr/ones to a masked prefix and reports whether
// it may be advertised as a FEC: loopback, link-local, unspecified and multicast
// addresses are excluded (RFC 5036 Section 1.3 address prefixes).
func advertisablePrefix(addr netip.Addr, ones int) (netip.Prefix, bool) {
	clean, ok := advertisableAddr(addr)
	if !ok {
		return netip.Prefix{}, false
	}
	return netip.PrefixFrom(clean, ones).Masked(), true
}

// allConnectedPrefixes returns the connected prefixes across all interfaces of the
// default network instance, used to test whether a candidate next hop is directly
// reachable. A read that fails is reported and yields nil, so no candidate counts as
// directly reachable (pickNextHop).
func allConnectedPrefixes() []netip.Prefix {
	addrs, err := network.InterfaceAddrs()
	if err != nil {
		reportAddressesUnread(logger(), err)
		return nil
	}
	out := make([]netip.Prefix, 0, len(addrs))
	for _, a := range addrs {
		if ipNet, ok := a.(*net.IPNet); ok {
			if p, ok := prefixFromIPNet(ipNet); ok {
				out = append(out, p)
			}
		}
	}
	return out
}

// pickNextHop chooses the IP next hop for a label binding. The session transport
// address is preferred when it is directly connected (the common single-hop case);
// otherwise the first peer interface address (from its Address message) that lies
// on a local connected subnet is used; failing both, the transport address is
// returned as a last resort.
func pickNextHop(transport netip.Addr, peerAddrs []netip.Addr, localPrefixes []netip.Prefix) netip.Addr {
	covered := func(a netip.Addr) bool {
		if !a.IsValid() {
			return false
		}
		for _, p := range localPrefixes {
			if p.Contains(a) {
				return true
			}
		}
		return false
	}
	if covered(transport) {
		return transport
	}
	for _, a := range peerAddrs {
		if covered(a) {
			return a
		}
	}
	return transport
}

// ensureIfaceBackend loads the iface component's default backend when nothing
// else has. It is a package variable so a test can substitute it: the real one
// opens a netlink socket, which a unit test has no business doing.
var ensureIfaceBackend = iface.EnsureBackend

// errIfaceBackendUnavailable marks an interface read that failed because no
// iface backend could be loaded, so ifaceReadFix can name the config fix
// instead of the device check.
var errIfaceBackendUnavailable = errors.New("no interface backend could be loaded")

// ifaceBackendFix is the next step when no iface backend loads: this build
// has no default backend, or the default one failed to start.
const ifaceBackendFix = "configure an interface backend: interface { backend kernel; }"

// ifaceReadFix returns the operator's next step for an interface read that
// failed with err: the backend config when no backend loaded, otherwise a
// check that the device exists.
func ifaceReadFix(err error, ifName string) string {
	if errors.Is(err, errIfaceBackendUnavailable) {
		return ifaceBackendFix
	}
	if oe, ok := errors.AsType[*opererr.Error](err); ok {
		if fix := oe.Fix(); fix != "" {
			return fix
		}
	}
	return "check that the interface is configured and its device exists: ip link show " + ifName
}

// interfacePrefixes returns the advertisable connected prefixes of the named
// interface. A missing interface or read error returns the error to the caller.
func interfacePrefixes(name string) ([]netip.Prefix, error) {
	// An LDP-only config has no interface{} block, and the iface component
	// loads its backend from THAT block alone. Without one, iface.Addresses
	// fails "iface: no backend loaded" and LDP originates no label for the
	// connected prefixes. EnsureBackend loads the build-time default and is a
	// no-op when an explicit interface{} backend already loaded one, so
	// `interface { backend vpp }` still wins. OSPF and IS-IS do the same
	// (internal/plugins/ospf/transport/backend_linux.go resolveOSPFInterface).
	if err := ensureIfaceBackend(); err != nil {
		return nil, fmt.Errorf("interface %s: %w: %w", name, errIfaceBackendUnavailable, err)
	}
	addrs, err := iface.Addresses(name)
	if err != nil {
		return nil, fmt.Errorf("read addresses of interface %s: %w", name, err)
	}
	out := make([]netip.Prefix, 0, len(addrs))
	for _, a := range addrs {
		addr, perr := netip.ParseAddr(a.Address)
		if perr != nil {
			continue
		}
		if p, ok := advertisablePrefix(addr, a.PrefixLength); ok {
			out = append(out, p)
		}
	}
	return out, nil
}

// interfaceAddresses returns the advertisable host addresses of the named interface.
func interfaceAddresses(name string) ([]netip.Addr, error) {
	if err := ensureIfaceBackend(); err != nil {
		return nil, fmt.Errorf("interface %s: %w: %w", name, errIfaceBackendUnavailable, err)
	}
	addrs, err := iface.Addresses(name)
	if err != nil {
		return nil, fmt.Errorf("read addresses of interface %s: %w", name, err)
	}
	out := make([]netip.Addr, 0, len(addrs))
	for _, a := range addrs {
		addr, perr := netip.ParseAddr(a.Address)
		if perr != nil {
			continue
		}
		if clean, ok := advertisableAddr(addr); ok {
			out = append(out, clean)
		}
	}
	return out, nil
}

// localAddresses collects deduplicated advertisable host addresses from lsrID,
// transport, and every configured LDP interface, logging unreadable interfaces.
func localAddresses(lsrID, transport netip.Addr, ifNames []string, log *slog.Logger) []netip.Addr {
	out := make([]netip.Addr, 0, len(ifNames)+2)
	add := func(a netip.Addr) {
		clean, ok := advertisableAddr(a)
		if !ok {
			return
		}
		if slices.Contains(out, clean) {
			return
		}
		out = append(out, clean)
	}
	add(lsrID)
	add(transport)
	for _, name := range ifNames {
		addrs, err := interfaceAddresses(name)
		if err != nil {
			log.Warn("ldp: cannot read interface addresses, LDP omits its local addresses from Address messages",
				"code", codeLDPAddressesUnread, "interface", name, "error", err, "fix", ifaceReadFix(err, name))
			continue
		}
		for _, a := range addrs {
			add(a)
		}
	}
	return out
}

// filterAddressesForPeer returns addresses matching peerAddr's IP family
// (RFC 7552 Section 6.1.1), or all addresses when peerAddr is invalid.
func filterAddressesForPeer(addrs []netip.Addr, peerAddr netip.Addr) []netip.Addr {
	if !peerAddr.IsValid() {
		return slices.Clone(addrs)
	}
	peerIs4 := peerAddr.Unmap().Is4()
	out := make([]netip.Addr, 0, len(addrs))
	for _, a := range addrs {
		a = a.Unmap()
		if !a.IsValid() {
			continue
		}
		if a.Is4() != peerIs4 {
			continue
		}
		out = append(out, a)
	}
	return out
}
