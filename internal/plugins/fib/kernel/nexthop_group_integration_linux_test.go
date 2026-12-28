//go:build integration && linux

// Design: docs/architecture/core-design.md -- Linux nexthop objects and ECMP groups
// Related: nexthop_object_linux.go -- nexthopManager, rawNexthopNetlinkOps
// Related: nexthop_linux.go -- addRichRoute, replaceRichRoute, delRichRoute

package fibkernel

import (
	"encoding/binary"
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/test/userns"
)

func createNHTestLink(t *testing.T, h *netlink.Handle, name, v4CIDR, v6CIDR string) netlink.Link {
	t.Helper()
	dummy := &netlink.Dummy{LinkAttrs: netlink.LinkAttrs{Name: name}}
	require.NoError(t, h.LinkAdd(dummy))
	link, err := h.LinkByName(name)
	require.NoError(t, err)
	require.NoError(t, h.LinkSetUp(link))

	v4Addr, err := netlink.ParseAddr(v4CIDR)
	require.NoError(t, err)
	require.NoError(t, h.AddrAdd(link, v4Addr))

	if v6CIDR != "" {
		v6Addr, err := netlink.ParseAddr(v6CIDR)
		require.NoError(t, err)
		v6Addr.Flags = unix.IFA_F_NODAD
		addErr := h.AddrAdd(link, v6Addr)
		if addErr != nil && !errors.Is(addErr, unix.EAFNOSUPPORT) && !errors.Is(addErr, unix.EACCES) {
			require.NoError(t, addErr)
		}
	}
	return link
}

func createForeignNexthop(t *testing.T, id uint32, ifindex int, gw netip.Addr) {
	t.Helper()
	hdr := unix.Nhmsg{
		Family:   unix.AF_INET,
		Scope:    unix.RT_SCOPE_UNIVERSE,
		Protocol: 4, // RTPROT_STATIC (foreign)
	}
	req := nl.NewNetlinkRequest(unix.RTM_NEWNEXTHOP, unix.NLM_F_CREATE|unix.NLM_F_EXCL|unix.NLM_F_ACK)
	req.AddRawData(serializeNhmsg(hdr))
	req.AddData(nl.NewRtAttr(unix.NHA_ID, nl.Uint32Attr(id)))
	req.AddData(nl.NewRtAttr(unix.NHA_OIF, nl.Uint32Attr(uint32(ifindex)))) //nolint:gosec // kernel ifindex is positive
	ip4 := gw.As4()
	req.AddData(nl.NewRtAttr(unix.NHA_GATEWAY, ip4[:]))
	_, err := req.Execute(unix.NETLINK_ROUTE, 0)
	require.NoError(t, err)
}

func zeNexthopsFromDump(dumped []dumpedNexthop) []dumpedNexthop {
	var out []dumpedNexthop
	for _, nh := range dumped {
		if nh.protocol == uint8(rtprotZE) {
			out = append(out, nh)
		}
	}
	return out
}

func rawRouteHasMultipathAttr(t *testing.T, prefix netip.Prefix, table uint32) bool {
	t.Helper()
	family := uint8(unix.AF_INET)
	if prefix.Addr().Is6() {
		family = unix.AF_INET6
	}
	req := nl.NewNetlinkRequest(unix.RTM_GETROUTE, unix.NLM_F_DUMP)
	req.AddData(&nl.RtMsg{Family: family, Table: unix.RT_TABLE_UNSPEC, Protocol: uint8(rtprotZE)})
	msgs, err := req.Execute(unix.NETLINK_ROUTE, unix.RTM_NEWROUTE)
	require.NoError(t, err)
	for _, m := range msgs {
		if len(m) < unix.SizeofRtMsg {
			continue
		}
		hdr := nl.DeserializeRtMsg(m)
		if hdr.Protocol != uint8(rtprotZE) || int(hdr.Dst_len) != prefix.Bits() {
			continue
		}
		attrs, parseErr := nl.ParseRouteAttr(m[unix.SizeofRtMsg:])
		require.NoError(t, parseErr)
		var dst netip.Addr
		tbl := uint32(hdr.Table)
		hasMP := false
		for _, attr := range attrs {
			switch attr.Attr.Type & nlattrTypeMask {
			case unix.RTA_DST:
				dst, _ = netip.AddrFromSlice(attr.Value)
			case unix.RTA_TABLE:
				if len(attr.Value) >= 4 {
					tbl = binary.NativeEndian.Uint32(attr.Value[:4])
				}
			case unix.RTA_MULTIPATH:
				hasMP = true
			}
		}
		if dst == prefix.Addr() && tbl == table {
			return hasMP
		}
	}
	return false
}

// VALIDATES: AC-4 -- Real Linux kernel nexthop object & MPATH group lifecycle:
//   - RTM_NEWNEXTHOP members + NEXTHOP_GRP_TYPE_MPATH group created under rtprotZE
//   - Route carries RTA_NH_ID + RTA_PRIORITY without RTA_MULTIPATH
//   - Gateway-only NHA_OIF resolution via RouteGetWithOptions
//   - IPv4-via-IPv6 (AF_INET6 member) and per-member MPLS NHA_ENCAP
//   - Group update replaces RTA_NH_ID cleanly without cascade route drop
//   - Withdraw and flush leave zero rtprotZE nexthop objects while preserving foreign NHs
//
// PREVENTS: Broken RTM_NEWNEXTHOP wire encoding, kernel EBUSY on teardown,
// cascade route drops on update, or leaked rtprotZE nexthop objects.
func TestKernelNexhopGroupIntegration(t *testing.T) {
	if !userns.Enter(t) {
		return
	}

	t.Run("ECMP nexthop group lifecycle IPv4-via-IPv6 update withdraw and flush", func(t *testing.T) {
		withNetNS(t, func() {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)

			h, err := netlink.NewHandle()
			require.NoError(t, err)
			defer h.Close()
			addLoopback(t, h)

			link0 := createNHTestLink(t, h, "zenh0", "192.0.2.1/24", "2001:db8:10::1/64")
			createNHTestLink(t, h, "zenh1", "198.51.100.1/24", "2001:db8:11::1/64")
			createNHTestLink(t, h, "zenh2", "203.0.113.1/24", "")

			// Create a low foreign operator nexthop ID that Ze must never touch.
			const foreignNHID uint32 = 10
			createForeignNexthop(t, foreignNHID, link0.Attrs().Index, netip.MustParseAddr("192.0.2.99"))

			backend := &netlinkBackend{handle: h}
			fk := newFIBKernel(backend)
			ops := rawNexthopNetlinkOps{}

			// 1. Install ECMP route via gateway-only IPv4 + IPv4-via-IPv6 (on-link).
			pfx := netip.MustParsePrefix("10.200.0.0/24")
			entry := incomingChange{
				Action:   routeaction.Add,
				TableID:  mainTableID,
				Prefix:   pfx,
				NextHop:  netip.MustParseAddr("192.0.2.2"),
				Distance: 20,
				Metric:   500,
				ECMPPaths: []sysribevents.ECMPPath{
					{NextHop: netip.MustParseAddr("2001:db8:11::2"), OnLink: true, Weight: 2},
				},
			}
			fk.processEvent(makeSysribPayload([]incomingChange{entry}))
			require.Empty(t, report.Errors(0))

			dumped, err := ops.DumpNexthops()
			require.NoError(t, err)
			zeNHs := zeNexthopsFromDump(dumped)
			require.Len(t, zeNHs, 3, "expected 2 member NHs + 1 MPATH group under rtprotZE")

			var seenV4, seenV6Via, seenGroup bool
			var firstGroupID uint32
			for _, nh := range zeNHs {
				assert.GreaterOrEqual(t, nh.id, minAllocatedNexthopID)
				if len(nh.group) == 2 {
					seenGroup = true
					firstGroupID = nh.id
				} else if nh.gateway == netip.MustParseAddr("192.0.2.2") {
					seenV4 = true
					assert.Equal(t, uint8(unix.AF_INET), nh.family)
				} else if nh.gateway == netip.MustParseAddr("2001:db8:11::2") {
					seenV6Via = true
					assert.Equal(t, uint8(unix.AF_INET6), nh.family)
					assert.NotZero(t, nh.flags&unix.RTNH_F_ONLINK)
				}
			}
			assert.True(t, seenV4 && seenV6Via && seenGroup)

			// Verify route carries RTA_NH_ID at priority 20 and NO RTA_MULTIPATH.
			nhIDs, err := ops.DumpRouteNexthopIDs()
			require.NoError(t, err)
			assert.Equal(t, firstGroupID, nhIDs[routeNHSlot{prefix: pfx.String(), table: mainTableID, priority: 20}])
			assert.False(t, rawRouteHasMultipathAttr(t, pfx, mainTableID))

			// Verify kernel FIB lookup succeeds and listZeRoutes counts both hops.
			_, err = forwardingDecision(t, h, "10.200.0.10")
			require.NoError(t, err)
			listed, err := backend.listZeRoutes()
			require.NoError(t, err)
			require.Len(t, listed, 1)
			assert.Equal(t, 2, listed[0].nextHops)
			assert.False(t, listed[0].degraded)

			// 2. Update ECMP group (swap 2nd member to 203.0.113.2): no cascade drop.
			entry.Action = routeaction.Update
			entry.ECMPPaths = []sysribevents.ECMPPath{
				{NextHop: netip.MustParseAddr("203.0.113.2"), Weight: 3},
			}
			fk.processEvent(makeSysribPayload([]incomingChange{entry}))
			require.Empty(t, report.Errors(0))

			nhIDs, err = ops.DumpRouteNexthopIDs()
			require.NoError(t, err)
			secondGroupID := nhIDs[routeNHSlot{prefix: pfx.String(), table: mainTableID, priority: 20}]
			assert.NotZero(t, secondGroupID)
			assert.NotEqual(t, firstGroupID, secondGroupID)

			dumped, err = ops.DumpNexthops()
			require.NoError(t, err)
			zeNHs = zeNexthopsFromDump(dumped)
			require.Len(t, zeNHs, 3, "old group and old member must be removed on replace")

			// 3. Install a second route sharing the new group, then withdraw first route
			// and flush the second; verify zero rtprotZE NHs remain and foreign NH survives.
			pfx2 := netip.MustParsePrefix("10.201.0.0/24")
			entry2 := entry
			entry2.Action = routeaction.Add
			entry2.Prefix = pfx2
			fk.processEvent(makeSysribPayload([]incomingChange{entry2}))

			entry.Action = routeaction.Withdraw
			fk.processEvent(makeSysribPayload([]incomingChange{entry}))
			dumped, err = ops.DumpNexthops()
			require.NoError(t, err)
			assert.Len(t, zeNexthopsFromDump(dumped), 3, "shared group must survive withdrawal of first route")

			fk.flushRoutes()
			dumped, err = ops.DumpNexthops()
			require.NoError(t, err)
			assert.Empty(t, zeNexthopsFromDump(dumped), "flush must remove all rtprotZE nexthops")
			assert.Len(t, dumped, 1, "foreign nexthop ID 10 must survive flush")
			assert.Equal(t, foreignNHID, dumped[0].id)
		})
	})

	t.Run("MPLS per-member NHA_ENCAP", func(t *testing.T) {
		loadMPLSModules(t)
		withNetNS(t, func() {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)

			h, err := netlink.NewHandle()
			require.NoError(t, err)
			defer h.Close()
			addLoopback(t, h)
			enableNetnsMPLS(t)

			createNHTestLink(t, h, "zempls0", "192.0.2.1/24", "")
			createNHTestLink(t, h, "zempls1", "198.51.100.1/24", "")

			fk := newFIBKernel(&netlinkBackend{handle: h})
			ops := rawNexthopNetlinkOps{}

			pfx := netip.MustParsePrefix("10.210.0.0/24")
			fk.processEvent(makeSysribPayload([]incomingChange{{
				Action:    routeaction.Add,
				TableID:   mainTableID,
				Prefix:    pfx,
				NextHop:   netip.MustParseAddr("192.0.2.2"),
				Distance:  20,
				Labels:    []uint32{16001},
				ECMPPaths: []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("198.51.100.2"), Labels: []uint32{16002, 24002}}},
			}}))
			require.Empty(t, report.Errors(0))

			dumped, err := ops.DumpNexthops()
			require.NoError(t, err)
			mplsMembers := 0
			for _, nh := range zeNexthopsFromDump(dumped) {
				if len(nh.group) == 0 && nh.encapType == unix.LWTUNNEL_ENCAP_MPLS {
					mplsMembers++
				}
			}
			assert.Equal(t, 2, mplsMembers, "both ECMP member nexthops must carry LWTUNNEL_ENCAP_MPLS")

			fk.processEvent(makeSysribPayload([]incomingChange{{
				Action: routeaction.Withdraw, TableID: mainTableID, Prefix: pfx,
			}}))
			dumped, err = ops.DumpNexthops()
			require.NoError(t, err)
			assert.Empty(t, zeNexthopsFromDump(dumped))
		})
	})
}
