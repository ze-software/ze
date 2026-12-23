//go:build integration && linux

// Design: docs/architecture/fib/fib-depth-4-srv6.md -- a changed distance retires the old priority in its own table.
// Related: srv6_integration_linux_test.go -- Service SID encapsulation on the wire.
// Related: backend_linux.go -- replaceOwnedRoute, which deletes the superseded priority.

package fibkernel

import (
	"net"
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/kernelrelease"
	"github.com/ze-software/ze/internal/core/report"
)

const (
	srv6RetireSID              = "2001:db8:5::1"
	srv6RetireMain             = 254
	srv6RetireVRF              = 1001
	srv6RetireDistance         = 20
	srv6RetireNewDistance      = 200
	srv6RetireForeignPriority  = 300
	srv6RetirePrivilegeReason  = "the kernel's SRv6 encapsulation support is probed in the initial user namespace"
	srv6RetireAttrTypeMask     = 0x3fff // rta_type without NLA_F_NESTED and NLA_F_NET_BYTEORDER
	srv6RetireRtnexthopAlignTo = 4
)

// srv6KernelRoute is one route as the kernel lists it: its priority, and each
// member as "gateway toward SID", in order.
type srv6KernelRoute struct {
	priority uint32
	members  []string
}

// srv6KernelRoutes reads the routes fib-kernel holds for prefix in table. It
// decodes the kernel's own answer, because the netlink library leaves the SRv6
// encapsulation of an equal-cost member out of what it lists. IPv6 can list the
// members of one route apart, so entries of one priority are joined.
func srv6KernelRoutes(t *testing.T, prefix netip.Prefix, table uint32) []srv6KernelRoute {
	t.Helper()
	family := uint8(unix.AF_INET6)
	if prefix.Addr().Is4() {
		family = unix.AF_INET
	}
	request := nl.NewNetlinkRequest(unix.RTM_GETROUTE, unix.NLM_F_DUMP)
	request.AddData(&nl.RtMsg{Family: family})
	replies, err := request.Execute(unix.NETLINK_ROUTE, unix.RTM_NEWROUTE)
	require.NoError(t, err)

	byPriority := map[uint32][]string{}
	for _, reply := range replies {
		header := nl.DeserializeRtMsg(reply)
		if header.Protocol != rtprotZE || int(header.Dst_len) != prefix.Bits() {
			continue
		}
		attrs := srv6RouteAttrs(t, reply[unix.SizeofRtMsg:])
		dst, ok := netip.AddrFromSlice(attrs[unix.RTA_DST])
		if !ok || dst != prefix.Addr() || nl.NativeEndian().Uint32(attrs[unix.RTA_TABLE]) != table {
			continue
		}
		var priority uint32
		if value := attrs[unix.RTA_PRIORITY]; value != nil {
			priority = nl.NativeEndian().Uint32(value)
		}
		if group := attrs[unix.RTA_MULTIPATH]; group != nil {
			byPriority[priority] = append(byPriority[priority], srv6GroupMembers(t, group)...)
			continue
		}
		byPriority[priority] = append(byPriority[priority], srv6Member(t, attrs))
	}

	routes := make([]srv6KernelRoute, 0, len(byPriority))
	for priority, members := range byPriority {
		slices.Sort(members)
		routes = append(routes, srv6KernelRoute{priority: priority, members: members})
	}
	slices.SortFunc(routes, func(a, b srv6KernelRoute) int { return int(a.priority) - int(b.priority) })
	return routes
}

func srv6RouteAttrs(t *testing.T, raw []byte) map[uint16][]byte {
	t.Helper()
	parsed, err := nl.ParseRouteAttr(raw)
	require.NoError(t, err)
	attrs := make(map[uint16][]byte, len(parsed))
	for _, attr := range parsed {
		attrs[attr.Attr.Type&srv6RetireAttrTypeMask] = attr.Value
	}
	return attrs
}

// srv6GroupMembers splits an RTA_MULTIPATH value into its rtnexthop entries.
func srv6GroupMembers(t *testing.T, group []byte) []string {
	t.Helper()
	var members []string
	for len(group) >= unix.SizeofRtNexthop {
		length := int(nl.NativeEndian().Uint16(group[0:2]))
		require.GreaterOrEqual(t, length, unix.SizeofRtNexthop)
		require.LessOrEqual(t, length, len(group))
		members = append(members, srv6Member(t, srv6RouteAttrs(t, group[unix.SizeofRtNexthop:length])))
		next := (length + srv6RetireRtnexthopAlignTo - 1) &^ (srv6RetireRtnexthopAlignTo - 1)
		group = group[min(next, len(group)):]
	}
	return members
}

func srv6Member(t *testing.T, attrs map[uint16][]byte) string {
	t.Helper()
	gateway, ok := netip.AddrFromSlice(attrs[unix.RTA_GATEWAY])
	require.True(t, ok, "the kernel lists a member without a gateway")
	encapType := attrs[unix.RTA_ENCAP_TYPE]
	if len(encapType) < 2 || nl.NativeEndian().Uint16(encapType) != nl.LWTUNNEL_ENCAP_SEG6 {
		return gateway.String() + " without SRv6"
	}
	encap := &netlink.SEG6Encap{}
	require.NoError(t, encap.Decode(attrs[unix.RTA_ENCAP]))
	require.Len(t, encap.Segments, 1)
	return gateway.String() + " toward " + encap.Segments[0].String()
}

// requireSRv6Encap skips on a stock kernel built without seg6 encapsulation and
// fails on Ze's kernel, which must carry it.
func requireSRv6Encap(t *testing.T) {
	t.Helper()
	release := kernelRelease(t)
	probe := kernelcap.SRv6Encap()
	if probe.State == kernelcap.StatePresent {
		return
	}
	if probe.State == kernelcap.StateAbsent && !kernelrelease.IsZe(release) {
		t.Skipf("stock kernel %s lacks CONFIG_IPV6_SEG6_LWTUNNEL (%v)", release, probe.Reason)
	}
	t.Fatalf("kernel %s: srv6-encap probe answered %v (%v), want present", release, probe.State, probe.Reason)
}

// VALIDATES: AC-26 -- 10.4.0.0/16 and 2001:db8:4::/48 are in tables 254 and 1001
// toward one Service SID at distance 20. When the distance in table 1001 becomes
// 200, table 1001 holds one Ze route per prefix, at priority 200, with every
// member encapsulated toward the SID; the priority 20 route is gone from it;
// table 254 keeps its own at priority 20; and another program's route for the
// prefix in table 1001 stays. Run with one next hop and with two.
// PREVENTS: the old priority forwarding beside the new one, and the change in
// one table reaching the route of another.
func TestKernelSRv6DistanceChangeRetiresOldPriority(t *testing.T) {
	skipWithoutInitNamespacePrivilege(t, srv6RetirePrivilegeReason)
	requireSRv6Encap(t)
	for _, tc := range []struct {
		name, prefix string
		gateways     []string
	}{
		{"IPv4 one next hop", "10.4.0.0/16", []string{"198.18.83.1"}},
		{"IPv4 two next hops", "10.4.0.0/16", []string{"198.18.83.1", "198.18.83.2"}},
		{"IPv6 one next hop", "2001:db8:4::/48", []string{"2001:db8:83::1"}},
		{"IPv6 two next hops", "2001:db8:4::/48", []string{"2001:db8:83::1", "2001:db8:83::2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withScopeBackend(t, func(backend *netlinkBackend, h *netlink.Handle, indices [2]int) {
				report.ResetForTest()
				defer report.ResetForTest()
				prefix := netip.MustParsePrefix(tc.prefix)
				addSRv6RetireAddress(t, h, indices[0])
				require.NoError(t, h.RouteAdd(&netlink.Route{
					Dst:       &net.IPNet{IP: prefix.Addr().AsSlice(), Mask: net.CIDRMask(prefix.Bits(), prefix.Addr().BitLen())},
					LinkIndex: indices[0], Protocol: foreignProtocol,
					Priority: srv6RetireForeignPriority, Table: srv6RetireVRF,
				}), "install another program's route")

				entry := incomingChange{
					Action: routeaction.Add, Prefix: prefix, NextHop: netip.MustParseAddr(tc.gateways[0]),
					SRv6SID: netip.MustParseAddr(srv6RetireSID), Protocol: "bgp",
					Distance: srv6RetireDistance, TableID: srv6RetireMain,
				}
				members := make([]string, 0, len(tc.gateways))
				for i, gateway := range tc.gateways {
					members = append(members, gateway+" toward "+srv6RetireSID)
					if i > 0 {
						entry.ECMPPaths = append(entry.ECMPPaths, events.ECMPPath{NextHop: netip.MustParseAddr(gateway)})
					}
				}
				payload := makeSysribPayload
				if prefix.Addr().Is6() {
					payload = makeIPv6SysribPayload
				}
				oldPriority := []srv6KernelRoute{{priority: srv6RetireDistance, members: members}}
				newPriority := []srv6KernelRoute{{priority: srv6RetireNewDistance, members: members}}

				// This test is about the priorities the kernel keeps, not about where it
				// forwards. TestSRv6RouteInInstanceNeedsPatch covers a kernel with no
				// patch 0014, on which table 1001 would get no SRv6 route.
				backend.srv6Patch.probe = func() kernelcap.Result {
					return kernelcap.Result{State: kernelcap.StatePresent}
				}
				writer := newFIBKernel(backend)
				writer.processEvent(payload([]incomingChange{entry}))
				entry.TableID = srv6RetireVRF
				writer.processEvent(payload([]incomingChange{entry}))
				require.Empty(t, report.Errors(0), "the installation raised FIB errors")
				require.Equal(t, oldPriority, srv6KernelRoutes(t, prefix, srv6RetireMain), "table 254 before the change")
				require.Equal(t, oldPriority, srv6KernelRoutes(t, prefix, srv6RetireVRF), "table 1001 before the change")

				entry.Action = routeaction.Update
				entry.Distance = srv6RetireNewDistance
				writer.processEvent(payload([]incomingChange{entry}))

				require.Empty(t, report.Errors(0), "the distance change raised FIB errors")
				require.Equal(t, newPriority, srv6KernelRoutes(t, prefix, srv6RetireVRF), "table 1001 after the change")
				require.Equal(t, oldPriority, srv6KernelRoutes(t, prefix, srv6RetireMain), "table 254 after the change")
				requireSRv6RetireForeignRoute(t, h, prefix)
			})
		})
	}
}

// addSRv6RetireAddress gives the device the subnet of the IPv6 gateways;
// withScopeBackend already gave it the IPv4 one.
func addSRv6RetireAddress(t *testing.T, h *netlink.Handle, index int) {
	t.Helper()
	link, err := h.LinkByIndex(index)
	require.NoError(t, err)
	address, err := netlink.ParseAddr("2001:db8:83::254/64")
	require.NoError(t, err)
	address.Flags = unix.IFA_F_NODAD
	require.NoError(t, h.AddrAdd(link, address))
}

func requireSRv6RetireForeignRoute(t *testing.T, h *netlink.Handle, prefix netip.Prefix) {
	t.Helper()
	family := netlink.FAMILY_V6
	if prefix.Addr().Is4() {
		family = netlink.FAMILY_V4
	}
	routes, err := h.RouteListFiltered(family, &netlink.Route{Table: srv6RetireVRF, Protocol: foreignProtocol},
		netlink.RT_FILTER_TABLE|netlink.RT_FILTER_PROTOCOL)
	require.NoError(t, err)
	require.Len(t, routes, 1, "another program's route in table 1001")
	require.Equal(t, prefix.String(), routes[0].Dst.String())
	require.Equal(t, srv6RetireForeignPriority, routes[0].Priority)
}
