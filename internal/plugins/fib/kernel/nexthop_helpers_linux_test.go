//go:build linux

// Design: docs/architecture/core-design.md -- Linux nexthop objects and ECMP groups
// Related: nexthop_object_linux.go -- rtprotZE nexthop objects and ECMP groups

package fibkernel

import (
	"encoding/binary"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/nldump"
)

// rawZeRoute holds the raw netlink route fields dumped for a Ze-owned prefix.
type rawZeRoute struct {
	priority     uint32
	nhid         uint32
	hasMultipath bool
	hasGateway   bool
	attrs        map[uint16][]byte
}

// dumpedKernelNexthop holds one parsed RTM_NEWNEXTHOP message from RTM_GETNEXTHOP.
type dumpedKernelNexthop struct {
	id           uint32
	family       uint8
	protocol     uint8
	flags        uint32
	ifindex      int
	gateway      netip.Addr
	encapType    uint16
	encapBytes   []byte
	group        []nhGroupMember
	groupType    uint16
	hasGroupType bool
	blackhole    bool
}

// resolvedNexthopMember holds one resolved member of a kernel ECMP nexthop group.
type resolvedNexthopMember struct {
	id         uint32
	family     uint8
	protocol   uint8
	flags      uint32
	ifindex    int
	gateway    netip.Addr
	weight     uint8
	encapType  uint16
	encapBytes []byte
}

// resolvedNexthopGroup holds a resolved rtprotZE multipath nexthop group and its members.
type resolvedNexthopGroup struct {
	groupID   uint32
	protocol  uint8
	groupType uint16
	members   []resolvedNexthopMember
}

func parseRouteAttrsMap(t *testing.T, raw []byte) map[uint16][]byte {
	t.Helper()
	parsed, err := nl.ParseRouteAttr(raw)
	require.NoError(t, err)
	attrs := make(map[uint16][]byte, len(parsed))
	for _, attr := range parsed {
		attrs[attr.Attr.Type&nlattrTypeMask] = attr.Value
	}
	return attrs
}

// dumpRawZeRoutes dumps raw RTM_GETROUTE entries owned by rtprotZE for prefix in table.
func dumpRawZeRoutes(t *testing.T, prefix netip.Prefix, table uint32) []rawZeRoute {
	t.Helper()
	family := uint8(unix.AF_INET)
	if prefix.Addr().Is6() {
		family = unix.AF_INET6
	}
	msgs, err := nldump.Complete(func() ([][]byte, error) {
		req := nl.NewNetlinkRequest(unix.RTM_GETROUTE, unix.NLM_F_DUMP)
		req.AddData(&nl.RtMsg{
			Family:   family,
			Table:    unix.RT_TABLE_UNSPEC,
			Protocol: uint8(rtprotZE),
		})
		return req.Execute(unix.NETLINK_ROUTE, unix.RTM_NEWROUTE)
	})
	require.NoError(t, err)

	wantAddr := prefix.Masked().Addr().Unmap()
	var out []rawZeRoute
	for _, msg := range msgs {
		if len(msg) < unix.SizeofRtMsg {
			continue
		}
		hdr := nl.DeserializeRtMsg(msg)
		if hdr.Protocol != uint8(rtprotZE) {
			continue
		}
		if int(hdr.Dst_len) != prefix.Bits() {
			continue
		}
		attrs := parseRouteAttrsMap(t, msg[unix.SizeofRtMsg:])
		dst := netip.IPv4Unspecified()
		if hdr.Family == unix.AF_INET6 {
			dst = netip.IPv6Unspecified()
		}
		if rawDst := attrs[unix.RTA_DST]; len(rawDst) > 0 {
			parsedDst, ok := netip.AddrFromSlice(rawDst)
			if !ok {
				continue
			}
			dst = parsedDst.Unmap()
		}
		if dst != wantAddr {
			continue
		}
		tbl := uint32(hdr.Table)
		if rawTable := attrs[unix.RTA_TABLE]; len(rawTable) >= 4 {
			tbl = binary.NativeEndian.Uint32(rawTable[:4])
		}
		if tbl != table {
			continue
		}
		var priority uint32
		if rawPrio := attrs[unix.RTA_PRIORITY]; len(rawPrio) >= 4 {
			priority = binary.NativeEndian.Uint32(rawPrio[:4])
		}
		var nhid uint32
		if rawNHID := attrs[attrNexthopID]; len(rawNHID) >= 4 {
			nhid = binary.NativeEndian.Uint32(rawNHID[:4])
		}
		out = append(out, rawZeRoute{
			priority:     priority,
			nhid:         nhid,
			hasMultipath: attrs[unix.RTA_MULTIPATH] != nil,
			hasGateway:   attrs[unix.RTA_GATEWAY] != nil || attrs[unix.RTA_VIA] != nil,
			attrs:        attrs,
		})
	}
	return out
}

// dumpKernelNexthops dumps all kernel nexthop objects and groups via RTM_GETNEXTHOP.
func dumpKernelNexthops(t *testing.T) []dumpedKernelNexthop {
	t.Helper()
	dumped, err := nldump.Complete(func() ([]dumpedKernelNexthop, error) {
		req := nl.NewNetlinkRequest(unix.RTM_GETNEXTHOP, unix.NLM_F_DUMP)
		req.AddRawData(serializeNhmsg(unix.Nhmsg{}))
		msgs, execErr := req.Execute(unix.NETLINK_ROUTE, unix.RTM_NEWNEXTHOP)
		if execErr != nil {
			return nil, execErr
		}
		result := make([]dumpedKernelNexthop, 0, len(msgs))
		for _, msg := range msgs {
			if len(msg) < unix.SizeofNhmsg {
				continue
			}
			item := dumpedKernelNexthop{
				family:   msg[0],
				protocol: msg[2],
				flags:    binary.NativeEndian.Uint32(msg[4:8]),
			}
			attrs, parseErr := nl.ParseRouteAttr(msg[unix.SizeofNhmsg:])
			if parseErr != nil {
				return nil, parseErr
			}
			for _, attr := range attrs {
				switch attr.Attr.Type & nlattrTypeMask {
				case unix.NHA_ID:
					if len(attr.Value) >= 4 {
						item.id = binary.NativeEndian.Uint32(attr.Value[:4])
					}
				case unix.NHA_OIF:
					if len(attr.Value) >= 4 {
						item.ifindex = int(binary.NativeEndian.Uint32(attr.Value[:4]))
					}
				case unix.NHA_GATEWAY:
					if addr, ok := netip.AddrFromSlice(attr.Value); ok {
						item.gateway = addr.Unmap()
					}
				case unix.NHA_ENCAP_TYPE:
					if len(attr.Value) >= 2 {
						item.encapType = binary.NativeEndian.Uint16(attr.Value[:2])
					}
				case unix.NHA_ENCAP:
					item.encapBytes = append([]byte(nil), attr.Value...)
				case unix.NHA_BLACKHOLE:
					item.blackhole = true
				case unix.NHA_GROUP_TYPE:
					if len(attr.Value) >= 2 {
						item.groupType = binary.NativeEndian.Uint16(attr.Value[:2])
						item.hasGroupType = true
					}
				case unix.NHA_GROUP:
					count := min(len(attr.Value)/unix.SizeofNexthopGrp, maxECMPGroupMembers)
					item.group = make([]nhGroupMember, 0, count)
					for idx := range count {
						off := idx * unix.SizeofNexthopGrp
						item.group = append(item.group, nhGroupMember{
							id:     binary.NativeEndian.Uint32(attr.Value[off : off+4]),
							weight: attr.Value[off+4],
						})
					}
				}
			}
			if item.id != 0 {
				result = append(result, item)
			}
		}
		return result, nil
	})
	require.NoError(t, err)
	return dumped
}

// zeKernelNexthops returns all rtprotZE nexthop objects and groups in the namespace.
func zeKernelNexthops(t *testing.T) []dumpedKernelNexthop {
	t.Helper()
	var out []dumpedKernelNexthop
	for _, nh := range dumpKernelNexthops(t) {
		if nh.protocol == uint8(rtprotZE) {
			out = append(out, nh)
		}
	}
	return out
}

// resolveKernelNexthopGroup resolves nhid into a validated rtprotZE multipath group and its members.
func resolveKernelNexthopGroup(t *testing.T, nhid uint32) resolvedNexthopGroup {
	t.Helper()
	require.NotZero(t, nhid, "ECMP route must carry a non-zero RTA_NH_ID")
	require.GreaterOrEqual(t, nhid, minAllocatedNexthopID, "nexthop group ID must be in Ze's allocated range")

	byID := make(map[uint32]dumpedKernelNexthop)
	for _, nh := range dumpKernelNexthops(t) {
		byID[nh.id] = nh
	}

	grp, ok := byID[nhid]
	require.True(t, ok, "kernel nexthop group %d missing from RTM_GETNEXTHOP dump", nhid)
	require.Equal(t, uint8(rtprotZE), grp.protocol, "nexthop group %d must have rtprotZE protocol", nhid)
	require.True(t, grp.hasGroupType, "nexthop group %d missing NHA_GROUP_TYPE", nhid)
	require.Equal(t, nexthopGrpTypeMPATH, grp.groupType, "nexthop group %d must be NEXTHOP_GRP_TYPE_MPATH", nhid)
	require.NotEmpty(t, grp.group, "nexthop group %d has no members", nhid)

	members := make([]resolvedNexthopMember, 0, len(grp.group))
	for _, entry := range grp.group {
		mem, exists := byID[entry.id]
		require.True(t, exists, "member nexthop %d referenced by group %d missing from kernel", entry.id, nhid)
		require.Equal(t, uint8(rtprotZE), mem.protocol, "member nexthop %d must have rtprotZE protocol", entry.id)
		require.Empty(t, mem.group, "member nexthop %d must not itself be a group", entry.id)
		require.False(t, mem.blackhole, "member nexthop %d must not be blackhole", entry.id)
		members = append(members, resolvedNexthopMember{
			id:         mem.id,
			family:     mem.family,
			protocol:   mem.protocol,
			flags:      mem.flags,
			ifindex:    mem.ifindex,
			gateway:    mem.gateway,
			weight:     entry.weight,
			encapType:  mem.encapType,
			encapBytes: mem.encapBytes,
		})
	}

	return resolvedNexthopGroup{
		groupID:   nhid,
		protocol:  grp.protocol,
		groupType: grp.groupType,
		members:   members,
	}
}

// requireECMPNexthopGroup asserts that prefix in table at priority is installed
// with RTA_NH_ID (no RTA_MULTIPATH, RTA_GATEWAY, or RTA_VIA) and returns the
// resolved rtprotZE nexthop group.
func requireECMPNexthopGroup(t *testing.T, prefix netip.Prefix, table, priority uint32) resolvedNexthopGroup {
	t.Helper()
	rawRoutes := dumpRawZeRoutes(t, prefix, table)
	var matched []rawZeRoute
	for _, route := range rawRoutes {
		if route.priority == priority {
			matched = append(matched, route)
		}
	}
	require.Len(t, matched, 1, "expected 1 rtprotZE route for %s in table %d at priority %d", prefix, table, priority)
	route := matched[0]
	require.False(t, route.hasMultipath, "ECMP route %s must not carry RTA_MULTIPATH", prefix)
	require.False(t, route.hasGateway, "ECMP route %s must not carry inline RTA_GATEWAY/RTA_VIA", prefix)
	return resolveKernelNexthopGroup(t, route.nhid)
}
