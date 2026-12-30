// Design: docs/architecture/ospf/ospf-ext-9-graceful-restart.md -- OSPFv3 GR preservation + v6 Grace-LSA.
// Related: gr_restarter.go (capture on prepare, restore on resume), origination_v6.go
//
//	(v6OriginateLinkLSA pattern), gr.go (grManager preserved Interface-ID map).
//
// RFC: standards/rfc/short/rfc5187.md sec 3.1 (LSA-ID -> prefix correspondence preservation),
//
//	sec 3.2 (Interface-ID preservation), sec 2.1/2.2 (native LS Type 0x000B Grace-LSA).
package ospf

import (
	"encoding/binary"
	"maps"
	"net/netip"

	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	packet "github.com/ze-software/ze/internal/plugins/ospf/packet"
	ospftypes "github.com/ze-software/ze/internal/plugins/ospf/types"
	ospfv3packet "github.com/ze-software/ze/internal/plugins/ospf/v3/packet"
	ospfv3types "github.com/ze-software/ze/internal/plugins/ospf/v3/types"
)

// lsidToUint32 is the inverse of v6SummaryLSID: it reads the arbitrary 32-bit LSA ID from a
// LinkStateID's big-endian bytes.
func lsidToUint32(id ospftypes.LinkStateID) uint32 {
	return binary.BigEndian.Uint32(id[:])
}

// captureInterfaceIDs snapshots the OSPFv3 Interface ID of every configured interface for the
// RFC 5187 sec 3.2 preservation map persisted in the restart fact.
func (e *engine) captureInterfaceIDs() map[string]uint32 {
	out := map[string]uint32{}
	topo := e.lsdbTopology()
	for i := range topo {
		if topo[i].Name == "" {
			continue
		}
		out[topo[i].Name] = topo[i].InterfaceID
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// capturePrefixLSIDs snapshots the RFC 5187 sec 3.1 LSA-ID -> prefix correspondence for
// redistributed OSPFv3 External LSAs (the arbitrary 32-bit LSA ID assigned per prefix).
func (e *engine) capturePrefixLSIDs() map[string]uint32 {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.redistV6) == 0 {
		return nil
	}
	out := make(map[string]uint32, len(e.redistV6))
	for pfx, lsid := range e.redistV6 {
		out[pfx.String()] = lsidToUint32(lsid)
	}
	return out
}

// restorePrefixLSIDs rebuilds the redistV6 LSA-ID map on resume so each redistributed prefix
// re-originates under the SAME arbitrary 32-bit LSA ID (RFC 5187 sec 3.1, no network churn).
func (e *engine) restorePrefixLSIDs(m map[string]uint32) {
	if len(m) == 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for s, v := range m {
		pfx, err := netip.ParsePrefix(s)
		if err != nil {
			continue
		}
		e.redistV6[pfx] = v6SummaryLSID(v)
		if v >= e.redistV6Next {
			e.redistV6Next = v + 1
		}
	}
}

// restoreInterfaceIDs restores the protocol Interface IDs for this engine's lifetime,
// including after graceful-restart suppression ends. Hellos, adjacency lookup and
// Link/Network/Router LSAs must retain the same identity (RFC 5187 sec 3.2).
func (e *engine) restoreInterfaceIDs(m map[string]uint32) {
	if e.gr == nil || len(m) == 0 {
		return
	}
	e.gr.mu.Lock()
	defer e.gr.mu.Unlock()
	if e.gr.preservedIfaceIDs == nil {
		e.gr.preservedIfaceIDs = map[string]uint32{}
	}
	maps.Copy(e.gr.preservedIfaceIDs, m)
}

// grInterfaceID returns the protocol Interface ID restored at startup (RFC 5187
// sec 3.2), or the live kernel ifindex when none was restored. The kernel transport
// index remains independent. Callers may hold e.mu; GR callbacks must release
// gr.mu before looking up engine state.
func (e *engine) grInterfaceID(name string) uint32 {
	if e.gr != nil {
		e.gr.mu.Lock()
		id, ok := e.gr.preservedIfaceIDs[name]
		e.gr.mu.Unlock()
		if ok {
			return id
		}
	}
	return interfaceIndex(name)
}

// grPreserveInterfaceID pins the active OSPFv3 Interface ID for name in
// gr.preservedIfaceIDs before a transport rebind swaps to a recreated control
// device, so neither Hellos nor re-originated LSAs change Interface ID when
// the new TAP gets a different kernel ifindex.
func (e *engine) grPreserveInterfaceID(name string, fallbackID uint32) {
	if e.gr == nil {
		return
	}
	e.mu.Lock()
	var activeID uint32
	if rt := e.interfaces[name]; rt != nil {
		activeID = rt.DetailSnapshot().InterfaceID
	}
	e.mu.Unlock()

	if activeID == 0 {
		activeID = interfaceIndex(name)
	}
	if activeID == 0 {
		activeID = fallbackID
	}
	if activeID == 0 {
		return
	}
	e.gr.mu.Lock()
	defer e.gr.mu.Unlock()
	if e.gr.preservedIfaceIDs == nil {
		e.gr.preservedIfaceIDs = map[string]uint32{}
	}
	if _, already := e.gr.preservedIfaceIDs[name]; !already {
		e.gr.preservedIfaceIDs[name] = activeID
	}
}

// v6OriginateGraceLSA originates (or MaxAge-flushes) the OSPFv3 native Grace-LSA (LS Type
// 0x000B, LS ID = Interface ID) on one interface, reusing the v6OriginateLinkLSA link-scope
// origination pattern (RFC 5187 sec 2.1/2.2). Returns the header OriginateLinkSelf returned
// and whether a new instance was installed (false when the interface has no usable Interface
// ID, the body is unchanged, or MinLSInterval refused).
func (e *engine) v6OriginateGraceLSA(router ospftypes.RouterID, info *ospflsdb.InterfaceInfo, period uint32, reason uint8, withdraw bool) (packet.LSAHeader, bool) {
	ifaceID := info.InterfaceID
	if ifaceID == 0 {
		return packet.LSAHeader{}, false
	}
	body := ospfv3packet.GraceLSA{GracePeriod: period, Reason: reason}
	bodyBytes := make([]byte, body.EncodedLen())
	body.WriteTo(bodyBytes, 0)
	key := ospftypes.LSAKey{
		Type:              ospftypes.LSTypeGraceV6,
		LinkStateID:       v6SummaryLSID(ifaceID),
		AdvertisingRouter: router,
	}
	if withdraw {
		// An engine that originated the LSA itself holds the same body, which
		// OriginateLinkSelf below refuses as unchanged. It stays the route of an engine that
		// holds no copy, because the one before the restart originated it.
		//
		// RFC 3623 Section 2.3: "Any grace-LSAs that the router originated should be flushed."
		if hdr, flushed := e.lsdb.WithdrawLinkSelf(info.Name, key); flushed {
			return hdr, true
		}
	}
	return e.lsdb.OriginateLinkSelf(info.Name, info.AreaID, key, bodyBytes, func(seq ospftypes.LSSequenceNumber, purge bool) packet.LSA {
		return v6SelfLSA(ospfv3packet.LSA{
			Header: v6OriginHeader(ospfv3types.LSTypeGrace, ospfv3types.LinkStateID(key.LinkStateID), router, seq, purge || withdraw),
			Grace:  &body,
		})
	})
}
