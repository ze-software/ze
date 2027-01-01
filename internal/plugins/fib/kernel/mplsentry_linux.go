//go:build linux

// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- Linux kernel AF_MPLS swap/pop programming
// Related: mplsentry.go -- mplsBackend interface and dispatch
// Related: nexthop_linux.go -- sibling rich-route (push) programming
//
// AF_MPLS routes are keyed by the incoming label (MPLSDst). A swap carries an
// outgoing label stack (NewDst = MPLSDestination); a pop carries none. The next
// hop is expressed with RTA_VIA (netlink.Via) because the route family is MPLS
// while the next hop is an IPv4/IPv6 address. Requires CAP_NET_ADMIN.
package fibkernel

import (
	"cmp"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/kernelcap"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/nldump"
)

func (n *netlinkBackend) addMPLSSwap(inLabel uint32, outLabels []uint32, nextHop netip.Addr, popTableID, pathMTU uint32, replace bool) error {
	n.contexts.mu.Lock()
	defer n.contexts.mu.Unlock()
	if n.contexts.closed {
		return errors.New("mpls label: backend closed")
	}
	if uint64(pathMTU) > maxNetlinkInt {
		return fmt.Errorf("mpls path MTU %d exceeds the netlink attribute integer range", pathMTU)
	}
	// An AF_MPLS route is keyed by the incoming label, and the kernel indexes it
	// into a table whose size defaults to 0. Repair that before the entry goes
	// in, not after (labelspace_linux.go).
	ensureLabelSpace()

	il := int(inLabel)
	route := &netlink.Route{
		Family:   unix.AF_MPLS,
		Protocol: rtprotZE,
		MPLSDst:  &il,
		MTU:      n.transitRouteMTU(pathMTU),
	}
	if len(outLabels) > 0 {
		labels := make([]int, len(outLabels))
		for i, l := range outLabels {
			labels[i] = int(l)
		}
		route.NewDst = &netlink.MPLSDestination{Labels: labels}
	}
	if nextHop.IsValid() {
		index, err := n.resolveMPLSNextHop(nextHop)
		if err != nil {
			return fmt.Errorf("mpls in-label %d next hop: %w", inLabel, err)
		}
		route.LinkIndex = index
		nextHop = nextHop.Unmap()
		af := unix.AF_INET
		if nextHop.Is6() {
			af = unix.AF_INET6
		}
		route.Via = &netlink.Via{AddrFamily: af, Addr: nextHop.AsSlice()}
	} else {
		index, err := n.resolvePopDevice(inLabel, popTableID)
		if err != nil {
			return err
		}
		route.LinkIndex = index
	}
	// The first install is exclusive even if another writer uses our protocol
	// number. Only a source-owned update can request Replace, and an external
	// protocol that took the label since then must remain untouched.
	if replace {
		owned, err := n.mplsSwapOwned(inLabel)
		if err != nil {
			return err
		}
		replace = owned
	}
	var err error
	if replace {
		err = n.handle.RouteReplace(route)
	} else {
		err = n.handle.RouteAdd(route)
	}
	if err != nil {
		return fmt.Errorf("mpls label install in-label %d: %w", inLabel, err)
	}
	return nil
}

// resolvePopDevice selects the Linux output interface for an unaddressed MPLS
// egress pop: loopback for default-table lookup (0 or 254), or the owning VRF
// master device (l3mdev) for VRF tables (1000..1999).
func (n *netlinkBackend) resolvePopDevice(inLabel, popTableID uint32) (int, error) {
	if popTableID == 0 {
		return n.loopbackIndex(inLabel)
	}
	if popTableID == networkinstance.DefaultTableID {
		return n.loopbackIndex(inLabel)
	}
	return n.resolveVRFDevice(popTableID)
}

func (n *netlinkBackend) loopbackIndex(inLabel uint32) (int, error) {
	// Egress disposition into the default table: Linux requires an output
	// device on every AF_MPLS route, so emit it out loopback to re-inject the
	// popped packet into the IP receive path.
	lo, err := n.handle.LinkByName("lo")
	if err != nil {
		return 0, fmt.Errorf("mpls pop in-label %d: loopback lookup: %w", inLabel, err)
	}
	return lo.Attrs().Index, nil
}

// resolveVRFDevice finds the single Linux VRF master device whose Table equals
// popTableID. It fails closed when zero or multiple VRF devices match so a VRF
// pop never falls back to loopback or an unintended table.
func (n *netlinkBackend) resolveVRFDevice(popTableID uint32) (int, error) {
	links, err := n.handle.LinkList()
	if err != nil {
		return 0, fmt.Errorf("fib-kernel: list links for VRF table %d: %w", popTableID, err)
	}
	matchedIdx := 0
	matches := 0
	for _, link := range links {
		vrf, isVRF := link.(*netlink.Vrf)
		if !isVRF {
			continue
		}
		if vrf.Table != popTableID {
			continue
		}
		matchedIdx = vrf.Attrs().Index
		matches++
	}
	if matches == 0 {
		return 0, fmt.Errorf("fib-kernel: no VRF device found for table %d", popTableID)
	}
	if matches > 1 {
		return 0, fmt.Errorf("fib-kernel: multiple VRF devices found for table %d", popTableID)
	}
	return matchedIdx, nil
}

func (n *netlinkBackend) delMPLSSwap(inLabel uint32) error {
	n.contexts.mu.Lock()
	defer n.contexts.mu.Unlock()
	if n.contexts.closed {
		return errors.New("mpls label: backend closed")
	}
	owned, err := n.mplsSwapOwned(inLabel)
	if err != nil {
		return err
	}
	if !owned {
		return nil
	}
	il := int(inLabel)
	route := &netlink.Route{
		Family:   unix.AF_MPLS,
		Protocol: rtprotZE,
		MPLSDst:  &il,
	}
	if err := n.handle.RouteDel(route); err != nil {
		return fmt.Errorf("mpls swap del in-label %d: %w", inLabel, err)
	}
	return nil
}

// mplsSwapOwned checks the kernel again before a retained source claim permits
// replacement or removal. An external protocol may have replaced the entry.
func (n *netlinkBackend) mplsSwapOwned(inLabel uint32) (bool, error) {
	label := int(inLabel)
	// The vendored RT_FILTER_DST falls back to IP-prefix comparison when MPLS
	// labels differ. Both IP destinations are nil for AF_MPLS, so that fallback
	// also admits unrelated labels. Select the label explicitly from the dump.
	routes, err := n.handle.RouteList(nil, unix.AF_MPLS)
	if err != nil {
		return false, fmt.Errorf("mpls label lookup in-label %d: %w", inLabel, err)
	}
	owned := false
	for i := range routes {
		if routes[i].MPLSDst == nil || *routes[i].MPLSDst != label {
			continue
		}
		if routes[i].Protocol != rtprotZE {
			return false, fmt.Errorf("mpls in-label %d belongs to another kernel protocol: %w", inLabel, unix.EEXIST)
		}
		owned = true
	}
	return owned, nil
}

// probeMPLSTable asks whether the kernel holds an AF_MPLS table, a var so a unit
// test answers for the host it runs on.
var probeMPLSTable = kernelcap.MPLS

// listZeMPLSSwaps lists every protocol-250 (rtproto.FIBKernel) AF_MPLS route
// currently present in the Linux kernel, in label order, and answers
// errMPLSNotSupported when the kernel holds no AF_MPLS table.
//
// A kernel without AF_MPLS can also answer the dump with no error and no MPLS
// route, which looks like an empty table, so an empty answer asks the probe. Only
// "absent" counts as no support: a probe that could not look leaves the kernel's
// own answer, no route, in place.
//
// The kernel is asked again when the table changed while it was read, as in
// listZeRoutes: an entry the dump lost would read as a label that is gone.
func (n *netlinkBackend) listZeMPLSSwaps() ([]installedMPLSSwap, error) {
	n.contexts.mu.Lock()
	defer n.contexts.mu.Unlock()
	if n.contexts.closed {
		return nil, errors.New("mpls label: backend closed")
	}
	routes, err := nldump.Complete(func() ([]netlink.Route, error) {
		return n.handle.RouteList(nil, unix.AF_MPLS)
	})
	if err != nil {
		if errors.Is(err, unix.EAFNOSUPPORT) {
			return nil, errMPLSNotSupported
		}
		if errors.Is(err, unix.EOPNOTSUPP) {
			return nil, errMPLSNotSupported
		}
		return nil, fmt.Errorf("mpls label list: %w", err)
	}
	if len(routes) == 0 && probeMPLSTable().State == kernelcap.StateAbsent {
		return nil, errMPLSNotSupported
	}
	seen := make(map[uint32]struct{})
	var swaps []installedMPLSSwap
	for i := range routes {
		if routes[i].Protocol != rtprotZE {
			continue
		}
		if routes[i].MPLSDst == nil {
			continue
		}
		dst := *routes[i].MPLSDst
		if dst < 0 {
			continue
		}
		if uint64(dst) > uint64(mplsfibevents.MaxLabel) {
			continue
		}
		label := uint32(dst)
		if _, dup := seen[label]; dup {
			continue
		}
		seen[label] = struct{}{}
		swaps = append(swaps, installedSwapOf(label, &routes[i]))
	}
	slices.SortFunc(swaps, func(a, b installedMPLSSwap) int { return cmp.Compare(a.inLabel, b.inLabel) })
	return swaps, nil
}

// installedSwapOf reads back what addMPLSSwap wrote: the outgoing stack from
// RTA_NEWDST, which the kernel leaves out for a pop, the next hop from RTA_VIA and
// the output device from RTA_OIF.
func installedSwapOf(label uint32, route *netlink.Route) installedMPLSSwap {
	swap := installedMPLSSwap{inLabel: label, device: route.LinkIndex, nextHops: 1}
	if len(route.MultiPath) > 0 {
		swap.nextHops = len(route.MultiPath)
	}
	if stack, ok := route.NewDst.(*netlink.MPLSDestination); ok && stack != nil {
		swap.outLabels = make([]uint32, len(stack.Labels))
		for i, out := range stack.Labels {
			swap.outLabels[i] = uint32(out) //nolint:gosec // netlink decodes each label from a 20-bit field.
		}
	}
	if via, ok := route.Via.(*netlink.Via); ok && via != nil {
		// netlink refuses an RTA_VIA that is not IPv4 or IPv6 before it gets here.
		if nextHop, valid := netip.AddrFromSlice(via.Addr); valid {
			swap.nextHop = nextHop
		}
	}
	return swap
}

// listMPLSDevices names every kernel device. A label popped out of lo is looked up
// in the main table, one popped out of a VRF device in the table of that VRF
// (resolvePopDevice), and any other device starts no lookup.
func (n *netlinkBackend) listMPLSDevices() (map[int]mplsDevice, error) {
	n.contexts.mu.Lock()
	defer n.contexts.mu.Unlock()
	if n.contexts.closed {
		return nil, errors.New("mpls label: backend closed")
	}
	links, err := nldump.Complete(n.handle.LinkList)
	if err != nil {
		return nil, fmt.Errorf("mpls label device list: %w", err)
	}
	devices := make(map[int]mplsDevice, len(links))
	for _, link := range links {
		device := mplsDevice{name: link.Attrs().Name}
		if vrf, ok := link.(*netlink.Vrf); ok {
			device.table = vrf.Table
		} else if device.name == "lo" {
			device.table = networkinstance.DefaultTableID
		}
		devices[link.Attrs().Index] = device
	}
	return devices, nil
}

// mplsZoneIndex returns the kernel ifindex of the link a next hop's zone names.
//
// A numeric zone is an ifindex already. A name is the Ze interface name a label source
// was configured with, as it is for the interface of an IP route (buildRichRoute), so it
// goes through the interface resolver, which applies the os-name and mac/match selectors.
// With no interface backend loaded there is no selector to apply: the name is the kernel
// device's own, and the backend's netlink handle answers it.
func (n *netlinkBackend) mplsZoneIndex(zone string) (int, error) {
	if index, parseErr := strconv.Atoi(zone); parseErr == nil {
		link, err := n.handle.LinkByIndex(index)
		if err != nil {
			return 0, err
		}
		return link.Attrs().Index, nil
	}
	if iface.GetBackend() != nil {
		return iface.ResolveLinuxIndex(zone)
	}
	link, err := n.handle.LinkByName(zone)
	if err != nil {
		return 0, err
	}
	return link.Attrs().Index, nil
}

// resolveMPLSNextHop returns the directly connected neighbor's device. A link-local
// address MUST retain its zone at this boundary: RTA_VIA carries only address
// bytes, so the zone becomes the route's output interface instead.
func (n *netlinkBackend) resolveMPLSNextHop(nextHop netip.Addr) (int, error) {
	nextHop = nextHop.Unmap()
	var options netlink.RouteGetOptions
	if zone := nextHop.Zone(); zone != "" {
		index, err := n.mplsZoneIndex(zone)
		if err != nil {
			return 0, fmt.Errorf("next-hop zone %s: %w", zone, err)
		}
		options.OifIndex = index
	} else if nextHop.Is6() && nextHop.IsLinkLocalUnicast() {
		return 0, errors.New("mpls: link-local next hop requires an interface zone")
	}
	routes, err := n.handle.RouteGetWithOptions(nextHop.WithZone("").AsSlice(), &options)
	if err != nil {
		return 0, fmt.Errorf("mpls next hop %s lookup: %w", nextHop, err)
	}
	if len(routes) != 1 {
		return 0, errors.New("mpls: next hop does not select one device")
	}
	route := &routes[0]
	if route.LinkIndex == 0 || route.Type != unix.RTN_UNICAST || len(route.Gw) != 0 || route.Encap != nil {
		return 0, errors.New("mpls: next hop is not directly connected")
	}
	if options.OifIndex != 0 && route.LinkIndex != options.OifIndex {
		return 0, errors.New("mpls: next-hop lookup selected another interface zone")
	}
	return route.LinkIndex, nil
}

// probeMPLSTransitMTU asks the kernel whether an AF_MPLS route may carry a path
// MTU, and a var so a unit test fakes the netlink reply. It asks in this
// process's own namespace, whose label space ensureLabelSpace has sized,
// because the daemon holds CAP_NET_ADMIN but not the CAP_SYS_ADMIN the
// enrolled probe (kernelcap.MPLSIPMTU) needs for its throwaway namespace.
var probeMPLSTransitMTU = kernelcap.MPLSIPMTUInThisNamespace

// transitRouteMTU returns the RTAX_MTU an AF_MPLS swap or pop carries for
// pathMTU: the path MTU on a kernel that accepts one, and none otherwise.
//
// Upstream Linux rejects RTA_METRICS on an AF_MPLS route (Linux limitation
// LL-MPLS-FORWARD-NO-PMTU, docs/architecture/linux-limitations.md); only a
// kernel carrying deploy/kernel/runtime/patches/0002-mpls-ip-mtu.patch accepts and
// enforces it. Sending the MTU to a stock kernel fails every transit install,
// so no transit LSP comes up (owner decision, 2026-10-08: install without it
// and warn). The kernel is asked once, at the first route that has a path MTU
// to carry, and an answer that is not "present" installs without one.
//
// MUST be called with n.contexts.mu held, after ensureLabelSpace: the probe
// addresses a label inside the label space.
func (n *netlinkBackend) transitRouteMTU(pathMTU uint32) int {
	if pathMTU == 0 {
		return 0
	}
	if n.transitMTU == kernelcap.StateUnspecified {
		n.transitMTU = askTransitMTU()
	}
	if n.transitMTU != kernelcap.StatePresent {
		return 0
	}
	return int(pathMTU)
}

// askTransitMTU runs the probe once and logs what the answer means for every
// transit route this process installs. It never returns StateUnspecified, so
// the kernel is not asked again.
func askTransitMTU() kernelcap.State {
	result := probeMPLSTransitMTU()
	switch result.State {
	case kernelcap.StatePresent:
		logger().Info("fib-kernel: the kernel enforces MPLS transit path MTU", "kernel", "CONFIG_MPLS_IP_MTU")
		return kernelcap.StatePresent
	case kernelcap.StateAbsent:
		logger().Warn("fib-kernel: this kernel cannot enforce an MPLS transit path MTU; "+
			"transit routes install without it, and an oversized labeled packet is dropped "+
			"by the kernel's MPLS forwarding instead of fragmented or answered with ICMP",
			"kernel", "CONFIG_MPLS_IP_MTU", "limitation", "LL-MPLS-FORWARD-NO-PMTU", "reason", result.Reason)
		return kernelcap.StateAbsent
	case kernelcap.StateUnknown, kernelcap.StateDenied, kernelcap.StateUnspecified:
		logger().Warn("fib-kernel: cannot determine whether the kernel enforces an MPLS transit path MTU; "+
			"transit routes install without it",
			"kernel", "CONFIG_MPLS_IP_MTU", "reason", result.Reason)
		return kernelcap.StateUnknown
	default:
		panic("BUG: invalid kernel capability state")
	}
}
