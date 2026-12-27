//go:build linux

// Design: docs/architecture/mpls/mpls-kernel.md -- kernel AF_MPLS table reader
// Related: show_forwarding.go -- the handler that picks a reader by data plane
// Related: register.go -- registers this reader for the "kernel" data plane
//
// dumpMPLSRoutes reads the kernel's AF_MPLS routing table via netlink. Each
// AF_MPLS route is keyed by an incoming label (MPLSDst); NewDst carries the
// outgoing label stack for a swap, Gw the next hop and LinkIndex the egress
// device. An outgoing stack consisting solely of the implicit-null label (3)
// means pop (penultimate-hop popping / disposition).
package mpls

import (
	"fmt"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rtproto"
)

// rtprotZE is the rtm_protocol the fib-kernel plugin tags its routes with;
// label-imposition (push) routes are ze-owned IP routes carrying an MPLS encap.
const rtprotZE = rtproto.FIBKernel

// ipRouteLister lists the kernel's IP routes of one family that match filter
// in the attributes mask names. netlink.RouteListFiltered is the one the
// command uses; a test hands routes of its own.
type ipRouteLister func(family int, filter *netlink.Route, mask uint64) ([]netlink.Route, error)

func dumpMPLSRoutes(limit int) ([]mplsfib.ForwardingEntry, error) {
	links, lerr := netlink.LinkList()
	if lerr != nil {
		return nil, fmt.Errorf("mpls: link list: %w", lerr)
	}
	idxName, vrfTableByIdx := buildLinkMaps(links)

	out := make([]mplsfib.ForwardingEntry, 0, limit)

	// AF_MPLS table: swap/pop entries keyed by incoming label.
	mplsRoutes, err := netlink.RouteList(nil, netlink.FAMILY_MPLS)
	if err != nil {
		return nil, fmt.Errorf("mpls: route list: %w", err)
	}
	out = appendMPLSLabelEntries(out, mplsRoutes, idxName, vrfTableByIdx, limit)
	if limit > 0 && len(out) >= limit {
		return out, nil
	}

	// IP tables: label-imposition (push) routes are ze-owned IP routes carrying
	// an MPLS label encap (BGP labeled-unicast or LDP/RSVP-TE ingress). Without
	// these, `show mpls forwarding` would omit every push entry.
	return appendPushEntries(out, netlink.RouteListFiltered, idxName, limit)
}

func buildLinkMaps(links []netlink.Link) (map[int]string, map[int]uint32) {
	idxName := make(map[int]string, len(links))
	vrfTableByIdx := make(map[int]uint32)
	for _, l := range links {
		attrs := l.Attrs()
		idxName[attrs.Index] = attrs.Name
		vrf, isVRF := l.(*netlink.Vrf)
		if !isVRF {
			continue
		}
		if iprule.VRFTables.Contains(vrf.Table) {
			vrfTableByIdx[attrs.Index] = vrf.Table
		}
	}
	return idxName, vrfTableByIdx
}

func appendMPLSLabelEntries(
	out []mplsfib.ForwardingEntry,
	mplsRoutes []netlink.Route,
	idxName map[int]string,
	vrfTableByIdx map[int]uint32,
	limit int,
) []mplsfib.ForwardingEntry {
	for i := range mplsRoutes {
		if limit > 0 && len(out) >= limit {
			return out
		}
		if mplsRoutes[i].MPLSDst == nil {
			continue
		}
		entry := mplsfib.ForwardingEntry{
			InLabel: *mplsRoutes[i].MPLSDst,
			Device:  idxName[mplsRoutes[i].LinkIndex],
		}
		if mplsRoutes[i].Gw != nil {
			entry.NextHop = mplsRoutes[i].Gw.String()
		}
		if dst, ok := mplsRoutes[i].NewDst.(*netlink.MPLSDestination); ok && dst != nil {
			entry.OutLabels = dst.Labels
		}
		entry.Operation = mplsfib.LabelOperation(entry.OutLabels)
		if entry.Operation == "pop" && entry.NextHop == "" && mplsRoutes[i].Via == nil {
			if tbl, ok := vrfTableByIdx[mplsRoutes[i].LinkIndex]; ok {
				t := tbl
				entry.TableID = &t
			}
		}
		out = append(out, entry)
	}
	return out
}

// appendPushEntries adds the push rows of every route table to out, up to
// limit rows in all, limit <= 0 meaning no cap.
//
// The bindings drop every table but main unless the mask holds
// RT_FILTER_TABLE, and with that bit a filter table of RT_TABLE_UNSPEC matches
// each one (vendor/github.com/vishvananda/netlink/route_linux.go,
// RouteListFilteredIter).
func appendPushEntries(out []mplsfib.ForwardingEntry, list ipRouteLister, idxName map[int]string, limit int) ([]mplsfib.ForwardingEntry, error) {
	filter := &netlink.Route{Table: unix.RT_TABLE_UNSPEC, Protocol: rtprotZE}
	for _, fam := range []int{netlink.FAMILY_V4, netlink.FAMILY_V6} {
		ipRoutes, ierr := list(fam, filter, netlink.RT_FILTER_TABLE|netlink.RT_FILTER_PROTOCOL)
		if ierr != nil {
			return nil, fmt.Errorf("mpls: ip route list: %w", ierr)
		}
		for i := range ipRoutes {
			if limit > 0 && len(out) >= limit {
				return out, nil
			}
			if entry, ok := pushEntryFromRoute(&ipRoutes[i], idxName); ok {
				out = append(out, entry)
			}
		}
	}
	return out, nil
}

// routeTable answers the number of the route table a kernel route is in, and
// false for a table that holds no selected route: the main table and the
// network-instance tables are the route tables. Ze's private label contexts
// (RSVP-TE bypasses, selected by a packet mark) also carry protocol 250 and a
// label stack, in tables of their own that no destination lookup reaches.
func routeTable(table int) (uint32, bool) {
	if table < 0 {
		return 0, false
	}
	id := uint32(table) //nolint:gosec // a netlink attribute carries the table as a uint32.
	if id == networkinstance.DefaultTableID {
		return id, true
	}
	return id, iprule.VRFTables.Contains(id)
}

// pushEntryFromRoute builds a "push" ForwardingEntry from a ze-owned IP route
// carrying an MPLS label encap, or returns ok=false when r is not one (foreign
// protocol, no prefix, a table that is no route table, or no MPLS encap).
func pushEntryFromRoute(r *netlink.Route, idxName map[int]string) (mplsfib.ForwardingEntry, bool) {
	if r.Protocol != rtprotZE || r.Dst == nil {
		return mplsfib.ForwardingEntry{}, false
	}
	table, ok := routeTable(r.Table)
	if !ok {
		return mplsfib.ForwardingEntry{}, false
	}
	enc, ok := r.Encap.(*netlink.MPLSEncap)
	if !ok || enc == nil {
		return mplsfib.ForwardingEntry{}, false
	}
	entry := mplsfib.ForwardingEntry{
		FEC:       r.Dst.String(),
		TableID:   &table,
		Operation: "push",
		OutLabels: enc.Labels,
		Device:    idxName[r.LinkIndex],
	}
	if r.Gw != nil {
		entry.NextHop = r.Gw.String()
	}
	return entry, true
}
